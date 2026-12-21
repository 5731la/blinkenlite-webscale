#!/usr/bin/env bash
# e2e-smoke.sh — end-to-end smoke test for blinkenlite-webscale.
set -euo pipefail

BASE_URL="${BASE_URL:-http://localhost:8091}"
npass=0
nfail=0

check() {
  local desc="$1"; shift
  if "$@" >/dev/null 2>&1; then
    echo "  ✓ $desc"
    npass=$((npass + 1))
  else
    echo "  ✗ $desc"
    nfail=$((nfail + 1))
  fi
}

echo "=== E2E Smoke Test ==="
echo "Target: $BASE_URL"

# 1. Health check
check "healthz returns ok" \
  sh -c "curl -sf '$BASE_URL/healthz' | grep -q '\"status\":\"ok\"'"

# 2. Config endpoint
check "config returns JSON with gridDefaults" \
  sh -c "curl -sf '$BASE_URL/api/config' | python3 -c 'import sys,json; d=json.load(sys.stdin); assert \"gridDefaults\" in d'"

# 3. Presets list (may be empty if DB not migrated, but should not 500)
check "presets endpoint responds without 5xx" \
  sh -c "code=\$(curl -sfo /dev/null -w '%{http_code}' '$BASE_URL/api/presets'); [ \$code -lt 500 ]"

# 4. WASM asset served
check "wasm module served at /wasm/anarchy_web.js" \
  sh -c "code=\$(curl -sfo /dev/null -w '%{http_code}' '$BASE_URL/wasm/anarchy_web.js'); [ \$code -eq 200 ] || [ \$code -eq 304 ]"

# 5. Static SPA index.html
check "SPA index.html served at root" \
  sh -c "curl -sf '$BASE_URL/' | grep -qi '<!doctype html\\|<div id=.root'"

# 6. Send endpoint validation (invalid code → 400, not 500)
check "send rejects invalid code with 4xx" \
  sh -c "code=\$(curl -sfo /dev/null -w '%{http_code}' -X POST '$BASE_URL/api/send' -H 'Content-Type: application/json' -d '{\"code\":\"\",\"mode\":\"repeat\"}'); [ \$code -ge 400 ] && [ \$code -lt 500 ]"

# 7. Altcha challenge endpoint (503 when disabled, 200 when enabled)
check "altcha challenge endpoint responds appropriately" \
  sh -c "code=\$(curl -sfo /dev/null -w '%{http_code}' '$BASE_URL/api/altcha/challenge'); [ \$code -eq 200 ] || [ \$code -eq 503 ]"

# 8. Rate limiter: rapid burst should eventually get 429
check "rate limiter responds to burst" \
  sh -c "for i in \$(seq 1 70); do curl -sfo /dev/null -w '%{http_code}\\n' '$BASE_URL/api/presets'; done | sort | uniq -c | grep -q '429' && true"

echo ""
echo "Results: $npass passed, $nfail failed"
[ $nfail -eq 0 ] || exit 1