#!/usr/bin/env bash
# admin-export-ai-data.sh — Export AI-generated content and feedback for admin review.
# Usage: ./scripts/admin-export-ai-data.sh [output_dir]
# Config: sources deploy/.env for DATABASE_URL (or set DATABASE_URL env var).
set -euo pipefail

# Auto-load deploy/.env only when DATABASE_URL isn't already set externally.
SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
ENV_FILE="$SCRIPT_DIR/../deploy/.env"
if [ -z "${DATABASE_URL:-}" ] && [ -f "$ENV_FILE" ]; then
    set -a && source "$ENV_FILE" && set +a
fi

DB_URL="${DATABASE_URL:?DATABASE_URL not set in environment or deploy/.env}"
OUTDIR="${1:-./ai-export-$(date +%Y%m%d-%H%M%S)}"
mkdir -p "$OUTDIR"

echo "=== AI Data Export ==="
echo "Database: $DB_URL"
echo "Output:   $OUTDIR"
echo ""

psql_tsv() {
    local sql="$1"
    local outfile="$2"
    psql "$DB_URL" -X -A -t -F $'\t' -c "$sql" > "$outfile"
}

psql_json() {
    local sql="$1"
    local outfile="$2"
    psql "$DB_URL" -X -At -c "SELECT coalesce(json_agg(t), '[]'::json) FROM ($sql) t;" > "$outfile"
}

# 1. Feedback ratings (thumbs up/down + comments)
echo "→ Exporting llm_feedback..."
psql_json \
    "SELECT id, created_at, user_prompt, raw_output, final_code, rating, comment FROM llm_feedback ORDER BY created_at DESC" \
    "$OUTDIR/llm-feedback.json"
psql_tsv \
    "SELECT rating, count(*) AS cnt FROM llm_feedback GROUP BY rating ORDER BY rating" \
    "$OUTDIR/feedback-summary.tsv"
echo "  $(wc -l < "$OUTDIR/llm-feedback.json") bytes → llm-feedback.json"
echo "  Summary → feedback-summary.tsv"

# 2. Failed generations (all retry attempts captured)
echo "→ Exporting llm_failures..."
psql_json \
    "SELECT id, prompt, attempts, final_error, created_at FROM llm_failures ORDER BY created_at DESC" \
    "$OUTDIR/llm-failures.json"
psql_tsv \
    "SELECT count(*) AS total_failures FROM llm_failures" \
    "$OUTDIR/failures-count.txt"
echo "  $(wc -l < "$OUTDIR/llm-failures.json") bytes → llm-failures.json"

# 3. Builder history (every generated program, including metadata)
echo "→ Exporting builder_history..."
psql_json \
    "SELECT id, code, prompt, mode, strip_len, speed_mult, wrap_mode, color_corrected, created_at FROM builder_history ORDER BY created_at DESC" \
    "$OUTDIR/builder-history.json"
psql_tsv \
    "SELECT mode, count(*) AS cnt, round(avg(speed_mult)::numeric, 2) AS avg_speed, min(strip_len)::int AS min_leds, max(strip_len)::int AS max_leds FROM builder_history GROUP BY mode ORDER BY cnt DESC" \
    "$OUTDIR/builder-stats.tsv"
echo "  $(wc -l < "$OUTDIR/builder-history.json") bytes → builder-history.json"
echo "  Stats → builder-stats.tsv"

# 4. Human-readable summary report
cat > "$OUTDIR/report.txt" <<REPORT
AI Usage Report — Generated $(date -u '+%Y-%m-%d %H:%M UTC')
============================================================

Feedback Ratings:
$(column -t -s$'\t' "$OUTDIR/feedback-summary.tsv" 2>/dev/null || cat "$OUTDIR/feedback-summary.tsv")

Builder Mode Breakdown:
$(column -t -s$'\t' "$OUTDIR/builder-stats.tsv" 2>/dev/null || cat "$OUTDIR/builder-stats.tsv")

Total Failures: $(cat "$OUTDIR/failures-count.txt")

Export Files:
  llm-feedback.json     — Full feedback with prompts, outputs, ratings, comments
  llm-failures.json     — Failed generation attempts with per-retry errors
  builder-history.json  — Every generated program with settings metadata
  feedback-summary.tsv  — Rating distribution
  failures-count.txt    — Total failure count
  builder-stats.tsv     — Per-mode aggregates (count, avg speed, avg LEDs)
REPORT

echo ""
echo "=== Export complete ==="
cat "$OUTDIR/report.txt"