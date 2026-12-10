#!/usr/bin/env bash
# Smoke test of the Laravel Go market (ADR-0040): migrate, seed, optional pb:import, serve, then
# check the public URLs, the admin login and every admin resource. Usage:
#   scripts/smoke-lgo.sh <market-lgo binary> [pb_data dir]
# HEADLESS=1 checks a -tags headless build (no /admin). DB_CONNECTION=postgres + DATABASE_URL in the environment select PostgreSQL; the default is SQLite in a temp dir.
set -euo pipefail
BIN=$(realpath "$1"); PB=${2:-}
DIR=$(mktemp -d); PORT=${SMOKE_PORT:-18093}; B=http://127.0.0.1:$PORT
export APP_ENV=local APP_DATA_DIR=$DIR APP_KEY=base64:$(head -c32 /dev/urandom | base64)
export ADMIN_EMAIL=owner@example.com ADMIN_PASSWORD=owner-password-1
cd "$DIR"
"$BIN" migrate --no-interaction >/dev/null
"$BIN" db:seed --no-interaction >/dev/null
if [ -n "$PB" ]; then "$BIN" pb:import "$PB"; fi
"$BIN" serve --host 127.0.0.1 --port "$PORT" > serve.log 2>&1 &
PID=$!; trap 'kill $PID 2>/dev/null; rm -rf "$DIR"' EXIT
for i in $(seq 1 50); do curl -fs -o /dev/null $B/healthz && break; sleep 0.2; done
fail=0
check() { local want=$1 url=$2 got; got=$(curl -s -b "$DIR/cj" -o /dev/null -w '%{http_code}' "$B$url"); \
  if [ "$got" != "$want" ]; then echo "FAIL $url: $got (want $want)"; fail=1; else echo "ok   $got $url"; fi; }
for u in / /catalog /blog /collections /sitemap.xml /robots.txt /healthz; do check 200 $u; done
check 404 /products/no-such-product
if [ -n "${HEADLESS:-}" ]; then
  check 404 /admin; check 404 /admin/login
else
check 200 /admin/login
check 302 /admin
T=$(curl -s -c "$DIR/cj" $B/admin/login | grep -o 'name="_token" value="[^"]*' | head -1 | sed 's/.*value="//')
curl -s -b "$DIR/cj" -c "$DIR/cj" -o /dev/null -X POST $B/admin/login --data-urlencode "_token=$T" \
  --data-urlencode email=$ADMIN_EMAIL --data-urlencode password=$ADMIN_PASSWORD
check 200 /admin
for r in $(curl -s -b "$DIR/cj" $B/admin | grep -o 'href="/admin/r/[^"]*' | sed 's/href="//' | sort -u); do check 200 $r; done
fi
if [ -n "$PB" ]; then
  for s in $(curl -s $B/sitemap.xml | grep -o '<loc>[^<]*' | sed "s#<loc>http://[^/]*##"); do check 200 "$s"; done
fi
if grep -qi 'panic' serve.log; then echo "FAIL: panic in serve.log"; fail=1; fi
exit $fail
