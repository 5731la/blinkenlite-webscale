// LLM failure persistence: stores failed generation attempts for investigation.
package db

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

// LLMFailureAttempt captures one retry cycle's output and validation error.
type LLMFailureAttempt struct {
	Output     string `json:"output"`
	ValidationError string `json:"validation_error,omitempty"`
	TransportError  string `json:"transport_error,omitempty"`
}

// StoreLLMFailure records a failed generation request with all attempt details.
func StoreLLMFailure(ctx context.Context, pool *pgxpool.Pool, prompt string, attempts []LLMFailureAttempt, finalErr string) error {
	data, err := json.Marshal(attempts)
	if err != nil {
		return fmt.Errorf("db: marshal llm failures: %w", err)
	}
	_, err = pool.Exec(ctx,
		`INSERT INTO llm_failures (prompt, attempts, final_error, created_at) VALUES ($1, $2, $3, $4)`,
		prompt, data, finalErr, time.Now(),
	)
	if err != nil {
		return fmt.Errorf("db: store llm failure: %w", err)
	}
	return nil
}

// RecentLLMFailures returns the most recent failed generations for admin review.
type LLMPresetRow struct {
	ID         int64     `json:"id"`
	Prompt     string    `json:"prompt"`
	Attempts   []LLMFailureAttempt `json:"attempts"`
	FinalError string    `json:"final_error"`
	CreatedAt  time.Time `json:"created_at"`
}

func ListRecentLLMFailures(ctx context.Context, pool *pgxpool.Pool, limit int) ([]LLMPresetRow, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	rows, err := pool.Query(ctx,
		`SELECT id, prompt, attempts, final_error, created_at FROM llm_failures ORDER BY created_at DESC LIMIT $1`,
		limit,
	)
	if err != nil {
		return nil, fmt.Errorf("db: list llm failures: %w", err)
	}
	defer rows.Close()

	var result []LLMPresetRow
	for rows.Next() {
		var r LLMPresetRow
		var rawAttempts []byte
		if err := rows.Scan(&r.ID, &r.Prompt, &rawAttempts, &r.FinalError, &r.CreatedAt); err != nil {
			return nil, fmt.Errorf("db: scan llm failure: %w", err)
		}
		if len(rawAttempts) > 0 {
			json.Unmarshal(rawAttempts, &r.Attempts)
		}
		result = append(result, r)
	}
	return result, nil
}