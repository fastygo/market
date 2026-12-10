package pbimport_test

import (
	"context"
	"database/sql"
	"path/filepath"
	"strings"
	"testing"

	"go.laravel.com/db"

	"github.com/fastygo/market/internal/pbimport"
	"github.com/fastygo/market/tests"
)

// fixture writes a minimal PocketBase data.db: the collections table and a few collections with
// only the fields the import reads (a missing column reads as empty).
func fixture(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	src, err := sql.Open("sqlite", filepath.Join(dir, "data.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer src.Close()
	for _, q := range []string{
		`CREATE TABLE _collections (id TEXT PRIMARY KEY, name TEXT)`,
		`INSERT INTO _collections VALUES ('c0', '_superusers'), ('c1', 'users'), ('c2', 'sellers'), ('c3', 'products'), ('c4', 'pages'), ('c5', 'offers')`,
		`CREATE TABLE _superusers (id TEXT, email TEXT, password TEXT, created TEXT, updated TEXT)`,
		`INSERT INTO _superusers VALUES ('su1', 'root@example.com', '$2a$10$abcdefghijklmnopqrstuuOJSqvXwqzW8s8xJt2b6Pz4XzQx0X5iK', '2026-01-02 03:04:05.000Z', '2026-01-02 03:04:05.000Z')`,
		`CREATE TABLE users (id TEXT, email TEXT, name TEXT, verified BOOLEAN, password TEXT, tokenKey TEXT, created TEXT, updated TEXT)`,
		`INSERT INTO users VALUES ('u1', 'buyer@example.com', 'Покупатель', 1, '', 'tk1', '2026-01-02 03:04:05.000Z', '2026-01-03 03:04:05.000Z')`,
		`CREATE TABLE sellers (id TEXT, slug TEXT, display_name TEXT, status TEXT, is_operator BOOLEAN, commission_bps NUMERIC, created TEXT, updated TEXT)`,
		`INSERT INTO sellers VALUES ('s1', 'studio', 'Студия', 'active', 0, 1500.0, '2026-01-02 03:04:05.000Z', '2026-01-02 03:04:05.000Z')`,
		`CREATE TABLE products (id TEXT, slug TEXT, title TEXT, status TEXT, seller TEXT, description TEXT, excerpt TEXT, attributes JSON, rating_avg NUMERIC, created TEXT, updated TEXT)`,
		`INSERT INTO products VALUES
			('p1', 'theme', 'Тема', 'published', 's1', 'Описание', 'Кратко', '{"stack":"go"}', 4.5, '2026-01-02 03:04:05.000Z', '2026-01-02 03:04:05.000Z'),
			('p2', 'draft-theme', 'Черновик', 'in_review', 's1', '', '', 'null', 0, '2026-01-02 03:04:05.000Z', '2026-01-02 03:04:05.000Z'),
			('p3', 'orphan', 'Без продавца', 'published', 'missing', '', '', '', 0, '2026-01-02 03:04:05.000Z', '2026-01-02 03:04:05.000Z')`,
		`CREATE TABLE offers (id TEXT, product TEXT, seller TEXT, license_type TEXT, price NUMERIC, currency TEXT, active BOOLEAN, created TEXT, updated TEXT)`,
		`INSERT INTO offers VALUES ('o1', 'p1', 's1', 'regular', 290000, 'RUB', 1, '2026-01-02 03:04:05.000Z', '2026-01-02 03:04:05.000Z'),
			('o3', 'p3', 's1', 'regular', 100, 'RUB', 1, '2026-01-02 03:04:05.000Z', '2026-01-02 03:04:05.000Z')`,
		`CREATE TABLE pages (id TEXT, slug TEXT, title TEXT, status TEXT, body TEXT, kind TEXT, version TEXT, updated_by TEXT, created TEXT, updated TEXT)`,
		`INSERT INTO pages VALUES ('pg1', 'terms', 'Условия', 'published', '# Условия', 'legal', '2', 'admin', '2026-01-02 03:04:05.000Z', '2026-01-04 03:04:05.000Z')`,
	} {
		if _, err := src.Exec(q); err != nil {
			t.Fatalf("%s: %v", q[:40], err)
		}
	}
	return dir
}

func count(t *testing.T, ctx context.Context, q string, args ...any) int {
	t.Helper()
	var n int
	if err := db.SelectOneInto(ctx, &n, q, args...); err != nil {
		t.Fatalf("%s: %v", q, err)
	}
	return n
}

func TestImport(t *testing.T) {
	ctx := tests.New(t).Context()
	var log strings.Builder
	rep, err := pbimport.Run(ctx, pbimport.Options{PBDir: fixture(t), DataDir: t.TempDir(), Locale: "ru", Log: &log})
	if err != nil {
		t.Fatalf("%v\n%s", err, log.String())
	}
	if rep.Rows["users"] != 1 || rep.Rows["sellers"] != 1 || rep.Rows["admin_users"] != 1 {
		t.Fatalf("rows %v", rep.Rows)
	}
	// the product without a seller is skipped, so is its offer (a required relation)
	if rep.Skipped["entries"] != 1 || rep.Skipped["offers"] != 1 || rep.Rows["offers"] != 1 {
		t.Fatalf("skipped %v rows %v\n%s", rep.Skipped, rep.Rows, log.String())
	}
	// statuses map onto Codex (in_review -> pending + review_state), times onto stamps
	var p struct {
		Status  string `db:"status"`
		Review  string `db:"review_state"`
		Locale  string `db:"locale"`
		Created string `db:"created_at"`
	}
	if err := db.SelectOneInto(ctx, &p, `SELECT status, review_state, locale, created_at FROM entries WHERE id = 'p2'`); err != nil {
		t.Fatal(err)
	}
	if p.Status != "pending" || p.Review != "in_review" || p.Locale != "ru" || p.Created != "2026-01-02T03:04:05.000Z" {
		t.Fatalf("p2 %+v", p)
	}
	if n := count(t, ctx, `SELECT COUNT(*) FROM product_details WHERE entry_id = 'p1' AND attributes = '{"stack":"go"}' AND rating_avg = 4.5`); n != 1 {
		t.Fatal("product details of p1")
	}
	if n := count(t, ctx, `SELECT COUNT(*) FROM product_details WHERE entry_id = 'p2' AND attributes IS NULL`); n != 1 {
		t.Fatal("a null JSON field is NULL")
	}
	// the seeded placeholder pages give way to PocketBase's; sellers and offers get entries rows
	if n := count(t, ctx, `SELECT COUNT(*) FROM entries WHERE kind = 'page'`); n != 1 {
		t.Fatalf("pages: %d", n)
	}
	if n := count(t, ctx, `SELECT COUNT(*) FROM entries WHERE kind = 'page' AND metadata LIKE '%"page_kind":"legal"%' AND published_at IS NOT NULL`); n != 1 {
		t.Fatal("page metadata and published_at")
	}
	if n := count(t, ctx, `SELECT COUNT(*) FROM entries WHERE (kind = 'seller' AND id = 's1' AND title = 'Студия') OR (kind = 'offer' AND id = 'o1')`); n != 2 {
		t.Fatalf("seller/offer entries: %d", n)
	}
	if n := count(t, ctx, `SELECT COUNT(*) FROM sellers WHERE id = 's1' AND commission_bps = 1500`); n != 1 {
		t.Fatal("a PocketBase number reads as an integer")
	}
	// a second import refuses the now non-empty database
	if _, err := pbimport.Run(ctx, pbimport.Options{PBDir: fixture(t), DataDir: t.TempDir()}); err == nil || !strings.Contains(err.Error(), "already has rows") {
		t.Fatalf("second import: %v", err)
	}
}

func TestImportNeedsPocketBase(t *testing.T) {
	ctx := tests.New(t).Context()
	if _, err := pbimport.Run(ctx, pbimport.Options{PBDir: t.TempDir(), DataDir: t.TempDir()}); err == nil {
		t.Fatal("a directory without data.db is refused")
	}
}
