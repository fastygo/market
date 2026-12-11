# Contributing

## Setup

- Go 1.27 (the toolchain line in `go.mod`; `GOTOOLCHAIN=auto` downloads it), curl, git.
- Only for generated assets: `templ` v0.3.1070 (`make generate`), Node + `npm ci` (`make css`),
  bun 1.4.4 (`make editor`), a `ui8kit/market-design` checkout (`make design`).
- `make dev` runs the market locally with demo data (README, "Quickstart").

## Workflow

- Work on `main` in small, logical commits; the message says what changed and why
  (`managed: require a token for /api/v1 reads`). Owner decisions and ADRs are cited by number.
- A change of behaviour, configuration or a migration gets a line in `CHANGELOG.md` under
  "Unreleased"; a new env variable goes into `deploy/market.env.example` with a placeholder and a
  comment.
- Architecture rules: `AGENTS.md`. Decisions: `.project/adr/` (a new ADR for a new direction; mark
  the old one superseded instead of deleting it).
- Schema: a new migration in `database/migrations`; never edit a released one.
- Generated files (`*_templ.go`, skins CSS, `ui/kit/`, `internal/ui8kit`, editor assets) are
  regenerated, not edited by hand, and committed with the source change.

## Before a push

```sh
make verify   # hygiene (secrets, PII, Cyrillic, UI8Kit rules), vet + race tests, headless tests,
              # lint, govulncheck, smoke of both builds: the CI jobs that run on Linux and SQLite
```

CI additionally runs the PostgreSQL tests and smoke, the PocketBase import rehearsal
(`make rehearse` locally) and the Windows builds. Keep CI green; a red `main` is fixed first.

## Never commit

Secrets, tokens, keys, `.env` files, databases, real legal ids, phone numbers or personal emails
(ADR-0016; `scripts/verify.sh` checks this). Use `example.com` addresses and `change-me`
placeholders. The Russian UI bundle (`ru.json`) and production data stay outside the repo.

## Releases and deploys

Tags, releases and server deploys only on the owner's request. Deploy steps and rollback:
`deploy/README.md`.
