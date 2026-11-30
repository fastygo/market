# ADR-0038: Payment providers per store and the revenue split

- Status: Accepted (owner t451u, 2026-11-30; partner halves confirmed t452u). Builds on ADR-0005 (sale
  models), ADR-0006 (ledger), ADR-0023 (partners), ADR-0033 (payment
  adapters).

## Context

Sellers accept payments with different systems: Prodamus with Robokassa,
only YooMoney, acquiring for the self-employed, YooKassa. Today the
provider is chosen for the whole process: `MARKET_YOOKASSA_*` credentials
are global, `payments.Registry` holds one gateway per provider code and
rules (`MARKET_PAYMENT_RULES`) select by currency, country, entity and
method (ADR-0033). The platform (OOO "IT Garage") and the seller split
revenue 50/50 (`sellers.commission_bps` = 5000, agent model). Partners
exist (`partners.rate_bps`, referral snapshot on the order), but their
share is not in the ledger.

## Decision

### 1. A payment account belongs to a store

- New collection `seller_payment_accounts` (planned, not built yet):
  `seller`, `provider` (code), `status` (`active`, `disabled`),
  `mode` (`test`, `live`), `public` settings (shop id, terminal id) and
  a `secret_ref` naming a secret held outside the database (environment
  or the secrets file of the host, `MARKET_PAY_<SELLER>_<PROVIDER>_*`).
  Secrets are never stored in SQLite.
- `payments.Gateway` stays the adapter contract. A new resolver
  `payments.AccountResolver` returns the gateway for `(seller, method)`:
  the store's active account first; the global gateway of ADR-0033 as
  the fallback, which is what every store uses today. Checkout already
  has one seller per order (`ErrMultiSeller`), so the order picks one
  account; the payment attempt records `provider` and the account id.
- Webhooks become `POST /webhooks/{provider}/{account}`; the account
  selects the verification secret. `/webhooks/{provider}` stays for the
  global account.
- Order of work: resolver with the global fallback (no behaviour
  change) → account collection and the seller settings page (status
  only, secrets via the operator) → the next adapters (Prodamus,
  Robokassa, YooMoney, self-employed acquiring), each one package.
- Step done now: none in code; this ADR is the plan. Credentials stay
  global until the resolver lands, because every live store uses the one
  YooKassa shop of the platform.

### 2. Revenue split

- Platform and seller split the line 50/50 (`commission_bps` 5000,
  unchanged).
- A partner earns `rate_bps` of the line: 3000 by default for new
  partners, up to 5000 for big bloggers (editor decision, capped at
  5000). Platform and seller pay it in equal halves: at 30 % each gives
  15 %, at 50 % each gives 25 %.
- Ledger (planned): a paid line with a referral posts
  `partner_payable -partner_share`, and reduces `platform_revenue` and
  `seller_payable` by half of it each (an odd minor unit goes to the
  seller side). The rate is the order snapshot, so a later rate change
  does not touch past orders. Until this lands, partner balances stay
  computed from paid referred orders as today.

## Consequences

- No credential moves now; the next provider work starts with the
  resolver, not with a second global gateway.
- The partner share is not yet in the ledger; payouts to partners stay
  manual (ADR-0035) and use the computed balance.

## Addendum (2026-11-30): optional affiliate program per item

- `products.affiliate_enabled` (bool, migration `1764000017`; every
  existing item and every new item starts with `true`). Flagship items
  turn it off in the seller item form or in `/editor/freezes`.
- When an order contains an item with the program off, checkout drops
  the partner attribution (`ordering.AffiliateReferral`): no partner share
  is computed or attributed for it. The partner cabinet has one site link
  and no per-item links, so there is nothing to hide.
- Partner rates: new partners start at 30% (`cabinet.PartnerDefaultBPS`);
  migration `1764000018` moves partners still at the old 10% default to
  30% and keeps every other (custom) rate.
