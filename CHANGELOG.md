# Changelog

## Unreleased

### Added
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

### Removed
- The committed `market` binary (now ignored).
