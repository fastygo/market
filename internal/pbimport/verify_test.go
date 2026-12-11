package pbimport_test

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"go.laravel.com/db"

	"github.com/fastygo/market/internal/pbimport"
	"github.com/fastygo/market/tests"
)

const stamp = `'2026-03-04 05:06:07.000Z'`

// moneyFixture is a small PocketBase market with money: two paid orders and a refund of half of
// one of them (a partial refund is not something the application issues, but the import must carry
// any amount), a payout, an entitlement and a release file on disk.
func moneyFixture(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	src, err := sql.Open("sqlite", filepath.Join(dir, "data.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer src.Close()
	collections := []string{"users", "storefronts", "sellers", "products", "offers", "orders", "order_items", "payments", "refunds", "payouts",
		"entitlements", "product_releases"}
	stmts := []string{`CREATE TABLE _collections (id TEXT PRIMARY KEY, name TEXT)`}
	for i, c := range collections {
		stmts = append(stmts, `INSERT INTO _collections VALUES ('c`+string(rune('a'+i))+`', '`+c+`')`)
	}
	stmts = append(stmts,
		`CREATE TABLE users (id TEXT, email TEXT, name TEXT, verified BOOLEAN, password TEXT, tokenKey TEXT, created TEXT, updated TEXT)`,
		`INSERT INTO users VALUES ('u1', 'buyer@example.com', 'Buyer', 1, '$2a$10$abcdefghijklmnopqrstuuOJSqvXwqzW8s8xJt2b6Pz4XzQx0X5iK', 'tk1', `+stamp+`, `+stamp+`)`,
		`CREATE TABLE storefronts (id TEXT, code TEXT, currency TEXT, created TEXT, updated TEXT)`,
		`INSERT INTO storefronts VALUES ('sf1', 'default', 'RUB', `+stamp+`, `+stamp+`)`,
		`CREATE TABLE sellers (id TEXT, slug TEXT, display_name TEXT, status TEXT, commission_bps NUMERIC, created TEXT, updated TEXT)`,
		`INSERT INTO sellers VALUES ('s1', 'studio', 'Studio', 'active', 1500, `+stamp+`, `+stamp+`)`,
		`CREATE TABLE products (id TEXT, slug TEXT, title TEXT, status TEXT, seller TEXT, created TEXT, updated TEXT)`,
		`INSERT INTO products VALUES ('p1', 'theme', 'Theme', 'published', 's1', `+stamp+`, `+stamp+`)`,
		`CREATE TABLE offers (id TEXT, product TEXT, seller TEXT, license_type TEXT, price_minor NUMERIC, currency TEXT, active BOOLEAN, created TEXT, updated TEXT)`,
		`INSERT INTO offers VALUES ('o1', 'p1', 's1', 'regular', 29000, 'RUB', 1, `+stamp+`, `+stamp+`)`,
		`CREATE TABLE orders (id TEXT, number TEXT, buyer TEXT, buyer_email TEXT, status TEXT, currency TEXT, storefront TEXT, subtotal_minor NUMERIC,
			total_minor NUMERIC, idempotency_key TEXT, status_version NUMERIC, paid_at TEXT, created TEXT, updated TEXT)`,
		`INSERT INTO orders VALUES ('or1', 'M-2026-000001', 'u1', 'buyer@example.com', 'paid', 'RUB', 'sf1', 29000, 29000, 'k1', 3, `+stamp+`, `+stamp+`, `+stamp+`),
			('or2', 'M-2026-000002', 'u1', 'buyer@example.com', 'refunded', 'RUB', 'sf1', 14900, 14900, 'k2', 5, `+stamp+`, `+stamp+`, `+stamp+`)`,
		`CREATE TABLE order_items (id TEXT, "order" TEXT, seller TEXT, product TEXT, offer TEXT, license_type TEXT, qty NUMERIC, line_minor NUMERIC,
			unit_price_minor NUMERIC, commission_minor NUMERIC, currency TEXT, created TEXT, updated TEXT)`,
		`INSERT INTO order_items VALUES ('li1', 'or1', 's1', 'p1', 'o1', 'regular', 1, 29000, 29000, 4350, 'RUB', `+stamp+`, `+stamp+`),
			('li2', 'or2', 's1', 'p1', 'o1', 'regular', 1, 14900, 14900, 2235, 'RUB', `+stamp+`, `+stamp+`)`,
		`CREATE TABLE payments (id TEXT, "order" TEXT, seller TEXT, provider TEXT, provider_payment_id TEXT, status TEXT, amount_minor NUMERIC, currency TEXT,
			idempotency_key TEXT, status_version NUMERIC, created TEXT, updated TEXT)`,
		`INSERT INTO payments VALUES ('pa1', 'or1', 's1', 'fake', 'fake_1', 'succeeded', 29000, 'RUB', 'k1', 2, `+stamp+`, `+stamp+`),
			('pa2', 'or2', 's1', 'fake', 'fake_2', 'refunded', 14900, 'RUB', 'k2', 4, `+stamp+`, `+stamp+`)`,
		`CREATE TABLE refunds (id TEXT, payment TEXT, "order" TEXT, seller TEXT, amount_minor NUMERIC, currency TEXT, provider TEXT, reason_code TEXT, status TEXT,
			created TEXT, updated TEXT)`,
		`INSERT INTO refunds VALUES ('rf1', 'pa2', 'or2', 's1', 7450, 'RUB', 'fake', 'operator', 'succeeded', `+stamp+`, `+stamp+`)`,
		`CREATE TABLE payouts (id TEXT, party_type TEXT, seller TEXT, amount_minor NUMERIC, currency TEXT, status TEXT, created TEXT, updated TEXT)`,
		`INSERT INTO payouts VALUES ('po1', 'seller', 's1', 1000, 'RUB', 'paid', `+stamp+`, `+stamp+`)`,
		`CREATE TABLE entitlements (id TEXT, user TEXT, seller TEXT, order_item TEXT, product TEXT, license_type TEXT, purchase_code TEXT, status TEXT,
			created TEXT, updated TEXT)`,
		`INSERT INTO entitlements VALUES ('en1', 'u1', 's1', 'li1', 'p1', 'regular', 'CODE-1', 'active', `+stamp+`, `+stamp+`)`,
		`CREATE TABLE product_releases (id TEXT, product TEXT, seller TEXT, version TEXT, status TEXT, storage_key TEXT, size NUMERIC, created TEXT, updated TEXT)`,
		`INSERT INTO product_releases VALUES ('re1', 'p1', 's1', '1.0.0', 'published', 's1/p1/abc/theme-1.0.0.zip', 5, `+stamp+`, `+stamp+`)`,
	)
	for _, q := range stmts {
		if _, err := src.Exec(q); err != nil {
			t.Fatalf("%.60s: %v", q, err)
		}
	}
	file := filepath.Join(dir, "files", "s1", "p1", "abc", "theme-1.0.0.zip")
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, []byte("12345"), 0o644); err != nil {
		t.Fatal(err)
	}
	return dir
}

func failing(checks []pbimport.Check) []string {
	var out []string
	for _, c := range checks {
		if !c.OK() {
			out = append(out, c.Name)
		}
	}
	return out
}

func TestVerifyMoney(t *testing.T) {
	ctx := tests.New(t).Context()
	pb, files := moneyFixture(t), t.TempDir()
	opt := pbimport.Options{PBDir: pb, DataDir: t.TempDir(), FilesDir: files}
	rep, err := pbimport.Run(ctx, opt)
	if err != nil {
		t.Fatal(err)
	}
	if rep.Rows["orders"] != 2 || rep.Rows["refunds"] != 1 || rep.Releases != 1 {
		t.Fatalf("rows %v releases %d", rep.Rows, rep.Releases)
	}
	// the release file moved to the folder the new deployment serves
	if b, err := os.ReadFile(filepath.Join(files, "s1", "p1", "abc", "theme-1.0.0.zip")); err != nil || string(b) != "12345" {
		t.Fatalf("release file: %q %v", b, err)
	}
	checks, err := pbimport.Verify(ctx, opt)
	if err != nil {
		t.Fatal(err)
	}
	if bad := failing(checks); len(bad) != 0 {
		t.Fatalf("a clean import differs: %v", bad)
	}
	// the sums are per status and currency, in minor units, and the partial refund keeps its amount
	var sawSum, sawRefund bool
	for _, c := range checks {
		if c.Name == "sum payments.amount_minor (minor units)" && strings.Contains(c.Got, "[refunded RUB] rows=1 sum=14900") && strings.Contains(c.Got, "[succeeded RUB] rows=1 sum=29000") {
			sawSum = true
		}
		if c.Name == "sum refunds.amount_minor (minor units)" && c.Got == "[succeeded RUB] rows=1 sum=7450" {
			sawRefund = true
		}
	}
	if !sawSum || !sawRefund {
		t.Fatalf("money sums missing: %v %v\n%v", sawSum, sawRefund, checks)
	}

	// a changed amount, a lost row and a changed password hash are all reported
	for _, q := range []string{`UPDATE payments SET amount_minor = amount_minor + 1 WHERE id = 'pa1'`, `DELETE FROM payouts`,
		`UPDATE users SET password_hash = 'x'`, `UPDATE orders SET status = 'paid' WHERE id = 'or2'`} {
		if _, err := db.Exec(ctx, q); err != nil {
			t.Fatal(err)
		}
	}
	bad := strings.Join(failing(mustVerify(t, ctx, opt)), " | ")
	for _, want := range []string{"rows payments", "sum payments.amount_minor", "count payouts", "users: password hashes", "rows orders", "sum orders.total_minor"} {
		if !strings.Contains(bad, want) {
			t.Fatalf("%q not reported in: %s", want, bad)
		}
	}
	// a release file that did not arrive is reported
	if err := os.Remove(filepath.Join(files, "s1", "p1", "abc", "theme-1.0.0.zip")); err != nil {
		t.Fatal(err)
	}
	if bad := strings.Join(failing(mustVerify(t, ctx, opt)), " | "); !strings.Contains(bad, "release files") {
		t.Fatalf("missing release file not reported: %s", bad)
	}
}

func mustVerify(t *testing.T, ctx context.Context, opt pbimport.Options) []pbimport.Check {
	t.Helper()
	c, err := pbimport.Verify(ctx, opt)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestCopyReleaseFiles(t *testing.T) {
	pb, to := moneyFixture(t), filepath.Join(t.TempDir(), "files")
	// the old default folder, then the same folder (MARKET_FILES_DIR kept): nothing to copy
	if n, err := pbimport.CopyReleaseFiles("", to, pb); err != nil || n != 1 {
		t.Fatalf("copy: %d %v", n, err)
	}
	if n, err := pbimport.CopyReleaseFiles("", to, pb); err != nil || n != 0 {
		t.Fatalf("second copy keeps the files: %d %v", n, err)
	}
	if n, err := pbimport.CopyReleaseFiles("", filepath.Join(pb, "files"), pb); err != nil || n != 0 {
		t.Fatalf("same folder: %d %v", n, err)
	}
	if n, err := pbimport.CopyReleaseFiles("", "", pb); err != nil || n != 0 {
		t.Fatalf("S3 storage copies nothing: %d %v", n, err)
	}
}
