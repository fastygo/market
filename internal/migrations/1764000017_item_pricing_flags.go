package migrations

import (
	"github.com/pocketbase/pocketbase/core"
	m "github.com/pocketbase/pocketbase/migrations"
)

func init() {
	m.Register(upItemPricingFlags, downItemPricingFlags)
}

// upItemPricingFlags adds per-item pricing flags (ADR-0037, ADR-0038):
// affiliate_enabled (every existing item keeps the affiliate program),
// price_from (the price is shown as "from") and price_note (plain text
// under the price, max 200). Additive and idempotent.
func upItemPricingFlags(app core.App) error {
	products, err := app.FindCollectionByNameOrId("products")
	if err != nil {
		return err
	}
	addedAffiliate := false
	if products.Fields.GetByName("affiliate_enabled") == nil {
		products.Fields.Add(&core.BoolField{Name: "affiliate_enabled"})
		addedAffiliate = true
	}
	if products.Fields.GetByName("price_from") == nil {
		products.Fields.Add(&core.BoolField{Name: "price_from"})
	}
	if products.Fields.GetByName("price_note") == nil {
		products.Fields.Add(&core.TextField{Name: "price_note", Max: 200})
	}
	if err := app.Save(products); err != nil {
		return err
	}
	if addedAffiliate {
		if _, err := app.DB().NewQuery("UPDATE products SET affiliate_enabled = TRUE").Execute(); err != nil {
			return err
		}
	}
	return nil
}

func downItemPricingFlags(app core.App) error {
	products, err := app.FindCollectionByNameOrId("products")
	if err != nil {
		return err
	}
	for _, f := range []string{"affiliate_enabled", "price_from", "price_note"} {
		products.Fields.RemoveByName(f)
	}
	return app.Save(products)
}
