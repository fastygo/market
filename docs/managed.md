# Managed API and MCP

The market serves the BuildY managed mode (ui8kit/contract managed/v1, Codex v0.4.0 records) in
both builds (`go build ./cmd/market` and `go build -tags headless ./cmd/market`): `/api/v1/*` and
`POST /mcp` (`github.com/buildytech/mcp` v0.3.0, 37 tools), mounted only with `BUILDY_MANAGED=1`.
Code: `internal/managed` (no import of `internal/admin` or `internal/marketadmin`; CI checks that the
headless binary links no panel code).

The API is **read only**: every write route and write tool answers `405` / tool error `read_only`.
Content goes through the market's moderation and money rules in the panel (`/admin`, full build)
and the cabinets (`/seller`, `/editor`, `/studio`, both builds).

## Access

Every `/api/v1` route and `POST /mcp` needs a Bearer token (`401` without one). With
`BUILDY_MANAGED_PUBLIC_READ=1` requests without a token may read the published, public records
(manifest, entries, terms, comments, menus, settings, dictionary and the contract documents);
orders, media, revisions, settings by key and the token routes always need their scope.

A token without `entries:read` sees what the storefront shows: published, public, listed entries;
an offer only while it is active and its product is published (an archived product does not show
through its offers). `entries:read` (the default agent scopes) also reads drafts and archived rows.
`MARKET_OPERATOR_TOKEN` is not a managed token: it only signs the operator endpoints (refunds);
BuildY uses a token made with `managed:token-create`.

## Connect an agent (MCP or REST)

1. Issue a token on the server, as the service user with the service env (the secret is printed
   once, as JSON, and stored only as a hash). The managed commands exist with `BUILDY_MANAGED=1`.

   ```sh
   runuser -u market -- sh -c 'set -a; . /etc/market/market.env; set +a; exec /opt/market/market \
     managed:token-create --name my-agent --days 30 \
     --scopes entries:read,terms:read,comments:read,menus:read,settings:read'
   ```

   Least privilege for a reading agent is the list above. Without `--scopes` a token gets the
   default agent scopes (every contract scope, write scopes included, which only ever answer
   `read_only`; never `orders:read`, `users:read`, `tokens:write`). `--days` defaults to 90.
   `managed:token-list` shows tokens without secrets; `managed:token-revoke <id>` ends one.
   `MARKET_OPERATOR_TOKEN` is **not** a managed token (it signs refunds only) and gets 401 here.
2. Give the agent the URL and the token. Keep the token in the client's secret store, not in a
   prompt or a repo.

   | | |
   |---|---|
   | MCP endpoint | `POST https://<site>/mcp`: streamable HTTP, JSON responses (no SSE stream; `GET /mcp` answers 405), stateless (no `Mcp-Session-Id`) |
   | Header | `Authorization: Bearer bty_...`; send `Content-Type: application/json` and `Accept: application/json, text/event-stream` |
   | Protocol | `initialize` (for example protocol `2025-06-18`; the answer names the version used), `notifications/initialized` (202), `tools/list` (37 tools), `tools/call`, `ping` |
   | REST | `https://<site>/api/v1/...`; the self-description is `GET /api/v1/openapi.json` (OpenAPI 3.1, needs a token too) |

   A client config (Cursor, Claude Code and other MCP clients with remote HTTP servers):

   ```json
   { "mcpServers": { "market": { "url": "https://<site>/mcp",
       "headers": { "Authorization": "Bearer ${MARKET_MCP_TOKEN}" } } } }
   ```
3. Check it:

   ```sh
   curl -s https://<site>/mcp -H "Authorization: Bearer $MARKET_MCP_TOKEN" \
     -H 'Content-Type: application/json' -H 'Accept: application/json, text/event-stream' \
     -d '{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"list_entries","arguments":{"kind":"product","per_page":2}}}'
   ```

A 401 means no, an unknown, a revoked or an expired token; a 403 names the missing scope. The
server instructions in the `initialize` answer come from the shared contract and mention write
tools: on the market every write tool answers `read_only`.

`openapi.json` takes the write routes from the router's own `writeRoutes` table and lists the read
routes next to `routes()`; `scripts/smoke.sh` calls every operation in it and validates it with
`openapi-spec-validator` (CI). Redocly `lint` reports no errors; its `operation-2xx-response`
warnings are the read-only write routes and `/graph`, which never succeed on purpose.

## Tokens and scopes

`market managed:token-create --name <n> [--scopes a,b]`, `managed:token-list`,
`managed:token-revoke <id>`.

| Scope | What | Default (no `--scopes`) |
|---|---|---|
| contract scopes (`entries:*`, `terms:*`, `comments:*`, `menus:*`, `settings:*`, `media:write`, `graph:read`, `revisions:read`, `types:read`, `types:write`) | buildytech/mcp v0.3.0 | yes |
| `orders:read` | `GET /orders`, `GET /orders/{id}` (customer emails) | **no** |
| `tokens:write` | the token routes | **no** |
| `users:read` | not offered: the market serves no users routes | refused |

`ExplicitScopes` = ui8kit/contract `EXPLICIT_SCOPES_V1` (`orders:read`, `users:read`,
`tokens:write`): a token gets them only by name. Personal data never comes with the default
scopes: orders need `orders:read`; a seller's `legal_ids` / `tax_profile` come only with
`entries:read`, marked `private`; buyer and user accounts are not served at all.

## What the site shows, and where an agent reads it

Smoke (`scripts/smoke.sh`, also `HEADLESS=1`) calls each row with an agent token.

| Site | API (`/api/v1`) | MCP tool | Notes |
|---|---|---|---|
| Products (`/`, `/catalog`, `/products/{slug}`) | `GET /entries?kind=product`, `/entries/{id}` | `list_entries`, `get_entry` | metadata: product_type, attributes, demo_url, price_from/price_note, rating, sales, seller_id, `cover_image`, `gallery`, `releases` (version, changelog, size, published_at) |
| Prices and licenses | `GET /entries?kind=offer` | `list_entries` | metadata: product_id, license_type, price, currency, support_months, tax_category, active |
| Categories and tags (`/catalog/{slug}`) | `GET /terms`, `/terms/{id}`, `/taxonomies` | `list_terms`, `get_term`, `list_taxonomies` | |
| Sellers (`/authors/{slug}`) | `GET /entries?kind=seller` | `list_entries` | metadata: headline, website, `avatar_url`, is_operator, commission_bps; legal ids and tax profile private |
| Collections (`/collections`) | `GET /entries?kind=collection` | `list_entries` | metadata: product_ids, eyebrow, lead, cta, tone |
| Pages (`/pages/{slug}`), blog (`/blog`) | `GET /entries?kind=page`, `kind=news`, `kind=guide`, `kind=article` | `list_entries`, `get_entry` | |
| Reviews (product page) | `GET /comments` | `list_comments`, `get_comment` | |
| Menu (header) | `GET /menus`, `/menus/{id}` | `list_menus`, `get_menu` | the primary menu is built from the pages |
| Site settings | `GET /settings`, `GET /settings/{key}` (`settings:read`) | `get_settings`, `get_setting` | keys: title (site_name), locale, language |
| UI dictionary | `GET /dictionary` | `get_dictionary` | |
| Media (covers, gallery, avatars) | `GET /media` (`entries:read`) | `list_media` | files at `/media/...`; resized covers at `/media/covers/...` |
| Orders (`/account/orders`) | `GET /orders`, `/orders/{id}` (`orders:read`, explicit) | — (the contract has no order tool) | lines, totals, tax, status |
| Manifest, OpenAPI, tools | `GET /manifest`, `/openapi.json`, `/mcp-tools.json` | `manifest` | `/mcp-tools.json` is the vendored ui8kit/contract file (`internal/managed/contract/`) |
| Content types, revisions, graph | `GET /content-types` (empty), `/revisions` (empty), `/graph` (501) | `list_content_types`, `get_content_type`, `list_revisions`, `get_revision`, `get_graph` | the market has fixed kinds and no revisions |

## Not served (by design or not yet)

- Release files and download links: the files stay behind `/dl/{token}` and `/products/{slug}/download`
  (a buyer's entitlement); the API shows only the release list.
- Buyers, team members, roles (`/users`, `/roles`, `users:read`): personal data; no route.
- Money records: payouts, refunds, ledger, frozen prices, seller finance; the cabinets and the panel
  show them. Orders are the only money record in the API.
- Writes of any kind (see above).
