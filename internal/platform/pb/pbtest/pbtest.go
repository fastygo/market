// Package pbtest boots a PocketBase app for integration tests the same way
// cmd/market does: our DB connector (BEGIN IMMEDIATE, busy_timeout), the
// write-protection hooks and all migrations including the placeholder seed.
package pbtest

import (
	"testing"

	"github.com/pocketbase/pocketbase/core"

	_ "github.com/fastygo/market/internal/migrations" // register migrations
	"github.com/fastygo/market/internal/platform/pb"
)

// New returns a migrated app in a temp dir, reset on cleanup.
func New(t testing.TB) core.App {
	t.Helper()
	app := core.NewBaseApp(core.BaseAppConfig{DataDir: t.TempDir(), DBConnect: pb.DBConnect})
	if err := app.Bootstrap(); err != nil {
		t.Fatal(err)
	}
	pb.RegisterGuards(app)
	if err := app.RunAllMigrations(); err != nil {
		t.Fatal(err)
	}
	// Test-only: seeded items are on sale (the 015 migration put them in
	// freeze_only); freeze tests switch an item back explicitly.
	if _, err := app.DB().NewQuery("UPDATE products SET sale_mode = 'on_sale'").Execute(); err != nil {
		t.Fatal(err)
	}
	// Test-only: items created by tests are on sale unless the test sets a
	// sale mode (production items start in freeze_only, ADR-0037).
	app.OnRecordCreate("products").BindFunc(func(e *core.RecordEvent) error {
		if e.Record.GetString("sale_mode") == "" {
			e.Record.Set("sale_mode", "on_sale")
		}
		return e.Next()
	})
	t.Cleanup(func() { _ = app.ResetBootstrapState() })
	return app
}
