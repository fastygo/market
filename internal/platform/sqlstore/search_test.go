package sqlstore_test

import (
	"testing"

	"go.laravel.com/db"

	"github.com/fastygo/market/internal/catalog"
	"github.com/fastygo/market/internal/platform/sqlstore"
)

// Catalog search is case-insensitive for Cyrillic on both databases (SQLite: internal/platform/sqlitefold).
func TestSearchCyrillicCaseInsensitive(t *testing.T) {
	ctx := newCtx(t)
	if _, err := db.Exec(ctx, `UPDATE entries SET title = 'Нордическая Тема' WHERE kind = 'product' AND slug = 'nordic-theme'`); err != nil {
		t.Fatal(err)
	}
	c := &sqlstore.Catalog{}
	for _, q := range []string{"нордическая", "ТЕМА", "Нордическая тема"} {
		ps, err := c.Products(ctx, "RUB", catalog.Filter{Query: q})
		if err != nil {
			t.Fatal(err)
		}
		found := false
		for _, p := range ps {
			found = found || p.Slug == "nordic-theme"
		}
		if !found {
			t.Errorf("query %q: nordic-theme not found among %d", q, len(ps))
		}
	}
}
