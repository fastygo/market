# Migration from PocketBase to Laravel Go (ADR-0040)

The market moved from PocketBase (the former `cmd/market` on `pb_data/`) to Laravel Go
(`go.laravel.com` v0.2.0, now `cmd/market`, binary `market`) with the data model of Codex v0.4
(`fastygo/codex`, schemas on [schema.buildy.tw](https://schema.buildy.tw)) and the managed/v1
records of `ui8kit/contract` 0.7.0 (548408e): media, user, role, api-token, order, payment,
refund, entitlement.

The PocketBase binary was removed from `main` on 2026-12-11 (phase 3). Its last commit is
`1536e70` (`scripts/rehearse/build-pocketbase.sh` builds it from there for the import rehearsal);
`e3dce04` is the last commit before the port started.

| | PocketBase (removed) | Laravel Go |
|---|---|---|
| Binary | `cmd/market` up to `1536e70` | `cmd/market` (`market`; it was `cmd/market-lgo` during the port) |
| Data | `pb_data/data.db`, `pb_data/storage/` | `$APP_DATA_DIR/database.sqlite` or PostgreSQL (`DB_CONNECTION=postgres`, `DATABASE_URL`), `$APP_DATA_DIR/media/` |
| Admin | PocketBase UI at `/_/` | starter panel at `/admin` (Filament-style resources, `internal/marketadmin`); none in the `headless` build |
| Storefront | `internal/web` on `platform/pb` | the same `internal/web` on `platform/sqlstore` |

**Production.** A server that still runs the PocketBase binary moves with the
[cut-over runbook](#cut-over-runbook); keep its old binary for the rollback.

**State on 2026-12-12.** market.storeee.ru runs Laravel Go since 2026-12-11 23:06 MSK. On
2026-12-12 the owner closed the PocketBase rollback: the PocketBase binary, `pb_data` and its
copies, the old unit and env, the rollback snapshots and the local backup folders were deleted
from the server. The runbook and the rollback steps below stay as history and for any other
server still on PocketBase. Rollback on market.storeee.ru now means the previous Laravel Go
binary plus a database copy (`deploy/README.md`, "Update and rollback") and the nightly off-server
backup.

## Phases

1. **Done (this commit series).** Schema (SQLite and PostgreSQL, one migration), the admin panel
   for every collection, the public catalog and editorial pages on SQL, the PocketBase importer
   `market-lgo pb:import <pb_data>`, a smoke script, CI.
2. **In progress.** Done: the money path on `sqlstore` and `internal/marketapp` (checkout and
   order creation, YooKassa and the fake gateway, webhooks with `payment_events` idempotency, the
   inbox/outbox workers, licenses/entitlements and `/dl`, refunds, receipts (`tax_documents`), the
   price freeze, mail through SMTP/Unisender/Resend/files journaled in `mail_events`, the guest
   checkout form and the buyer's order pages); the cabinets (magic links and sessions, roles and
   applications, the seller cabinet with items, media in `$APP_DATA_DIR/media`, release upload to
   local files or S3 with moderation, team and finance, the partner cabinet and payouts, the editor
   queues); the sales CRM (`internal/crm`, vendored from market-crm with a `crm.Reader`:
   `sqlstore.CRM` here, `crmhost.Reader` in `cmd/market`); metrics (write transaction stats,
   `MARKET_METRICS_ADDR` loopback listener). The PocketBase money, cabinet, authoring, release,
   freeze and download tests run on SQLite and PostgreSQL (`internal/platform/sqlstore/*_test.go`).
   `cmd/market-lgo` links no PocketBase package. The operator CLI is Laravel commands
   (`commands/market.go`, checked by the smoke script) and every PocketBase cron job is a tick.
   The BuildY managed API of the starter (`internal/managed`, `BUILDY_MANAGED=1`) serves the Codex
   entries, terms, comments, menus, settings, media and the orders at `/api/v1` and `/mcp`
   (the order routes are in `ui8kit/contract` `api/openapi.json`, scope `orders:read`).
   Cyrillic search is case-insensitive on SQLite (`internal/platform/sqlitefold`).
   Panel saves of sellers and offers keep their entries rows in sync.
   Remaining: the UI8Kit template pass.
3. **Done (2026-12-11).** Rehearsed (`scripts/rehearse-import.sh`, CI job `postgres`): a
   PocketBase binary makes money data, `pb:import` loads it into SQLite and PostgreSQL,
   `pb:verify` and the cabinets agree. Then the PocketBase binary, `internal/platform/pb`,
   `internal/migrations`, `internal/crmhost`, `internal/mail/pbmail`, `metrics/dbxmetrics`, the
   PocketBase load test and the module registry left `main`, `cmd/market-lgo` became
   `cmd/market`, and the admin panel became optional at build time (`-tags headless`).
   Production servers switch with the [runbook](#cut-over-runbook).

## Inventory of the PocketBase market

### Collections (33) and where they go

Content becomes Codex: `articles`, `pages`, `collections` and `products` are **entries** (kind
`article`/`news`/`guide`, `page`, `collection`, `product`); `categories` are **terms** of the
taxonomy `category`; `reviews` are **comments**; every file field is a **media** row. Sellers and
offers are entry kinds too (codex `conformance/fixtures/commerce.manifest.json`): their id is an
`entries` row of kind `seller` / `offer`, and the manifest fields live in the typed tables
`sellers` and `offers` (`sqlstore.SyncKinds` keeps both sides whole). Orders, payments, refunds and
entitlements follow the contract schemas; receipts (`tax_documents`), the ledger, the outbox and
price freezes stay internal to the platform.

Status mapping (`internal/codexmap`):

| PocketBase | Codex entry | extra |
|---|---|---|
| `draft` | `draft` | |
| `in_review` | `pending` | `review_state = in_review` |
| `rejected` | `draft` | `review_state = rejected` |
| `published` | `published` | |
| `unlisted` (products) | `published` | `product_details.listed = 0` |
| `archived` | `archived` | |
| review `pending` / `published` / `rejected` | comment `hold` / `approved` / `trash` | |

Column conventions: text ids (PocketBase ids are kept; new rows get ULIDs), ISO-8601 UTC text
timestamps (`2006-01-02T15:04:05.000Z`), money as BIGINT minor units, booleans as BIGINT 0/1, JSON
as text, `relation` -> `<name>_id`, file -> `<name>_media_id`, `created`/`updated` ->
`created_at`/`updated_at`. Superusers become `admin_users` (bcrypt hash kept); `users` keep their
bcrypt hash, so buyers sign in with the same password.

<!-- mapping:start -->
| Market table | PocketBase source | Columns (target ← source when renamed) | Notes |
| --- | --- | --- | --- |
| `media` | files | path (new), original_name (new), mime (new), size (new), alt (new), owner_type (new), owner_id (new), field (new) | every PocketBase file field (covers, galleries, avatars, images) becomes a media row; the file moves to $APP_DATA_DIR/media/ |
| `users` | users | email, name, verified, password_hash ← password, avatar_media_id ← avatar, locale, pd_consent_version, marketing_opt_in, token_key ← tokenKey | buyers, authors, vendors, partners; the bcrypt hash and tokenKey are kept (old passwords keep working; a PocketBase session is a PocketBase JWT and ends at the cut-over, the user signs in again), emailVisibility is dropped |
| `user_roles` | user_roles | user_id ← user, role, status, granted_by, note |  |
| `role_applications` | role_applications | user_id ← user, role, status, message, store_name, store_slug, website, decided_by, decided_at, decision_note |  |
| `storefronts` | storefronts | code, hosts, commerce_mode, region, countries, currency, default_locale, locales, tax_display, modules, enabled_providers, brand, order_number_prefix |  |
| `sellers` | sellers | slug, display_name, is_operator, country, legal_name, legal_ids, tax_profile, sale_model, commission_bps, status, contract_version, headline, bio, avatar_media_id ← avatar, website, joined_at | manifest kind seller (codex commerce.manifest.json): the id is also an entries row of kind seller (title = display_name, content = bio); legal and tax fields stay here |
| `seller_members` | seller_members | seller_id ← seller, user_id ← user, role |  |
| `partners` | partners | user_id ← user, code, level_path, status, rate_bps, payout_method, parent_id ← parent |  |
| `taxonomies` | - | name (new), hierarchical (new), kinds (new) | Codex taxonomy definitions; seeded with category (products) |
| `terms` | categories | locale (new), taxonomy_id (new), name ← title, slug, description (new), parent_id ← parent, position ← sort, metadata (new), version (new) | Codex term; categories.attribute_schema goes to metadata.attribute_schema |
| `entries` | articles+pages+collections+products | locale (new), kind (new), status (new), visibility (new), slug (new), title (new), content (new), content_html (new), excerpt (new), author_id (new), seller_id (new), parent_id (new), featured_media_id (new), template (new), position (new), pinned (new), format (new), review_state (new), review_note (new), updated_by (new), metadata (new), version (new), published_at (new), deleted_at (new) | Codex entry (v0.4): articles (kind article/news/guide), pages (kind page), collections (kind collection) and products (kind product) |
| `entry_terms` | - | entry_id (new), term_id (new), position (new) | Codex entry.terms; products.category |
| `product_details` | products | entry_id (new), product_type, demo_url, attributes, gallery (new), listed (new), rating_avg, rating_count, sales_count, description_version, sale_mode, intro_until, affiliate_enabled, price_from, price_note | commerce fields of a product entry (id = product id); images -> gallery (media ids); unlisted -> listed=0 |
| `comments` | reviews | locale (new), entry_id ← product, parent_id (new), author_id ← user, author_name, content ← body, status (new), rating, order_id ← order, reply, reply_at, metadata (new), version (new) | Codex comment; reviews: pending->hold, published->approved, rejected->trash |
| `ui_messages` | ui_messages | locale, key, value | DictionaryV04 overlay (market i18n import) |
| `offers` | offers | product_id ← product, seller_id ← seller, license_type, price ← price_minor, regular_price ← regular_price_minor, currency, tax_category, support_months, stock (new), sku (new), active | manifest kind offer (codex commerce.manifest.json): the id is also an entries row of kind offer; price/regular_price are money (integer minor units); stock NULL = unlimited |
| `product_releases` | product_releases | product_id ← product, seller_id ← seller, version, changelog, storage_key, size, sha256, status, released_at, review_note, reviewed_by, reviewed_at, manifest, flag_count |  |
| `orders` | orders | number, customer_id ← buyer, customer_email ← buyer_email, status, currency, storefront_id ← storefront, region, subtotal_minor, discount_minor, tax_minor, total_minor, tax_display, customer_country ← buyer_country, idempotency_key, terms_version, snapshot_digest, version ← status_version, paid_at, cancelled_at, cancel_reason, referral | order.schema.json; buyer -> customer_id, status_version -> version; lines[] live in order_lines |
| `order_lines` | order_items | order_id ← order, seller_id ← seller, product_id ← product, offer_id ← offer, license_type, title ← title_snapshot, product_slug, license_title, unit_price_minor, unit_discount_minor, quantity ← qty, total_minor ← line_minor, tax_category, tax_rate_bp, tax_mode, tax_code, tax_minor, sale_model, support_months, license_terms_version, currency, commission_minor, agent_info, freeze_id | order.lines[] (order.schema.json Line): title_snapshot -> title, qty -> quantity, line_minor -> total_minor |
| `payments` | payments | order_id ← order, seller_id ← seller, provider, method, provider_payment_id, status, amount_minor, currency, idempotency_key, confirmation_url, version ← status_version, next_reconcile_at, raw, attempt, legal_entity |  |
| `payment_events` | payment_events | provider, event_id, type, provider_payment_id, payload, verified, status, locked_until, attempts, received_at, processed_at, error |  |
| `refunds` | refunds | payment_id ← payment, order_id ← order, seller_id ← seller, amount_minor, currency, provider, reason ← reason_code, note, idempotency_key, provider_refund_id, status, requested_by, attempts, last_error, version (new) | refund.schema.json; reason_code -> reason |
| `tax_documents` | tax_documents | payment_id ← payment, refund_id ← refund, order_id ← order, seller_id ← seller, region, kind, operation, issuer, external_id, number, status, lines, attrs, total_minor, currency, buyer_email, attempts, last_error, issued_at |  |
| `entitlements` | entitlements | customer_id ← user, seller_id ← seller, order_id (new), order_line_id ← order_item, product_id ← product, offer_id (new), license_type, code ← purchase_code, status, support_months_snapshot, support_until, granted_at, version (new) | entitlement.schema.json; user -> customer_id, order_item -> order_line_id, purchase_code -> code; order_id/offer_id filled from the line |
| `downloads` | downloads | entitlement_id ← entitlement, release_id ← release, at, ip_hash, ua_hash |  |
| `ledger_entries` | ledger_entries | txn_id, account, seller_id ← seller, amount_minor, currency, ref_type, ref_id | append-only, no updated_at |
| `payouts` | payouts | party_type, seller_id ← seller, partner_id ← partner, amount_minor, currency, status, requested_by_id ← requested_by, period, reference, note, paid_at |  |
| `referral_clicks` | referral_clicks | partner_id ← partner, landing, ip_hash |  |
| `price_freezes` | price_freezes | email, user_id ← user, status, token_hash, token_expires, confirmed_at, used_at, used_order, canceled_at, decided_by, note, marketing_consent, consent_at, ip_hash |  |
| `price_freeze_items` | price_freeze_items | freeze_id ← freeze, product_id ← product, offer_id ← offer, license_type, price_minor, currency |  |
| `consents` | consents | user_id ← user, email, document, version, accepted_at, ip_hash, order_key |  |
| `outbox` | outbox | topic, idempotency_key, payload, status, locked_until, attempts, next_attempt_at, last_error |  |
| `alerts` | alerts | kind, ref_type, ref_id, message, resolved |  |
| `mail_events` | mail_events | to, topic, subject, ref_type, ref_id, channel, provider, status, message_id, response, idempotency_key, sent_at | sales CRM mail journal (market-crm) |
<!-- mapping:end -->

### HTTP routes

Every public URL keeps its path: `/`, `/catalog`, `/catalog/{slug}`, `/products/{slug}`,
`/authors/{slug}`, `/blog`, `/blog/{slug}`, `/pages/{slug}`, `/collections`, `/collections/{slug}`,
`/sitemap.xml`, `/robots.txt`, the favicons, `/media/...`; plus the account, checkout, `/dl/{token}`,
seller, partner, studio and editor screens (served by the same `internal/web` handler, live in phase
2). The storefront is mounted in Laravel's bare route group (its own CSRF, CSP and sessions, as on
PocketBase); `/admin`, `/media/{file}` and `/healthz` are Laravel routes. PocketBase's `/_/` and
`/api/collections/...` are gone: the record API was locked for clients already (ADR-0011).

With `BUILDY_MANAGED=1` the binary also serves the BuildY managed API (`internal/managed`, ported
from `fastygo/laravel-starter`): `GET /api/v1/manifest|openapi.json|dictionary|entries|terms|
taxonomies|comments|menus|settings|media` (Codex v0.4 records straight from the market's tables:
products, offers and sellers carry the codex commerce manifest fields in `metadata`, a seller's
`legal_ids` / `tax_profile` only for a token with `entries:read`, marked private), `GET
/api/v1/orders` and `/api/v1/orders/{id}` (contract `order.schema.json` with the lines, scope
`orders:read`), the token routes, and `/mcp` (buildytech/mcp v0.3.0 tools; coverage in `docs/managed.md`). Tokens:
`managed:token-create --name <n> --scopes <list>`, `managed:token-list`, `managed:token-revoke <id>`.
The smoke script checks every route and can dump the answers (`SMOKE_DUMP`); they validate against
the contract schemas.

### CLI

| PocketBase (removed, `market ...`) | Laravel Go (`market ...`) |
|---|---|
| `serve --http` | `serve --host --port` |
| `migrate` (auto) | `migrate`, `db:seed` (first admin, taxonomy, default storefront) |
| `superuser upsert` | `admin:user <email>` |
| -- | `pb:import <pb_data> [--locale] [--files DIR]`, `pb:verify <pb_data> [--files DIR]` |
| `role grant <email> <role>` | `role:grant <email> <role>` |
| `seller vat <slug> yes\|no` | `seller:vat <slug> yes\|no` |
| `seller add-member <slug> <email> [role]` | `seller:add-member <slug> <email> [role]` |
| `item sale <slug> freeze_only\|on_sale` | `item:sale <slug> freeze_only\|on_sale` |
| `user add <email>` | `user:add <email>` |
| `user password <email>` (stdin) | `user:password <email>` (stdin) |
| `i18n check <file>`, `i18n import <file> [--force]` | `i18n:check <file>`, `i18n:import <file> [--force]` |
| `demo seed` (`MARKET_DEMO=1`) | `demo:seed` (`MARKET_DEMO=1`) |

Laravel commands are named `group:verb`, so the space becomes a colon (deviation in naming only;
the arguments, guards and output are the same).

### Cron jobs and hooks

`market_payment_timeouts` (every minute), `market_freezes` and `market_reconcile` (every 5 minutes)
and the inbox/outbox workers (every 2 s) are Laravel ticks of the server process
(`marketapp.Commerce.Ticks`: one process runs them, as with PocketBase; several replicas would each
run them, which the leases and conditional updates tolerate). `market_db_optimize` is the hourly `market:db-optimize` tick (`PRAGMA optimize` on SQLite;
PostgreSQL relies on autovacuum/autoanalyze). The product cover hook (WebP derivation on create/update) runs at storefront start for
every product cover on the new stack; the panel hook on save is phase 2.

### Environment

`MARKET_*` variables keep their names where the feature exists: `MARKET_STOREFRONT`,
`MARKET_LOCALE`, `MARKET_CONTENT_LOCALE`, `MARKET_PUBLIC_URL`/`MARKET_BASE_URL`, the secrets
(`MARKET_SESSION_SECRET`, `MARKET_DOWNLOAD_SECRET`), payments (`MARKET_FAKE_GATEWAY`,
`MARKET_YOOKASSA_*`, `MARKET_PAYMENT_*`), storage (`MARKET_S3_*`, `MARKET_FILES_DIR`), proxies
(`MARKET_TRUSTED_PROXIES`, `MARKET_CLIENT_IP_HEADER`) and mail (`MARKET_MAIL_*`), read by the same
checks as the PocketBase binary (`internal/marketapp/config.go`; `APP_ENV` other than `production` counts as
development, like `MARKET_DEV=1`). New on Laravel Go: `MARKET_SMTP_HOST`, `MARKET_SMTP_PORT`,
`MARKET_SMTP_USERNAME`, `MARKET_SMTP_PASSWORD`, `MARKET_SMTP_TLS` (the PocketBase admin mail
settings are gone; `MARKET_MAIL_PROVIDER` defaults to `smtp` when `MARKET_SMTP_HOST` is set, else
`file`) and `MARKET_OPERATOR_TOKEN` (32+ characters, the bearer token of operator commands such as
the refund endpoint; PocketBase superuser tokens are gone). Laravel adds `APP_ENV`, `APP_KEY`, `APP_DATA_DIR`,
`DB_CONNECTION`, `DATABASE_URL`, `ADMIN_EMAIL`, `ADMIN_PASSWORD`, `ADMIN_ENABLED`.

## UI8Kit rules

The storefront, cabinet and editor screens (`internal/web/screens`, templ on the UI8Kit kit in
`ui/kit`) are the same files in both binaries, so the two stacks render the same DOM; `verify.sh`
keeps the raw-tag and literal-text gates on them (rules 02 and 04; raw tags only where the kit has
no primitive, as allowed). The Laravel Go panel views (`resources/views`, the starter's panel) pass
the ui8px 8+4 gate with `max 0` (`scripts/ui8px.sh`, ui8px 0.5.0 built from `ui8kit/ui8px-cli` at
`7e5eb9a`, policy `.ui8px/policy` as in the starter; CI runs it). The screens are app screens:
ui8kit/contract rule 05 gives the Apps layer no 8+4 and no `spacing` group, so `scripts/ui8px.sh
--screens` only reports them (52 findings today, mostly `gap-3`, `gap-1`, `gap-1.5`, `mt-0.5`,
`p-3` and utilities the preset does not list). They are not changed during the migration: the
PocketBase binary serves the same screens in production until the cut-over.

## Importing a PocketBase market

```bash
market migrate && market db:seed
market pb:import /srv/market/pb_data            # read-only on pb_data
market pb:verify /srv/market/pb_data            # exit 1 on any difference
```

The import runs in one transaction and refuses a database that already has users, entries or
orders. A row whose required relation points at a missing record is skipped and reported; an
optional dangling relation becomes NULL. Images are copied to `$APP_DATA_DIR/media/` as
`<recordId>-<file>` (media id `<recordId>-<field>`). Release archives are copied from
`pb_data/files` (or `--files`, the folder of `MARKET_FILES_DIR`) to the Laravel Go files folder
(`MARKET_FILES_DIR`, default `$APP_DATA_DIR/files`), keeping the same relative path, which is what
the `releases` rows and `/dl` use; nothing is copied with S3 (the bucket is shared as it is).

`pb:verify` reads `pb_data/data.db` read-only and compares it with the new database: password
hashes, counts of every table, every mapped column of every row (so a changed amount, status or
reference is named), independent sums of every money column (`*_minor`, prices) grouped by status,
currency and party, and the presence and size of every release file. Run it right after the import
and before the first request: later logins (bcrypt rehash of an admin) and new orders are
differences by design.

## Cut-over runbook

Rehearse it first with `scripts/rehearse/build-pocketbase.sh /tmp/pb-market` and
`scripts/rehearse-import.sh /tmp/pb-market bin/market` (a fresh `pb_data` made
by the PocketBase binary with the demo seed and the fake gateway: 10 orders over several buyers and
sellers, a full refund, a chargeback, a frozen price, a free item, a guest order, payouts of a
seller and a partner, webhook replays; then `pb:import` into SQLite and, with `REHEARSE_PG_URL`,
PostgreSQL). It takes about 35 s and needs Python 3, `curl` and, for PostgreSQL, `psql`.

**0. Before the day.**
- Build `market` from the commit to deploy (`make build`, or `make build TAGS=headless` without
  the panel); keep the running PocketBase binary as `/opt/market/market-pocketbase` for the
  rollback (the new one takes its path `/opt/market/market`). Run the rehearsal against a *copy* of the real
  `pb_data` too (`pb:import` + `pb:verify` on a scratch database; no payments involved).
- Prepare `/etc/market/market.env` for the new binary. Carry over **the same** secrets:
  `MARKET_SESSION_SECRET`, `MARKET_DOWNLOAD_SECRET` (signed `/dl` links stay valid for their
  10 minutes only if it is the same), `MARKET_YOOKASSA_*` and the other `MARKET_PAYMENT_*`,
  `MARKET_PUBLIC_URL`, `MARKET_MAIL_*`/`MARKET_SMTP_*`, `MARKET_S3_*`, `MARKET_FILES_DIR`,
  `MARKET_TRUSTED_PROXIES`. Add `APP_ENV=production`, `APP_KEY`, `APP_DATA_DIR`, `DB_CONNECTION`,
  `DATABASE_URL`, `ADMIN_EMAIL`, `ADMIN_PASSWORD`, `MARKET_OPERATOR_TOKEN`, `BUILDY_MANAGED`.
  Mail: the PocketBase admin SMTP settings are gone; copy them into `MARKET_SMTP_HOST`,
  `MARKET_SMTP_PORT`, `MARKET_SMTP_USERNAME`, `MARKET_SMTP_PASSWORD` (`MARKET_MAIL_PROVIDER=smtp`
  or unset). `MARKET_MAIL_PROVIDER=pocketbase` without `MARKET_SMTP_HOST` refuses to start.
  Remove `--dir` and `--http` from the unit: `serve --host 127.0.0.1 --port 8090`
  (`deploy/market.service`). `MARKET_DB_MAX_OPEN_CONNS` / `MARKET_DB_CACHE_KIB` no longer apply.
- Create the new database and run `market migrate --force && market db:seed --force` against it
  (with `APP_DATA_DIR=/var/lib/market` next to the old `pb_data/`).
- Put the Caddy/proxy change ready: same upstream address or a new one, request bodies of 513 MB
  on `POST /seller/items/*/releases`; drop the PocketBase `/_/` rules. The payment provider's
  webhook URL (`/webhooks/yookassa`, alias `/hooks/pay/yookassa`) is unchanged (same paths on both
  binaries).

**1. Maintenance window and backup.**
- Switch the edge to a maintenance page (or stop the proxy upstream) so that no order is created
  during the copy. Stop PocketBase gracefully (`systemctl stop market`, SIGTERM) so the WAL is
  checkpointed; a hot copy of `data.db` is not a backup.
- Back up the whole `pb_data` (`data.db`, `files/`, `storage/`, `mail/`, and the folder of
  `MARKET_FILES_DIR` if it is elsewhere): `tar --zstd -cf pb_data-$(date +%F).tar.zst pb_data`,
  copy it off the host (external storage in the same jurisdiction), check it extracts. This copy
  is also the rollback point.

**2. Import and verify (before serving).**
```bash
cd /var/lib/market
sudo -u market env $(cat /etc/market/market.env | xargs) /opt/market/market pb:import /var/lib/market/pb_data
sudo -u market env $(cat /etc/market/market.env | xargs) /opt/market/market pb:verify /var/lib/market/pb_data
```
Every line must read `ok`; any `FAIL` stops the cut-over (the new database is disposable: drop it,
fix, redo). Note the reported skipped rows (dangling required relations) and decide for each.
Compare the counts printed with the figures of the last PocketBase finance page of the operator.

**3. Switch.**
- Start `market serve` (systemd unit `ExecStart=/opt/market/market serve --host 127.0.0.1 --port 8090`,
  `ProtectSystem=strict` with `ReadWritePaths` for the data folder and the files folder).
- Smoke before opening: `/healthz`, `/`, `/catalog`, sign in as the operator at `/admin` with the
  old superuser password (the bcrypt hash is carried over), one buyer sign-in, `/account/orders`.
- Point the proxy at it and remove the maintenance page. In the payment provider's dashboard the
  webhook URL stays; check that a test event answers 200 (`duplicate: true` for an old one).
- What changes for people: **everyone is signed out once** (a PocketBase session is a PocketBase JWT;
  the new binary signs its own tokens, so users sign in again with the same password or a magic
  link); the admin panel is `/admin` instead of `/_/`; old `/api/files/<collection>/<id>/<file>`
  image URLs answer `301` to `/media/<id>-<file>`; `/api/collections/...` is gone (it was locked).
- Watch the first hour: `journalctl -u market`, new orders and webhooks (`payment_events`),
  the outbox draining, the mail journal (`mail_events`).

**4. Rollback.** `pb:import` never writes to `pb_data` (checked by the rehearsal: the hash of
`data.db` and `files/` is the same afterwards, and the PocketBase binary started on the same
`pb_data` renders all 80 compared pages as before).
- To go back at any time: stop `market`, put `/opt/market/market-pocketbase` back (or build the
  PocketBase binary from `1536e70`), restore the old unit and env and start it on the same `pb_data`, restore the proxy and, if it moved, the
  webhook URL. Users sign in again once more.
- **Orders, payments, refunds, payouts, reviews, signups taken by the Laravel Go `market` after the switch
  exist only in its database.** Rolling back after the first new order loses them unless you
  re-apply them by hand: export them first (`orders`, `payments`, `refunds`, `payouts`, `users`
  created after the switch; for the money reconcile with the provider's dashboard) and re-enter or
  script them into PocketBase. A refund or chargeback that arrives for an order made on the new
  side will not find it on the old one. Decide the point of no return in advance: the first
  paid order on the new binary, or after the first day of clean reconciliation.
- Keep the PocketBase binary, its unit and the `pb_data` backup for at least 14 days.

**5. After.** Reconcile with the provider (sum of succeeded payments of the day, refunds), keep
the old `pb_data` read-only until no rollback is wanted any more.

## Production cut-over: corrections from market.storeee.ru (2026-12-11)

The storefront on mkt-vps (Incus `apps/market` behind Caddy in `web/edge`) moved to v1.0.0 with
the runbook above. Upstream down for 1.4 s, no failed request seen by an external probe;
`pb:import` 1078 rows, 2 media files, 0 release files (S3), 0 skipped; `pb:verify` 75 checks, all
equal; 37 public pages, sitemap and robots identical to PocketBase. What the runbook needed:

- **Seed after the import, not before.** `market migrate --force && market db:seed --force` before
  `pb:import` creates the `ADMIN_EMAIL` panel account; when it is the PocketBase superuser's email
  the import skips the superuser and `pb:verify` fails `admin_users: password hashes`. Run only
  `market migrate --force`, then `pb:import`, `pb:verify`; `serve` seeds on start and the first-admin
  seeder skips because the imported account exists (it keeps the old superuser password).
- **`APP_URL` is required** (now in `deploy/market.env.example`): outside `local`/`testing` the
  framework's TrustHosts answers 400 on every route except `/healthz` when the request host is not
  the `APP_URL` host.
- **Loading the env for the CLI.** `env $(cat /etc/market/market.env | xargs)` breaks on quoted
  values with spaces (`SITE_NAME="StorEEE Market"`); use
  `sh -c 'set -a; . /etc/market/market.env; set +a; exec /opt/market/market "$@"' market pb:import ...`.
- **Proxy health check.** A Caddy `health_uri /api/health` (PocketBase) marks the new binary down
  (404, then 503 for everyone): switch it to `/healthz` in the same reload; `rewrite /api/health /healthz`
  keeps old external checks green.
- **Listen address.** `--host 127.0.0.1` only works when the proxy shares the network namespace;
  with the edge in another container bind the container address (`--host 10.10.40.20`).
- **Memory.** `MemoryHigh=640M`/`MemoryMax=768M` of `deploy/market.service` must stay below the
  container limit (`limits.memory=512MiB` there: 400M/460M, `GOMEMLIMIT=320MiB`; RSS ~70 MB).
- **Panel at the edge.** With the default build the panel is `/admin`; the edge answers 404 on
  `/admin` and `/admin/*` (this also hides the operator refund endpoint, which is called from the
  host). Reach the panel through an SSH tunnel to the container address.
- **SMTP from PocketBase.** The admin mail settings are in `pb_data/data.db`, table `_params`,
  row `settings`: `smtp.host`, `smtp.port`, `smtp.username`, `smtp.password`, `smtp.tls`,
  `meta.senderAddress`, `meta.senderName` -> `MARKET_SMTP_*`, `MARKET_MAIL_FROM`, `MARKET_MAIL_FROM_NAME`
  (read them with `json_extract`, never print them).
- **Backup format.** `tar --zstd` needs `zstd`, which a minimal container may lack; `tar -czf` is fine.
- **Host backups.** A pre-hook that copies `pb_data/*.db` with `sqlite3 .backup` must also copy
  `$APP_DATA_DIR/database.sqlite` after the switch.
- **Toolchain.** govulncheck on v1.0.0 with go1.27.3 reported 7 standard-library advisories (fixed in
  go1.27.5) and GO-2026-7051 in `golang.org/x/net` v0.63.0; production was built with go1.27.5, main
  now pins `toolchain go1.27.5`, `golang.org/x/net` v0.64.0 and runs govulncheck in CI.

## Removal and rename (done on 2026-12-11)

The PocketBase code left `main` before the production switch, on the owner's go-ahead: the
binary on the servers is replaced by the runbook above, not by the repository. Removed:
`cmd/market` (PocketBase), `internal/platform/pb` (with `pbtest`), `internal/migrations`,
`internal/crmhost`, `internal/mail/pbmail`, `internal/platform/metrics/dbxmetrics`,
`scripts/loadtest` (seeded and ran the PocketBase binary), `internal/modules` (unused), and the
`github.com/pocketbase/*` modules. `cmd/market-lgo` is `cmd/market`; `scripts/smoke-lgo.sh` is
`scripts/smoke.sh`. Kept: `internal/pbimport` (`pb:import`, `pb:verify`; plain SQLite reads of
`pb_data`, no PocketBase module), `scripts/pbport` (the schema spec), and the rehearsal with the
PocketBase binary built from `1536e70` in CI.

## Deviations from the schemas

- Catalog search uses portable `LOWER(...) LIKE` instead of the PocketBase FTS5 index (substring
  match, no ranking or stemming). On SQLite `internal/platform/sqlitefold` replaces the built-in
  ASCII-only `LOWER`/`UPPER` with Unicode case folding (Go `strings.ToLower`), so Cyrillic search is
  case-insensitive on both databases (`TestSearchCyrillicCaseInsensitive`).
- `sellers`/`offers` keep typed columns (the manifest fields) next to their `entries` row instead of
  `entries.metadata`, so the catalog can sort and filter by price in SQL on both databases. The
  offer price is `offers.price` (money, integer minor units), was `price_minor`.
- `order.lines[]` is stored in the table `order_lines` (one row per line); entitlements keep
  `seller_id` and `support_months_snapshot` beyond the schema; orders keep `snapshot_digest` and
  `referral`; payments keep `seller_id`, `raw`, `next_reconcile_at`, `legal_entity`.
- `entries.review_state` / `review_note` carry the market's moderation states that Codex v0.4 has
  no status for (`in_review`, `rejected`).
- The buyer API takes the session token (the cabinet cookie value, `v1.<id>.<exp>.<mac>`) as its
  bearer token instead of a PocketBase auth token; passwords are bcrypt (imported PocketBase
  hashes are bcrypt too and keep working).
- Rows start at `version` 1 (PocketBase's `status_version` started at 0).
- `SEED_DEMO=true` seeds the placeholder catalog with the items on sale (PocketBase seeded them
  freeze_only).
- Sessions: a PocketBase session is a PocketBase JWT; the cabinets of Laravel Go sign their own
  `v1.<id>.<exp>.<mac>` token, so every user signs in again once at the cut-over (same password,
  magic links work as before). `pb:import` carries the password hashes and `tokenKey`.
- Old `/api/files/<collection>/<id>/<file>` image URLs (mail, bookmarks, search indexes) answer
  `301` to `/media/<id>-<file>` (`internal/admin` support routes).
- `market user password` on PocketBase needs 16+ characters while the demo seed accounts have 10+;
  the rehearsal uses 16+ for the accounts it adds. Imported hashes work whatever their length.
- "Newest" ordering: unpublished entries sort after the published ones on both databases
  (`NULLS LAST`; PostgreSQL would put NULL first), and items created in the same millisecond have
  no defined order between them (the demo seed does this; real catalogs do not).
- Media of items (covers, galleries) are files in `$APP_DATA_DIR/media` served at `/media/<file>`
  (PocketBase served `/api/files/...`); `db:seed` adds the placeholder legal/info pages that
  PocketBase seeded in a migration (pb:import replaces them).
- Per-statement database timers of the metrics endpoint exist only for the PocketBase pools; the
  Laravel Go binary exports the write transaction stats.
- The managed API is read only: the contract's write routes answer 405 `read_only` (MCP: a
  `read_only` tool error), because content goes through the market's moderation and money rules
  in the panel and the cabinets. It mounts on SQLite too (the starter needs PostgreSQL: there the
  API adapts other tables, here the tables are the contract's). No content revisions
  (`list_revisions` is empty) and no graph (`get_graph` answers `not_implemented`).
- Sellers and offers saved in the panel get their `entries` row on save (`admin.Revise` ->
  `sqlstore.SyncKindsOnSave`); a deleted one's row is dropped at the next sync (any later panel
  save of a seller/offer, `pb:import` or the storefront start), since the hook runs before the
  delete, which may still be refused.
