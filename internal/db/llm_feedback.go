// LLM feedback persistence: stores user ratings on generated code for prompt improvement.
package db

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

// RecordLLMFeedback stores a user's thumbs-up/down rating on LLM-generated code,
// along with the full system+user messages and raw output for future analysis.
func RecordLLMFeedback(ctx context.Context, pool *pgxpool.Pool, userPrompt string, messages []any, rawOutput, finalCode string, rating int, comment string) error {
	msgsJSON, err := json.Marshal(messages)
	if err != nil {
		return fmt.Errorf("db: marshal llm feedback messages: %w", err)
	}
	_, err = pool.Exec(ctx,
		`INSERT INTO llm_feedback (user_prompt, full_messages, raw_output, final_code, rating, comment, created_at) VALUES ($1, $2, $3, $4, $5, $6, $7)`,
		userPrompt, msgsJSON, rawOutput, finalCode, rating, comment, time.Now(),
	)
	if err != nil {
		return fmt.Errorf("db: store llm feedback: %w", err)
	}
	return nil
}

// RecentLLMFeedback returns recent feedback entries for admin review.
type LLFFeedbackRow struct {
	ID         int64     `json:"id"`
	UserPrompt string    `json:"user_prompt"`
	Rating     int       `json:"rating"`
	Comment    string    `json:"comment"`
	CreatedAt  time.Time `json:"created_at"`
}

func ListRecentLLMFeedback(ctx context.Context, pool *pgxpool.Pool, limit int) ([]LLFFeedbackRow, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	rows, err := pool.Query(ctx,
		`SELECT id, user_prompt, rating, comment, created_at FROM llm_feedback ORDER BY created_at DESC LIMIT $1`,
		limit,
	)
	if err != nil {
		return nil, fmt.Errorf("db: list llm feedback: %w", err)
	}
	defer rows.Close()

	var result []LLFFeedbackRow
	for rows.Next() {
		var r LLFFeedbackRow
		if err := rows.Scan(&r.ID, &r.UserPrompt, &r.Rating, &r.Comment, &r.CreatedAt); err != nil {
			return nil, fmt.Errorf("db: scan llm feedback: %w", err)
		}
		result = append(result, r)
	}
	return result, nil
}