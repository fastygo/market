"""Target schema of the Laravel Go market and its PocketBase source (ADR-0040).

Run `python3 scripts/pbport/gen.py` to regenerate
database/migrations/2026_12_11_000001_create_market_tables.go (only while it is unreleased),
internal/pbimport/mapping_gen.go and the mapping table in docs/migration-from-pocketbase.md.

Column kinds: text (NOT NULL default ''), ntext (nullable text), int (BIGINT default 0),
bool (BIGINT 0/1), real (DOUBLE default 0), json (text, nullable), time (ISO-8601 text, nullable),
nint (nullable BIGINT), ver (record version, BIGINT default 1), ref:<table> (nullable text FK, set null), req:<table> (text FK, restrict), own:<table> (text FK,
cascade), media (nullable text FK to media).
"""

# (column, kind, source field or None for the default rule, extra)
# default source rule: ref/req/own/media drop the _id/_media_id suffix, created_at/updated_at come
# from created/updated, everything else keeps its name. "-" means no PocketBase source.

def stamps():
    return [("created_at", "time", None, ""), ("updated_at", "time", None, "")]

T = {}
ORDER = []

def table(name, src, cols, uniques=(), indexes=(), partial=(), stamps_=True, note=""):
    T[name] = dict(src=src, cols=cols + (stamps() if stamps_ else []), uniques=uniques,
                   indexes=indexes, partial=partial, note=note)
    ORDER.append(name)

# --- identity -------------------------------------------------------------------------------
table("media", "files", [
    ("path", "text", "-", "unique"), ("original_name", "text", "-", ""), ("mime", "text", "-", ""),
    ("size", "int", "-", ""), ("alt", "text", "-", ""), ("owner_type", "text", "-", ""),
    ("owner_id", "text", "-", ""), ("field", "text", "-", ""),
], indexes=[("owner_type", "owner_id")], note="every PocketBase file field (covers, galleries, avatars, images) becomes a media row; the file moves to $APP_DATA_DIR/media/")

table("users", "users", [
    ("email", "text", None, "unique"), ("name", "text", None, ""), ("verified", "bool", None, ""),
    ("password_hash", "ntext", "password", ""), ("avatar_media_id", "media", "avatar", ""),
    ("locale", "text", None, ""), ("pd_consent_version", "text", None, ""),
    ("marketing_opt_in", "bool", None, ""), ("token_key", "text", "tokenKey", ""),
], note="buyers, authors, vendors, partners; the bcrypt hash and tokenKey are kept (old passwords keep working; a PocketBase session is a PocketBase JWT and ends at the cut-over, the user signs in again), emailVisibility is dropped")

table("user_roles", "user_roles", [
    ("user_id", "own:users", None, ""), ("role", "text", None, ""), ("status", "text", None, ""),
    ("granted_by", "text", None, ""), ("note", "text", None, ""),
], uniques=[("user_id", "role")])

table("role_applications", "role_applications", [
    ("user_id", "own:users", None, ""), ("role", "text", None, ""), ("status", "text", None, ""),
    ("message", "text", None, ""), ("store_name", "text", None, ""), ("store_slug", "text", None, ""),
    ("website", "text", None, ""), ("decided_by", "text", None, ""), ("decided_at", "time", None, ""),
    ("decision_note", "text", None, ""),
], indexes=[("user_id", "role"), ("status",)])

# --- stores and storefront ------------------------------------------------------------------
table("storefronts", "storefronts", [
    ("code", "text", None, "unique"), ("hosts", "json", None, ""), ("commerce_mode", "text", None, ""),
    ("region", "text", None, ""), ("countries", "json", None, ""), ("currency", "text", None, ""),
    ("default_locale", "text", None, ""), ("locales", "json", None, ""), ("tax_display", "text", None, ""),
    ("modules", "json", None, ""), ("enabled_providers", "json", None, ""), ("brand", "json", None, ""),
    ("order_number_prefix", "text", None, ""),
])

table("sellers", "sellers", [
    ("slug", "text", None, "unique"), ("display_name", "text", None, ""), ("is_operator", "bool", None, ""),
    ("country", "text", None, ""), ("legal_name", "text", None, ""), ("legal_ids", "json", None, ""),
    ("tax_profile", "json", None, ""), ("sale_model", "text", None, ""), ("commission_bps", "int", None, ""),
    ("status", "text", None, ""), ("contract_version", "text", None, ""), ("headline", "text", None, ""),
    ("bio", "text", None, ""), ("avatar_media_id", "media", "avatar", ""), ("website", "text", None, ""),
    ("joined_at", "time", None, ""),
], note="manifest kind seller (codex commerce.manifest.json): the id is also an entries row of kind seller (title = display_name, content = bio); legal and tax fields stay here")

table("seller_members", "seller_members", [
    ("seller_id", "own:sellers", None, ""), ("user_id", "own:users", None, ""), ("role", "text", None, ""),
], uniques=[("seller_id", "user_id")], indexes=[("user_id",)])

table("partners", "partners", [
    ("user_id", "req:users", None, "unique"), ("code", "text", None, "unique"), ("level_path", "json", None, ""),
    ("status", "text", None, ""), ("rate_bps", "int", None, ""), ("payout_method", "text", None, ""),
    ("parent_id", "ref:partners", None, ""),
])

# --- Codex content --------------------------------------------------------------------------
table("taxonomies", "-", [
    ("name", "text", "-", ""), ("hierarchical", "bool", "-", ""), ("kinds", "json", "-", ""),
], note="Codex taxonomy definitions; seeded with category (products)")

table("terms", "categories", [
    ("locale", "text", "-", ""), ("taxonomy_id", "req:taxonomies", "-", ""), ("name", "text", "title", ""),
    ("slug", "text", None, ""), ("description", "text", "-", ""), ("parent_id", "ref:terms", "parent", ""),
    ("position", "int", "sort", ""), ("metadata", "json", "-", ""), ("version", "int", "-", ""),
], uniques=[("taxonomy_id", "locale", "slug")], note="Codex term; categories.attribute_schema goes to metadata.attribute_schema")

table("entries", "articles+pages+collections+products", [
    ("locale", "text", "-", ""), ("kind", "text", "-", ""), ("status", "text", "-", ""),
    ("visibility", "text", "-", ""), ("slug", "text", "-", ""), ("title", "text", "-", ""),
    ("content", "text", "-", ""), ("content_html", "text", "-", ""), ("excerpt", "text", "-", ""),
    ("author_id", "ref:users", "-", ""), ("seller_id", "ref:sellers", "-", ""), ("parent_id", "ref:entries", "-", ""),
    ("featured_media_id", "media", "-", ""), ("template", "text", "-", ""), ("position", "int", "-", ""),
    ("pinned", "bool", "-", ""), ("format", "text", "-", ""), ("review_state", "text", "-", ""),
    ("review_note", "text", "-", ""), ("updated_by", "text", "-", ""), ("metadata", "json", "-", ""),
    ("version", "int", "-", ""), ("published_at", "time", "-", ""), ("deleted_at", "time", "-", ""),
], uniques=[("kind", "locale", "slug")], indexes=[("kind", "status", "published_at"), ("seller_id", "kind", "status"), ("author_id",)],
   note="Codex entry (v0.4): articles (kind article/news/guide), pages (kind page), collections (kind collection) and products (kind product)")

table("entry_terms", "-", [
    ("entry_id", "own:entries", "-", ""), ("term_id", "own:terms", "-", ""), ("position", "int", "-", ""),
], uniques=[("entry_id", "term_id")], indexes=[("term_id",)], stamps_=False, note="Codex entry.terms; products.category")

table("product_details", "products", [
    ("entry_id", "own:entries", "-", "unique"), ("product_type", "text", None, ""), ("demo_url", "text", None, ""),
    ("attributes", "json", None, ""), ("gallery", "json", "-", ""), ("listed", "bool", "-", ""),
    ("rating_avg", "real", None, ""), ("rating_count", "int", None, ""), ("sales_count", "int", None, ""),
    ("description_version", "int", None, ""), ("sale_mode", "text", None, ""), ("intro_until", "time", None, ""),
    ("affiliate_enabled", "bool", None, ""), ("price_from", "bool", None, ""), ("price_note", "text", None, ""),
], note="commerce fields of a product entry (id = product id); images -> gallery (media ids); unlisted -> listed=0")

table("comments", "reviews", [
    ("locale", "text", "-", ""), ("entry_id", "own:entries", "product", ""), ("parent_id", "ref:comments", "-", ""),
    ("author_id", "ref:users", "user", ""), ("author_name", "text", None, ""), ("content", "text", "body", ""),
    ("status", "text", "-", ""), ("rating", "int", None, ""), ("order_id", "ntext", "order", ""),
    ("reply", "text", None, ""), ("reply_at", "time", None, ""), ("metadata", "json", "-", ""), ("version", "int", "-", ""),
], uniques=[("entry_id", "author_id")], indexes=[("status",)], note="Codex comment; reviews: pending->hold, published->approved, rejected->trash")

table("ui_messages", "ui_messages", [
    ("locale", "text", None, ""), ("key", "text", None, ""), ("value", "text", None, ""),
], uniques=[("locale", "key")], note="DictionaryV04 overlay (market i18n import)")

# --- commerce -------------------------------------------------------------------------------
table("offers", "offers", [
    ("product_id", "own:entries", None, ""), ("seller_id", "req:sellers", None, ""), ("license_type", "text", None, ""),
    ("price", "int", "price_minor", ""), ("regular_price", "int", "regular_price_minor", ""), ("currency", "text", None, ""),
    ("tax_category", "text", None, ""), ("support_months", "int", None, ""), ("stock", "nint", "-", ""),
    ("sku", "text", "-", ""), ("active", "bool", None, ""),
], uniques=[("product_id", "license_type", "currency")], indexes=[("seller_id",)],
   note="manifest kind offer (codex commerce.manifest.json): the id is also an entries row of kind offer; price/regular_price are money (integer minor units); stock NULL = unlimited")

table("product_releases", "product_releases", [
    ("product_id", "own:entries", None, ""), ("seller_id", "req:sellers", None, ""), ("version", "text", None, ""),
    ("changelog", "text", None, ""), ("storage_key", "text", None, ""), ("size", "int", None, ""),
    ("sha256", "text", None, ""), ("status", "text", None, ""), ("released_at", "time", None, ""),
    ("review_note", "text", None, ""), ("reviewed_by", "text", None, ""), ("reviewed_at", "time", None, ""),
    ("manifest", "json", None, ""), ("flag_count", "int", None, ""),
], uniques=[("product_id", "version")], indexes=[("seller_id",), ("status",)])

table("orders", "orders", [
    ("number", "text", None, "unique"), ("customer_id", "ref:users", "buyer", ""), ("customer_email", "text", "buyer_email", ""),
    ("status", "text", None, ""), ("currency", "text", None, ""), ("storefront_id", "req:storefronts", None, ""),
    ("region", "text", None, ""), ("subtotal_minor", "int", None, ""), ("discount_minor", "int", None, ""),
    ("tax_minor", "int", None, ""), ("total_minor", "int", None, ""), ("tax_display", "text", None, ""),
    ("customer_country", "text", "buyer_country", ""), ("idempotency_key", "text", None, "unique"), ("terms_version", "text", None, ""),
    ("snapshot_digest", "text", None, ""), ("version", "ver", "status_version", ""), ("paid_at", "time", None, ""),
    ("cancelled_at", "time", None, ""), ("cancel_reason", "text", None, ""), ("referral", "json", None, ""),
], indexes=[("customer_id", "status")], note="order.schema.json; buyer -> customer_id, status_version -> version; lines[] live in order_lines")

table("order_lines", "order_items", [
    ("order_id", "own:orders", None, ""), ("seller_id", "req:sellers", None, ""), ("product_id", "req:entries", None, ""),
    ("offer_id", "req:offers", None, ""), ("license_type", "text", None, ""), ("title", "text", "title_snapshot", ""),
    ("product_slug", "text", None, ""), ("license_title", "text", None, ""), ("unit_price_minor", "int", None, ""),
    ("unit_discount_minor", "int", None, ""), ("quantity", "int", "qty", ""), ("total_minor", "int", "line_minor", ""),
    ("tax_category", "text", None, ""), ("tax_rate_bp", "int", None, ""), ("tax_mode", "text", None, ""),
    ("tax_code", "text", None, ""), ("tax_minor", "int", None, ""), ("sale_model", "text", None, ""),
    ("support_months", "int", None, ""), ("license_terms_version", "text", None, ""), ("currency", "text", None, ""),
    ("commission_minor", "int", None, ""), ("agent_info", "json", None, ""), ("freeze_id", "text", None, ""),
], uniques=[("order_id", "offer_id")], indexes=[("seller_id",)], note="order.lines[] (order.schema.json Line): title_snapshot -> title, qty -> quantity, line_minor -> total_minor")

table("payments", "payments", [
    ("order_id", "req:orders", None, ""), ("seller_id", "req:sellers", None, ""), ("provider", "text", None, ""),
    ("method", "text", None, ""), ("provider_payment_id", "text", None, ""), ("status", "text", None, ""),
    ("amount_minor", "int", None, ""), ("currency", "text", None, ""), ("idempotency_key", "text", None, "unique"),
    ("confirmation_url", "text", None, ""), ("version", "ver", "status_version", ""), ("next_reconcile_at", "int", None, ""),
    ("raw", "json", None, ""), ("attempt", "int", None, ""), ("legal_entity", "text", None, ""),
], uniques=[("order_id", "attempt")], indexes=[("status", "next_reconcile_at"), ("seller_id",)],
   partial=[("payments_provider_id_unique", "provider, provider_payment_id", "provider_payment_id != ''"),
            ("payments_one_succeeded_unique", "order_id", "status = 'succeeded'")])

table("payment_events", "payment_events", [
    ("provider", "text", None, ""), ("event_id", "text", None, ""), ("type", "text", None, ""),
    ("provider_payment_id", "text", None, ""), ("payload", "json", None, ""), ("verified", "bool", None, ""),
    ("status", "text", None, ""), ("locked_until", "int", None, ""), ("attempts", "int", None, ""),
    ("received_at", "time", None, ""), ("processed_at", "time", None, ""), ("error", "text", None, ""),
], uniques=[("provider", "event_id")], indexes=[("status", "locked_until")])

table("refunds", "refunds", [
    ("payment_id", "req:payments", None, ""), ("order_id", "req:orders", None, ""), ("seller_id", "req:sellers", None, ""),
    ("amount_minor", "int", None, ""), ("currency", "text", None, ""), ("provider", "text", None, ""),
    ("reason", "text", "reason_code", ""), ("note", "text", None, ""), ("idempotency_key", "text", None, "unique"),
    ("provider_refund_id", "text", None, ""), ("status", "text", None, ""), ("requested_by", "text", None, ""),
    ("attempts", "int", None, ""), ("last_error", "text", None, ""), ("version", "ver", "-", ""),
], indexes=[("order_id",), ("status",), ("seller_id",)], note="refund.schema.json; reason_code -> reason",
   partial=[("refunds_provider_id_unique", "provider, provider_refund_id", "provider_refund_id != ''"),
            ("refunds_one_live_unique", "payment_id", "status != 'failed'")])

table("tax_documents", "tax_documents", [
    ("payment_id", "ref:payments", None, ""), ("refund_id", "ref:refunds", None, ""), ("order_id", "req:orders", None, ""),
    ("seller_id", "req:sellers", None, ""), ("region", "text", None, ""), ("kind", "text", None, ""),
    ("operation", "text", None, ""), ("issuer", "text", None, ""), ("external_id", "text", None, ""),
    ("number", "text", None, ""), ("status", "text", None, ""), ("lines", "json", None, ""), ("attrs", "json", None, ""),
    ("total_minor", "int", None, ""), ("currency", "text", None, ""), ("buyer_email", "text", None, ""),
    ("attempts", "int", None, ""), ("last_error", "text", None, ""), ("issued_at", "time", None, ""),
], indexes=[("status",), ("seller_id",)],
   partial=[("tax_documents_issuer_external_unique", "issuer, external_id", "external_id != ''"),
            ("tax_documents_payment_kind_unique", "payment_id, kind", "refund_id IS NULL"),
            ("tax_documents_refund_kind_unique", "refund_id, kind", "refund_id IS NOT NULL")])

table("entitlements", "entitlements", [
    ("customer_id", "req:users", "user", ""), ("seller_id", "req:sellers", None, ""), ("order_id", "ref:orders", "-", ""),
    ("order_line_id", "req:order_lines", "order_item", "unique"), ("product_id", "req:entries", None, ""),
    ("offer_id", "ref:offers", "-", ""), ("license_type", "text", None, ""), ("code", "text", "purchase_code", "unique"),
    ("status", "text", None, ""), ("support_months_snapshot", "int", None, ""), ("support_until", "time", None, ""),
    ("granted_at", "time", None, ""), ("version", "ver", "-", ""),
], indexes=[("customer_id",), ("seller_id",)], note="entitlement.schema.json; user -> customer_id, order_item -> order_line_id, purchase_code -> code; order_id/offer_id filled from the line")

table("downloads", "downloads", [
    ("entitlement_id", "own:entitlements", None, ""), ("release_id", "req:product_releases", None, ""),
    ("at", "time", None, ""), ("ip_hash", "text", None, ""), ("ua_hash", "text", None, ""),
], indexes=[("entitlement_id",)])

table("ledger_entries", "ledger_entries", [
    ("txn_id", "text", None, ""), ("account", "text", None, ""), ("seller_id", "ref:sellers", None, ""),
    ("amount_minor", "int", None, ""), ("currency", "text", None, ""), ("ref_type", "text", None, ""),
    ("ref_id", "text", None, ""), ("created_at", "time", None, ""),
], uniques=[("txn_id", "account")], indexes=[("account", "currency", "created_at"), ("seller_id", "currency", "created_at"), ("ref_type", "ref_id")], stamps_=False, note="append-only, no updated_at")

table("payouts", "payouts", [
    ("party_type", "text", None, ""), ("seller_id", "ref:sellers", None, ""), ("partner_id", "ref:partners", None, ""),
    ("amount_minor", "int", None, ""), ("currency", "text", None, ""), ("status", "text", None, ""),
    ("requested_by_id", "ref:users", "requested_by", ""), ("period", "text", None, ""), ("reference", "text", None, ""),
    ("note", "text", None, ""), ("paid_at", "time", None, ""),
], indexes=[("seller_id",), ("partner_id",), ("status",)])

table("referral_clicks", "referral_clicks", [
    ("partner_id", "own:partners", None, ""), ("landing", "text", None, ""), ("ip_hash", "text", None, ""),
], indexes=[("partner_id", "created_at")])

table("price_freezes", "price_freezes", [
    ("email", "text", None, ""), ("user_id", "ref:users", None, ""), ("status", "text", None, ""),
    ("token_hash", "text", None, ""), ("token_expires", "time", None, ""), ("confirmed_at", "time", None, ""),
    ("used_at", "time", None, ""), ("used_order", "text", None, ""), ("canceled_at", "time", None, ""),
    ("decided_by", "text", None, ""), ("note", "text", None, ""), ("marketing_consent", "bool", None, ""),
    ("consent_at", "time", None, ""), ("ip_hash", "text", None, ""),
], indexes=[("email",), ("status", "token_expires"), ("token_hash",)],
   partial=[("price_freezes_one_active_unique", "email", "status = 'active'")])

table("price_freeze_items", "price_freeze_items", [
    ("freeze_id", "own:price_freezes", None, ""), ("product_id", "own:entries", None, ""), ("offer_id", "ref:offers", None, ""),
    ("license_type", "text", None, ""), ("price_minor", "int", None, ""), ("currency", "text", None, ""),
], indexes=[("freeze_id",), ("product_id",)])

table("consents", "consents", [
    ("user_id", "ref:users", None, ""), ("email", "text", None, ""), ("document", "text", None, ""),
    ("version", "text", None, ""), ("accepted_at", "time", None, ""), ("ip_hash", "text", None, ""),
    ("order_key", "text", None, ""),
], indexes=[("user_id", "document")])

# --- workers and journal --------------------------------------------------------------------
table("outbox", "outbox", [
    ("topic", "text", None, ""), ("idempotency_key", "text", None, "unique"), ("payload", "json", None, ""),
    ("status", "text", None, ""), ("locked_until", "int", None, ""), ("attempts", "int", None, ""),
    ("next_attempt_at", "int", None, ""), ("last_error", "text", None, ""),
], indexes=[("status", "next_attempt_at")])

table("alerts", "alerts", [
    ("kind", "text", None, ""), ("ref_type", "text", None, ""), ("ref_id", "text", None, ""),
    ("message", "text", None, ""), ("resolved", "bool", None, ""),
], uniques=[("kind", "ref_type", "ref_id")])

table("mail_events", "mail_events", [
    ("to", "text", None, ""), ("topic", "text", None, ""), ("subject", "text", None, ""), ("ref_type", "text", None, ""),
    ("ref_id", "text", None, ""), ("channel", "text", None, ""), ("provider", "text", None, ""), ("status", "text", None, ""),
    ("message_id", "text", None, ""), ("response", "text", None, ""), ("idempotency_key", "text", None, ""),
    ("sent_at", "time", None, ""),
], indexes=[("ref_type", "ref_id"), ("to", "created_at"), ("status", "created_at")], note="sales CRM mail journal (market-crm)")
