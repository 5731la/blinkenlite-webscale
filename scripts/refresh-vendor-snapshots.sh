#!/usr/bin/env bash
# refresh-vendor-snapshots.sh — re-pin upstream SHAs in deploy/Containerfile.
# The Containerfile clones at build time; this script updates the pinned commits.
set -euo pipefail

REPO_ROOT="$(cd "$(dirname "$0")/.." && pwd)"
CONTAINERFILE="$REPO_ROOT/deploy/Containerfile"

echo "=== Fetching latest HEADs from upstream ==="
ANARCHY_SHA=$(git -C /home/gido5731/anarchy rev-parse HEAD)
BLINKENLITE_SHA=$(git -C /home/gido5731/blinkenlite rev-parse HEAD)

echo "anarchy:     $ANARCHY_SHA"
echo "blinkenlite: $BLINKENLITE_SHA"

# Update ARG lines in Containerfile
sed -i "s/^ARG ANARCHY_SHA=.*/ARG ANARCHY_SHA=$ANARCHY_SHA/" "$CONTAINERFILE"
sed -i "s/^ARG BLINKENLITE_SHA=.*/ARG BLINKENLITE_SHA=$BLINKENLITE_SHA/" "$CONTAINERFILE"

echo "✓ Containerfile pinned SHAs updated."
echo ""
echo "Next steps:"
echo "  1. Review changes: git diff deploy/Containerfile"
echo "  2. Rebuild container: docker compose -f deploy/compose.yml build --no-cache web"
echo "  3. Commit if satisfied."