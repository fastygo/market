package sqlstore_test

import (
	"context"
	"net/http"
	"testing"

	"go.laravel.com/db"

	"github.com/fastygo/market/internal/platform/sqlstore"
	"github.com/fastygo/market/tests"
)

// newCtx is the PocketBase pbtest.New of the SQL stores: a fresh migrated database (SQLite in
// memory, or TEST_DATABASE_URL) with the demo catalog on sale, and items created by tests on
// sale too (production items start in freeze_only, ADR-0037).
func newCtx(t *testing.T) context.Context {
	t.Helper()
	c := tests.New(t)
	ctx := c.Context()
	if err := sqlstore.SeedCatalog(ctx); err != nil {
		t.Fatal(err)
	}
	sqlstore.NewItemSaleMode = "on_sale"
	t.Cleanup(func() { sqlstore.NewItemSaleMode = "" })
	return ctx
}

// withDB runs requests of a test server on the test database (the request context of a bare
// httptest server has no application scope). Requests are serialised on the test transaction.
func withDB(ctx context.Context, h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h.ServeHTTP(w, r.WithContext(db.Concurrent(ctx)))
	})
}

// entitle gives a user an active license of a product through a minimal paid order (the order
// line is required by the schema: entitlements.order_line_id).
func entitle(t *testing.T, ctx context.Context, id, userID, sellerID, productID, code string) {
	t.Helper()
	var sf, offer string
	if err := db.SelectOneInto(ctx, &sf, `SELECT id FROM storefronts LIMIT 1`); err != nil {
		t.Fatal(err)
	}
	if err := db.SelectOneInto(ctx, &offer, `SELECT id FROM offers WHERE product_id = ? LIMIT 1`, productID); err != nil {
		t.Fatal(err)
	}
	stmts := []struct {
		q string
		a []any
	}{
		{`INSERT INTO orders (id, number, customer_id, status, currency, storefront_id, version) VALUES (?, ?, ?, 'paid', 'RUB', ?, 1)`,
			[]any{"o" + id, "T-" + id, userID, sf}},
		{`INSERT INTO order_lines (id, order_id, seller_id, product_id, offer_id, license_type, title, currency) VALUES (?, ?, ?, ?, ?, 'regular', 'x', 'RUB')`,
			[]any{"l" + id, "o" + id, sellerID, productID, offer}},
		{`INSERT INTO entitlements (id, customer_id, seller_id, order_id, order_line_id, product_id, offer_id, license_type, code, status, version)
			VALUES (?, ?, ?, ?, ?, ?, ?, 'regular', ?, 'active', 1)`, []any{id, userID, sellerID, "o" + id, "l" + id, productID, offer, code}},
	}
	for _, s := range stmts {
		if _, err := db.Exec(ctx, s.q, s.a...); err != nil {
			t.Fatal(err)
		}
	}
}
