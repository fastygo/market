# ADR-0039: market-crm module (sales view, customer card, mail journal)

- Status: Accepted (owner t451u, 2026-11-30). Builds on ADR-0026
  (transactional mail), ADR-0035 (cabinet roles), ADR-0037 (freeze).

## Context

Editors need to see, per item and per customer, what happened: orders,
payment, the license, downloads, the emails the market sent and the
freezes. This is a CRM-shaped view that other fastygo projects can reuse,
so it lives in its own public Go module, `github.com/fastygo/market-crm`
(Apache-2.0, like the market).

## Decision

### 1. The module

- `crm.Register(app core.App, cfg crm.Config)` adds its migrations,
  routes and hooks to a PocketBase app. `Config` names the section path
  (`/editor/sales`), the roles allowed (`chief_editor` in the market;
  PocketBase superusers always), the collection names it reads, the
  session lookup (a function returning the signed-in user and roles, so
  the module has no market import) and a dictionary function for texts.
- The market consumes it with a normal `go get` of a tagged version. A
  `replace` directive is used only during local development and is never
  committed.
- Screens use templ and UI8Kit primitives inside the module; every text
  comes from the dictionary passed in.

### 2. Mail journal

- Collection `mail_events` (owned by the module): `to`, `topic`
  (`purchase`, `signin`, `freeze_confirm`, `freeze_on_sale`, ...),
  `ref_type` and `ref_id` (order, freeze), `channel` (`email`),
  `provider` (mailer code), `status` (`queued`, `sent`, `failed`),
  `message_id`, `response` (provider answer or error, truncated),
  `idempotency_key`, timestamps.
- `crm.Journal` wraps the one `mail.Sender` of the process: every send
  writes `queued`, then `sent` or `failed` with the answer. The market
  wires the journal around its sender, so all mail paths are logged by
  the single send function. The journal never blocks a send: a failed
  insert is logged, the mail still goes.

### 3. Sales section (`/editor/sales`)

- Per item: orders with paid or unpaid, license issued, downloaded, the
  mail events of the order (channel, provider answer) and the freezes of
  the item. Filters: paid, unpaid, not downloaded, marketing consent.
- Customer card (by email): purchases, freezes, mails, and a timeline of
  interactions by date and time (order created, paid, download, sign-in,
  freeze requested and confirmed). Buttons copy the email and open
  `mailto:` with a subject.
- CSV export of the filtered list (UTF-8 with BOM for spreadsheet apps).
- Access: `chief_editor` role and superusers; a new role value in
  `user_roles` (`market role grant <email> chief_editor`).

### 4. Marketing consent

- A separate checkbox at checkout and at the freeze form, off by
  default (38-FZ art. 18). Checkout writes a `consents` row with document
  `marketing`; the freeze stores the flag and time on the freeze. The
  CRM filter uses both.

## Consequences

- The market gains one dependency it controls; the module can be tagged
  and released on its own.
- The journal records metadata, not bodies: the subject and the topic are
  enough to tell what was sent.
