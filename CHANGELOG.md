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

### Removed
- The committed `market` binary (now ignored).
