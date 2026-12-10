#!/usr/bin/env bash
# The ui8px gate (ui8kit preset, max 0) on the Laravel Go panel views: resources/views (the
# starter's panel, same policy as fastygo/laravel-starter: .ui8px/policy extends ui8kit, allowed.json
# lists the app-level deltas). The storefront and cabinet screens (internal/web/screens) are app
# screens, brand taste with no 8+4 rule (ui8kit/contract rule 05, layer "Apps"): --screens reports
# them, never fails. ui/kit is the installed kit (never edited) and is not linted.
#
# ui8px 0.5.0 is built from github.com/ui8kit/ui8px-cli at a pinned commit (tag v0.5.0 =
# 7e5eb9a65a9eacbbaab34778bc19dfd091e373c3; no npm registry package needed). The build fails if the
# fetched tree is not that commit. Set UI8PX="node /path/to/dist/index.js" to use another build.
#   scripts/ui8px.sh                 lint resources/views
#   scripts/ui8px.sh --rendered DIR  also lint rendered HTML saved in DIR (report only)
#   scripts/ui8px.sh --screens       also report internal/web/screens (app screens, report only)
set -euo pipefail
TAG="${UI8PX_TAG:-v0.5.0}"
SHA="${UI8PX_SHA:-7e5eb9a65a9eacbbaab34778bc19dfd091e373c3}"
ROOT="$(cd "$(dirname "$0")/.." && pwd)"
cd "$ROOT"
if [[ -z "${UI8PX:-}" ]]; then
  DIR=".tools/ui8px-cli-${SHA:0:7}"
  if [[ ! -f "$DIR/dist/index.js" ]]; then
    rm -rf "$DIR"
    git -c advice.detachedHead=false clone -q --depth 1 --branch "$TAG" https://github.com/ui8kit/ui8px-cli "$DIR"
    got="$(git -C "$DIR" rev-parse HEAD)"
    if [[ "$got" != "$SHA" ]]; then
      echo "ui8px $TAG is $got, expected $SHA: refusing to build" >&2
      rm -rf "$DIR"; exit 1
    fi
    (cd "$DIR" && npm ci --silent --no-audit --no-fund && npm run --silent build)
  fi
  UI8PX="node $DIR/dist/index.js"
fi
$UI8PX lint resources/views
if [[ "${1:-}" == "--screens" ]]; then
  $UI8PX lint internal/web/screens --ignore '*_templ.go' || true
fi
if [[ "${1:-}" == "--rendered" && -n "${2:-}" ]]; then
  # Rendered pages carry the kit's own recipe classes (ui/kit), which the app cannot
  # change: report, do not fail.
  $UI8PX lint "$2" || true
fi
