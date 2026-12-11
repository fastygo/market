#!/usr/bin/env bash
# Builds the PocketBase market binary (removed from main after the cut-over) from the last commit
# that had it, for the import rehearsal only:
#   scripts/rehearse/build-pocketbase.sh <out binary> [ref, default 1536e70]
# The checkout is a temporary git worktree; nothing in the working tree changes.
set -euo pipefail
OUT=$(realpath -m "$1"); REF=${2:-1536e70}
ROOT=$(cd "$(dirname "$0")/../.." && pwd)
WT=$(mktemp -d); trap 'git -C "$ROOT" worktree remove --force "$WT" >/dev/null 2>&1 || rm -rf "$WT"' EXIT
git -C "$ROOT" worktree add --detach "$WT" "$REF" >/dev/null 2>&1
( cd "$WT" && CGO_ENABLED=0 go build -trimpath -o "$OUT" ./cmd/market )
echo "PocketBase market built from $REF: $OUT"
