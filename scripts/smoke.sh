#!/usr/bin/env bash
# Smoke test of the market (Laravel Go, ADR-0040): migrate, seed, optional pb:import, serve, then
# check the public URLs, the admin login and every admin resource. Usage:
#   scripts/smoke.sh <market binary> [pb_data dir of a PocketBase market]
# HEADLESS=1 checks a -tags headless build (no /admin). DB_CONNECTION=postgres + DATABASE_URL in the environment select PostgreSQL; the default is SQLite in a temp dir.
# Without a pb_data dir the placeholder catalog is seeded (SEED_DEMO) and a fake-gateway purchase
# runs end to end: checkout form, provider page, webhook, inbox/outbox ticks, receipt, ledger,
# entitlement, purchase email and the signed /dl link.
set -euo pipefail
BIN=$(realpath "$1"); PB=${2:-}; ROOT=$(cd "$(dirname "$0")/.." && pwd)
DIR=$(mktemp -d); PORT=${SMOKE_PORT:-18093}; B=http://127.0.0.1:$PORT
export APP_ENV=local APP_DATA_DIR=$DIR APP_KEY=base64:$(head -c32 /dev/urandom | base64)
export ADMIN_EMAIL=owner@example.com ADMIN_PASSWORD=owner-password-1
export MARKET_FAKE_GATEWAY=1 MARKET_PUBLIC_URL=$B MARKET_MAIL_PROVIDER=file
# the managed API (/api/v1, /mcp) is on unless BUILDY_MANAGED=0; SMOKE_DUMP=<dir> keeps its answers
export BUILDY_MANAGED=${BUILDY_MANAGED:-1}
if [ -z "$PB" ]; then export SEED_DEMO=true; fi
cd "$DIR"
"$BIN" migrate --no-interaction >/dev/null
"$BIN" db:seed --no-interaction >/dev/null
if [ -n "$PB" ]; then "$BIN" pb:import "$PB"; fi
if [ -z "$PB" ]; then
  # operator commands (role/seller/item/user/i18n/demo)
  cli() { if "$BIN" "$@" >/dev/null 2>&1; then echo "ok   cli $*"; else echo "FAIL cli $*"; fail_cli=1; fi; }
  fail_cli=0
  cli user:add ops@example.com
  echo "a-long-enough-password-1" | cli user:password ops@example.com
  cli role:grant ops@example.com vendor
  cli seller:vat ops-store no
  cli seller:add-member godudy ops@example.com staff
  cli item:sale nordic-theme freeze_only
  cli i18n:check "$ROOT/ui/dict/en.json"
  MARKET_DEMO=1 MARKET_DEMO_PASSWORD=demo-password-1 cli demo:seed
  [ "$fail_cli" = 0 ] || { echo "FAIL operator commands"; exit 1; }
fi
if [ "$BUILDY_MANAGED" = 1 ]; then
  TOK=$("$BIN" managed:token-create --name smoke --scopes entries:read,orders:read,comments:read 2>/dev/null | grep -o '"token":"[^"]*' | sed 's/.*:"//')
  WTOK=$("$BIN" managed:token-create --name smoke-w --scopes entries:write 2>/dev/null | grep -o '"token":"[^"]*' | sed 's/.*:"//')
  # A token created without a scope list (an agent token) never reads customer emails.
  ATOK=$("$BIN" managed:token-create --name smoke-agent 2>/dev/null | grep -o '"token":"[^"]*' | sed 's/.*:"//')
  # A token without entries:read sees only what the public storefront shows.
  PTOK=$("$BIN" managed:token-create --name smoke-public --scopes comments:read 2>/dev/null | grep -o '"token":"[^"]*' | sed 's/.*:"//')
fi
"$BIN" serve --host 127.0.0.1 --port "$PORT" > serve.log 2>&1 &
PID=$!; trap 'kill $PID 2>/dev/null; rm -rf "$DIR"' EXIT
for i in $(seq 1 50); do curl -fs -o /dev/null $B/healthz && break; sleep 0.2; done
fail=0
check() { local want=$1 url=$2 got; got=$(curl -s -b "$DIR/cj" -o /dev/null -w '%{http_code}' "$B$url"); \
  if [ "$got" != "$want" ]; then echo "FAIL $url: $got (want $want)"; fail=1; else echo "ok   $got $url"; fi; }
for u in / /catalog /blog /collections /sitemap.xml /robots.txt /healthz; do check 200 $u; done
robots=$(curl -s "$B/robots.txt")
case "$robots" in *'Disallow: /admin'*'Disallow: /api/'*'Disallow: /mcp'*) echo "ok   robots.txt closes /admin /api/ /mcp";; *) echo "FAIL robots.txt: $robots"; fail=1;; esac
if curl -s "$B/sitemap.xml" | grep -q '<lastmod>'; then echo "ok   sitemap.xml has lastmod"; else echo "FAIL sitemap.xml: no lastmod"; fail=1; fi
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
if [ -z "$PB" ]; then
  # a purchase with the fake gateway (guest checkout form -> provider page -> webhook)
  CO=$(curl -s -c "$DIR/cj" -b "$DIR/cj" $B/checkout/aurora-theme)
  CS=$(echo "$CO" | grep -o 'name="csrf" value="[^"]*' | sed 's/.*value="//')
  KEY=$(echo "$CO" | grep -o 'name="key" value="[^"]*' | sed 's/.*value="//')
  PAY=$(curl -s -c "$DIR/cj" -b "$DIR/cj" -o /dev/null -w '%{redirect_url}' -X POST $B/checkout/form -H "Origin: $B" \
    --data-urlencode csrf=$CS --data-urlencode key=$KEY --data-urlencode product=aurora-theme --data-urlencode license=regular \
    --data-urlencode email=buyer@example.com --data-urlencode terms=1)
  case "$PAY" in */fakepay/*) echo "ok   checkout -> ${PAY#$B}";; *) echo "FAIL checkout: no provider redirect ($PAY)"; fail=1;; esac
  RET=$(curl -s -b "$DIR/cj" -o /dev/null -w '%{redirect_url}' -X POST -H 'Content-Type: application/x-www-form-urlencoded' "$PAY/succeed")
  case "$RET" in */checkout/return/*) echo "ok   paid -> ${RET#$B}";; *) echo "FAIL fake payment: $RET"; fail=1;; esac
  DL=""; for i in $(seq 1 40); do
    DL=$(curl -s -b "$DIR/cj" "$RET" | grep -o 'href="/dl/[^"]*' | head -1 | sed 's/href="//'); [ -n "$DL" ] && break; sleep 0.25
  done
  if [ -n "$DL" ]; then echo "ok   download link on the return page"; check 302 "$DL"; else echo "FAIL no /dl link after payment"; fail=1; fi
  for i in $(seq 1 40); do ls "$DIR"/mail/*paid.eml >/dev/null 2>&1 && break; sleep 0.25; done
  if ls "$DIR"/mail/*paid.eml >/dev/null 2>&1; then echo "ok   purchase email (outbox tick)"; else echo "FAIL no purchase email"; fail=1; fi
  # buyer cabinet: magic link by email -> session -> orders list
  AC=$(curl -s -c "$DIR/cb" -b "$DIR/cb" $B/account)
  CS=$(echo "$AC" | grep -o 'name="csrf" value="[^"]*' | head -1 | sed 's/.*value="//')
  curl -s -c "$DIR/cb" -b "$DIR/cb" -o /dev/null -X POST $B/account/link -H "Origin: $B" \
    --data-urlencode csrf=$CS --data-urlencode email=buyer@example.com
  ML=""; for i in $(seq 1 40); do
    ML=$(cat "$DIR"/mail/*.eml 2>/dev/null | tr -d '=\r' | grep -o '/account/magic/[A-Za-z0-9._~%-]*' | tail -1); [ -n "$ML" ] && break; sleep 0.25
  done
  if [ -n "$ML" ]; then
    curl -s -c "$DIR/cb" -b "$DIR/cb" -o /dev/null "$B$ML"
    if curl -s -b "$DIR/cb" $B/account/orders | grep -q 'M-'; then echo "ok   cabinet: magic link sign-in, orders listed"; else echo "FAIL cabinet orders"; fail=1; fi
  else echo "FAIL no magic link email"; fail=1; fi
  check 200 /pages/terms
  check 303 /editor/sales
fi
if [ "$BUILDY_MANAGED" = 1 ]; then
  # managed API: no anonymous reads (BUILDY_MANAGED_PUBLIC_READ unset), orders behind orders:read,
  # writes read only, MCP tools
  api() { local want=$1 path=$2 name=$3; shift 3; local got
    got=$(curl -s -o "$DIR/api.json" -w '%{http_code}' "$@" "$B/api/v1$path")
    if [ "$got" != "$want" ]; then echo "FAIL api $path: $got (want $want)"; fail=1; else echo "ok   $got api $path"; fi
    if [ -n "${SMOKE_DUMP:-}" ] && [ -n "$name" ]; then mkdir -p "$SMOKE_DUMP"; cp "$DIR/api.json" "$SMOKE_DUMP/$name.json"; fi; }
  for p in /manifest /openapi.json /dictionary /entries /terms /taxonomies /comments /menus/primary /settings /mcp-tools.json /orders; do
    api 401 "$p" ""; done
  got=$(curl -s -o /dev/null -w '%{http_code}' -X POST -H 'Content-Type: application/json' $B/mcp -d '{"jsonrpc":"2.0","id":1,"method":"tools/list"}')
  if [ "$got" != 401 ]; then echo "FAIL mcp without a token: $got (want 401)"; fail=1; else echo "ok   401 mcp without a token"; fi
  api 200 "/entries?per_page=100" entries -H "Authorization: Bearer $PTOK"
  # the product page's releases (version, changelog) are in the product metadata
  grep -q '"releases"' "$DIR/api.json" || { echo "FAIL api /entries: no product releases"; fail=1; }
  # without entries:read only published, public records (an offer only with a published product)
  if grep -qE '"status":"(draft|pending|archived)"' "$DIR/api.json"; then echo "FAIL api /entries: unpublished entry without entries:read"; fail=1; fi
  api 200 "/entries?per_page=100" entries-private -H "Authorization: Bearer $TOK"
  api 200 "/terms?per_page=100" terms -H "Authorization: Bearer $PTOK"
  api 200 "/taxonomies" taxonomies -H "Authorization: Bearer $PTOK"
  api 200 "/comments?per_page=100" comments -H "Authorization: Bearer $TOK"
  api 200 "/menus/primary" menu -H "Authorization: Bearer $PTOK"
  api 200 "/settings" settings -H "Authorization: Bearer $PTOK"
  api 200 "/dictionary" dictionary -H "Authorization: Bearer $PTOK"
  api 200 "/manifest" manifest -H "Authorization: Bearer $PTOK"
  api 200 "/orders" orders -H "Authorization: Bearer $TOK"
  if [ -z "$PB" ] && ! grep -q '"total":[1-9]' "$DIR/api.json"; then echo "FAIL api /orders: no order after the purchase"; fail=1; fi
  api 403 "/orders" "" -H "Authorization: Bearer $ATOK"
  api 405 "/entries" "" -X POST -H "Authorization: Bearer $WTOK"
  api 401 "/entries" "" -H "Authorization: Bearer bty_nope"
  got=$(curl -s -X POST -H "Authorization: Bearer $TOK" -H 'Content-Type: application/json' $B/mcp \
    -d '{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"list_entries","arguments":{"kind":"product","per_page":1}}}')
  case "$got" in *'"result"'*'product'*) echo "ok   mcp list_entries";; *) echo "FAIL mcp list_entries: ${got:0:200}"; fail=1;; esac
  # contract 0.3.0 (buildytech/mcp v0.3.0): the served tool list, the new read routes, and the
  # site's data through MCP with an agent token (default scopes: no orders, no tokens)
  api 200 "/mcp-tools.json" mcp-tools -H "Authorization: Bearer $ATOK"
  if [ "$(grep -o '"inputSchema"' "$DIR/api.json" | wc -l)" != 37 ]; then
    echo "FAIL api /mcp-tools.json: not the 37 contract tools"; fail=1; fi
  api 200 "/openapi.json" openapi -H "Authorization: Bearer $ATOK"
  # the document is OpenAPI 3.1 and every operation in it is a real route (JSON answer, never the
  # router's plain-text 404); write routes only ever answer 403/405 to this token
  cp "$DIR/api.json" "$DIR/openapi.json"
  if out=$(python3 - "$DIR/openapi.json" "$B/api/v1" "$ATOK" <<'PY'
import json, sys, urllib.request, urllib.error
doc = json.load(open(sys.argv[1])); base, tok = sys.argv[2], sys.argv[3]
assert doc.get("openapi", "").startswith("3."), "no openapi 3.x key"
assert len(doc.get("paths", {})) >= 20, "too few paths"
bad = []
for path, ops in doc["paths"].items():
    for method in ops:
        req = urllib.request.Request(base + path.replace("{key}", "title").replace("{id}", "x"), method=method.upper(),
                                     headers={"Authorization": "Bearer " + tok, "Content-Type": "application/json"},
                                     data=b"{}" if method in ("post", "put", "patch") else None)
        try:
            r = urllib.request.urlopen(req); ct = r.headers.get("Content-Type", ""); code = r.status
        except urllib.error.HTTPError as e:
            ct = e.headers.get("Content-Type", ""); code = e.code
        if "json" not in ct and code != 204:
            bad.append(f"{method.upper()} {path} -> {code} {ct}")
print("; ".join(bad) if bad else f"{sum(len(o) for o in doc['paths'].values())} operations")
sys.exit(1 if bad else 0)
PY
  ); then echo "ok   openapi.json: 3.x, $out answer JSON"; else echo "FAIL openapi.json: $out"; fail=1; fi
  if command -v openapi-spec-validator >/dev/null 2>&1; then
    if openapi-spec-validator "$DIR/openapi.json" >/dev/null 2>&1; then echo "ok   openapi-spec-validator"; else echo "FAIL openapi-spec-validator"; fail=1; fi
  fi
  api 200 "/media?per_page=100" media -H "Authorization: Bearer $TOK"
  api 200 "/settings/title" setting -H "Authorization: Bearer $ATOK"
  api 200 "/content-types" content-types -H "Authorization: Bearer $ATOK"
  api 200 "/revisions" revisions -H "Authorization: Bearer $ATOK"
  api 405 "/settings/title" "" -X PUT -H "Authorization: Bearer $ATOK"
  api 403 "/tokens" "" -H "Authorization: Bearer $ATOK"
  # MCP streamable HTTP handshake: initialize, notifications/initialized (202), GET is 405 (no SSE)
  got=$(curl -s -X POST -H "Authorization: Bearer $ATOK" -H 'Content-Type: application/json' -H 'Accept: application/json, text/event-stream' $B/mcp \
    -d '{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"smoke","version":"0"}}}')
  case "$got" in *'"protocolVersion"'*'"serverInfo"'*) echo "ok   mcp initialize";; *) echo "FAIL mcp initialize: ${got:0:200}"; fail=1;; esac
  got=$(curl -s -o /dev/null -w '%{http_code}' -X POST -H "Authorization: Bearer $ATOK" -H 'Content-Type: application/json' $B/mcp -d '{"jsonrpc":"2.0","method":"notifications/initialized"}')
  if [ "$got" = 202 ]; then echo "ok   mcp notifications/initialized 202"; else echo "FAIL mcp notifications/initialized: $got"; fail=1; fi
  mcp() { local name=$1 args=$2 want=$3 got
    got=$(curl -s -X POST -H "Authorization: Bearer $ATOK" -H 'Content-Type: application/json' $B/mcp \
      -d "{\"jsonrpc\":\"2.0\",\"id\":1,\"method\":\"tools/call\",\"params\":{\"name\":\"$name\",\"arguments\":$args}}")
    case "$got" in *'"result"'*$want*) echo "ok   mcp $name $args";; *) echo "FAIL mcp $name $args: ${got:0:300}"; fail=1;; esac; }
  mcp list_entries '{"kind":"product","per_page":1}' 'product'
  mcp list_entries '{"kind":"seller","per_page":1}' 'seller'
  mcp list_entries '{"kind":"offer","per_page":1}' 'offer'
  mcp list_entries '{"kind":"page","per_page":1}' 'page'
  mcp list_terms '{"taxonomy":"category"}' 'category'
  mcp list_comments '{}' 'total'
  mcp list_media '{}' 'total'
  mcp get_menu '{"id":"primary"}' 'items'
  mcp get_settings '{}' 'locale'
  mcp get_setting '{"key":"title"}' 'value'
  mcp list_content_types '{}' 'data'
  mcp get_dictionary '{}' 'locale'
  mcp create_entry '{"kind":"page","title":"x"}' 'read_only'
  got=$(curl -s -X POST -H "Authorization: Bearer $ATOK" -H 'Content-Type: application/json' $B/mcp \
    -d '{"jsonrpc":"2.0","id":1,"method":"tools/list"}')
  n=$(printf '%s' "$got" | grep -o '"inputSchema"' | wc -l)
  if [ "$n" -ge 30 ]; then echo "ok   mcp tools/list: $n tools for an agent token"; else echo "FAIL mcp tools/list: $n tools: ${got:0:200}"; fail=1; fi
fi
if grep -qi 'panic' serve.log; then echo "FAIL: panic in serve.log"; fail=1; fi
exit $fail
