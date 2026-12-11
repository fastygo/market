# Handoff for a backend engineer

State on 2026-12-11: v1.0.0, PocketBase removed, Laravel Go only; market.storeee.ru runs it. Read this first, then `README.md` and
`.project/README.md` (ADR index, decisions log).

## What it is

A white-label commerce engine for digital goods: Laravel Go
(`go.laravel.com`, ADR-0040; one binary `market`, SQLite or PostgreSQL, admin
panel at `/admin`, or none in the `-tags headless` build) plus templ SSR
pages built only from UI8Kit primitives. Storefront brand is data
(StorEEE Market); the core is region-neutral, the RU region pack holds
taxes and receipts.

## Run

```sh
make build                                    # Go only; generated code is committed
export APP_ENV=local ADMIN_EMAIL=owner@example.com ADMIN_PASSWORD=owner-password-1 SEED_DEMO=true
MARKET_FAKE_GATEWAY=1 ./bin/market serve --host 127.0.0.1 --port 8090   # or MARKET_DEV=1 without the fake gateway
# storefront /, /catalog?q=theme, /products/aurora-theme, /authors/godudy; cabinet /account; admin /admin
```

Migrations (`database/migrations`) and the seeders (first admin, taxonomy,
storefront, placeholder pages; the placeholder catalog with `SEED_DEMO=true`)
apply on start.
Full browser flow with the fake gateway: README "Try the money path".
Production layout and every variable with comments:
`deploy/market.env.example` (mode 0600, never commit values).

## Environment variables (names only)

- Laravel Go: `APP_ENV`, `APP_KEY`, `APP_DATA_DIR`, `DB_CONNECTION`,
  `DATABASE_URL`, `AUTO_MIGRATE`, `ADMIN_EMAIL`, `ADMIN_PASSWORD`,
  `ADMIN_ENABLED`, `SITE_NAME`, `TRUSTED_PROXIES`, `BUILDY_MANAGED`,
  `MARKET_OPERATOR_TOKEN`, `SEED_DEMO`.
- Core: `MARKET_STOREFRONT`, `MARKET_PUBLIC_URL` (alias `MARKET_BASE_URL`;
  also canonical, `og:url` and JSON-LD links), `MARKET_TRUSTED_PROXIES`,
  `MARKET_CLIENT_IP_HEADER`, `MARKET_PAYMENT_TIMEOUT`, `MARKET_TERMS_VERSION`,
  `MARKET_CHECKOUT_METHOD`, `MARKET_SIGNUPS` (closed by default),
  `MARKET_DEV`, `GOMEMLIMIT`.
- Secrets (32+ characters, different from each other):
  `MARKET_SESSION_SECRET`, `MARKET_DOWNLOAD_SECRET`.
- Files: local by default (`MARKET_FILES_DIR`, default `$APP_DATA_DIR/files`);
  S3 when `MARKET_S3_ENDPOINT` is set: `MARKET_S3_REGION`, `MARKET_S3_BUCKET`,
  `MARKET_S3_ACCESS_KEY`, `MARKET_S3_SECRET_KEY`, `MARKET_S3_PREFIX`,
  `MARKET_S3_URL_TTL`, `MARKET_S3_PATH_STYLE`.

### Start-up checks (fail-fast)

Production is `APP_ENV=production` (the default) without `MARKET_FAKE_GATEWAY=1` or `MARKET_DEV=1`.
`serve` then refuses to start and lists every problem when:

- `MARKET_SESSION_SECRET` or `MARKET_DOWNLOAD_SECRET` is missing, shorter
  than 32 characters, or both are equal;
- `MARKET_PUBLIC_URL` (alias `MARKET_BASE_URL`) is missing, not `https`, or
  has a path, or both are set to different values;
- `MARKET_TRUSTED_PROXIES` has a bad CIDR, or `MARKET_CLIENT_IP_HEADER` is set
  without it;
- `MARKET_S3_ENDPOINT` is set but region, bucket, keys or prefix are
  missing or invalid, or the local files directory cannot be created;
- a duration (`MARKET_S3_URL_TTL`, `MARKET_PAYMENT_TIMEOUT`) does not parse.

Mail: an unset `MARKET_MAIL_PROVIDER` (or the old `pocketbase`) needs
`MARKET_SMTP_HOST` in production (ADR-0026). Development mode keeps the old
defaults (random per-process secrets, any public URL, mail to files) and
prints `WARNING` lines to stderr. Other commands (`admin:user`, `migrate`)
need no market env.

### Client IP

The client address comes from `MARKET_CLIENT_IP_HEADER` (default
`X-Forwarded-For` when proxies are set) only when the direct peer is in
`MARKET_TRUSTED_PROXIES`; the rightmost hop that is not a trusted proxy
wins, otherwise the peer address. Used by the YooKassa IP allowlist and the
download and consent IP hashes. Behind the Incus edge, set
`MARKET_TRUSTED_PROXIES` to that address (documentation example:
`10.0.0.2/32`).

### Release files

Storage keys (`product_releases.storage_key`) are relative. Local mode
serves `<MARKET_FILES_DIR>/<key>` on `/files/` with HMAC-signed, expiring
links (`MARKET_DOWNLOAD_SECRET`); S3 mode pre-signs
`<bucket>/<MARKET_S3_PREFIX><key>`, so one bucket can be shared with other
folders. Upload files to the same path the key names; `.` and `..` key
segments are rejected. In S3 mode `/dl` checks the object with a signed
HEAD first: a published release whose object is missing shows "file not
uploaded yet" (404, logged as `download: release file missing`) instead of
the storage's NoSuchKey page; the entitlement stays.

Vendors upload releases on the item page (`/seller/items/{id}`, panel
"Releases", ADR-0036) in both modes: the archive is streamed to disk,
checked, stored under `<seller-slug>/<item-slug>/<item-slug>-<version>.zip`
(local file or S3 `PUT`) and queued in `review`. Editors approve or reject at
`/editor/releases`; only `published` releases are downloadable. With S3 the
access key needs PutObject, DeleteObject and GetObject on the prefix.
Executables and secret-looking files are flagged for the moderator, not
refused (no antivirus).

### Return page and the order cookie

The checkout form sets `market_order` (httpOnly, Lax, path
`/checkout/return/`, 24 h, HMAC with `MARKET_SESSION_SECRET`, bound to one
order id). When the provider sends the buyer back, the browser that placed
the order sees the order number and signed `/dl` links of its paid items
without signing in; another browser sees only the payment status. The
cookie never starts a session.

The sign-in link form answers "no such account" for an unknown email
(owner decision 2026-11-27): it creates no user and sends no mail. This
reveals which emails have accounts; the auth rate limit per IP applies.
- Payments: `MARKET_YOOKASSA_SHOP_ID`, `MARKET_YOOKASSA_SECRET_KEY`,
  `MARKET_YOOKASSA_API_URL`, `MARKET_YOOKASSA_RECEIPTS`,
  `MARKET_YOOKASSA_REFUND_RECEIPTS`, `MARKET_YOOKASSA_CHECK_IP`;
  optional: `MARKET_PAYMENT_PROVIDERS`, `MARKET_PAYMENT_RULES`,
  `MARKET_PAYMENT_ENTITY`; development only: `MARKET_FAKE_GATEWAY`,
  `MARKET_FAKE_WEBHOOK_SECRET`.
- Mail: `MARKET_MAIL_PROVIDER`, `MARKET_SMTP_HOST`, `MARKET_SMTP_PORT`,
  `MARKET_SMTP_USERNAME`, `MARKET_SMTP_PASSWORD`, `MARKET_SMTP_TLS`,
  `MARKET_MAIL_FROM`, `MARKET_MAIL_FROM_NAME`, `MARKET_MAIL_DIR`,
  `MARKET_MAIL_API_KEY`, `MARKET_MAIL_API_URL`.

## Manual onboarding (sign-ups closed)

`MARKET_SIGNUPS=closed` (the default) removes the register form and the
role application forms, and `POST /account/register` and
`POST /account/roles` refuse with 403 / an error flash. Existing users still
sign in with a password or a magic link (links go only to existing
accounts). Guest checkout still creates the buyer account it needs to
deliver the purchase. Set `MARKET_SIGNUPS=open` to restore self sign-up.

Vendor, author and partner are not a single field on `users`: vendor is a
`seller_members` row, author and editor are `user_roles` rows, partner is a
`partners` row (ADR-0035). The CLI does all of it in one step; run it in
the container as the service user with the service data dir, for example
`runuser -u market -- sh -c 'set -a; . /etc/market/market.env; set +a; exec /opt/market/market <command>'`
(not `env $(cat ... | xargs)`: it breaks on quoted values with spaces):

| Goal                               | Command                                          |
|------------------------------------|--------------------------------------------------|
| create a buyer account (no email)  | `market user:add <email>`                        |
| set a password (stdin, no email)   | `market user:password <email> < file`            |
| vendor of an existing store        | `market seller:add-member <store-slug> <email> [owner\|staff]` |
| vendor with a new store            | `market role:grant <email> vendor` (store `<name>-store`, `pending_review`) |
| author, partner, editor            | `market role:grant <email> author\|partner\|editor` |
| chief editor (sales CRM)           | `market role:grant <email> chief_editor` |
| store VAT status (before first sale) | `market seller:vat <store-slug> yes\|no`      |
| open sales / back to price freeze  | `market item:sale <slug> on_sale\|freeze_only`   |

The user then signs in at `/account` with "Send link" and sets a password
under `/account/security`. In the admin panel (`/admin`, default build) the
same result is: a `users` row; then a `seller_members` row (`seller`, `user`,
`role` owner or staff) for a vendor, or a `user_roles` row (`role` author or
editor, `status` active).
Prefer the CLI for partners: it generates the referral code.

## Real vs fake

| Area | State |
| --- | --- |
| Catalog, product pages, dark theme | Real (placeholder seed data) |
| Checkout, orders, inbox/outbox workers, refunds, ledger | Real (ADR-0007) |
| Payments: YooKassa | Adapter behind `payments.Gateway` (ADR-0025, ADR-0033). Covered by `httptest` tests; an optional smoke against the YooKassa test shop runs when `YOOKASSA_TEST_SHOP_ID` and `YOOKASSA_TEST_SECRET_KEY` are set (test keys only, never live). Agent (marketplace) receipt lines are rejected until the agent scheme is decided |
| Payments: fake gateway | `MARKET_FAKE_GATEWAY=1` emulates redirect, return and webhook; must be 0 in production |
| Mail | SMTP (`MARKET_SMTP_*`), Unisender or Resend, journaled in `mail_events`; `.eml` files with `MARKET_MAIL_PROVIDER=file` (development) (ADR-0026) |
| Buyer cabinet | Real: magic link or password sign-in, cookie session, CSRF, orders, downloads (ADR-0027). No password reset screen yet (magic links cover it) |
| Downloads | Signed `/dl` links to signed local files (`MARKET_FILES_DIR`, default) or S3 pre-signed URLs under `MARKET_S3_PREFIX` |
| 54-FZ receipts | Through YooKassa receipts when enabled; fake issuer only with the fake gateway; no issuer with `MARKET_YOOKASSA_RECEIPTS=0` |
| Russian texts | Not in the repo (no Cyrillic rule); only `ui/dict/en.json`. The operator keeps `ru.json` (DictionaryV04) and loads it with `market i18n:import` + `MARKET_LOCALE=ru` (deploy/README.md) |
| Vendor marketplace (phase 3) | Slice 1 real: brand config, seller profiles, author pages `/authors/{slug}`, item cards with authors, catalog search (ADR-0020). Role applications, the seller cabinet (items, releases with moderation, ADR-0035/0036), the per-store revenue split (ADR-0038) and the sales CRM (ADR-0039) are real; payout requests and balances are in the cabinet, the transfer itself is manual (ADR-0021) |

## Where things are

- Entry: `cmd/market/main.go`; wiring: `bootstrap/app.go` (Laravel Go app,
  storefront mount, managed API), `internal/marketapp` (env, payments, mail,
  workers as ticks), `bootstrap/panel.go` (admin panel, `!headless`).
- Domain: `internal/ordering`, `internal/licensing`, `internal/account`,
  `internal/notify`, `internal/taxdocs`; providers in `internal/payments/*`,
  `internal/mail/*`; persistence in `internal/platform/sqlstore`; SSR in
  `internal/web` and `internal/web/screens`.
- Decisions: `.project/adr`; open questions for the owner:
  `.project/open-questions.md`; roadmap and status: `.project/plan.md`.

## Tests and gate

- `make verify` must pass before every push: `scripts/verify.sh` (templ
  freshness, gofmt, vet, no Cyrillic, no real email addresses or committed env
  files, UI8Kit screen rules, `go test -race ./...`), the headless tests,
  `make lint`, `make vuln` and both smokes (CONTRIBUTING.md).
- End-to-end cycles on SQLite (and PostgreSQL with `TEST_DATABASE_URL`):
  `internal/platform/sqlstore/money_test.go`, `download_test.go`,
  `cabinet_flow_test.go`, `freeze_flow_test.go`, `release_flow_test.go`;
  `scripts/smoke.sh` runs the built binary (both builds in CI).
- Unit tests next to each package (`internal/payments/yookassa`,
  `internal/mail`, `internal/mail/smtpmail`, `internal/account`, ...).

## Must know

- Rule zero (ADR-0007): no network call inside a write transaction; claim,
  call, apply. Providers call `tx.AssertNoTx`.
- New storefront routes are listed in the `*Patterns` slices
  (`web.AllPatterns`, checked by tests).
- Run one serving process per database: the inbox and outbox workers run as
  ticks of the server process and assume a single instance.
- The outbox retries transient failures with backoff up to 8 attempts.
  `payments.ErrPermanent` and `mail.ErrPermanent` are not retried: the row
  goes `dead` at once and the worker logs it; a refund or tax document gets
  `failed` plus an alert. SMTP 550-554 is permanent; 4xx, auth errors
  and a missing sender address stay retryable (fixed in the env).
- Generated files (`*_templ.go`, skin CSS, `ui/kit`) are committed; never
  edit them by hand (ADR-0014).
- No secrets, real personal data or Cyrillic in the repo (ADR-0016).
- Item delete (ADR-0036): only `draft` or `archived` items without order
  lines, entitlements or reviews. Release files that storage refused to
  delete are logged as `release file orphaned` with the key; remove them
  by hand.
- Error pages (`notice` with status >= 400) send `noindex` (meta and
  `X-Robots-Tag`) and no canonical or `og:url`.
- Sale mode and price freeze (ADR-0037): every item starts in
  `freeze_only` (an empty `sale_mode` means freeze_only): no Buy button, checkout refuses with
  `ErrNotOnSale` (also the JSON API, `not_purchasable`). The product page
  shows the intro price, the regular price from `intro_until` (default
  2027-01-01 00:00 MSK) and the freeze form (honeypot `website`, 3 requests
  per 10 minutes per IP and per email). The link `/freeze/confirm?t=` works
  24 hours (token stored as sha256) and confirms only on the button POST.
  One active freeze per email (unique partial index); it never expires and
  becomes `used` when an order with its price is paid. Checkout uses
  min(frozen, current) by the buyer email and stores `order_lines.freeze_id`.
  Opening sales (seller panel, `/editor/freezes`, or `market item:sale`)
  queues outbox `email.freeze_on_sale` for each active freeze of the item.
  The `market_freezes` tick (every 5 minutes) deletes expired
  pending requests and moves `offers.regular_price` into
  `price` once `intro_until` passed. Freeze tests switch an item
  back explicitly.
- Sales CRM (ADR-0039, module `github.com/fastygo/market-crm`, Apache-2.0):
  `/editor/sales` for `chief_editor` (CLI grant); items, orders per item (paid, license, downloads, mails),
  freezes, filters, customer card with timeline, CSV export. The module
  renders through `crm.UI`, implemented by `internal/web/crm.go` with the
  market screens (`screens/crm.templ`), so Tailwind sees every class.
  Every email is written to `mail_events` (`sqlstore` mail journal):
  queued, then sent or failed with the provider message id. The timeline has no sign-ins (there is no sign-in log).
- Item price flags: `affiliate_enabled` (off for
  flagship items: no partner attribution on their orders), `price_from`
  ("from" before every price, default note when no `price_note`) and
  `price_note` (plain text, max 200; the default note is prefilled and
  stored when "from" is on). Seller item form and
  `/editor/freezes`. The partner default is 30%.
