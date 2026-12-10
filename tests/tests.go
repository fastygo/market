// Package tests builds the test client of the Laravel Go market (ADR-0040): an in-memory SQLite
// database per client, migrated and seeded with the default storefront. TEST_DATABASE_URL=
// postgres://… runs the same tests on PostgreSQL (the framework derives numbered copies beside
// that database, so the user needs CREATEDB).
package tests

import (
	"cmp"
	"os"
	"testing"

	"go.laravel.com/laraveltest"

	"github.com/fastygo/market/bootstrap"
)

// New returns a migrated test client with the default storefront (db:seed).
func New(t testing.TB, with ...laraveltest.Option) *laraveltest.Client {
	with = append([]laraveltest.Option{
		laraveltest.Env(map[string]string{
			"APP_ENV":                "testing",
			"APP_DEBUG":              "true",
			"APP_KEY":                "base64:AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=",
			"APP_DATA_DIR":           t.TempDir(),
			"BCRYPT_ROUNDS":          "4",
			"CACHE_STORE":            "memory",
			"MAIL_MAILER":            "log",
			"QUEUE_CONNECTION":       "sync",
			"SESSION_DRIVER":         "memory",
			"ADMIN_EMAIL":            "owner@example.com",
			"ADMIN_PASSWORD":         "owner-password-1",
			"MARKET_PUBLIC_URL":      "http://127.0.0.1",
			"MARKET_SESSION_SECRET":  "test-session-secret-0123456789abcdef",
			"MARKET_DOWNLOAD_SECRET": "test-download-secret-0123456789abcdef",
			"MARKET_MAIL_PROVIDER":   "file",
			"DATABASE_URL":           cmp.Or(os.Getenv("TEST_DATABASE_URL"), "sqlite://:memory:"),
		}),
		laraveltest.RefreshDatabase,
	}, with...)
	c := laraveltest.New(t, bootstrap.Options(), with...)
	c.Seed("database")
	return c
}
