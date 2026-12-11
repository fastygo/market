//go:build !headless

package sqlstore_test

import (
	"testing"

	"go.laravel.com/db"

	"github.com/fastygo/market/internal/admin"
	"github.com/fastygo/market/internal/platform/sqlstore"
)

// A seller and an offer saved in the panel get their Codex entries row on save (admin.Revise,
// set by bootstrap); a deleted offer's row goes at the next sync.
func TestPanelSaveSyncsKinds(t *testing.T) {
	ctx := newCtx(t)
	if admin.Revise == nil {
		t.Fatal("bootstrap sets admin.Revise")
	}
	entry := func(id string) (title, status string, ok bool) {
		var row struct {
			Title  string `db:"title"`
			Status string `db:"status"`
		}
		if err := db.SelectOneInto(ctx, &row, `SELECT title, status FROM entries WHERE id = ?`, id); err != nil {
			return "", "", false
		}
		return row.Title, row.Status, true
	}
	sellers := admin.Source{Table: "sellers"}
	sid, err := sellers.Insert(ctx, admin.Record{"slug": "panel-store", "display_name": "Panel Store", "status": "active"}, true)
	if err != nil {
		t.Fatal(err)
	}
	if title, status, ok := entry(sid); !ok || title != "Panel Store" || status != "published" {
		t.Fatalf("seller entry after create: %q %q %v", title, status, ok)
	}
	if err := sellers.Update(ctx, sid, admin.Record{"display_name": "Renamed Store", "status": "blocked"}, true); err != nil {
		t.Fatal(err)
	}
	if title, status, _ := entry(sid); title != "Renamed Store" || status != "draft" {
		t.Fatalf("seller entry after update: %q %q", title, status)
	}
	var product string
	if err := db.SelectOneInto(ctx, &product, `SELECT id FROM entries WHERE kind = 'product' ORDER BY slug LIMIT 1`); err != nil {
		t.Fatal(err)
	}
	offers := admin.Source{Table: "offers"}
	oid, err := offers.Insert(ctx, admin.Record{"product_id": product, "seller_id": sid, "license_type": "panel", "price": 1000,
		"currency": "RUB", "tax_category": "standard", "active": 1}, true)
	if err != nil {
		t.Fatal(err)
	}
	if _, status, ok := entry(oid); !ok || status != "published" {
		t.Fatalf("offer entry after create: %q %v", status, ok)
	}
	if _, err := offers.Delete(ctx, []string{oid}); err != nil {
		t.Fatal(err)
	}
	if err := sqlstore.SyncKinds(ctx); err != nil {
		t.Fatal(err)
	}
	if _, _, ok := entry(oid); ok {
		t.Fatal("the deleted offer's entry stays")
	}
}
