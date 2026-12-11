# market

A white-label commerce engine for digital goods (sites, templates, designs,
extensions, modules). First storefront: StorEEE Market (brand config, not
code); GoDudY is one of its sellers.

- Runs as a single store or a multi-vendor marketplace (commerce mode).
- Region-, locale- and brand-agnostic core; regions, locales, payment
  providers, product types and marketplace features are modules.
- Stack: Laravel Go (`go.laravel.com`, ADR-0040) + templ SSR on UI8Kit, SQLite or PostgreSQL.
  One Go binary at runtime (`cmd/market`); Node is build-time tooling only. Content is Codex v0.4
  (entries, terms, comments, media); commerce follows `ui8kit/contract` managed/v1.
- Two builds of the same binary: the default one with the admin panel at `/admin`, and the
  headless one (`-tags headless`) without it: storefront, cabinets, checkout, `/dl`, the managed
  API (`/api/v1`) and MCP (`/mcp`) work the same in both.

Moving from the former PocketBase market (`pb_data`): `market pb:import` + `market pb:verify`
and the cut-over runbook in [docs/migration-from-pocketbase.md](docs/migration-from-pocketbase.md).
No secrets or real legal or personal data in this repo (ADR-0016).

| Read next | For |
| --- | --- |
| [docs/README.md](docs/README.md) | the map of every document |
| [HANDOFF.md](HANDOFF.md) | a new backend engineer: layout, money path, what is real |
| [CONTRIBUTING.md](CONTRIBUTING.md) | branches, commits, the gate before a push |
| [deploy/README.md](deploy/README.md) | systemd, env, Caddy, update and rollback |
| [docs/managed.md](docs/managed.md) | the managed API and MCP for BuildY |
| [CHANGELOG.md](CHANGELOG.md) | releases |

## Quickstart (5 minutes)

Needs Go 1.27 (`go.mod`; `GOTOOLCHAIN=auto` fetches it) and curl. Generated code and CSS are
committed, so Node and templ are not needed to run.

```sh
git clone https://github.com/fastygo/market.git && cd market
make dev            # builds bin/market, creates storage/dev, serves http://127.0.0.1:8090
```

`make dev` (`scripts/dev.sh`) seeds the placeholder catalog and one demo account per role
(`editor@`, `author@`, `vendor@`, `partner@`, `buyer@example.com`, password `demo-password-1`),
turns on the fake payment gateway, writes mail to `storage/dev/mail/*.eml` and creates a managed
API token in `storage/dev/managed-token`. Random local keys go to `storage/dev/dev.env`
(gitignored). `rm -rf storage/dev` starts over.

- storefront http://127.0.0.1:8090/, `/catalog`, `/products/aurora-theme`, `/authors/godudy`
- admin panel http://127.0.0.1:8090/admin (`owner@example.com` / `owner-password-1`)
- API `curl -H "Authorization: Bearer $(cat storage/dev/managed-token)" http://127.0.0.1:8090/api/v1/manifest`
- `make smoke` runs the CI smoke test against a fresh temp database

## Build variants

| Variant | Command | What is in it |
| --- | --- | --- |
| full (default) | `make build` → `bin/market` | storefront, cabinets, checkout, `/dl`, managed API, MCP, admin panel `/admin` |
| headless | `make build-headless` → `bin/market-headless` | the same without the admin panel (CI checks it links no panel code) |

Both are `CGO_ENABLED=0 -trimpath -ldflags "-s -w"` static binaries (pure Go SQLite).

## Configuration

All configuration is environment variables; the complete, commented list with safe placeholders is
[deploy/market.env.example](deploy/market.env.example). The minimum for production:
`APP_ENV=production`, `APP_KEY`, `APP_URL` (trusted host; without it every route but `/healthz`
answers 400), `MARKET_PUBLIC_URL`, `MARKET_SESSION_SECRET`, `MARKET_DOWNLOAD_SECRET`, a mail
transport and a payment provider.

`serve` also migrates and seeds on start (`AUTO_MIGRATE=false` skips it). With `APP_ENV=production`
(the default) and without `MARKET_FAKE_GATEWAY=1` or `MARKET_DEV=1` the server refuses to start
without its secrets, `MARKET_PUBLIC_URL` and a mail transport (HANDOFF.md, start-up checks); see
`deploy/market.env.example`. Data lives in `APP_DATA_DIR` (`database.sqlite`, `media/`, `files/`,
`mail/`); `DB_CONNECTION=postgres DATABASE_URL=postgres://...` selects PostgreSQL.

### Windows (PowerShell)

Needs Go (version in `go.mod`); no C compiler (pure Go SQLite). The CSS and
`*_templ.go` files are committed, so Node and templ are not needed to run.

```powershell
git clone https://github.com/fastygo/market.git; cd market
$env:CGO_ENABLED = "0"
go build -o bin/market.exe ./cmd/market
$env:APP_ENV = "local"; $env:ADMIN_EMAIL = "owner@example.com"; $env:ADMIN_PASSWORD = "owner-password-1"
$env:MARKET_FAKE_GATEWAY = "1"               # optional: fake payment provider
.\bin\market.exe migrate; .\bin\market.exe db:seed --no-interaction
.\bin\market.exe serve --host 127.0.0.1 --port 8090
# storefront http://127.0.0.1:8090/   admin http://127.0.0.1:8090/admin
```

`$env:` variables last for the PowerShell session; set them again in a new
window.

## Try the money path locally (fake gateway)

With `MARKET_FAKE_GATEWAY=1` the fake gateway plays the provider (same
redirect, return and webhook sequence as YooKassa); downloads redirect to a
signed `/files/` URL served from `$APP_DATA_DIR/files` unless `MARKET_S3_*`
is set (see `deploy/market.env.example`).

Open `/products/aurora-theme`, enter an email in the buy form and accept the
terms: the fake payment page opens, "Pay" returns to
`/checkout/return/{order}` with the download link. The purchase mail (with a
cabinet magic link) goes through the configured transport; with
`MARKET_MAIL_PROVIDER=file` it lands in `$APP_DATA_DIR/mail/*.eml`
(ADR-0026). The cabinet lives at `/account` (orders, downloads, sign out).
`scripts/smoke.sh` runs the same purchase with curl. Set
`MARKET_SESSION_SECRET` and `MARKET_PUBLIC_URL` for stable links.

## Mail (ADR-0026)

`MARKET_MAIL_PROVIDER=smtp` with `MARKET_SMTP_HOST`, `MARKET_SMTP_PORT`,
`MARKET_SMTP_USERNAME`, `MARKET_SMTP_PASSWORD` (`MARKET_SMTP_TLS=starttls|tls`)
and `MARKET_MAIL_FROM` / `MARKET_MAIL_FROM_NAME`; every sent mail is journaled
in `mail_events`. Hosts without SMTP egress can use `unisender` or `resend`
with `MARKET_MAIL_API_KEY`. `file` writes `.eml` files (development). In
production an unset provider without `MARKET_SMTP_HOST` refuses to start.

## Managed API and MCP (BuildY)

`BUILDY_MANAGED=1` serves `/api/v1` (Codex entries with the commerce manifest fields, terms,
taxonomies, comments, menus, settings, media, dictionary, manifest, orders) and `/mcp`
(`github.com/buildytech/mcp` tools), read only. Every route needs a Bearer token (401 without
one); `BUILDY_MANAGED_PUBLIC_READ=1` opens the published, public records to anonymous reads.
Tokens: `market managed:token-create --name NAME [--scopes entries:read,orders:read]`; a token
created without a scope list gets the default agent scopes, which never include personal data
(`orders:read`, `users:read`, `tokens:write` must be named). Details: [docs/managed.md](docs/managed.md).

## YooKassa (ADR-0025, ADR-0033)

1. In the YooKassa personal account choose "Add store" and create a test
   store.
2. Integration, API keys: issue a secret key. Put the shop id and the key
   into `MARKET_YOOKASSA_SHOP_ID` and `MARKET_YOOKASSA_SECRET_KEY` (env or
   secrets file, never the command line).
3. Integration, HTTP notifications: URL
   `https://<public host>/webhooks/yookassa` (the previous path
   `/hooks/pay/yookassa` remains an alias), events `payment.succeeded`,
   `payment.canceled`, `refund.succeeded`.
4. Settings, Online cash register: enable the receipt test mode, or run with
   `MARKET_YOOKASSA_RECEIPTS=0`.
5. Set `MARKET_PUBLIC_URL`; behind a proxy or tunnel also
   `MARKET_TRUSTED_PROXIES=<proxy CIDR>` (the header defaults to
   `X-Forwarded-For`). Test card
   5555 5555 5555 4477 (any future date, any CVC).

Going live changes only the shop id and the secret key.

## Develop

`make help` lists the targets.

| Task | Command | Needs |
| --- | --- | --- |
| Local run with demo data | `make dev` | Go |
| Build | `make build`, `make build-headless` | Go |
| Test | `make test`, `make test-headless` | Go (race: a C toolchain) |
| Lint | `make lint` (gofmt, vet of both builds, `go mod tidy -diff`) | Go |
| Vulnerabilities | `make vuln` (govulncheck, both builds) | Go, network |
| Smoke | `make smoke`, `make smoke-headless` | curl |
| Gate before push (= CI on Linux) | `make verify` | Go, curl |
| PocketBase import rehearsal | `make rehearse` | Python 3, curl |
| Regenerate templ | `make generate` | `templ` v0.3.1070 |
| Rebuild CSS | `npm ci && make css` | Node (build time only) |
| Reinstall the UI8Kit kit | `make ui8kit` | Node, `templ` |
| EditorY island | `make editor` | bun 1.4.4 |

Generated code is committed (`*_templ.go`, `internal/web/static/skins/*.css`,
`ui/kit/`), so a clean clone builds with Go alone; regenerate with the
commands above, never edit generated files (ADR-0014).

## Deploy

One binary and one env file per host, behind Caddy: [deploy/README.md](deploy/README.md) (systemd
unit, env, edge, update and rollback). Release builds: `make build` on a workstation or CI with the
toolchain pinned in `go.mod`; run `make vuln` on the exact commit before it goes to a server.
