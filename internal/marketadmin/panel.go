//go:build !headless

// Package marketadmin declares the market's admin panel (ADR-0040): one Filament-style resource
// per market table on the starter's internal/admin, replacing the PocketBase admin UI at /_/.
// Content (Codex entries, terms, comments) and catalog data are editable; money tables (orders,
// payments, refunds, ledger, tax documents) are read-only, because their changes go through the
// ordering service, never through a form.
package marketadmin

import (
	"context"
	"fmt"

	"go.laravel.com/db"

	"github.com/fastygo/market/internal/admin"
	"github.com/fastygo/market/internal/text"
)

// Option lists of the panel (the Codex and market values).
var (
	entryStatus   = admin.Choices("draft", "Draft", "pending", "Pending", "scheduled", "Scheduled", "published", "Published", "archived", "Archived", "trashed", "Trashed")
	entryKinds    = admin.Choices("product", "Product", "article", "Article", "news", "News", "guide", "Guide", "page", "Page", "collection", "Collection", "offer", "Offer", "seller", "Seller")
	visibility    = admin.Choices("public", "Public", "private", "Private")
	reviewStates  = admin.Choices("", "None", "in_review", "In review", "rejected", "Rejected")
	commentStatus = admin.Choices("approved", "Approved", "hold", "Hold", "spam", "Spam", "trash", "Trash")
	sellerStatus  = admin.Choices("draft", "Draft", "pending_review", "Pending review", "active", "Active", "suspended", "Suspended", "applied", "Applied", "closed", "Closed", "rejected", "Rejected")
	saleModels    = admin.Choices("principal", "Principal", "agent", "Agent")
	saleModes     = admin.Choices("", "Not set", "freeze_only", "Freeze only", "on_sale", "On sale")
	releaseStatus = admin.Choices("draft", "Draft", "review", "Review", "published", "Published", "rejected", "Rejected", "yanked", "Yanked")
	orderStatus   = admin.Choices("pending", "Pending", "awaiting_payment", "Awaiting payment", "paid", "Paid", "fulfilled", "Fulfilled", "cancelled", "Cancelled", "refund_pending", "Refund pending", "refunded", "Refunded", "disputed", "Disputed")
	roleNames     = admin.Choices("editor", "Editor", "author", "Author", "chief_editor", "Chief editor")
	roleStatus    = admin.Choices("active", "Active", "suspended", "Suspended")
	appRoles      = admin.Choices("author", "Author", "vendor", "Vendor", "partner", "Partner")
	appStatus     = admin.Choices("pending", "Pending", "approved", "Approved", "rejected", "Rejected", "withdrawn", "Withdrawn")
	partnerStatus = admin.Choices("active", "Active", "suspended", "Suspended", "closed", "Closed")
	payoutStatus  = admin.Choices("requested", "Requested", "approved", "Approved", "paid", "Paid", "rejected", "Rejected")
	memberRoles   = admin.Choices("owner", "Owner", "staff", "Staff")
	commerceModes = admin.Choices("single_store", "Single store", "marketplace", "Marketplace")
	taxDisplay    = admin.Choices("inclusive", "Inclusive", "exclusive", "Exclusive")
)

// NewPanel builds the market panel named brand.
func NewPanel(brand string) *admin.Panel {
	p := admin.NewPanel(brand).Link(text.T("admin.view_on_site"), "/", "globe")
	p.Widget(
		admin.StatWidget("Products", count(`SELECT COUNT(*) FROM entries WHERE kind = 'product' AND status = 'published'`)),
		admin.StatWidget("In review", count(`SELECT COUNT(*) FROM entries WHERE status = 'pending'`)),
		admin.StatWidget("Paid orders", count(`SELECT COUNT(*) FROM orders WHERE status IN ('paid', 'fulfilled')`)),
		admin.StatWidget("Releases to review", count(`SELECT COUNT(*) FROM product_releases WHERE status = 'review'`)),
	)
	p.Add(content()...)
	p.Add(catalog()...)
	p.Add(stores()...)
	p.Add(sales()...)
	p.Add(people()...)
	p.Add(system()...)
	return p
}

func count(q string) func(ctx context.Context) (string, error) {
	return func(ctx context.Context) (string, error) {
		n, err := db.SelectOne[int](ctx, q)
		return fmt.Sprint(n), err
	}
}

func content() []admin.Resource {
	return []admin.Resource{
		admin.NewResource("entries").WithIcon("file").InGroup("Content").Order(1).Title("title").
			Fields(
				admin.SelectField("kind", entryKinds).Req().WithDefault("article"),
				admin.NewField("title", admin.Text).Req().Full(),
				admin.SlugField("slug", "title"),
				admin.SelectField("status", entryStatus).Req().WithDefault("draft"),
				admin.SelectField("visibility", visibility).Req().WithDefault("public"),
				admin.NewField("locale", admin.Text).Req().WithDefault("und").WithHelp("BCP 47 tag; und when the site has one language"),
				admin.NewField("excerpt", admin.Textarea).Full(),
				admin.NewField("content", admin.Markdown).Full(),
				admin.RelationField("seller_id", "sellers", "display_name").WithLabel("Store"),
				admin.RelationField("author_id", "users", "email").WithLabel("Author"),
				admin.RelationField("featured_media_id", "media", "original_name").WithLabel("Featured media"),
				admin.SelectField("review_state", reviewStates),
				admin.NewField("review_note", admin.Textarea).Full(),
				admin.NewField("position", admin.Number).WithDefault("0"),
				admin.NewField("pinned", admin.Boolean),
				admin.NewField("metadata", admin.JSON).WithDefault("{}").Full(),
				admin.NewField("version", admin.Number).WithDefault("1"),
				admin.NewField("published_at", admin.Text).WithHelp("ISO-8601, e.g. 2026-12-11T10:00:00.000Z"),
			).
			List(admin.NewTable(
				admin.TextColumn("title").Sort().Search(),
				admin.BadgeColumn("kind"),
				admin.TextColumn("slug").Search(),
				admin.BadgeColumn("status").WithTones("published", "success", "pending", "info", "archived", "warning", "trashed", "danger"),
				admin.DateColumn("updated_at").Sort(),
			).WithFilters(admin.SelectFilter("kind", entryKinds), admin.SelectFilter("status", entryStatus)).SortBy("updated_at", true)),
		admin.NewResource("terms").Labels("Category", "Categories").WithSlug("categories").WithIcon("folder").InGroup("Content").Order(2).Title("name").
			Fields(
				admin.RelationField("taxonomy_id", "taxonomies", "name").Req().WithLabel("Taxonomy"),
				admin.NewField("name", admin.Text).Req(),
				admin.SlugField("slug", "name"),
				admin.NewField("locale", admin.Text).Req().WithDefault("und"),
				admin.RelationField("parent_id", "terms", "name").WithLabel("Parent"),
				admin.NewField("position", admin.Number).WithDefault("0"),
				admin.NewField("description", admin.Textarea).Full(),
				admin.NewField("metadata", admin.JSON).WithHelp(`{"attribute_schema": …}`).Full(),
			).
			List(admin.NewTable(admin.TextColumn("name").Sort().Search(), admin.TextColumn("slug"), admin.NumberColumn("position").Sort()).SortBy("position", false)),
		admin.NewResource("comments").Labels("Review", "Reviews").WithSlug("reviews").WithIcon("message").InGroup("Content").Order(3).Title("author_name").
			Fields(
				admin.RelationField("entry_id", "entries", "title").Req().WithLabel("Product"),
				admin.RelationField("author_id", "users", "email").WithLabel("Author"),
				admin.NewField("author_name", admin.Text),
				admin.NewField("rating", admin.Number).AtLeast(1).AtMost(5),
				admin.NewField("content", admin.Textarea).Full(),
				admin.SelectField("status", commentStatus).Req().WithDefault("hold"),
				admin.NewField("reply", admin.Textarea).Full(),
			).
			List(admin.NewTable(
				admin.RelationColumn("entry_id", "entries", "title").WithLabel("Product"),
				admin.TextColumn("author_name").Search(),
				admin.NumberColumn("rating").Sort(),
				admin.BadgeColumn("status").WithTones("approved", "success", "hold", "info", "trash", "danger"),
				admin.DateColumn("created_at").Sort(),
			).WithFilters(admin.SelectFilter("status", commentStatus)).
				WithBulk(admin.SetAction("approve", "Approve", "status", "approved"), admin.SetAction("trash", "Trash", "status", "trash"))),
		admin.NewResource("taxonomies").WithIcon("tags").InGroup("Content").Order(4).Title("name").
			Fields(admin.NewField("name", admin.Text).Req(), admin.NewField("hierarchical", admin.Boolean), admin.NewField("kinds", admin.JSON).WithDefault("[]")).
			List(admin.NewTable(admin.TextColumn("name"), admin.BooleanColumn("hierarchical"))),
	}
}

func catalog() []admin.Resource {
	return []admin.Resource{
		admin.NewResource("product_details").Labels("Product details", "Product details").WithIcon("package").InGroup("Catalog").Order(10).Title("entry_id").
			Fields(
				admin.RelationField("entry_id", "entries", "title").Req().WithLabel("Product"),
				admin.NewField("product_type", admin.Text).WithDefault("plain"),
				admin.NewField("demo_url", admin.URL),
				admin.NewField("listed", admin.Boolean).WithHelp("Off: reachable by link, left out of lists (unlisted)"),
				admin.SelectField("sale_mode", saleModes),
				admin.NewField("intro_until", admin.Text).WithHelp("ISO-8601"),
				admin.NewField("affiliate_enabled", admin.Boolean),
				admin.NewField("price_from", admin.Boolean),
				admin.NewField("price_note", admin.Text).MaxLen(200),
				admin.NewField("attributes", admin.JSON).WithHelp(`{"stack": "…", "tags": "a, b"}`).Full(),
				admin.NewField("gallery", admin.JSON).WithHelp("media ids").WithDefault("[]").Full(),
			).
			List(admin.NewTable(
				admin.RelationColumn("entry_id", "entries", "title").WithLabel("Product"),
				admin.TextColumn("product_type"), admin.TextColumn("sale_mode"), admin.BooleanColumn("listed"),
				admin.NumberColumn("rating_count").WithLabel("Ratings").Sort(), admin.NumberColumn("sales_count").WithLabel("Sales").Sort(),
			)),
		admin.NewResource("offers").WithIcon("dollar").InGroup("Catalog").Order(11).Title("license_type").
			Fields(
				admin.RelationField("product_id", "entries", "title").Req().WithLabel("Product"),
				admin.RelationField("seller_id", "sellers", "display_name").Req().WithLabel("Store"),
				admin.NewField("license_type", admin.Text).Req().WithDefault("regular"),
				admin.NewField("price", admin.Money).WithLabel("Price").Req(),
				admin.NewField("regular_price", admin.Money).WithLabel("Regular price"),
				admin.NewField("currency", admin.Text).Req().WithDefault("RUB"),
				admin.NewField("tax_category", admin.Text).Req().WithDefault("digital_goods"),
				admin.NewField("support_months", admin.Number).WithDefault("0"),
				admin.NewField("sku", admin.Text).WithLabel("SKU"),
				admin.NewField("stock", admin.Number).WithHelp("Empty = unlimited (digital goods)"),
				admin.NewField("active", admin.Boolean),
			).
			List(admin.NewTable(
				admin.RelationColumn("product_id", "entries", "title").WithLabel("Product"),
				admin.TextColumn("license_type"), admin.MoneyColumn("price").WithLabel("Price").Sort(),
				admin.TextColumn("currency"), admin.BooleanColumn("active"),
			)),
		admin.NewResource("product_releases").Labels("Release", "Releases").WithSlug("releases").WithIcon("archive").InGroup("Catalog").Order(12).Title("version").
			Fields(
				admin.RelationField("product_id", "entries", "title").Req().WithLabel("Product"),
				admin.RelationField("seller_id", "sellers", "display_name").Req().WithLabel("Store"),
				admin.NewField("version", admin.Text).Req(),
				admin.NewField("changelog", admin.Markdown).Full(),
				admin.SelectField("status", releaseStatus).Req().WithDefault("review"),
				admin.NewField("review_note", admin.Textarea).Full(),
			).
			List(admin.NewTable(
				admin.RelationColumn("product_id", "entries", "title").WithLabel("Product"),
				admin.TextColumn("version").Search(), admin.NumberColumn("size"),
				admin.BadgeColumn("status").WithTones("published", "success", "review", "info", "rejected", "danger", "yanked", "warning"),
				admin.DateColumn("created_at").Sort(),
			).WithFilters(admin.SelectFilter("status", releaseStatus))),
		admin.NewResource("media").WithIcon("image").InGroup("Catalog").Order(13).Title("original_name").ReadOnlyResource().WithoutTimestamps().
			Fields(admin.NewField("path", admin.Text), admin.NewField("original_name", admin.Text), admin.NewField("mime", admin.Text),
				admin.NewField("size", admin.Number), admin.NewField("owner_type", admin.Text), admin.NewField("owner_id", admin.Text)).
			List(admin.NewTable(admin.TextColumn("original_name").Search(), admin.TextColumn("mime"), admin.NumberColumn("size"),
				admin.TextColumn("owner_type"), admin.DateColumn("created_at").Sort())),
	}
}

func stores() []admin.Resource {
	return []admin.Resource{
		admin.NewResource("sellers").Labels("Store", "Stores").WithSlug("stores").WithIcon("store").InGroup("Stores").Order(20).Title("display_name").Public("/authors/{slug}").
			Fields(
				admin.NewField("display_name", admin.Text).Req(),
				admin.SlugField("slug", "display_name"),
				admin.SelectField("status", sellerStatus).Req().WithDefault("draft"),
				admin.NewField("is_operator", admin.Boolean),
				admin.NewField("headline", admin.Text).MaxLen(160),
				admin.NewField("bio", admin.Textarea).Full(),
				admin.NewField("website", admin.URL),
				admin.NewField("country", admin.Text),
				admin.NewField("legal_name", admin.Text),
				admin.SelectField("sale_model", saleModels),
				admin.NewField("commission_bps", admin.Number).AtLeast(0).AtMost(10000),
				admin.NewField("tax_profile", admin.JSON).WithHelp(`{"vat_payer": false}`).Full(),
				admin.NewField("legal_ids", admin.JSON).Full(),
				admin.NewField("contract_version", admin.Text),
			).
			List(admin.NewTable(admin.TextColumn("display_name").Sort().Search(), admin.TextColumn("slug").Search(),
				admin.BadgeColumn("status").WithTones("active", "success", "pending_review", "info", "suspended", "danger"),
				admin.DateColumn("created_at").Sort()).WithFilters(admin.SelectFilter("status", sellerStatus))),
		admin.NewResource("seller_members").Labels("Store member", "Store members").WithIcon("users").InGroup("Stores").Order(21).Title("role").
			Fields(admin.RelationField("seller_id", "sellers", "display_name").Req().WithLabel("Store"),
				admin.RelationField("user_id", "users", "email").Req().WithLabel("User"), admin.SelectField("role", memberRoles).Req().WithDefault("staff")).
			List(admin.NewTable(admin.RelationColumn("seller_id", "sellers", "display_name").WithLabel("Store"),
				admin.RelationColumn("user_id", "users", "email").WithLabel("User"), admin.BadgeColumn("role"))),
		admin.NewResource("partners").WithIcon("handshake").InGroup("Stores").Order(22).Title("code").
			Fields(admin.RelationField("user_id", "users", "email").Req().WithLabel("User"), admin.NewField("code", admin.Text).Req().MaxLen(32),
				admin.SelectField("status", partnerStatus).Req().WithDefault("active"), admin.NewField("rate_bps", admin.Number).AtLeast(0).AtMost(10000),
				admin.NewField("payout_method", admin.Text), admin.RelationField("parent_id", "partners", "code").WithLabel("Parent")).
			List(admin.NewTable(admin.TextColumn("code").Search(), admin.RelationColumn("user_id", "users", "email").WithLabel("User"),
				admin.NumberColumn("rate_bps"), admin.BadgeColumn("status"))),
		admin.NewResource("payouts").WithIcon("wallet").InGroup("Stores").Order(23).Title("period").
			Fields(admin.NewField("party_type", admin.Text).Req(), admin.RelationField("seller_id", "sellers", "display_name").WithLabel("Store"),
				admin.RelationField("partner_id", "partners", "code").WithLabel("Partner"), admin.NewField("amount_minor", admin.Money).WithLabel("Amount"),
				admin.NewField("currency", admin.Text).Req(), admin.SelectField("status", payoutStatus).Req(), admin.NewField("period", admin.Text),
				admin.NewField("reference", admin.Text), admin.NewField("note", admin.Textarea).Full()).
			List(admin.NewTable(admin.TextColumn("party_type"), admin.MoneyColumn("amount_minor").WithLabel("Amount"), admin.TextColumn("currency"),
				admin.BadgeColumn("status"), admin.DateColumn("created_at").Sort())),
	}
}

// readOnly is a money or journal table: listed and shown, never edited in the panel.
func readOnly(table, singular, plural, icon string, order int, title string, cols ...admin.Column) admin.Resource {
	fields := make([]admin.Field, 0, len(cols))
	for _, c := range cols {
		fields = append(fields, admin.NewField(c.Name, admin.Text))
	}
	return admin.NewResource(table).Labels(singular, plural).WithIcon(icon).InGroup("Sales").Order(order).Title(title).ReadOnlyResource().
		Fields(fields...).List(admin.NewTable(cols...).SortBy("created_at", true))
}

func sales() []admin.Resource {
	return []admin.Resource{
		admin.NewResource("orders").WithIcon("cart").InGroup("Sales").Order(30).Title("number").ReadOnlyResource().
			Fields(admin.NewField("number", admin.Text), admin.SelectField("status", orderStatus), admin.NewField("customer_email", admin.Email),
				admin.NewField("total_minor", admin.Money).WithLabel("Total"), admin.NewField("currency", admin.Text), admin.NewField("paid_at", admin.Text)).
			List(admin.NewTable(admin.TextColumn("number").Search(), admin.TextColumn("customer_email").Search(),
				admin.MoneyColumn("total_minor").WithLabel("Total").Sort(), admin.TextColumn("currency"),
				admin.BadgeColumn("status").WithTones("paid", "info", "fulfilled", "success", "cancelled", "danger", "refunded", "warning"),
				admin.DateColumn("created_at").Sort()).WithFilters(admin.SelectFilter("status", orderStatus)).SortBy("created_at", true)),
		readOnly("order_lines", "Order line", "Order lines", "list", 31, "title",
			admin.RelationColumn("order_id", "orders", "number").WithLabel("Order"), admin.TextColumn("title").Search(),
			admin.TextColumn("license_type"), admin.MoneyColumn("total_minor").WithLabel("Line"), admin.DateColumn("created_at").Sort()),
		readOnly("payments", "Payment", "Payments", "dollar", 32, "provider_payment_id",
			admin.RelationColumn("order_id", "orders", "number").WithLabel("Order"), admin.TextColumn("provider"), admin.TextColumn("provider_payment_id").Search(),
			admin.MoneyColumn("amount_minor").WithLabel("Amount"), admin.BadgeColumn("status"), admin.DateColumn("created_at").Sort()),
		readOnly("refunds", "Refund", "Refunds", "undo", 33, "idempotency_key",
			admin.RelationColumn("order_id", "orders", "number").WithLabel("Order"), admin.MoneyColumn("amount_minor").WithLabel("Amount"),
			admin.TextColumn("reason"), admin.BadgeColumn("status"), admin.DateColumn("created_at").Sort()),
		readOnly("entitlements", "Licence", "Licences", "key", 34, "code",
			admin.TextColumn("code").Search(), admin.RelationColumn("product_id", "entries", "title").WithLabel("Product"),
			admin.RelationColumn("customer_id", "users", "email").WithLabel("Customer"), admin.BadgeColumn("status"), admin.DateColumn("created_at").Sort()),
		readOnly("downloads", "Download", "Downloads", "download", 35, "id",
			admin.RelationColumn("entitlement_id", "entitlements", "code").WithLabel("Licence"), admin.DateColumn("at"), admin.DateColumn("created_at").Sort()),
		readOnly("ledger_entries", "Ledger entry", "Ledger", "book", 36, "txn_id",
			admin.TextColumn("txn_id").Search(), admin.TextColumn("account"), admin.MoneyColumn("amount_minor").WithLabel("Amount"),
			admin.TextColumn("currency"), admin.TextColumn("ref_type"), admin.DateColumn("created_at").Sort()),
		readOnly("tax_documents", "Tax document", "Tax documents", "receipt", 37, "number",
			admin.TextColumn("kind"), admin.TextColumn("number").Search(), admin.MoneyColumn("total_minor").WithLabel("Total"),
			admin.BadgeColumn("status"), admin.DateColumn("created_at").Sort()),
		readOnly("price_freezes", "Price freeze", "Price freezes", "snowflake", 38, "email",
			admin.TextColumn("email").Search(), admin.BadgeColumn("status"), admin.DateColumn("confirmed_at"), admin.DateColumn("created_at").Sort()),
		readOnly("mail_events", "Mail", "Mail journal", "mail", 39, "subject",
			admin.TextColumn("to").Search(), admin.TextColumn("topic"), admin.TextColumn("subject").Search(), admin.BadgeColumn("status"),
			admin.DateColumn("created_at").Sort()),
	}
}

func people() []admin.Resource {
	return []admin.Resource{
		admin.NewResource("users").Labels("Customer", "Customers").WithSlug("customers").WithIcon("user").InGroup("People").Order(40).Title("email").
			Fields(admin.NewField("email", admin.Email).Req().Uniq(), admin.NewField("name", admin.Text), admin.NewField("verified", admin.Boolean),
				admin.NewField("locale", admin.Text), admin.NewField("marketing_opt_in", admin.Boolean)).
			List(admin.NewTable(admin.TextColumn("email").Sort().Search(), admin.TextColumn("name").Search(), admin.BooleanColumn("verified"),
				admin.DateColumn("created_at").Sort()).SortBy("created_at", true)),
		admin.NewResource("user_roles").Labels("Role", "Roles").WithIcon("shield").InGroup("People").Order(41).Title("role").
			Fields(admin.RelationField("user_id", "users", "email").Req().WithLabel("User"), admin.SelectField("role", roleNames).Req(),
				admin.SelectField("status", roleStatus).Req().WithDefault("active"), admin.NewField("note", admin.Textarea)).
			List(admin.NewTable(admin.RelationColumn("user_id", "users", "email").WithLabel("User"), admin.BadgeColumn("role"), admin.BadgeColumn("status"))),
		admin.NewResource("role_applications").Labels("Application", "Applications").WithIcon("inbox").InGroup("People").Order(42).Title("store_name").
			Fields(admin.RelationField("user_id", "users", "email").Req().WithLabel("User"), admin.SelectField("role", appRoles).Req(),
				admin.SelectField("status", appStatus).Req().WithDefault("pending"), admin.NewField("store_name", admin.Text), admin.NewField("store_slug", admin.Text),
				admin.NewField("website", admin.URL), admin.NewField("message", admin.Textarea).Full(), admin.NewField("decision_note", admin.Textarea).Full()).
			List(admin.NewTable(admin.RelationColumn("user_id", "users", "email").WithLabel("User"), admin.BadgeColumn("role"),
				admin.BadgeColumn("status").WithTones("approved", "success", "pending", "info", "rejected", "danger"), admin.DateColumn("created_at").Sort()).
				WithFilters(admin.SelectFilter("status", appStatus))),
	}
}

func system() []admin.Resource {
	return []admin.Resource{
		admin.NewResource("storefronts").WithIcon("globe").InGroup("System").Order(90).Title("code").
			Fields(admin.NewField("code", admin.Text).Req().Uniq(), admin.SelectField("commerce_mode", commerceModes).Req().WithDefault("single_store"),
				admin.NewField("region", admin.Text).Req().WithDefault("ru"), admin.NewField("currency", admin.Text).Req().WithDefault("RUB"),
				admin.NewField("default_locale", admin.Text).Req().WithDefault("ru"), admin.SelectField("tax_display", taxDisplay).Req().WithDefault("inclusive"),
				admin.NewField("order_number_prefix", admin.Text), admin.NewField("brand", admin.JSON).Full(), admin.NewField("hosts", admin.JSON),
				admin.NewField("enabled_providers", admin.JSON), admin.NewField("locales", admin.JSON), admin.NewField("countries", admin.JSON),
				admin.NewField("modules", admin.JSON)).
			List(admin.NewTable(admin.TextColumn("code"), admin.TextColumn("commerce_mode"), admin.TextColumn("currency"), admin.TextColumn("region"))),
		admin.NewResource("ui_messages").Labels("UI message", "UI messages").WithIcon("languages").InGroup("System").Order(91).Title("key").
			Fields(admin.NewField("locale", admin.Text).Req(), admin.NewField("key", admin.Text).Req(), admin.NewField("value", admin.Textarea).Full()).
			List(admin.NewTable(admin.TextColumn("locale"), admin.TextColumn("key").Sort().Search(), admin.TextColumn("value").Search()).SortBy("key", false)),
		admin.NewResource("alerts").WithIcon("bell").InGroup("System").Order(92).Title("kind").
			Fields(admin.NewField("kind", admin.Text).Req(), admin.NewField("ref_type", admin.Text), admin.NewField("ref_id", admin.Text),
				admin.NewField("message", admin.Textarea).Full(), admin.NewField("resolved", admin.Boolean)).
			List(admin.NewTable(admin.TextColumn("kind"), admin.TextColumn("message").Search(), admin.BooleanColumn("resolved"), admin.DateColumn("created_at").Sort()).
				WithFilters(admin.BooleanFilter("resolved"))),
		readOnly("outbox", "Outbox job", "Outbox", "send", 93, "topic",
			admin.TextColumn("topic"), admin.TextColumn("idempotency_key").Search(), admin.BadgeColumn("status"), admin.NumberColumn("attempts"),
			admin.DateColumn("created_at").Sort()),
		readOnly("payment_events", "Payment event", "Payment events", "activity", 94, "event_id",
			admin.TextColumn("provider"), admin.TextColumn("event_id").Search(), admin.TextColumn("type"), admin.BadgeColumn("status"),
			admin.DateColumn("created_at").Sort()),
	}
}
