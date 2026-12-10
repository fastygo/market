# AGENTS.md (market)

Read [HANDOFF.md](HANDOFF.md) and [.project/README.md](.project/README.md) first.

## The migration in progress (ADR-0040)

- Two binaries build from `main`: `cmd/market` (PocketBase, production) and `cmd/market-lgo`
  (Laravel Go). Do not break either; CI builds and tests both.
- New work on data goes to Laravel Go: tables in `scripts/pbport/spec.py`, then
  `python3 scripts/pbport/gen.py` regenerates the migration (only while it is unreleased), the
  import mapping (`internal/pbimport/mapping_gen.go`) and the table in
  `docs/migration-from-pocketbase.md`. Once released, add a new migration instead.
- Content is Codex v0.4 (`fastygo/codex`): entries, terms, comments, media. Commerce records follow
  `ui8kit/contract` managed/v1 (order, payment, refund, entitlement); sellers and offers are entry
  kinds of the codex commerce manifest. Status mapping lives in `internal/codexmap`.
- Domain packages stay storage-free (ADR-0002); SQL lives in `internal/platform/sqlstore`, portable
  across SQLite and PostgreSQL (`?` placeholders, no dialect-only SQL, `CAST(? AS TEXT)` for a
  parameter in a select list).
- The admin panel is `internal/marketadmin` on the starter's `internal/admin` (build tag `headless`
  leaves it out). `internal/admin`, `internal/ui8kit`, `internal/text`, `internal/boot` come from
  `fastygo/laravel-starter`; keep them close to upstream.
- UI follows the UI8Kit rules (`ui8kit/contract`): spacing 8+4; raw HTML tags only where a UI8Kit
  primitive is missing; custom ui8px deviations only at the app level; ui8px is built from
  github.com/ui8kit/ui8px-cli, not npm.

## Gates

- `go vet ./... && go test ./...`, `gofmt` (generated `internal/ui8kit` excluded)
- `scripts/verify.sh` (secrets, PII, Cyrillic, UI8Kit literals, templ, EditorY)
- `scripts/smoke-lgo.sh <market-lgo> [pb_data]` (SQLite; `DB_CONNECTION=postgres DATABASE_URL=...`
  for PostgreSQL; `HEADLESS=1` for a headless build)

## Repo rules

- Work on `main`; no pull requests, tags, releases or deploys from agents.
- Commit as `Grok Bot <grokbot@users.noreply.github.com>`.
