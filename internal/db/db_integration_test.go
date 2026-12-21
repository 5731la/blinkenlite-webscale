//go:build integration

// Integration tests for internal/db against a live PostgreSQL instance.
// Guarded by build tag `integration`; run with TEST_DB=1 make test-integration.
package db_test

import (
	"context"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/5731la/blinkenlite-webscale/internal/db"
	"github.com/jackc/pgx/v5/pgxpool"
)

func testURL(t *testing.T) string {
	t.Helper()
	if os.Getenv("TEST_DB") != "1" {
		t.Skip("set TEST_DB=1 to run database integration tests")
	}
	u := os.Getenv("DATABASE_URL")
	if u == "" {
		t.Skip("DATABASE_URL not set")
	}
	return u
}

func newPool(t *testing.T, url string) *pgxpool.Pool {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	pool, err := db.Open(ctx, url)
	if err != nil {
		t.Fatalf("open pool: %v", err)
	}
	t.Cleanup(pool.Close)
	return pool
}

// freshDB returns a pool whose presets table is empty regardless of prior state.
func freshDB(t *testing.T) *pgxpool.Pool {
	t.Helper()
	url := testURL(t)
	pool := newPool(t, url)
	ctx := context.Background()
	if _, err := pool.Exec(ctx, `TRUNCATE presets RESTART IDENTITY`); err != nil {
		t.Fatalf("clear presets: %v", err)
	}
	// Reset migration records so each test re-applies migrations from scratch
	// (all scripts are idempotent: IF NOT EXISTS / ON CONFLICT DO NOTHING).
	if _, err := pool.Exec(ctx, `DELETE FROM schema_migrations`); err != nil {
		t.Fatalf("clear schema_migrations: %v", err)
	}
	return pool
}

func TestMigrateIsIdempotent(t *testing.T) {
	url := testURL(t)
	pool := newPool(t, url)
	ctx := context.Background()
	for i := range 2 {
		if err := db.Migrate(ctx, pool); err != nil {
			t.Fatalf("migrate pass %d: %v", i+1, err)
		}
	}
	var n int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM schema_migrations WHERE version IN (1, 2)`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 2 {
		t.Errorf("expected 2 recorded migrations, got %d", n)
	}
}

func TestSeededPresets(t *testing.T) {
	pool := freshDB(t)
	ctx := context.Background()
	if err := db.Migrate(ctx, pool); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	store := db.NewStore(pool)
	list, err := store.List(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(list) < 6 {
		t.Errorf("expected >=6 seeded presets, got %d", len(list))
	}
	seen := map[string]bool{}
	for _, p := range list {
		if seen[p.Slug] {
			t.Errorf("duplicate slug %q", p.Slug)
		}
		seen[p.Slug] = true
		if !db.ValidMode(p.Mode) {
			t.Errorf("preset %q has invalid mode %q", p.Slug, p.Mode)
		}
		if p.GridWidth < db.MinGridWidth || p.GridWidth > db.MaxGridWidth {
			t.Errorf("preset %q has grid_width %d out of range", p.Slug, p.GridWidth)
		}
		full, err := store.Get(ctx, p.Slug)
		if err != nil {
			t.Fatalf("get %s: %v", p.Slug, err)
		}
		if full.Code == "" {
			t.Errorf("preset %q has empty code", p.Slug)
		}
		if strings.Contains(full.Code, "\x00") {
			t.Errorf("preset %q code contains NUL", p.Slug)
		}
	}
}

func TestPresetCRUD(t *testing.T) {
	pool := freshDB(t)
	ctx := context.Background()
	if err := db.Migrate(ctx, pool); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	store := db.NewStore(pool)

	in := db.NewPresetInput{
		Name: "Test Pattern!!!",
		Code: "r = 255;\ng = time;\nb = 0;",
		Tags: "test,demo",
	}
	created, err := store.Create(ctx, in)
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if created.Slug != "test-pattern" {
		t.Errorf("slug = %q, want test-pattern", created.Slug)
	}
	if created.Mode != db.ModeRepeat {
		t.Errorf("default mode = %q, want repeat", created.Mode)
	}
	if created.GridWidth != 56 {
		t.Errorf("default grid_width = %d, want 56", created.GridWidth)
	}

	got, err := store.Get(ctx, "test-pattern")
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	if got.Name != in.Name || got.Code != in.Code || got.Tags != in.Tags {
		t.Errorf("round-trip mismatch: %+v vs %+v", got, in)
	}

	updated, err := store.Update(ctx, "test-pattern", db.NewPresetInput{
		Name:      "Renamed",
		Code:      "r = 0;",
		Tags:      "",
		Mode:      db.ModeShimmy,
		GridWidth: 19,
	})
	if err != nil {
		t.Fatalf("update: %v", err)
	}
	if updated.Slug != "test-pattern" {
		t.Errorf("slug changed on update: %q", updated.Slug)
	}
	if updated.Name != "Renamed" || updated.Mode != db.ModeShimmy || updated.GridWidth != 19 {
		t.Errorf("update did not apply: %+v", updated)
	}
	if !updated.UpdatedAt.After(created.CreatedAt) && !updated.UpdatedAt.Equal(created.CreatedAt) {
		t.Errorf("updated_at did not advance")
	}

	if err := store.Delete(ctx, "test-pattern"); err != nil {
		t.Fatalf("delete: %v", err)
	}
	if _, err := store.Get(ctx, "test-pattern"); err != db.ErrPresetNotFound {
		t.Errorf("get after delete = %v, want ErrPresetNotFound", err)
	}
	if err := store.Delete(ctx, "test-pattern"); err != db.ErrPresetNotFound {
		t.Errorf("delete twice = %v, want ErrPresetNotFound", err)
	}
}

func TestCreateSlugCollision(t *testing.T) {
	pool := freshDB(t)
	ctx := context.Background()
	if err := db.Migrate(ctx, pool); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	store := db.NewStore(pool)
	base := db.NewPresetInput{Name: "Same Name", Code: "r = 1;"}
	if _, err := store.Create(ctx, base); err != nil {
		t.Fatal(err)
	}
	second, err := store.Create(ctx, base)
	if err != nil {
		t.Fatal(err)
	}
	if second.Slug != "same-name-2" {
		t.Errorf("collision slug = %q, want same-name-2", second.Slug)
	}
}

func TestValidation(t *testing.T) {
	cases := []struct {
		name    string
		in      db.NewPresetInput
		wantErr bool
	}{
		{"valid", db.NewPresetInput{Name: "Ok", Code: "r = 1;"}, false},
		{"empty name", db.NewPresetInput{Name: "", Code: "r = 1;"}, true},
		{"empty code", db.NewPresetInput{Name: "X", Code: ""}, true},
		{"nul in code", db.NewPresetInput{Name: "X", Code: "r = 1;\x00"}, true},
		{"code too large", db.NewPresetInput{Name: "X", Code: strings.Repeat("a", db.MaxCodeBytes+1)}, true},
		{"code at cap", db.NewPresetInput{Name: "X", Code: strings.Repeat("a", db.MaxCodeBytes)}, false},
		{"bad mode", db.NewPresetInput{Name: "X", Code: "r = 1;", Mode: "warp"}, true},
		{"grid too small", db.NewPresetInput{Name: "X", Code: "r = 1;", GridWidth: 0 - 1}, true},
		{"grid too big", db.NewPresetInput{Name: "X", Code: "r = 1;", GridWidth: 1025}, true},
		{"grid min ok", db.NewPresetInput{Name: "X", Code: "r = 1;", GridWidth: 1}, false},
		{"grid max ok", db.NewPresetInput{Name: "X", Code: "r = 1;", GridWidth: 1024}, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			err := db.Validate(c.in)
			if (err != nil) != c.wantErr {
				t.Fatalf("Validate() err = %v, wantErr %v", err, c.wantErr)
			}
			if err != nil && !db.IsInvalidPreset(err) {
				t.Fatalf("error type %T not *ErrInvalidPreset", err)
			}
		})
	}
}

func TestLoadMigrationsOrdering(t *testing.T) {
	migs, err := db.LoadMigrations()
	if err != nil {
		t.Fatal(err)
	}
	if len(migs) < 2 {
		t.Fatalf("expected >=2 migrations, got %d", len(migs))
	}
	for i := 1; i < len(migs); i++ {
		if migs[i].Version <= migs[i-1].Version {
			t.Errorf("migrations not sorted at %d: %v then %v", i, migs[i-1].Name, migs[i].Name)
		}
	}
	names := []string{}
	for _, m := range migs {
		names = append(names, fmt.Sprintf("%d:%s", m.Version, m.Name))
	}
	t.Log(strings.Join(names, ", "))
}
