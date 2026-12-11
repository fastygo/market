#!/usr/bin/env bash
# Local development run (make dev): SQLite in storage/dev, demo catalog and demo accounts, the fake
# payment gateway, mail written to files, the managed API on. Nothing leaves the machine.
#   scripts/dev.sh [binary, default bin/market]   PORT=8090 HOST=127.0.0.1
# First run creates storage/dev/dev.env with random local keys (gitignored) and a managed API token
# in storage/dev/managed-token (scope: everything an agent gets). `rm -rf storage/dev` starts over.
set -euo pipefail
ROOT=$(cd "$(dirname "$0")/.." && pwd); cd "$ROOT"
BIN=${1:-bin/market}; HOST=${HOST:-127.0.0.1}; PORT=${PORT:-8090}
DIR=$ROOT/storage/dev; mkdir -p "$DIR"
rnd() { head -c "$1" /dev/urandom | base64 | tr -d '\n'; }
if [ ! -f "$DIR/dev.env" ]; then
  umask 077
  {
    echo "APP_KEY=base64:$(rnd 32)"
    echo "MARKET_SESSION_SECRET=$(rnd 48)"
    echo "MARKET_DOWNLOAD_SECRET=$(rnd 48)"
  } > "$DIR/dev.env"
  fresh=1
fi
set -a; . "$DIR/dev.env"; set +a
export APP_ENV=local APP_DATA_DIR=$DIR
export ADMIN_EMAIL=${ADMIN_EMAIL:-owner@example.com} ADMIN_PASSWORD=${ADMIN_PASSWORD:-owner-password-1}
export MARKET_FAKE_GATEWAY=1 MARKET_PUBLIC_URL=http://$HOST:$PORT MARKET_MAIL_PROVIDER=file
export BUILDY_MANAGED=1 SEED_DEMO=true
"$BIN" migrate -n -q
if [ "${fresh:-}" = 1 ]; then
  "$BIN" db:seed -n >/dev/null
  MARKET_DEMO=1 MARKET_DEMO_PASSWORD=${MARKET_DEMO_PASSWORD:-demo-password-1} "$BIN" demo:seed >/dev/null
  "$BIN" managed:token-create --name dev 2>/dev/null | grep -o '"token":"[^"]*' | sed 's/.*:"//' > "$DIR/managed-token"
fi
cat <<MSG
market dev: http://$HOST:$PORT  (data: storage/dev, mail: storage/dev/mail)
  panel   http://$HOST:$PORT/admin  ($ADMIN_EMAIL / the ADMIN_PASSWORD you set, default in scripts/dev.sh)
  demo    accounts from demo:seed (password: MARKET_DEMO_PASSWORD, default demo-password-1)
  API     curl -H "Authorization: Bearer \$(cat storage/dev/managed-token)" http://$HOST:$PORT/api/v1/manifest
MSG
exec "$BIN" serve --host "$HOST" --port "$PORT"
