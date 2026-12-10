package sqlstore

import (
	"context"

	"go.laravel.com/db"

	"github.com/fastygo/market/internal/codexmap"
)

// SyncKinds keeps the Codex view of the catalog whole (ADR-0040, codex commerce.manifest.json):
// every seller and every offer is also an entries row of kind seller / offer with the same id, so
// product_id, offer_id and seller_id in orders, lines and entitlements are entry ids. The typed
// columns stay in sellers and offers (the manifest fields); the entries row carries the Codex
// envelope (kind, slug, title, status). It inserts missing rows and refreshes title and status;
// it is idempotent and runs after pb:import and when the storefront starts.
func SyncKinds(ctx context.Context) error {
	now := codexmap.Now()
	stmts := []struct {
		q    string
		args []any
	}{
		{`INSERT INTO entries (id, locale, kind, status, visibility, slug, title, content, content_html, excerpt,
			template, position, pinned, format, review_state, review_note, updated_by, version, published_at, created_at, updated_at)
		SELECT s.id, 'und', 'seller', CASE WHEN s.status = 'active' THEN 'published' ELSE 'draft' END, 'public',
			s.slug, s.display_name, s.bio, '', s.headline, '', 0, 0, 'markdown', '', '', '', 1, s.created_at, s.created_at, CAST(? AS TEXT)
		FROM sellers s WHERE NOT EXISTS (SELECT 1 FROM entries e WHERE e.id = s.id)`, []any{now}},
		{`INSERT INTO entries (id, locale, kind, status, visibility, slug, title, content, content_html, excerpt,
			seller_id, parent_id, template, position, pinned, format, review_state, review_note, updated_by, version,
			published_at, created_at, updated_at)
		SELECT o.id, p.locale, 'offer', CASE WHEN o.active = 1 THEN 'published' ELSE 'draft' END, 'public',
			p.slug || '-' || o.license_type || '-' || LOWER(o.currency), p.title || ' (' || o.license_type || ')', '', '', '',
			o.seller_id, o.product_id, '', 0, 0, 'markdown', '', '', '', 1, o.created_at, o.created_at, CAST(? AS TEXT)
		FROM offers o JOIN entries p ON p.id = o.product_id WHERE NOT EXISTS (SELECT 1 FROM entries e WHERE e.id = o.id)`, []any{now}},
		{`UPDATE entries SET title = (SELECT s.display_name FROM sellers s WHERE s.id = entries.id),
			status = (SELECT CASE WHEN s.status = 'active' THEN 'published' ELSE 'draft' END FROM sellers s WHERE s.id = entries.id)
		WHERE kind = 'seller' AND EXISTS (SELECT 1 FROM sellers s WHERE s.id = entries.id)`, nil},
		{`UPDATE entries SET status = (SELECT CASE WHEN o.active = 1 THEN 'published' ELSE 'draft' END FROM offers o WHERE o.id = entries.id)
		WHERE kind = 'offer' AND EXISTS (SELECT 1 FROM offers o WHERE o.id = entries.id)`, nil},
		// a seller or offer deleted in the panel leaves its entries row behind (the panel hook runs
		// before the delete, which may still be refused); drop it here
		{`DELETE FROM entries WHERE kind = 'seller' AND NOT EXISTS (SELECT 1 FROM sellers s WHERE s.id = entries.id)`, nil},
		{`DELETE FROM entries WHERE kind = 'offer' AND NOT EXISTS (SELECT 1 FROM offers o WHERE o.id = entries.id)`, nil},
		{`UPDATE entitlements SET order_id = (SELECT l.order_id FROM order_lines l WHERE l.id = entitlements.order_line_id)
		WHERE order_id IS NULL`, nil},
		{`UPDATE entitlements SET offer_id = (SELECT l.offer_id FROM order_lines l WHERE l.id = entitlements.order_line_id)
		WHERE offer_id IS NULL`, nil},
	}
	for _, s := range stmts {
		if _, err := db.Exec(ctx, s.q, s.args...); err != nil {
			return err
		}
	}
	return nil
}

// SyncKindsOnSave is the panel's save hook (admin.Revise): a seller or offer created or changed
// in /admin gets its entries row at once, not at the next start. Other tables are left alone.
func SyncKindsOnSave(ctx context.Context, table string, _ []string, op string) error {
	if table != "sellers" && table != "offers" {
		return nil
	}
	if op == "delete" {
		return nil // the row still exists; the next sync drops the orphan
	}
	return SyncKinds(ctx)
}
