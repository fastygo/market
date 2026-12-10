// Package seeders seeds the first admin account and the Codex taxonomy of product categories.
package seeders

import (
	"context"
	"crypto/rand"
	"fmt"
	"math/big"
	"os"
	"path/filepath"

	laravel "go.laravel.com"

	"github.com/fastygo/market/internal/admin"
	"github.com/fastygo/market/internal/boot"
	"github.com/fastygo/market/internal/codexmap"
	"github.com/fastygo/market/internal/platform/sqlstore"
	"go.laravel.com/db"
	"go.laravel.com/str"

	"github.com/fastygo/market/services"
)

// All are the seeders db:seed runs.
var All = []laravel.Seeder{
	{Name: "database", Run: Database, WithoutEvents: true},
}

// Database is `market db:seed`: the first admin account, then the preset's demo data. Safe to
// run again.
//
// In production (APP_ENV=production) the built-in default password is never used: when
// ADMIN_PASSWORD is unset, "password" or shorter than 12 characters, the first admin gets a
// random password, written to $APP_DATA_DIR/initial-admin-password (mode 0600) instead of the
// log. Change it with `market admin:user <email>` and delete the file.
func Database(ctx context.Context) error {
	s := services.From(ctx)
	// A headless build has no panel to sign in to: no first admin (`market admin:user` still
	// creates one for a later full build of the same database).
	has, err := db.Table("admin_users").Exists(ctx)
	if err != nil {
		return err
	}
	if !has && !admin.Headless {
		password := s.AdminPassword
		if s.Production && !admin.StrongEnough(password) {
			if password, err = generatedAdminPassword(s.DataDir, s.AdminEmail); err != nil {
				return err
			}
		}
		if _, err := admin.UpsertLocalUser(ctx, s.AdminEmail, "Admin", password, "admin"); err != nil {
			return err
		}
	}
	if err := seedTaxonomies(ctx); err != nil {
		return err
	}
	if err := seedStorefront(ctx); err != nil {
		return err
	}
	if err := sqlstore.SeedPages(ctx); err != nil {
		return err
	}
	if s.SeedDemo {
		// the PocketBase placeholder catalog (six products, offers, releases, the fake card provider)
		return sqlstore.SeedCatalog(ctx)
	}
	return nil
}

// seedStorefront adds the default storefront (the PocketBase seed values with the StorEEE brand,
// ADR-0020) when the table is empty; pb:import replaces it with the imported rows.
func seedStorefront(ctx context.Context) error {
	has, err := db.Table("storefronts").Exists(ctx)
	if err != nil || has {
		return err
	}
	stamp := codexmap.Now()
	return db.Table("storefronts").Insert(ctx, db.Values{"id": str.ULID(), "code": "default",
		"hosts": "[]", "commerce_mode": "single_store", "region": "ru", "countries": `["RU"]`, "currency": "RUB",
		"default_locale": "en", "locales": `["en"]`, "tax_display": "inclusive", "modules": "{}",
		"enabled_providers": "{}", "order_number_prefix": "M",
		"brand":      `{"name":"StorEEE Market","short_name":"StorEEE","tagline":"Easy to find, Easy to learn, Easy to Sell","skin":"storeee"}`,
		"created_at": stamp, "updated_at": stamp})
}

// seedTaxonomies adds the category taxonomy (products) when it is missing.
func seedTaxonomies(ctx context.Context) error {
	has, err := db.Table("taxonomies").WhereEq("id", "category").Exists(ctx)
	if err != nil || has {
		return err
	}
	stamp := codexmap.Now()
	return db.Table("taxonomies").Insert(ctx, db.Values{"id": "category", "name": "Categories", "hierarchical": 1,
		"kinds": `["product"]`, "created_at": stamp, "updated_at": stamp})
}

// generatedAdminPassword makes a random first-admin password and saves it next to the
// database for the operator to read once.
func generatedAdminPassword(dir, email string) (string, error) {
	password, err := RandomPassword(24)
	if err != nil {
		return "", err
	}
	path := filepath.Join(dir, "initial-admin-password")
	if err := boot.WritePrivate(path, email+"\n"+password+"\n"); err != nil {
		return "", fmt.Errorf("could not write %s: %w", path, err)
	}
	fmt.Fprintf(os.Stderr, "ADMIN_PASSWORD is not set to a strong value, so the first admin %s got a random "+
		"password. Read it from %s (owner-only), then change it with `market admin:user %s` and delete the file.\n", email, path, email)
	return password, nil
}

// alphabet has no look-alike characters (0 O 1 l I).
const alphabet = "ABCDEFGHJKLMNPQRSTUVWXYZabcdefghijkmnopqrstuvwxyz23456789"

// RandomPassword returns n characters from alphabet, each equally likely (crypto/rand).
func RandomPassword(n int) (string, error) {
	out := make([]byte, n)
	limit := big.NewInt(int64(len(alphabet)))
	for i := range out {
		k, err := rand.Int(rand.Reader, limit)
		if err != nil {
			return "", fmt.Errorf("no random source: %w", err)
		}
		out[i] = alphabet[k.Int64()]
	}
	return string(out), nil
}
