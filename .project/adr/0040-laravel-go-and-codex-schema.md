# ADR-0040: Laravel Go and the Codex schema instead of PocketBase

- Status: Accepted (owner pt58u, 2026-12-10). Supersedes the PocketBase parts of ADR-0002,
  ADR-0011 and ADR-0013 once phase 3 of the migration ends. Plan, inventory and the table mapping:
  `docs/migration-from-pocketbase.md`.

## Context

The market runs on PocketBase: its records, admin UI, auth, cron, hooks and file storage. The other
fastygo projects (laravel-starter, fastyrusty) run on Laravel Go / Laravel Rust with one shared data
model: Codex v0.4 entries, terms and comments (`fastygo/codex`) and the managed/v1 records of
`ui8kit/contract` (media, users, roles, API tokens, order, payment, refund, entitlement). The
domain packages of the market are already PocketBase-free (ADR-0002); only `internal/platform/pb`,
`internal/migrations`, `cmd/market` and a few adapters import PocketBase.

## Decision

1. The market moves to Laravel Go (`go.laravel.com`), one pure-Go binary for SQLite and
   PostgreSQL, with the starter's admin panel (`internal/admin`, resources in
   `internal/marketadmin`), build tag `headless` for a build without the panel.
2. Content is Codex: articles, pages, collections and products are `entries` (by kind), categories
   are `terms`, reviews are `comments`, files are `media`. Sellers and offers are entry kinds of the
   codex commerce manifest; their typed fields stay in `sellers`/`offers`, keyed by the entry id.
3. Orders, order lines, payments, refunds and entitlements use the field names of the contract
   schemas (`customer_id`, `lines[]` -> `order_lines`, `version`, `code`, `reason`); receipts, the
   ledger, the outbox and price freezes stay internal tables.
4. The port is side by side: `cmd/market-lgo` grows next to `cmd/market` and both build from main;
   `e3dce04` is the rollback point. `market-lgo pb:import` moves a `pb_data` into the new database.
5. PocketBase is deleted (code, dependency, `cmd/market`) only after the money path, cabinets,
   workers and CLI run on `sqlstore` and a production import rehearsal passed.

## Consequences

- One data model and one admin across the fastygo stacks; the managed API/MCP of the starter can
  serve the market's entries.
- Two binaries in CI until the cut-over.
- FTS5 search is replaced by portable LIKE search until a search index lands (see the migration
  doc, deviations).
