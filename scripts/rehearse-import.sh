#!/usr/bin/env bash
# Import rehearsal (ADR-0040 cut-over): money data made by the PocketBase binary, imported into
# the market (Laravel Go) on SQLite and (with DATABASE_URL) PostgreSQL, then checked.
#
#   scripts/rehearse-import.sh <PocketBase market binary> <market binary> [workdir]
#
# The PocketBase binary is no longer on main: scripts/rehearse/build-pocketbase.sh builds it from
# the last commit that had it (1536e70).
#
# 1. a fresh pb_data: demo seed, the fake gateway, extra accounts with passwords (CLI);
# 2. rehearse/drive.py plays orders, refunds, a chargeback, a freeze, payouts, webhook replays and
#    downloads over HTTP against the running PocketBase binary (only local data, no network);
# 3. `market pb:import` on SQLite, and on PostgreSQL when REHEARSE_PG_URL is set;
# 4. `market pb:verify` reconciles counts and money in minor units, rehearse/check.py logs in
#    with the old passwords, replays /dl links and compares every cabinet page with the PocketBase
#    page of the same account.
# Nothing here touches a production server; the environment of the caller is not exported.
set -euo pipefail
PBBIN=$(realpath "$1"); LGO=$(realpath "$2"); ROOT=$(cd "$(dirname "$0")/.." && pwd)
W=${3:-$(mktemp -d)}; mkdir -p "$W"; W=$(realpath "$W")
PORT=${REHEARSE_PORT:-18101}   # PocketBase and then Laravel Go use the same origin: the pages must match byte for byte
PW=demo-password-1; XPW=rehearsal-password-2   # demo seed accounts; extra accounts (user password needs 16+)
# carried over from the PocketBase deployment: signed links and sessions keep working only with the same secrets
SECRETS=(MARKET_SESSION_SECRET=rehearsal-session-secret-0123456789abcdef MARKET_DOWNLOAD_SECRET=rehearsal-download-secret-0123456789abcd
         MARKET_FAKE_WEBHOOK_SECRET=rehearsal-webhook-secret MARKET_TRUSTED_PROXIES=127.0.0.0/8)
pids=()
cleanup() { for p in "${pids[@]:-}"; do [ -n "$p" ] && kill "$p" 2>/dev/null || true; done; }
trap cleanup EXIT
step() { echo; echo "== $*"; }

# ---- 1. fresh PocketBase data ----
step "PocketBase: fresh pb_data, demo seed, accounts"
rm -rf "$W/pb_data"; mkdir -p "$W/pb_data"
pb() { env MARKET_FAKE_GATEWAY=1 MARKET_PUBLIC_URL=http://127.0.0.1:$PORT MARKET_DEMO=1 MARKET_DEMO_PASSWORD=$PW MARKET_MAIL_PROVIDER=file \
  "$PBBIN" --dir "$W/pb_data" "$@" 2>&1 | grep -v 'modernc\|^$\|WARN You are'; }
pb demo seed
pb superuser upsert ops@example.com operator-pass-12
for u in buyer2 buyer3 ops2; do pb user add $u@example.com; echo "$XPW" | pb user password $u@example.com; done
pb role grant ops2@example.com vendor
pb seller vat godudy no; pb seller vat demo-studio no
pb seller add-member godudy ops2@example.com owner
for s in demo-landing-kit aurora-theme seo-toolkit forms-lite agency-site; do pb item sale $s on_sale >/dev/null; done
# the placeholder seed writes several products in the same millisecond; "Newest" then has no defined
# order between them on any database. Real catalogs have distinct stamps: give these distinct ones.
python3 - "$W/pb_data/data.db" <<'PY'
import sqlite3, sys
c = sqlite3.connect(sys.argv[1])
c.execute("UPDATE products SET created = strftime('%Y-%m-%d %H:%M:%f', '2026-12-01 00:00:00', '+' || rowid || ' minutes') || 'Z'")
c.commit()
PY
# the placeholder releases of the seeded catalog have no files; give them one so /dl can serve them
python3 - "$W/pb_data/files/placeholder" <<'PY'
import os, sys, zipfile
d = sys.argv[1]; os.makedirs(d, exist_ok=True)
for s in "aurora-theme nordic-theme seo-toolkit forms-lite agency-site shop-starter".split():
    with zipfile.ZipFile("%s/%s-1.0.0.zip" % (d, s), "w") as z: z.writestr("README.md", "# %s\n" % s)
PY

step "PocketBase: serve and drive"
env MARKET_FAKE_GATEWAY=1 MARKET_PUBLIC_URL=http://127.0.0.1:$PORT MARKET_MAIL_PROVIDER=file "${SECRETS[@]}" \
  "$PBBIN" --dir "$W/pb_data" serve --http 127.0.0.1:$PORT > "$W/pb-serve.log" 2>&1 &
PBPID=$!; pids+=("$PBPID")
for i in $(seq 1 100); do curl -fs -o /dev/null http://127.0.0.1:$PORT/api/health && break; sleep 0.2; done
( cd "$ROOT/scripts/rehearse" && python3 drive.py http://127.0.0.1:$PORT "$W/pb_data" "$W/expect.json" )
echo "PocketBase cabinets (snapshot)"
( cd "$ROOT/scripts/rehearse" && python3 check.py snapshot http://127.0.0.1:$PORT "$W/expect.json" "$W/snap-pb" )
kill "$PBPID"; wait "$PBPID" 2>/dev/null || true
echo "driven; pb_data at $W/pb_data"
# the import only reads pb_data: remember what is in it, to prove that below (rollback = start the old binary again)
treehash() { ( cd "$W/pb_data" && find data.db files -type f -print0 | sort -z | xargs -0 sha256sum | sha256sum | cut -c1-16 ); }
PBHASH=$(treehash)

# ---- 2. Laravel Go: import, verify, serve, check; once per database ----
lgo_run() {  # <label> [postgres url]
  local label=$1 dir="$W/lgo-$1" url=${2:-} rc=0
  step "Laravel Go on $label: migrate, pb:import, pb:verify"
  rm -rf "$dir"; mkdir -p "$dir"
  local envs=(APP_ENV=local APP_DATA_DIR="$dir" APP_KEY=base64:$(head -c32 /dev/urandom | base64) ADMIN_EMAIL=owner@example.com
              ADMIN_PASSWORD=owner-password-1 MARKET_FAKE_GATEWAY=1 MARKET_PUBLIC_URL=http://127.0.0.1:$PORT MARKET_MAIL_PROVIDER=file
              BUILDY_MANAGED=0 "${SECRETS[@]}")
  [ -n "$url" ] && envs+=(DB_CONNECTION=postgres DATABASE_URL="$url")
  lg() { ( cd "$dir" && env "${envs[@]}" "$LGO" "$@" 2>&1 | grep -v ' WARN ' ); }
  lg migrate --no-interaction >/dev/null
  lg db:seed --no-interaction >/dev/null
  lg pb:import "$W/pb_data" | tail -4
  lg pb:verify "$W/pb_data" | tee "$W/verify-$label.log" | grep -v '^ok ' | head -40
  grep -c '^ok ' "$W/verify-$label.log" | sed 's/^/pb:verify checks equal: /'
  ! grep -q '^FAIL' "$W/verify-$label.log" || { echo "pb:verify found differences"; return 1; }
  step "Laravel Go on $label: serve, cabinets against PocketBase, old passwords, /dl, replays, new purchase"
  ( cd "$dir" && exec env "${envs[@]}" "$LGO" serve --host 127.0.0.1 --port $PORT > "$dir/serve.log" 2>&1 ) &
  local pid=$!; pids+=("$pid")
  for i in $(seq 1 100); do curl -fs -o /dev/null http://127.0.0.1:$PORT/healthz && break; sleep 0.2; done
  ( cd "$ROOT/scripts/rehearse" && python3 check.py snapshot http://127.0.0.1:$PORT "$W/expect.json" "$W/snap-$label" ) || rc=1
  ( cd "$ROOT/scripts/rehearse" && python3 check.py compare "$W/snap-pb" "$W/snap-$label" ) || rc=1
  ( cd "$ROOT/scripts/rehearse" && python3 check.py lgo http://127.0.0.1:$PORT "$W/expect.json" "$W/pb_data" "rehearsal-webhook-secret" ) || rc=1
  grep -qi panic "$dir/serve.log" && { echo "panic in serve.log"; rc=1; }
  kill "$pid" 2>/dev/null; wait "$pid" 2>/dev/null || true
  return $rc
}
fail=0
lgo_run sqlite || fail=1
if [ -n "${REHEARSE_PG_URL:-}" ]; then
  PSQL=${PSQL:-psql}
  "$PSQL" "$REHEARSE_PG_URL/postgres?sslmode=disable" -q -c "DROP DATABASE IF EXISTS rehearse" -c "CREATE DATABASE rehearse"
  lgo_run postgres "$REHEARSE_PG_URL/rehearse?sslmode=disable" || fail=1
fi

step "rollback proof: pb_data is untouched and the PocketBase binary serves the same pages from it"
if [ "$(treehash)" = "$PBHASH" ]; then echo "pb_data (data.db + files) unchanged by the imports: $PBHASH"
else echo "pb_data changed during the import"; fail=1; fi
env MARKET_FAKE_GATEWAY=1 MARKET_PUBLIC_URL=http://127.0.0.1:$PORT MARKET_MAIL_PROVIDER=file "${SECRETS[@]}" \
  "$PBBIN" --dir "$W/pb_data" serve --http 127.0.0.1:$PORT > "$W/pb-serve2.log" 2>&1 &
PBPID=$!; pids+=("$PBPID")
for i in $(seq 1 100); do curl -fs -o /dev/null http://127.0.0.1:$PORT/api/health && break; sleep 0.2; done
( cd "$ROOT/scripts/rehearse" && python3 check.py snapshot http://127.0.0.1:$PORT "$W/expect.json" "$W/snap-pb2" >/dev/null &&
  python3 check.py compare "$W/snap-pb" "$W/snap-pb2" ) || fail=1
kill "$PBPID"; wait "$PBPID" 2>/dev/null || true

step "finance figures shown to the vendor, the second seller and the partner (RUB)"
( cd "$ROOT/scripts/rehearse"
  python3 check.py finance "$W/snap-pb" > "$W/finance-pb.txt"; echo "PocketBase:"; cut -c1-200 "$W/finance-pb.txt"
  for d in "$W"/snap-sqlite "$W"/snap-postgres; do
    [ -d "$d" ] || continue
    python3 check.py finance "$d" > "$W/finance-$(basename "$d").txt"
    if cmp -s "$W/finance-pb.txt" "$W/finance-$(basename "$d").txt"; then echo "$(basename "$d" | sed s/snap-//): the same figures"
    else echo "$(basename "$d" | sed s/snap-//): FIGURES DIFFER"; diff "$W/finance-pb.txt" "$W/finance-$(basename "$d").txt" || true; exit 1; fi
  done ) || fail=1
[ "$fail" = 0 ] && echo && echo "REHEARSAL OK" || { echo; echo "REHEARSAL FAILED"; exit 1; }
