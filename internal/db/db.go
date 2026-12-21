// Package db owns the PostgreSQL connection pool, embedded SQL migrations,
// and preset persistence for blinkenlite-webscale.
package db

import (
	"context"
	"embed"
	"errors"
	"fmt"
	"io/fs"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

//go:embed all:migrations
var migrationFS embed.FS

const migrationsDir = "migrations"

// ErrPresetNotFound is returned by Get/Delete when no preset matches the slug.
var ErrPresetNotFound = errors.New("db: preset not found")

// Open connects to the database at databaseURL and returns a ready-to-use
// pool. The caller owns Close(). Migrations are NOT applied here; call Migrate.
func Open(ctx context.Context, databaseURL string) (*pgxpool.Pool, error) {
	cfg, err := pgxpool.ParseConfig(databaseURL)
	if err != nil {
		return nil, fmt.Errorf("db: parse database url: %w", err)
	}
	cfg.MaxConns = 8
	cfg.MaxConnIdleTime = 5 * time.Minute
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		return nil, fmt.Errorf("db: connect: %w", err)
	}
	pingCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	if err := pool.Ping(pingCtx); err != nil {
		pool.Close()
		return nil, fmt.Errorf("db: ping: %w", err)
	}
	return pool, nil
}

// Migration is one versioned SQL script from the embedded set.
type Migration struct {
	Version int    // numeric prefix of the filename, e.g. 2 for 0002_*.sql
	Name    string // full filename, e.g. 0002_seed_presets.sql
	SQL     string
}

// LoadMigrations returns all embedded migration scripts sorted by version.
func LoadMigrations() ([]Migration, error) {
	entries, err := fs.Glob(migrationFS, migrationsDir+"/*.sql")
	if err != nil {
		return nil, fmt.Errorf("db: list migrations: %w", err)
	}
	migs := make([]Migration, 0, len(entries))
	for _, entry := range entries {
		version, err := versionOf(entry)
		if err != nil {
			return nil, err
		}
		sqlBytes, err := migrationFS.ReadFile(entry)
		if err != nil {
			return nil, fmt.Errorf("db: read migration %s: %w", entry, err)
		}
		migs = append(migs, Migration{Version: version, Name: entry[strings.LastIndex(entry, "/")+1:], SQL: string(sqlBytes)})
	}
	sort.Slice(migs, func(i, j int) bool { return migs[i].Version < migs[j].Version })
	return migs, nil
}

// versionOf extracts the integer prefix ("0007_foo.sql" → 7).
func versionOf(name string) (int, error) {
	base := name
	if i := strings.LastIndex(base, "/"); i >= 0 {
		base = base[i+1:]
	}
	underscore := strings.IndexByte(base, '_')
	if underscore <= 0 {
		return 0, fmt.Errorf("db: migration file %q has no numeric prefix", base)
	}
	v, err := strconv.Atoi(base[:underscore])
	if err != nil {
		return 0, fmt.Errorf("db: migration file %q has invalid version prefix: %w", base, err)
	}
	return v, nil
}

// Migrate applies every pending embedded migration in version order inside a
// single transaction each, tracking applied versions in schema_migrations.
// Safe to call on every startup: already-applied versions are skipped.
func Migrate(ctx context.Context, pool *pgxpool.Pool) error {
	if _, err := pool.Exec(ctx, `CREATE TABLE IF NOT EXISTS schema_migrations (
		version    INTEGER PRIMARY KEY,
		name       TEXT NOT NULL,
		applied_at TIMESTAMPTZ NOT NULL DEFAULT now()
	)`); err != nil {
		return fmt.Errorf("db: create schema_migrations: %w", err)
	}

	migs, err := LoadMigrations()
	if err != nil {
		return err
	}

	applied, err := appliedVersions(ctx, pool)
	if err != nil {
		return err
	}

	for _, m := range migs {
		if applied[m.Version] {
			continue
		}
		tx, err := pool.Begin(ctx)
		if err != nil {
			return fmt.Errorf("db: begin migration %s: %w", m.Name, err)
		}
		if _, err := tx.Exec(ctx, m.SQL); err != nil {
			_ = tx.Rollback(ctx)
			return fmt.Errorf("db: apply migration %s: %w", m.Name, err)
		}
		if _, err := tx.Exec(ctx,
			`INSERT INTO schema_migrations (version, name) VALUES ($1, $2)`, m.Version, m.Name); err != nil {
			_ = tx.Rollback(ctx)
			return fmt.Errorf("db: record migration %s: %w", m.Name, err)
		}
		if err := tx.Commit(ctx); err != nil {
			return fmt.Errorf("db: commit migration %s: %w", m.Name, err)
		}
	}
	return nil
}

func appliedVersions(ctx context.Context, pool *pgxpool.Pool) (map[int]bool, error) {
	rows, err := pool.Query(ctx, `SELECT version FROM schema_migrations`)
	if err != nil {
		return nil, fmt.Errorf("db: read schema_migrations: %w", err)
	}
	defer rows.Close()
	out := map[int]bool{}
	for rows.Next() {
		var v int
		if err := rows.Scan(&v); err != nil {
			return nil, fmt.Errorf("db: scan schema_migrations: %w", err)
		}
		out[v] = true
	}
	return out, rows.Err()
}
