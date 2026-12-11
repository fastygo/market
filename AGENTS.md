# AGENTS.md (market)

Read [HANDOFF.md](HANDOFF.md) and [.project/README.md](.project/README.md) first.

## Architecture (ADR-0040)

- One binary, `cmd/market` (Laravel Go), in two builds: default (with the admin panel) and
  `-tags headless` (no panel). CI builds, tests and smokes both. The PocketBase binary is gone; only
  `internal/pbimport` (`market pb:import`, `market pb:verify`) reads an old `pb_data` (plain SQLite
  reads, no PocketBase module). Do not add PocketBase back.
- New tables: a new migration in `database/migrations` (the first one is generated from
  `scripts/pbport/spec.py` by `python3 scripts/pbport/gen.py`, which also writes the import mapping
  `internal/pbimport/mapping_gen.go` and the table in `docs/migration-from-pocketbase.md`; it is
  released, so do not regenerate it with changes: add a migration).
- Content is Codex v0.4 (`fastygo/codex`): entries, terms, comments, media. Commerce records follow
  `ui8kit/contract` managed/v1 (order, payment, refund, entitlement); sellers and offers are entry
  kinds of the codex commerce manifest. Status mapping lives in `internal/codexmap`.
- Domain packages stay storage-free (ADR-0002); SQL lives in `internal/platform/sqlstore`, portable
  across SQLite and PostgreSQL (`?` placeholders, no dialect-only SQL, `CAST(? AS TEXT)` for a
  parameter in a select list, `NULLS LAST` where NULL order matters).
- The admin panel is `internal/marketadmin` on the starter's `internal/admin`; panel files carry
  `//go:build !headless` (the starter's convention). The storefront, cabinets, money path, managed
  API and MCP must not import `internal/admin` or `internal/marketadmin`: shared pieces live in
  neutral packages (`internal/uploads` for `/media`). CI fails when the headless build links them.
- Everything the site shows must stay readable through the managed API / MCP
  (`internal/managed`, coverage table in `docs/managed.md`); personal data (orders, users) only with
  an explicit scope, never in the default agent scopes.
- `internal/admin`, `internal/ui8kit`, `internal/text`, `internal/boot`, `internal/managed` follow
  `fastygo/laravel-starter`; keep them close to upstream.
- UI follows the UI8Kit rules (`ui8kit/contract`): spacing 8+4; raw HTML tags only where a UI8Kit
  primitive is missing; custom ui8px deviations only at the app level; ui8px is built from
  github.com/ui8kit/ui8px-cli, not npm.

## Gates

`make verify` runs the Linux/SQLite part of CI in one command (CONTRIBUTING.md); the pieces:

- `go vet ./... && go test ./...` and the same with `-tags headless`; `gofmt` (generated
  `internal/ui8kit` excluded)
- `scripts/verify.sh` (secrets, PII, Cyrillic, UI8Kit literals, templ, EditorY)
- `scripts/ui8px.sh` (8+4 gate on the panel views, max 0; `--screens` reports the app screens)
- `scripts/smoke.sh <market> [pb_data]` (SQLite; `DB_CONNECTION=postgres DATABASE_URL=...`
  for PostgreSQL; `HEADLESS=1` for a headless build)
- `scripts/rehearse-import.sh` (pb:import of PocketBase money data; the PocketBase binary comes
  from `scripts/rehearse/build-pocketbase.sh`)

## Repo rules

- Work on `main`; no pull requests, tags, releases or deploys from agents unless the owner asks.
- Commit as `Grok Bot <grokbot@users.noreply.github.com>`.
