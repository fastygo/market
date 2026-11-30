package migrations

import (
	"github.com/pocketbase/pocketbase/core"
	m "github.com/pocketbase/pocketbase/migrations"
)

func init() {
	m.Register(upSaleModeFreeze, downSaleModeFreeze)
}

// SaleModes of a product (ADR-0037): freeze_only shows the intro price and
// the freeze form, on_sale enables Buy.
var SaleModes = []string{"freeze_only", "on_sale"}

// FreezeStatuses of price_freezes (ADR-0037).
var FreezeStatuses = []string{"pending", "active", "used", "canceled"}

// IntroUntilDefault is the switch to the regular price written for
// existing products: 2027-01-01 00:00 Europe/Moscow.
const IntroUntilDefault = "2026-12-31 21:00:00.000Z"

var freezeCollections = []string{"price_freeze_items", "price_freezes"}

// upSaleModeFreeze is additive (ADR-0037): products get sale_mode (every
// existing product starts as freeze_only) and intro_until; offers get
// regular_price_minor (0: no change at the switch); order_items get the
// freeze id used for the line; price_freezes and price_freeze_items hold
// the freezes. Idempotent.
func upSaleModeFreeze(app core.App) error {
	products, err := app.FindCollectionByNameOrId("products")
	if err != nil {
		return err
	}
	if products.Fields.GetByName("sale_mode") == nil {
		products.Fields.Add(sel("sale_mode", false, SaleModes...))
	}
	if products.Fields.GetByName("intro_until") == nil {
		products.Fields.Add(&core.DateField{Name: "intro_until"})
	}
	if err := app.Save(products); err != nil {
		return err
	}
	if _, err := app.DB().NewQuery("UPDATE products SET sale_mode = 'freeze_only' WHERE sale_mode = ''").Execute(); err != nil {
		return err
	}
	if _, err := app.DB().NewQuery("UPDATE products SET intro_until = '" + IntroUntilDefault + "' WHERE intro_until = ''").Execute(); err != nil {
		return err
	}
	offers, err := app.FindCollectionByNameOrId("offers")
	if err != nil {
		return err
	}
	if offers.Fields.GetByName("regular_price_minor") == nil {
		offers.Fields.Add(&core.NumberField{Name: "regular_price_minor", OnlyInt: true, Min: ptr(0)})
		if err := app.Save(offers); err != nil {
			return err
		}
	}
	items, err := app.FindCollectionByNameOrId("order_items")
	if err != nil {
		return err
	}
	if items.Fields.GetByName("freeze_id") == nil {
		items.Fields.Add(text("freeze_id", false))
		if err := app.Save(items); err != nil {
			return err
		}
	}
	users, err := app.FindCollectionByNameOrId("users")
	if err != nil {
		return err
	}
	if _, err := app.FindCollectionByNameOrId("price_freezes"); err != nil {
		c := core.NewBaseCollection("price_freezes")
		c.Fields.Add(text("email", true), rel("user", users, false), sel("status", true, FreezeStatuses...),
			text("token_hash", false), date("token_expires"), date("confirmed_at"), date("used_at"), text("used_order", false),
			date("canceled_at"), text("decided_by", false), text("note", false),
			&core.BoolField{Name: "marketing_consent"}, date("consent_at"), text("ip_hash", false))
		timestamps(c)
		c.AddIndex("idx_price_freezes_active_email", true, "email", "status = 'active'")
		c.AddIndex("idx_price_freezes_email", false, "email", "")
		c.AddIndex("idx_price_freezes_token", false, "token_hash", "")
		c.AddIndex("idx_price_freezes_status", false, "status, token_expires", "")
		if err := app.Save(c); err != nil {
			return err
		}
	}
	if _, err := app.FindCollectionByNameOrId("price_freeze_items"); err != nil {
		fr, err := app.FindCollectionByNameOrId("price_freezes")
		if err != nil {
			return err
		}
		c := core.NewBaseCollection("price_freeze_items")
		c.Fields.Add(&core.RelationField{Name: "freeze", CollectionId: fr.Id, MaxSelect: 1, Required: true, CascadeDelete: true},
			rel("product", products, true), rel("offer", offers, false), text("license_type", true),
			&core.NumberField{Name: "price_minor", OnlyInt: true, Min: ptr(0)}, text("currency", true))
		timestamps(c)
		c.AddIndex("idx_price_freeze_items_freeze", false, "freeze", "")
		c.AddIndex("idx_price_freeze_items_product", false, "product", "")
		if err := app.Save(c); err != nil {
			return err
		}
	}
	return nil
}

// downSaleModeFreeze removes what upSaleModeFreeze added.
func downSaleModeFreeze(app core.App) error {
	for _, name := range freezeCollections {
		if c, err := app.FindCollectionByNameOrId(name); err == nil {
			if err := app.Delete(c); err != nil {
				return err
			}
		}
	}
	for coll, fields := range map[string][]string{
		"products":    {"sale_mode", "intro_until"},
		"offers":      {"regular_price_minor"},
		"order_items": {"freeze_id"},
	} {
		c, err := app.FindCollectionByNameOrId(coll)
		if err != nil {
			return err
		}
		for _, f := range fields {
			c.Fields.RemoveByName(f)
		}
		if err := app.Save(c); err != nil {
			return err
		}
	}
	return nil
}
