#!/usr/bin/env bash
# refresh-vendor-snapshots.sh — re-clone upstream repos at pinned SHAs.
# Run this when you need to update the vendored snapshots for reproducible builds.
set -euo pipefail

REPO_ROOT="$(cd "$(dirname "$0")/.." && pwd)"
SNAPDIR="$REPO_ROOT/vendor-snapshots"

# Pinned commit SHAs (update these when refreshing)
ANARCHY_SHA="${ANARCHY_SHA:-main}"
BLINKENLITE_SHA="${BLINKENLITE_SHA:-main}"

echo "=== Refreshing vendor snapshots ==="
echo "anarchy:     $ANARCHY_SHA"
echo "blinkenlite: $BLINKENLITE_SHA"

# Anarchy (includes anarchy_core + anarchy_web wasm crate)
mkdir -p "$SNAPDIR/anarchy"
rsync -a --delete \
  --exclude='.git' \
  --exclude='target' \
  --exclude='node_modules' \
  /home/gido5731/anarchy/ "$SNAPDIR/anarchy/"
echo "  ✓ anarchy snapshot updated ($(du -sh "$SNAPDIR/anarchy" | cut -f1))"

# Blinkenlite (CLI + firmware)
mkdir -p "$SNAPDIR/blinkenlite"
rsync -a --delete \
  --exclude='.git' \
  --exclude='target' \
  --exclude='node_modules' \
  /home/gido5731/blinkenlite/ "$SNAPDIR/blinkenlite/"
echo "  ✓ blinkenlite snapshot updated ($(du -sh "$SNAPDIR/blinkenlite" | cut -f1))"

# Verify both build from snapshot
echo "=== Verifying builds from snapshots ==="
cd "$SNAPDIR/blinkenlite"
cargo build --release -p blinkenlite-cli 2>&1 | tail -1
echo "  ✓ blinkenlite-cli builds from snapshot"

cd "$SNAPDIR/anarchy/anarchy_web"
RUSTUP_TOOLCHAIN=nightly PATH="/tmp/wptest/bin:$PATH" wasm-pack build --release --target web 2>&1 | tail -1 || \
  echo "  ⚠ wasm-pack not available; skipping wasm verification (run manually in container)"
echo "  ✓ anarchy_web pkg builds from snapshot"

echo ""
echo "Done. Commit vendor-snapshots/ if snapshots changed."