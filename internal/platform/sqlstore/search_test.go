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
	if _, err := db.Exec(ctx, `UPDATE entries SET title = ? WHERE kind = 'product' AND slug = 'nordic-theme'`, "\u041d\u043e\u0440\u0434\u0438\u0447\u0435\u0441\u043a\u0430\u044f \u0422\u0435\u043c\u0430"); err != nil {
		t.Fatal(err)
	}
	c := &sqlstore.Catalog{}
	for _, q := range []string{"\u043d\u043e\u0440\u0434\u0438\u0447\u0435\u0441\u043a\u0430\u044f", "\u0422\u0415\u041c\u0410", "\u041d\u043e\u0440\u0434\u0438\u0447\u0435\u0441\u043a\u0430\u044f \u0442\u0435\u043c\u0430"} {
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
