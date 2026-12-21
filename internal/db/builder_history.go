// Builder history persistence: records every anarchy program generated in the
// visual builder for future recall / analytics / debugging. Not exposed to frontend.
package db

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

// BuilderHistoryEntry captures one generation event from the visual builder.
type BuilderHistoryEntry struct {
	Code           string    `json:"code"`
	Prompt         string    `json:"prompt,omitempty"`
	Mode           string    `json:"mode"`
	StripLen       int       `json:"strip_len"`
	SpeedMult      float64   `json:"speed_mult"`
	WrapMode       string    `json:"wrap_mode"`
	ColorCorrected bool      `json:"color_corrected"`
	CreatedAt      time.Time `json:"created_at"`
}

// RecordBuilderHistory inserts a new entry into builder_history. Call this
// from the LLM generate handler and/or a dedicated builder-save endpoint.
func RecordBuilderHistory(ctx context.Context, pool *pgxpool.Pool, e BuilderHistoryEntry) error {
	if e.CreatedAt.IsZero() {
		e.CreatedAt = time.Now()
	}
	_, err := pool.Exec(ctx,
		`INSERT INTO builder_history (code, prompt, mode, strip_len, speed_mult, wrap_mode, color_corrected, created_at)
		 VALUES ($1, $2, $3, $4, $5, $6, $7, $8)`,
		e.Code, e.Prompt, e.Mode, e.StripLen, e.SpeedMult, e.WrapMode, e.ColorCorrected, e.CreatedAt,
	)
	if err != nil {
		return fmt.Errorf("db: record builder history: %w", err)
	}
	return nil
}

// ListRecentBuilderHistory returns recent builder entries for admin/debug use.
func ListRecentBuilderHistory(ctx context.Context, pool *pgxpool.Pool, limit int) ([]BuilderHistoryEntry, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	rows, err := pool.Query(ctx,
		`SELECT code, prompt, mode, strip_len, speed_mult, wrap_mode, color_corrected, created_at
		 FROM builder_history ORDER BY created_at DESC LIMIT $1`,
		limit,
	)
	if err != nil {
		return nil, fmt.Errorf("db: list builder history: %w", err)
	}
	defer rows.Close()

	var result []BuilderHistoryEntry
	for rows.Next() {
		var e BuilderHistoryEntry
		if err := rows.Scan(&e.Code, &e.Prompt, &e.Mode, &e.StripLen, &e.SpeedMult, &e.WrapMode, &e.ColorCorrected, &e.CreatedAt); err != nil {
			return nil, fmt.Errorf("db: scan builder history: %w", err)
		}
		result = append(result, e)
	}
	return result, rows.Err()
}