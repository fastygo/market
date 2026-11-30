package migrations_test

import (
	"fmt"
	"github.com/fastygo/market/internal/migrations"
	"testing"

	"github.com/pocketbase/dbx"
	"github.com/pocketbase/pocketbase/core"

	"github.com/fastygo/market/internal/platform/pb/pbtest"
)

func brandOf(t *testing.T, app core.App, code string) map[string]any {
	t.Helper()
	sf, err := app.FindFirstRecordByData("storefronts", "code", code)
	if err != nil {
		t.Fatal(err)
	}
	b := map[string]any{}
	if err := sf.UnmarshalJSONField("brand", &b); err != nil {
		t.Fatal(err)
	}
	return b
}

func setBrand(t *testing.T, app core.App, code string, b map[string]any) {
	t.Helper()
	sf, err := app.FindFirstRecordByData("storefronts", "code", code)
	if err != nil {
		t.Fatal(err)
	}
	sf.Set("brand", b)
	if err := app.Save(sf); err != nil {
		t.Fatal(err)
	}
}

// rerun forgets the applied data migrations from file prefix on and runs
// all pending migrations again, as an upgrade of an older database does.
func rerun(t *testing.T, app core.App, files ...string) {
	t.Helper()
	for _, f := range files {
		if _, err := app.DB().NewQuery("DELETE FROM _migrations WHERE file = {:f}").Bind(dbx.Params{"f": f}).Execute(); err != nil {
			t.Fatal(err)
		}
	}
	if err := app.RunAllMigrations(); err != nil {
		t.Fatal(err)
	}
}

func TestFreshDatabaseHasStoreeeBrand(t *testing.T) {
	app := pbtest.New(t)
	b := brandOf(t, app, "default")
	if b["name"] != "StorEEE Market" || b["skin"] != "storeee" || b["short_name"] != "StorEEE" ||
		b["tagline"] != "Easy to find, Easy to learn, Easy to Sell" {
		t.Fatalf("brand %v", b)
	}
}

// An existing database (production) still has the GoDudY seed brand and
// operator keys the seed never had; the upgrade changes name and skin,
// adds short name and tagline, and keeps every other key.
func TestUpgradeFromGoDudYBrand(t *testing.T) {
	app := pbtest.New(t)
	setBrand(t, app, "default", map[string]any{"name": "GoDudY", "skin": "godudy", "logo": "/static/logo.svg"})
	rerun(t, app, "1764000006_storeee_brand.go")
	b := brandOf(t, app, "default")
	if b["name"] != "StorEEE Market" || b["skin"] != "storeee" || b["logo"] != "/static/logo.svg" ||
		b["tagline"] != "Easy to find, Easy to learn, Easy to Sell" {
		t.Fatalf("brand %v", b)
	}
	// idempotent: a second run changes nothing
	rerun(t, app, "1764000006_storeee_brand.go")
	if b2 := brandOf(t, app, "default"); len(b2) != len(b) || b2["name"] != b["name"] {
		t.Fatalf("second run changed the brand: %v", b2)
	}
}

func TestUpgradeKeepsEditedBrand(t *testing.T) {
	app := pbtest.New(t)
	edited := map[string]any{"name": "Other Market", "skin": "godudy", "tagline": "Own tagline"}
	setBrand(t, app, "default", edited)
	rerun(t, app, "1764000006_storeee_brand.go")
	b := brandOf(t, app, "default")
	if b["name"] != "Other Market" || b["skin"] != "godudy" || b["tagline"] != "Own tagline" {
		t.Fatalf("operator brand overwritten: %v", b)
	}
}

// downgradeSellers puts the sellers schema and GoDudY back to the state
// before 1764000007 (production on 2026-11-25): no profile fields, the
// old status list, GoDudY `draft`, plus one product with a dangling seller.
func downgradeSellers(t *testing.T, app core.App, status string) {
	t.Helper()
	col, err := app.FindCollectionByNameOrId("sellers")
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{"headline", "bio", "avatar", "website", "joined_at"} {
		col.Fields.RemoveByName(f)
	}
	col.Fields.GetByName("status").(*core.SelectField).Values = []string{"draft", "pending_review", "active", "suspended"}
	if err := app.Save(col); err != nil {
		t.Fatal(err)
	}
	s, err := app.FindFirstRecordByData("sellers", "slug", "godudy")
	if err != nil {
		t.Fatal(err)
	}
	s.Set("status", status)
	if err := app.Save(s); err != nil {
		t.Fatal(err)
	}
	if _, err := app.DB().NewQuery("UPDATE products SET seller = 'gone' WHERE slug = 'forms-lite'").Execute(); err != nil {
		t.Fatal(err)
	}
}

func TestFreshDatabaseHasGoDudYSeller(t *testing.T) {
	app := pbtest.New(t)
	s, err := app.FindFirstRecordByData("sellers", "slug", "godudy")
	if err != nil {
		t.Fatal(err)
	}
	if s.GetString("status") != "active" || s.GetString("display_name") != "GoDudY" || s.GetString("headline") == "" ||
		s.GetString("bio") == "" || s.GetDateTime("joined_at").IsZero() {
		t.Fatalf("seller %v", s.FieldsData())
	}
	// ADR-0016: no legal or KYC data in seeds
	if s.GetString("legal_name") != "" || s.GetString("legal_ids") != "{}" && s.GetString("legal_ids") != "" {
		t.Fatalf("legal data in seed: %q %q", s.GetString("legal_name"), s.GetString("legal_ids"))
	}
	n := 0
	if err := app.DB().NewQuery("SELECT COUNT(*) FROM products WHERE seller != {:s}").Bind(dbx.Params{"s": s.Id}).Row(&n); err != nil || n != 0 {
		t.Fatalf("products not linked to GoDudY: %d %v", n, err)
	}
}

func TestUpgradeSellerProfiles(t *testing.T) {
	app := pbtest.New(t)
	downgradeSellers(t, app, "draft")
	rerun(t, app, "1764000007_seller_profiles.go")
	s, err := app.FindFirstRecordByData("sellers", "slug", "godudy")
	if err != nil {
		t.Fatal(err)
	}
	if s.GetString("status") != "active" || s.GetString("headline") == "" || s.GetDateTime("joined_at").IsZero() {
		t.Fatalf("seller %v", s.FieldsData())
	}
	p, err := app.FindFirstRecordByData("products", "slug", "forms-lite")
	if err != nil || p.GetString("seller") != s.Id {
		t.Fatalf("dangling product not linked: %v %v", p, err)
	}
	// operator edits survive a second run
	s.Set("headline", "Edited")
	if err := app.Save(s); err != nil {
		t.Fatal(err)
	}
	rerun(t, app, "1764000007_seller_profiles.go")
	s, _ = app.FindFirstRecordByData("sellers", "slug", "godudy")
	if s.GetString("headline") != "Edited" || s.GetString("status") != "active" {
		t.Fatalf("second run changed the seller: %v", s.FieldsData())
	}
	col, _ := app.FindCollectionByNameOrId("sellers")
	vals := col.Fields.GetByName("status").(*core.SelectField).Values
	if len(vals) != 7 {
		t.Fatalf("status values %v", vals)
	}
}

func TestUpgradeKeepsSuspendedSeller(t *testing.T) {
	app := pbtest.New(t)
	downgradeSellers(t, app, "suspended")
	rerun(t, app, "1764000007_seller_profiles.go")
	s, _ := app.FindFirstRecordByData("sellers", "slug", "godudy")
	if s.GetString("status") != "suspended" {
		t.Fatalf("status %q", s.GetString("status"))
	}
}

func TestUsersAPILock(t *testing.T) {
	app := pbtest.New(t)
	users, err := app.FindCollectionByNameOrId("users")
	if err != nil {
		t.Fatal(err)
	}
	if users.CreateRule != nil {
		t.Fatalf("CreateRule = %v, want nil (server-only create)", *users.CreateRule)
	}
	if users.PasswordAuth.Enabled {
		t.Fatal("PasswordAuth should be disabled for the public API")
	}
	if users.OTP.Enabled || users.OAuth2.Enabled {
		t.Fatal("OTP and OAuth2 should stay disabled")
	}
}

func TestUsersAPILockUpgrade(t *testing.T) {
	app := pbtest.New(t)
	users, err := app.FindCollectionByNameOrId("users")
	if err != nil {
		t.Fatal(err)
	}
	empty := ""
	users.CreateRule = &empty
	users.PasswordAuth.Enabled = true
	if err := app.Save(users); err != nil {
		t.Fatal(err)
	}
	rerun(t, app, "1764000011_users_api_lock.go")
	users, err = app.FindCollectionByNameOrId("users")
	if err != nil {
		t.Fatal(err)
	}
	if users.CreateRule != nil || users.PasswordAuth.Enabled {
		t.Fatal("upgrade did not lock the users API")
	}
}

func TestPaymentAttemptFields(t *testing.T) {
	app := pbtest.New(t)
	col, err := app.FindCollectionByNameOrId("payments")
	if err != nil {
		t.Fatal(err)
	}
	if col.Fields.GetByName("attempt") == nil || col.Fields.GetByName("legal_entity") == nil {
		t.Fatal("payments must have attempt and legal_entity (ADR-0033)")
	}
	col.Fields.RemoveByName("attempt")
	col.Fields.RemoveByName("legal_entity")
	col.RemoveIndex("idx_payments_order_attempt")
	if err := app.Save(col); err != nil {
		t.Fatal(err)
	}
	rerun(t, app, "1764000012_payment_attempts.go")
	col, err = app.FindCollectionByNameOrId("payments")
	if err != nil {
		t.Fatal(err)
	}
	if col.Fields.GetByName("attempt") == nil || col.Fields.GetByName("legal_entity") == nil {
		t.Fatal("upgrade did not restore attempt fields")
	}
}

// ADR-0035: the roles and content migration is expand-only, server-only
// (nil API rules) and safe to run again on a database that has it.
func TestRolesContentMigration(t *testing.T) {
	app := pbtest.New(t)
	rerun(t, app, "1764000013_roles_content.go")
	for _, name := range []string{"user_roles", "role_applications", "partners", "referral_clicks", "payouts",
		"articles", "pages", "collections", "reviews", "ui_messages"} {
		c, err := app.FindCollectionByNameOrId(name)
		if err != nil {
			t.Fatal(err)
		}
		if c.ListRule != nil || c.ViewRule != nil || c.CreateRule != nil || c.UpdateRule != nil || c.DeleteRule != nil {
			t.Fatalf("%s has API rules", name)
		}
	}
	n := 0
	if err := app.DB().NewQuery("SELECT COUNT(*) FROM pages WHERE slug IN ('terms','privacy','offer','refund')").Row(&n); err != nil || n != 4 {
		t.Fatalf("legal pages %d %v", n, err)
	}
	orders, _ := app.FindCollectionByNameOrId("orders")
	products, _ := app.FindCollectionByNameOrId("products")
	if orders.Fields.GetByName("referral") == nil || products.Fields.GetByName("review_note") == nil {
		t.Fatal("expand fields missing")
	}
}

// Existing items start in freeze_only with the default intro deadline
// (ADR-0037); the migration is idempotent.
func TestSaleModeFreezeMigration(t *testing.T) {
	app := pbtest.New(t)
	if _, err := app.DB().NewQuery("UPDATE products SET sale_mode = '', intro_until = ''").Execute(); err != nil {
		t.Fatal(err)
	}
	rerun(t, app, "1764000015_sale_mode_freeze.go")
	var rows []struct {
		Mode  string `db:"sale_mode"`
		Until string `db:"intro_until"`
	}
	if err := app.DB().NewQuery("SELECT sale_mode, intro_until FROM products").All(&rows); err != nil || len(rows) == 0 {
		t.Fatal(err, len(rows))
	}
	for _, r := range rows {
		if r.Mode != "freeze_only" || r.Until != "2026-12-31 21:00:00.000Z" {
			t.Fatalf("row %+v", r)
		}
	}
	for _, c := range []string{"price_freezes", "price_freeze_items"} {
		if _, err := app.FindCollectionByNameOrId(c); err != nil {
			t.Fatal(c, err)
		}
	}
}

func TestChiefEditorRoleMigration(t *testing.T) {
	app := pbtest.New(t)
	rerun(t, app, "1764000016_chief_editor_role.go")
	c, err := app.FindCollectionByNameOrId("user_roles")
	if err != nil {
		t.Fatal(err)
	}
	f := c.Fields.GetByName("role").(*core.SelectField)
	n := 0
	for _, v := range f.Values {
		if v == "chief_editor" {
			n++
		}
	}
	if n != 1 {
		t.Fatalf("values %v", f.Values)
	}
}

func TestItemPricingFlagsAndPartnerRateMigrations(t *testing.T) {
	app := pbtest.New(t)
	products, _ := app.FindCollectionByNameOrId("products")
	for _, f := range []string{"affiliate_enabled", "price_from", "price_note"} {
		products.Fields.RemoveByName(f)
	}
	if err := app.Save(products); err != nil {
		t.Fatal(err)
	}
	rerun(t, app, "1764000017_item_pricing_flags.go")
	n := -1
	if err := app.DB().NewQuery("SELECT COUNT(*) FROM products WHERE affiliate_enabled = FALSE").Row(&n); err != nil || n != 0 {
		t.Fatalf("affiliate default: %v %d", err, n)
	}
	users, _ := app.FindCollectionByNameOrId("users")
	partners, _ := app.FindCollectionByNameOrId("partners")
	for i, rate := range []int{1000, 4000} {
		u := core.NewRecord(users)
		u.SetEmail(fmt.Sprintf("p%d@example.com", i))
		u.SetPassword("test-password-123")
		if err := app.Save(u); err != nil {
			t.Fatal(err)
		}
		p := core.NewRecord(partners)
		p.Load(map[string]any{"user": u.Id, "code": fmt.Sprintf("code%d", i), "status": "active", "rate_bps": rate})
		if err := app.Save(p); err != nil {
			t.Fatal(err)
		}
	}
	rerun(t, app, "1764000018_partner_rate_30.go")
	var rates []struct {
		Rate int `db:"rate_bps"`
	}
	if err := app.DB().NewQuery("SELECT rate_bps FROM partners ORDER BY code").All(&rates); err != nil || len(rates) != 2 ||
		rates[0].Rate != 3000 || rates[1].Rate != 4000 {
		t.Fatalf("rates %+v %v", rates, err)
	}
}

func TestPriceNoteDefaultMigration(t *testing.T) {
	app := pbtest.New(t)
	if _, err := app.DB().NewQuery("UPDATE products SET price_from = TRUE, price_note = '' WHERE slug = 'aurora-theme'").Execute(); err != nil {
		t.Fatal(err)
	}
	if _, err := app.DB().NewQuery("UPDATE products SET price_from = TRUE, price_note = 'custom' WHERE slug = 'nordic-theme'").Execute(); err != nil {
		t.Fatal(err)
	}
	rerun(t, app, "1764000019_price_note_default.go")
	var rows []struct {
		Slug string `db:"slug"`
		Note string `db:"price_note"`
	}
	if err := app.DB().NewQuery("SELECT slug, price_note FROM products WHERE price_from = TRUE ORDER BY slug").All(&rows); err != nil {
		t.Fatal(err)
	}
	for _, r := range rows {
		want := migrations.DefaultPriceNoteRU
		if r.Slug == "nordic-theme" {
			want = "custom"
		}
		if r.Note != want {
			t.Fatalf("%s: %q", r.Slug, r.Note)
		}
	}
	if len(rows) == 0 {
		t.Fatal("no rows")
	}
}
