// Preset persistence: CRUD over the presets table with validation and
// slug generation. All writes funnel through this file so the future
// approval hook (§4.2 of docs/PLAN.md) touches one place only.
package db

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Limits mirrored by the sender package; kept here so the DB layer is
// self-contained and independently testable.
const (
	// MaxCodeBytes is the 64 KiB code cap from PLAN.md §4.3.
	MaxCodeBytes = 64 * 1024
	// MinGridWidth/MaxGridWidth bound the virtual-grid width (PLAN.md §4.4).
	MinGridWidth = 1
	MaxGridWidth = 1024
)

// Mode is the loop transform applied when sending a preset's pattern.
type Mode string

// Supported loop modes.
const (
	ModeRepeat      Mode = "repeat"
	ModeScrollLeft  Mode = "scroll_left"
	ModeScrollRight Mode = "scroll_right"
	ModeShimmy      Mode = "shimmy"
)

// ErrInvalidPreset wraps per-field validation failures; Details lists reasons.
type ErrInvalidPreset struct {
	Details []string
}

func (e *ErrInvalidPreset) Error() string {
	return "db: invalid preset: " + strings.Join(e.Details, "; ")
}

// IsInvalidPreset reports whether err was produced by Validate/NewPreset.
func IsInvalidPreset(err error) bool {
	var e *ErrInvalidPreset
	return errors.As(err, &e)
}

// ValidMode reports whether m is a supported loop mode.
func ValidMode(m Mode) bool {
	switch m {
	case ModeRepeat, ModeScrollLeft, ModeScrollRight, ModeShimmy:
		return true
	}
	return false
}

// Preset is a stored gallery entry.
type Preset struct {
	ID        int64     `json:"id"`
	Slug      string    `json:"slug"`
	Name      string    `json:"name"`
	Code      string    `json:"code"`
	Tags      string    `json:"tags"`
	Mode      Mode      `json:"mode"`
	GridWidth int       `json:"grid_width"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

// PresetSummary is the light shape returned by List (no code/timestamps).
type PresetSummary struct {
	Slug      string `json:"slug"`
	Name      string `json:"name"`
	Tags      string `json:"tags"`
	Mode      Mode   `json:"mode"`
	GridWidth int    `json:"grid_width"`
}

// Store reads/writes presets against a pgx pool.
type Store struct {
	pool *pgxpool.Pool
}

// NewStore builds a Store on an existing pool.
func NewStore(pool *pgxpool.Pool) *Store {
	return &Store{pool: pool}
}
// Pool exposes the underlying pgx pool for direct queries outside Store methods.
func (s *Store) Pool() *pgxpool.Pool { return s.pool }

// NewPresetInput describes a user-supplied preset for Create/Update.
type NewPresetInput struct {
	Name      string
	Code      string
	Tags      string // optional; comma-separated
	Mode      Mode   // optional; defaults to repeat
	GridWidth int    // optional; 0 means default 56
}

// GenerateSlug derives a url-safe slug from an arbitrary name, preserving
// readability: lowercase, non-alphanumerics collapsed to single dashes,
// leading/trailing dashes trimmed. Returns "" when nothing alphanumeric
// survives. Callers append a numeric suffix if the result collides.
func GenerateSlug(name string) string {
	name = strings.ToLower(strings.TrimSpace(name))
	var b strings.Builder
	lastDash := false
	for _, r := range name {
		switch {
		case unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_':
			// underscores are valid anarchy identifiers; keep them verbatim
			b.WriteRune(r)
			lastDash = false
		case lastDash || b.Len() == 0:
			// skip: leading dashes and runs of separators collapse
		default:
			b.WriteByte('-')
			lastDash = true
		}
	}
	out := b.String()
	return strings.Trim(out, "-")
}

// Validate enforces field constraints. Empty Name or Code fails; Tags may be
// empty; Mode must be known (empty counts as invalid here — callers default it);
// GridWidth must lie in [MinGridWidth, MaxGridWidth]. Code must not contain
// NUL bytes (mirrors sender hardening).
func Validate(in NewPresetInput) error {
	var problems []string
	add := func(format string, args ...any) {
		problems = append(problems, fmt.Sprintf(format, args...))
	}
	if strings.TrimSpace(in.Name) == "" {
		add("name is required")
	}
	if len(in.Code) == 0 {
		add("code is required")
	} else if len(in.Code) > MaxCodeBytes {
		add("code exceeds %d bytes", MaxCodeBytes)
	}
	if strings.ContainsRune(in.Code, 0) {
		add("code contains NUL byte")
	}
	if in.Mode != "" && !ValidMode(in.Mode) {
		add("unknown mode %q", in.Mode)
	}
	// GridWidth == 0 is the "unset" sentinel handled by withDefaults; any
	// explicit value must sit inside the inclusive range.
	if in.GridWidth != 0 && (in.GridWidth < MinGridWidth || in.GridWidth > MaxGridWidth) {
		add("grid_width out of range (%d..%d)", MinGridWidth, MaxGridWidth)
	}
	if len(problems) > 0 {
		return &ErrInvalidPreset{Details: problems}
	}
	return nil
}

// withDefaults applies create-time defaults: mode repeat, grid width 56.
func (in NewPresetInput) withDefaults() NewPresetInput {
	if in.Mode == "" {
		in.Mode = ModeRepeat
	}
	if in.GridWidth == 0 {
		in.GridWidth = 56
	}
	return in
}

// Create inserts a new preset, deriving a unique slug from its name. If the
// base slug already exists, a -2, -3, … suffix is tried until free.
func (s *Store) Create(ctx context.Context, in NewPresetInput) (*Preset, error) {
	in = in.withDefaults()
	if err := Validate(in); err != nil {
		return nil, err
	}

	base := GenerateSlug(in.Name)
	if base == "" {
		return nil, &ErrInvalidPreset{Details: []string{"name yields no usable slug characters"}}
	}
	slug := base
	for n := 2; ; n++ {
		exists, err := s.slugExists(ctx, slug)
		if err != nil {
			return nil, err
		}
		if !exists {
			break
		}
		slug = fmt.Sprintf("%s-%d", base, n)
	}

	row := s.pool.QueryRow(ctx, `
		INSERT INTO presets (slug, name, code, tags, mode, grid_width)
		VALUES ($1, $2, $3, $4, $5, $6)
		RETURNING id, slug, name, code, tags, mode, grid_width, created_at, updated_at`,
		slug, in.Name, in.Code, in.Tags, string(in.Mode), in.GridWidth)
	return scanPreset(row)
}

// Get returns one preset by slug, or ErrPresetNotFound.
func (s *Store) Get(ctx context.Context, slug string) (*Preset, error) {
	row := s.pool.QueryRow(ctx, `
		SELECT id, slug, name, code, tags, mode, grid_width, created_at, updated_at
		FROM presets WHERE slug = $1`, slug)
	p, err := scanPreset(row)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrPresetNotFound
	}
	return p, err
}

// List returns summaries of all presets ordered by name.
func (s *Store) List(ctx context.Context) ([]PresetSummary, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT slug, name, tags, mode, grid_width FROM presets ORDER BY name ASC`)
	if err != nil {
		return nil, fmt.Errorf("db: list presets: %w", err)
	}
	defer rows.Close()
	out := []PresetSummary{}
	for rows.Next() {
		var p PresetSummary
		if err := rows.Scan(&p.Slug, &p.Name, &p.Tags, &p.Mode, &p.GridWidth); err != nil {
			return nil, fmt.Errorf("db: scan preset summary: %w", err)
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// Update replaces name/code/tags/mode/grid_width of an existing preset.
// Slug and timestamps other than updated_at are preserved.
func (s *Store) Update(ctx context.Context, slug string, in NewPresetInput) (*Preset, error) {
	in = in.withDefaults()
	if err := Validate(in); err != nil {
		return nil, err
	}
	row := s.pool.QueryRow(ctx, `
		UPDATE presets SET
			name = $2, code = $3, tags = $4, mode = $5, grid_width = $6, updated_at = now()
		WHERE slug = $1
		RETURNING id, slug, name, code, tags, mode, grid_width, created_at, updated_at`,
		slug, in.Name, in.Code, in.Tags, string(in.Mode), in.GridWidth)
	p, err := scanPreset(row)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrPresetNotFound
	}
	return p, err
}

// Delete removes a preset by slug. Returns ErrPresetNotFound when absent.
func (s *Store) Delete(ctx context.Context, slug string) error {
	tag, err := s.pool.Exec(ctx, `DELETE FROM presets WHERE slug = $1`, slug)
	if err != nil {
		return fmt.Errorf("db: delete preset: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return ErrPresetNotFound
	}
	return nil
}

func (s *Store) slugExists(ctx context.Context, slug string) (bool, error) {
	var n int
	err := s.pool.QueryRow(ctx, `SELECT count(*) FROM presets WHERE slug = $1`, slug).Scan(&n)
	if err != nil {
		return false, fmt.Errorf("db: check slug: %w", err)
	}
	return n > 0, nil
}

type scanner interface {
	Scan(dest ...any) error
}

func scanPreset(sc scanner) (*Preset, error) {
	var p Preset
	var mode string
	err := sc.Scan(&p.ID, &p.Slug, &p.Name, &p.Code, &p.Tags, &mode, &p.GridWidth, &p.CreatedAt, &p.UpdatedAt)
	if err != nil {
		return nil, err
	}
	p.Mode = Mode(mode)
	return &p, nil
}
