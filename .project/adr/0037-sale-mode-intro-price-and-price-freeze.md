# ADR-0037: Sale mode, intro price and price freeze

- Status: Accepted (owner t451u, 2026-11-30). Builds on ADR-0004
  (pricing snapshots), ADR-0007 (checkout protocol, outbox), ADR-0026
  (transactional mail), ADR-0035 (cabinet roles). Replaces nothing.
- Deadline: the freeze is live before the first items go on sale
  (about 2026-12-05).

## Context

The catalog opens before most items are finished. The owner wants no
discounts and no promo codes. Instead every item has two prices: an
intro price that holds for everyone now, and a higher regular price from
1 January. A buyer who wants an item that is not ready yet "freezes" the
intro price with an email address and buys later at that price, even
after 1 January. Test orders must stop being publicly creatable while an
item is not ready.

## Decision

### 1. Two prices, no discounts

- `offers.price_minor` stays the price charged now (the intro price).
  New `offers.regular_price_minor` is the price from the switch date;
  0 means "no change". New `products.intro_until` is the switch date
  (default `MARKET_INTRO_UNTIL`, 2027-01-01 00:00 Europe/Moscow).
- A cron job (every 5 minutes and at start) promotes the regular price:
  for items whose `intro_until` has passed it copies
  `regular_price_minor` into `price_minor` and sets the former to 0. It
  is idempotent and the catalog, checkout and receipts keep reading one
  price column; nothing else changes at the switch.
- `ordering.Price` still refuses any discount (`ErrDiscount`); a frozen
  price is a unit price, not a discount line.
- The seller edits both prices on the item card ("price now" and "price
  from <date>"), for the regular and the extended license.

### 2. Sale mode per item

- `products.sale_mode`: `freeze_only` (not ready: no Buy button, the
  page shows the intro price and a "Freeze the price" form) or `on_sale`
  (Buy enabled). The seller of the item and editors switch it; the
  editor's product moderation page and the seller's publication panel
  have the switch.
- Checkout refuses lines of a `freeze_only` item (`ErrNotOnSale`), also
  for free items and for direct `POST /checkout/form` calls, so no order
  can be created publicly for an item that is not ready.
- Migration `1764000015_sale_mode_freeze` is additive: it adds the
  fields and collections, sets every existing product to `freeze_only`,
  copies nothing into `regular_price_minor` (0, the seller sets it) and
  sets `intro_until` to the default date. Down drops the fields and the
  two freeze collections. An operator opens an item with
  `market item sale <slug> on_sale` or in the UI.

### 3. Price freeze

Collections (all API rules nil, written only by domain code):

- `price_freezes`: `email` (normalized), `user` (optional relation),
  `status` (`pending`, `active`, `used`, `canceled`), `token_hash`
  (SHA-256 hex of the one-time token), `token_expires`, `confirmed_at`,
  `used_at`, `used_order`, `canceled_at`, `decided_by`, `note`,
  `marketing_consent` + `consent_at`, `ip_hash`, timestamps. Partial
  unique index: one `active` row per email.
- `price_freeze_items`: `freeze`, `product`, `offer`, `license_type`,
  `price_minor`, `currency`. One line today; the table exists so a later
  "freeze a set" needs no schema change.

Flow:

1. The item page (`freeze_only`) has a form: email, a honeypot field
   (`website`, hidden; a filled one is answered "check your mail" and
   nothing happens), a marketing consent checkbox (off by default), CSRF.
   `POST /freeze` is rate limited per IP and per email (3 per 10 minutes
   each) and always answers "check your mail", so the form does not tell
   whether an address already has a freeze.
2. It creates a `pending` freeze with one line holding the current
   price of the regular license offer, a random 32-byte token (only the
   hash is stored) valid 24 h, and sends the confirmation email through
   the configured mailer (`notify.FreezeConfirmEmail`). A previous
   pending freeze of the same email is canceled. If the email already has
   an `active` freeze, no pending row is made; the email says so instead
   (it names the frozen item).
3. `GET /freeze/confirm?t=...` shows the item and a Confirm button;
   `POST /freeze/confirm` activates it (mail scanners that open links do
   not confirm). Activation checks the hash, the expiry and that the
   email has no other active freeze, in one transaction.
4. A confirmed freeze never expires. The cleanup job deletes `pending`
   rows whose token expired (with their lines).
5. When an item switches to `on_sale`, an outbox row
   `email.freeze_on_sale` (key `freeze:onsale:<freeze>:<product>`) is
   queued per active freeze of that item; the outbox worker sends it
   with retries (ADR-0026). Development uses the file mailer.
6. Checkout: if the buyer email has an `active` freeze with a line for
   the offer's product and license, the unit price is
   `min(frozen, current)`, the order line stores the freeze id
   (`order_items.freeze_id`), and the payment apply step marks the freeze
   `used` (`used_order`, `used_at`). A failed payment leaves it active.
   After `used` the email may freeze another item.
7. Editors list freezes on `/editor/freezes` (status filter) and can
   cancel a pending or active freeze, extend a pending token by 24 h, or
   restore a canceled freeze to active (if the email has no other active
   one). Each decision stores `decided_by` and a note.

### 4. Privacy

- Only the email, the item, the price, an IP hash (keyed with the
  download key, like consents) and the consent flag are stored.
- Marketing consent (38-FZ art. 18) is a separate, unticked checkbox at
  the freeze form and at checkout; transactional mails (confirmation,
  "on sale") do not depend on it.

## Consequences

- One price column keeps every reader unchanged; the switch is a data
  change made by a job, visible in the `updated` timestamp of the offer.
- A buyer with a freeze pays at most the frozen price forever; a seller
  who lowers the price later still sells at the lower one.
- `freeze_only` blocks test purchases on prod: tests switch an item to
  `on_sale` on a local copy or use the fake gateway locally.

## Addendum (2026-11-30): "from" prices and free items

- `products.price_from` (bool, migration `1764000017`) shows every price
  of the item as "from": item page, cards, freeze form, checkout preview.
  The freeze email and page say that the "from" price is frozen
  (`mail.freeze.price_from`, `ui.freeze.from_frozen`).
- `products.price_note` (plain text, one line, at most 200 characters,
  escaped) is shown under the price in small muted text. The default
  note `ui.pricing.default_note` (owner-approved) is prefilled into the
  field when `price_from` is on and the note is empty, stored on save,
  and still used at render time as a fallback. Migration `1764000019`
  writes it into existing `price_from` items with an empty note.
- Both are set in the seller item form and in `/editor/freezes`.
- A free item (price 0) has nothing to freeze: no freeze card, the request
  is refused, and until sales open the page says the item is not
  available yet.
- Emails use the instance locale (the `ui_messages` overlay), English
  remains the fallback.
