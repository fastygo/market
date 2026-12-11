package sqlstore_test

import (
	"testing"

	"go.laravel.com/db"

	"github.com/fastygo/market/internal/catalog"
	"github.com/fastygo/market/internal/editorial"
	"github.com/fastygo/market/internal/platform/sqlstore"
)

// "Newest" puts items that were never published (published_at NULL, like the seeded placeholders and
// imported ones) after the published ones on SQLite and PostgreSQL alike (PostgreSQL sorts NULL first
// in DESC order unless told otherwise; PocketBase and SQLite sort it last).
func TestNewestSortsUnpublishedLast(t *testing.T) {
	ctx := newCtx(t)
	if _, err := db.Exec(ctx, `UPDATE entries SET published_at = NULL WHERE kind = 'product'`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, `UPDATE entries SET published_at = '2026-06-01T00:00:00.000Z' WHERE kind = 'product' AND slug = 'nordic-theme'`); err != nil {
		t.Fatal(err)
	}
	ps, err := (&sqlstore.Catalog{}).Products(ctx, "RUB", catalog.Filter{})
	if err != nil || len(ps) < 2 {
		t.Fatalf("products %d %v", len(ps), err)
	}
	if ps[0].Slug != "nordic-theme" {
		t.Fatalf("the published item comes first, got %s", ps[0].Slug)
	}
}

// The editor's page list is ordered by kind, then slug, as PocketBase listed it.
func TestPagesOrderedByKindThenSlug(t *testing.T) {
	ctx := newCtx(t)
	e := &sqlstore.Editorial{Locale: "en"}
	if _, err := db.Exec(ctx, `INSERT INTO users (id, email, name, token_key) VALUES ('ed9', 'ed9@example.com', 'Ed', 'k')`); err != nil {
		t.Fatal(err)
	}
	for _, p := range []editorial.Page{
		{Slug: "zeta", Title: "Zeta", Kind: "info", Status: "published"},
		{Slug: "alpha-law", Title: "Alpha law", Kind: "legal", Status: "published"},
		{Slug: "beta", Title: "Beta", Kind: "info", Status: "published"},
	} {
		if err := e.SavePage(ctx, p, "ed9"); err != nil {
			t.Fatal(err)
		}
	}
	all, err := e.Pages(ctx)
	if err != nil {
		t.Fatal(err)
	}
	pos := map[string]int{}
	for i, p := range all {
		pos[p.Slug] = i
	}
	if !(pos["beta"] < pos["zeta"] && pos["zeta"] < pos["alpha-law"]) {
		t.Fatalf("want info pages (beta, zeta) before legal (alpha-law): %v", pos)
	}
	for _, p := range all {
		if p.Kind == "legal" && pos[p.Slug] < pos["zeta"] {
			t.Fatalf("legal page %s before an info page", p.Slug)
		}
	}
}
