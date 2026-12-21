#!/usr/bin/env bash
# admin-query-ai.sh — Interactive CLI for querying AI generation data.
# Usage: ./scripts/admin-query-ai.sh [command] [args...]
# Config: sources deploy/.env for DATABASE_URL (or set DATABASE_URL env var).
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
ENV_FILE="$SCRIPT_DIR/../deploy/.env"
# External env wins; only fall back to .env when unset.
if [ -z "${DATABASE_URL:-}" ] && [ -f "$ENV_FILE" ]; then
    set -a && source "$ENV_FILE" && set +a
fi

DB_URL="${DATABASE_URL:?DATABASE_URL not set in environment or deploy/.env}"

show_help() {
    cat <<'EOF'
Commands:
  feedback [N]       Show last N feedback entries (default 20)
  failures [N]       Show last N failed generations (default 20)
  history [N]        Show last N builder history entries (default 20)
  stats              Summary statistics across all tables
  prompts            List all unique user prompts (most frequent first)
  bad-outputs        Show outputs that received thumbs-down
  good-outputs       Show outputs that received thumbs-up
  search PATTERN     Search prompts and code for a pattern (regex)
  export FILENAME    Export all data to a JSONL file
  help               This help message
EOF
}

q() {
    psql "$DB_URL" -X "$@"
}

case "${1:-help}" in
    feedback)
        q -c "SELECT id, created_at::timestamp(0), rating, left(user_prompt, 60) AS prompt, comment FROM llm_feedback ORDER BY created_at DESC LIMIT ${2:-20};"
        ;;
    failures)
        q -c "SELECT id, created_at::timestamp(0), left(prompt, 60) AS prompt, jsonb_array_length(attempts) AS attempts, left(final_error, 80) AS error FROM llm_failures ORDER BY created_at DESC LIMIT ${2:-20};"
        ;;
    history)
        q -c "SELECT id, created_at::timestamp(0), mode, strip_len, speed_mult, color_corrected, left(code, 60) AS code_preview FROM builder_history ORDER BY created_at DESC LIMIT ${2:-20};"
        ;;
    stats)
        echo "=== Feedback Ratings ==="
        q -c "SELECT CASE rating WHEN 1 THEN '👍 Good' ELSE '👎 Bad' END AS rating, count(*) FROM llm_feedback GROUP BY rating;"
        echo ""
        echo "=== Builder Mode Breakdown ==="
        q -c "SELECT mode, count(*) AS cnt, round(avg(speed_mult)::numeric, 2) AS avg_speed, min(strip_len) AS min_leds, max(strip_len) AS max_leds FROM builder_history GROUP BY mode ORDER BY cnt DESC;"
        echo ""
        echo "=== Failure Stats ==="
        q -c "SELECT count(*) AS total_failures, round(avg(jsonb_array_length(attempts))::numeric, 1) AS avg_attempts FROM llm_failures;"
        echo ""
        echo "=== Total Records ==="
        q -c "SELECT 'feedback' AS tbl, count(*) FROM llm_feedback UNION ALL SELECT 'failures', count(*) FROM llm_failures UNION ALL SELECT 'builder_history', count(*) FROM builder_history;"
        ;;
    prompts)
        q -c "SELECT user_prompt, count(*) AS uses, max(created_at)::timestamp(0) AS last_used FROM llm_feedback GROUP BY user_prompt ORDER BY uses DESC LIMIT 50;"
        ;;
    bad-outputs)
        q -x -c "SELECT created_at::timestamp(0), user_prompt, final_code, comment FROM llm_feedback WHERE rating = -1 ORDER BY created_at DESC LIMIT ${2:-10};"
        ;;
    good-outputs)
        q -x -c "SELECT created_at::timestamp(0), user_prompt, final_code, comment FROM llm_feedback WHERE rating = 1 ORDER BY created_at DESC LIMIT ${2:-10};"
        ;;
    search)
        if [ -z "${2:-}" ]; then
            echo "Usage: $0 search PATTERN" >&2; exit 1
        fi
        echo "=== Searching in prompts ==="
        q -c "SELECT id, created_at::timestamp(0), rating, left(user_prompt, 80) AS match FROM llm_feedback WHERE user_prompt ILIKE '%${2}%' ORDER BY created_at DESC LIMIT 20;"
        echo ""
        echo "=== Searching in generated code ==="
        q -c "SELECT id, created_at::timestamp(0), rating, left(final_code, 80) AS match FROM llm_feedback WHERE final_code ILIKE '%${2}%' ORDER BY created_at DESC LIMIT 20;"
        ;;
    export)
        OUTFILE="${2:-ai-export-$(date +%Y%m%d-%H%M%S).jsonl}"
        echo '{"type":"feedback","data":[' > "$OUTFILE"
        q -At -c "SELECT row_to_json(t) FROM (SELECT * FROM llm_feedback ORDER BY created_at) t;" | sed 's/$/,/' >> "$OUTFILE"
        echo '{"type":"failures","data":[' >> "$OUTFILE"
        q -At -c "SELECT row_to_json(t) FROM (SELECT * FROM llm_failures ORDER BY created_at) t;" | sed 's/$/,/' >> "$OUTFILE"
        echo '{"type":"history","data":[' >> "$OUTFILE"
        q -At -c "SELECT row_to_json(t) FROM (SELECT * FROM builder_history ORDER BY created_at) t;" | sed 's/$/,//' >> "$OUTFILE"
        echo '}' >> "$OUTFILE"
        echo "Exported $(wc -l < "$OUTFILE") lines → $OUTFILE"
        ;;
    help|*)
        show_help
        ;;
esac