# Changelog

## Unreleased

- Docs: state note in `docs/migration-from-pocketbase.md`: the PocketBase rollback files of
  market.storeee.ru were deleted on 2026-12-12; rollback is the previous Laravel Go binary plus a
  database copy and the nightly off-server backup.
- Managed API: `GET /api/v1/openapi.json` lists every served route (45 operations, with
  `operationId`, scopes, global bearer security, an error schema, the token routes and the
  read-only write routes); it passes `openapi-spec-validator` and Redocly lint (0 errors). Smoke
  calls every operation, validates the document (CI installs `openapi-spec-validator` 0.9.0) and
  runs the MCP handshake (`initialize`, `notifications/initialized`). `docs/managed.md`: "Connect
  an agent" (token, URL, client config, check).
- SEO: `robots.txt` drops the PocketBase `/_/` line and closes `/admin`, `/api/`, `/mcp`, `/dl/`,
  `/files/`, `/freeze`, `/webhooks/`; `sitemap.xml` has `<lastmod>` for products, authors,
  pages, blog posts and the home and catalog pages.
- Security (managed API): every `/api/v1` route answers 401 without a Bearer token (before, the
  public reads were anonymous); `BUILDY_MANAGED_PUBLIC_READ=1` restores anonymous reads of
  published, public records. Without `entries:read` an offer shows only while its product is
  published and public (an archived product no longer shows through its offers). Smoke covers it.
- DX: `make dev` (`scripts/dev.sh`: demo data, fake gateway, file mail, a managed token in
  `storage/dev`), `make help`, `build-headless`, `test-headless`, `lint`, `vuln`, `smoke`,
  `smoke-headless`, `rehearse`; `make verify` now runs the Linux/SQLite CI checks (hygiene, race
  tests, headless tests, lint, govulncheck, both smokes). New `CONTRIBUTING.md`, `docs/README.md`
  (documentation map), `scripts/README.md` (PocketBase-only tools marked); README with a 5-minute
  quickstart, build variants and configuration; `deploy/README.md` "Update and rollback".
- `deploy/market.env.example` lists every variable the binary reads (added `ADMIN_AUTH`,
  `SEED_DEMO`, `MARKET_CONTENT_LOCALE`, `ASSET_URL`, `MARKET_PAYMENT_TIMEOUT`,
  `MARKET_YOOKASSA_API_URL`, `MARKET_MAIL_API_URL`, `BUILDY_MANAGED_PUBLIC_READ`).
- Docs: ADR index complete to ADR-0040; ADR-0001 and ADR-0011 superseded, ADR-0002, ADR-0017 and
  ADR-0026 amended by ADR-0040; HANDOFF fixed (`order_lines.freeze_id`, `offers.regular_price`,
  env loading with `set -a; .`, the real state of vendor features and the Russian UI); the dead
  goja check left `scripts/verify.sh`; `scripts/medusa-ref.mjs` moved next to its output in
  `.project/reference/medusa/`.
- market.storeee.ru runs v1.0.0 since 2026-12-11 (PocketBase cut-over); runbook corrections in
  `docs/migration-from-pocketbase.md` ("Production cut-over"): seed after `pb:import`, `APP_URL`
  required (added to `deploy/market.env.example`), env loading, proxy health path, listen address.
- Security: `toolchain go1.27.5` (7 standard-library advisories of go1.27.3), `golang.org/x/net`
  v0.64.0 (GO-2026-7051), govulncheck in CI.

## 1.0.0 (2026-12-11)

First tagged release: one Laravel Go binary `market` (PocketBase removed), optional admin
(`-tags headless`), managed API and MCP on buildytech/mcp v0.3.0.

### Breaking
- PocketBase is gone (ADR-0040 phase 3): the PocketBase binary, `internal/platform/pb`,
  `internal/migrations`, `internal/crmhost`, `internal/mail/pbmail`, `metrics/dbxmetrics`,
  `scripts/loadtest` and the unused `internal/modules` are removed with the `pocketbase/*`
  modules. `cmd/market-lgo` is now `cmd/market` (binary `market`), `scripts/smoke-lgo.sh` is
  `scripts/smoke.sh`. A server on the PocketBase binary switches with the cut-over runbook
  (`docs/migration-from-pocketbase.md`): new env (`APP_*`, `MARKET_SMTP_*`), `serve --host --port`
  instead of `--http --dir`, `market pb:import` + `market pb:verify`, admin at `/admin`.
- Production refuses to start with an unset or `pocketbase` mail provider and no
  `MARKET_SMTP_HOST` (the PocketBase admin SMTP settings no longer exist).

### Changed
- Managed API and MCP: `github.com/buildytech/mcp` v0.1.0 → v0.3.0 (37 tools). The nine new tools
  are served (`list_content_types` empty, `get_content_type` 404, `get_setting` for title, locale,
  language; the write tools answer `read_only`), with `GET /settings/{key}`, `/content-types`,
  `/revisions`, `/graph` (501) and `GET /mcp-tools.json` (vendored ui8kit/contract `a929cbc`).
  Scopes add `types:read` / `types:write`; `ExplicitScopes` (`orders:read`, `users:read`,
  `tokens:write`) are never in the default agent scopes; `users:read` is refused (no users routes).
  Product entries carry `cover_image`, `gallery` and the published `releases`; sellers `avatar_url`.
  Coverage table: `docs/managed.md`.
- The admin panel is optional: `go build -tags headless ./cmd/market` leaves out `internal/admin`,
  `internal/marketadmin`, the first-admin seeder and `admin:user`; storefront, checkout, cabinets,
  `/dl`, the managed API and MCP stay. Shared upload routes moved to `internal/uploads`; the token
  store no longer uses admin helpers. CI builds, tests and smokes both variants.
- Managed API (`internal/managed`, Laravel Go build only): `orders:read` is never given to a token
  created without a scope list (`AgentScopes`, `managed:token-create` without `--scopes`), so an
  agent token cannot read customer emails; name `orders:read` to read orders (ui8kit/contract
  `EXPLICIT_SCOPES_V1`). `scripts/smoke-lgo.sh` checks that such a token gets 403 on `/orders`.

### Added
- Import rehearsal and cut-over runbook (`docs/migration-from-pocketbase.md`): `scripts/rehearse-import.sh`
  (a PocketBase binary makes orders, refunds, a chargeback, a frozen price, payouts and webhook
  replays; `pb:import` into SQLite and PostgreSQL; 80 cabinet pages, old passwords, `/dl` links,
  webhook replays and a new purchase are checked; pb_data is proven untouched), a CI step on the
  `postgres` job, `pb:verify <pb_data>` (counts, every mapped column, money sums in minor units,
  release files) and `pb:import --files`. PocketBase is not removed.
- Laravel Go build `cmd/market-lgo` next to the PocketBase `cmd/market` (ADR-0040): Codex v0.4
  schema for content (entries, terms, comments, media) and contract managed/v1 names for commerce
  (orders with `order_lines`, payments, refunds, entitlements), SQLite and PostgreSQL from one
  binary, the starter admin panel at `/admin` with a resource for every former PocketBase
  collection, the public storefront (home, catalog, categories, product, author, blog, pages,
  collections, sitemap) on SQL, `pb:import` for an existing `pb_data`, `scripts/smoke-lgo.sh`.
- Sellers and offers are also Codex entries (kind `seller` / `offer`, codex commerce manifest).
- CI (`.github/workflows/ci.yml`): both binaries, hygiene gates, SQLite smoke (full and headless,
  fresh and imported), PostgreSQL smoke, Windows smoke. Dependabot with no pull requests.
- `docs/migration-from-pocketbase.md`: inventory, mapping, phases, deviations.
- Laravel Go money path (ADR-0040 phase 2): `internal/marketapp` wires ordering, YooKassa and the
  fake gateway, webhooks, the inbox/outbox workers and the cron jobs (as ticks), licensing and
  `/dl`, refunds, receipts, price freezes, the buyer cabinet and mail on `internal/platform/sqlstore`;
  an SMTP sender (`internal/mail/smtpmail`) and the `mail_events` journal without PocketBase;
  `SEED_DEMO=true` seeds the placeholder catalog; the PocketBase money tests run on SQLite and
  PostgreSQL; the smoke script buys an item with the fake gateway.
- Laravel Go cabinets: roles and applications, seller items, media, releases (local or S3) and
  moderation, team, finance, partner and payouts on `sqlstore`; the sales CRM vendored as
  `internal/crm` (a `crm.Reader` per stack); metrics listener; placeholder pages in `db:seed`;
  `cmd/market-lgo` no longer links PocketBase (`metrics/dbxmetrics` keeps the dbx hooks for
  `cmd/market`).
- Laravel Go operator commands: `role:grant`, `seller:vat`, `seller:add-member`, `item:sale`,
  `user:add`, `user:password`, `i18n:check`, `i18n:import`, `demo:seed` (same arguments and guards
  as the PocketBase `market role grant` etc.); the `market:db-optimize` hourly tick.
- BuildY managed API on the Laravel Go build (`internal/managed`, `BUILDY_MANAGED=1`): read-only
  `/api/v1` (entries with the commerce manifest fields, terms, taxonomies, comments, menus,
  settings, media, dictionary, manifest) and the orders (`GET /api/v1/orders`, `/orders/{id}`,
  scope `orders:read`, listed in `ui8kit/contract` `api/openapi.json`), API tokens
  (`managed:token-*`), `/mcp` with the buildytech/mcp v0.1.0 tools; the smoke script checks it.
- Case-insensitive Cyrillic (any Unicode) catalog search on SQLite: `internal/platform/sqlitefold`
  overrides SQLite's ASCII-only `LOWER`/`UPPER` for the Laravel Go build.
- ui8px 8+4 gate (`scripts/ui8px.sh`, ui8px 0.5.0 built from ui8kit/ui8px-cli at 7e5eb9a, max 0)
  on the Laravel Go panel views, in CI; `--screens` reports the app screens (no 8+4 rule there).
- Sellers and offers saved in the Laravel Go panel get their Codex `entries` row (kind seller /
  offer) on save; `SyncKinds` drops the rows of deleted ones.

### Fixed
- `pb:import` copies the release archives (`pb_data/files`) so `/dl` serves imported licenses;
  `/api/files/...` image URLs of PocketBase redirect to `/media/...`; PostgreSQL lists unpublished
  entries last in "Newest" (`NULLS LAST`); the editor's page list is ordered by kind and slug.

### Removed
- The committed `market` binary (now ignored).
