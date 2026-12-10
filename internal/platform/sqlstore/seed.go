package sqlstore

import (
	"context"

	"github.com/fastygo/market/internal/codexmap"
	"github.com/fastygo/market/internal/content"
	"github.com/fastygo/market/internal/editorial"
)

// SeedCatalog adds the placeholder catalog of the PocketBase seed migrations (ADR-0016: no real
// legal, personal or contact data): the operator seller GoDudY (principal, VAT payer), three
// categories, six products with a published 1.0.0 release (placeholder storage key) and a
// regular RUB offer each (on sale, so the demo can be bought; PocketBase started them as
// freeze_only), and the fake card provider on the default storefront when it has no
// providers yet. It does nothing when a seller exists. SEED_DEMO=true runs it from db:seed;
// the tests use it as their fixture.
func SeedCatalog(ctx context.Context) error {
	n, err := count(ctx, "SELECT COUNT(*) FROM sellers", nil)
	if err != nil || n > 0 {
		return err
	}
	return runTx(ctx, "seed.catalog", func(ctx context.Context) error {
		seller, err := insert(ctx, "sellers", map[string]any{"slug": "godudy", "display_name": "GoDudY", "is_operator": true,
			"status": "draft", "sale_model": "principal", "legal_ids": "{}", "tax_profile": `{"vat_payer":true}`})
		if err != nil {
			return err
		}
		cats := map[string]string{}
		for _, c := range []struct {
			slug, title string
			pos         int
		}{{"themes", "Themes", 10}, {"plugins", "Plugins", 20}, {"templates", "Site templates", 30}} {
			id, err := insert(ctx, "terms", map[string]any{"taxonomy_id": "category", "locale": "", "name": c.title, "slug": c.slug, "position": c.pos})
			if err != nil {
				return err
			}
			cats[c.slug] = id
		}
		for _, p := range []struct {
			slug, title, excerpt, cat string
			price                     int64
		}{
			{"aurora-theme", "Aurora theme", "A fast block theme for stores and blogs.", "themes", 290000},
			{"nordic-theme", "Nordic theme", "A calm theme for portfolios.", "themes", 190000},
			{"seo-toolkit", "SEO toolkit", "Meta tags, sitemaps and schema in one plugin.", "plugins", 149000},
			{"forms-lite", "Forms lite", "Accessible forms without a page builder.", "plugins", 0},
			{"agency-site", "Agency site", "A ready agency site with case studies.", "templates", 490000},
			{"shop-starter", "Shop starter", "A digital shop template with catalog pages.", "templates", 390000},
		} {
			desc := p.excerpt + "\n\nPlaceholder description for the phase 0 skeleton."
			descHTML, err := content.Render(desc)
			if err != nil {
				return err
			}
			pr := newRec("products")
			pr.Load(map[string]any{"seller": seller, "slug": p.slug, "product_type": "plain", "category": cats[p.cat],
				"title": p.title, "excerpt": p.excerpt, "description": desc, "description_html": descHTML, "affiliate_enabled": true,
				"status": "published", "published_at": codexmap.Now(), "demo_url": "https://example.com/demo/" + p.slug,
				"sale_mode": "on_sale"})
			if err := save(ctx, pr); err != nil {
				return err
			}
			if _, err := insert(ctx, "product_releases", map[string]any{"product_id": pr.Id, "seller_id": seller, "version": "1.0.0",
				"status": "published", "storage_key": "placeholder/" + p.slug + "-1.0.0.zip", "released_at": "2026-11-24T00:00:00.000Z"}); err != nil {
				return err
			}
			if _, err := insert(ctx, "offers", map[string]any{"product_id": pr.Id, "seller_id": seller, "license_type": "regular",
				"price": p.price, "currency": "RUB", "tax_category": "standard", "support_months": 6, "active": true}); err != nil {
				return err
			}
		}
		if _, err := execN(ctx, `UPDATE storefronts SET enabled_providers = '{"card":"fake"}' WHERE code = 'default'
			AND (enabled_providers IS NULL OR enabled_providers = '{}' OR enabled_providers = '')`, nil); err != nil {
			return err
		}
		return SyncKinds(ctx)
	})
}

// seedPages are the placeholder pages of the PocketBase migration 1764000013 (ADR-0035): the
// editor replaces them in the cabinet; English only in the repo (ADR-0016).
var seedPages = []struct{ slug, title, kind string }{
	{"terms", "Terms of use", "legal"},
	{"privacy", "Privacy policy", "legal"},
	{"offer", "Public offer", "legal"},
	{"refund", "Refund policy", "legal"},
	{"licenses", "Licenses", "legal"},
	{"about", "About the market", "info"},
	{"help", "Help for buyers", "info"},
	{"sell", "Sell on the market", "info"},
	{"rules", "Publishing rules", "info"},
	{"contacts", "Contacts", "info"},
}

const seedPageBody = "This page is a draft. The editor replaces this text in the cabinet (Editor, Pages)."

// SeedPages adds the placeholder legal and info pages (published, version 1, updated_by seed)
// that are missing; pb:import replaces them with the PocketBase pages.
func SeedPages(ctx context.Context) error {
	e := &Editorial{}
	for _, p := range seedPages {
		n, err := count(ctx, `SELECT COUNT(*) FROM entries WHERE kind = 'page' AND slug = {:s}`, P{"s": p.slug})
		if err != nil {
			return err
		}
		if n > 0 {
			continue
		}
		if err := e.SavePage(ctx, editorial.Page{Slug: p.slug, Title: p.title, Body: seedPageBody, Kind: p.kind, Version: "1"}, "seed"); err != nil {
			return err
		}
	}
	return nil
}
