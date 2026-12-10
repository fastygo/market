// Package services holds the market's own settings, read once from the environment (or .env).
package services

import (
	"context"
	"strings"

	laravel "go.laravel.com"
	"go.laravel.com/config"

	"github.com/fastygo/market/internal/boot"
)

// Services are the starter settings every handler and seeder reads with [From].
type Services struct {
	// SiteName is SITE_NAME: the panel title (the storefront brand comes from the storefronts
	// table); empty means "Market".
	SiteName string
	// Storefront is MARKET_STOREFRONT: the storefronts.code this process serves (default "default").
	Storefront string
	// Locale is MARKET_LOCALE: the ui dictionary locale (the ui_messages overlay over English).
	Locale string
	// ContentLocale is MARKET_CONTENT_LOCALE: the Codex locale of new entries (default "und").
	ContentLocale string
	// PublicURL is MARKET_PUBLIC_URL (alias MARKET_BASE_URL): the origin of absolute links.
	PublicURL string
	// AdminEmail and AdminPassword are the first admin account, created by db:seed.
	AdminEmail    string
	AdminPassword string
	// AdminEnabled is ADMIN_ENABLED (default true): false leaves the panel's routes out at run
	// time (/admin answers 404, the public header shows no Admin button); the API stays.
	AdminEnabled bool
	// AdminAuth is ADMIN_AUTH: local (passwords) or oidc (not implemented, answers 501).
	AdminAuth string
	// SeedDemo is SEED_DEMO (default false): db:seed adds the placeholder catalog (sqlstore.SeedCatalog).
	SeedDemo bool
	// Production is APP_ENV=production.
	Production bool
	// DataDir is APP_DATA_DIR: the database, app.key, media/ and initial-admin-password.
	DataDir string
	// TrustedProxies are the reverse proxies whose X-Forwarded-* headers are trusted.
	TrustedProxies []string
	// AssetURL is ASSET_URL: an optional path prefix for CSS/JS URLs when a proxy serves the app
	// under a path (for example /p/abc), without a trailing slash. Empty at the domain root.
	AssetURL string
}

// New reads the settings.
func New(env *config.Env, app *laravel.App) Services {
	return *Read(env)
}

// Read reads the settings from env (also used before the application exists).
func Read(env *config.Env) *Services {
	var proxies []string
	for _, p := range strings.Split(env.String("TRUSTED_PROXIES", "127.0.0.1,::1"), ",") {
		if p = strings.TrimSpace(p); p != "" {
			proxies = append(proxies, p)
		}
	}
	dataDir := env.String("APP_DATA_DIR", "")
	if dataDir == "" {
		dataDir = boot.DataDir()
	}
	return &Services{
		SiteName:       strings.TrimSpace(env.String("SITE_NAME", "Market")),
		Storefront:     strings.TrimSpace(env.String("MARKET_STOREFRONT", "default")),
		Locale:         strings.TrimSpace(env.String("MARKET_LOCALE", "")),
		ContentLocale:  strings.TrimSpace(env.String("MARKET_CONTENT_LOCALE", "und")),
		PublicURL:      strings.TrimRight(strings.TrimSpace(env.String("MARKET_PUBLIC_URL", env.String("MARKET_BASE_URL", ""))), "/"),
		AssetURL:       strings.TrimRight(strings.TrimSpace(env.String("ASSET_URL", "")), "/"),
		AdminEmail:     strings.ToLower(strings.TrimSpace(env.String("ADMIN_EMAIL", "admin@example.com"))),
		AdminPassword:  env.String("ADMIN_PASSWORD", "password"),
		AdminEnabled:   env.Bool("ADMIN_ENABLED", true),
		AdminAuth:      strings.ToLower(env.String("ADMIN_AUTH", "local")),
		SeedDemo:       env.Bool("SEED_DEMO", false),
		Production:     env.String("APP_ENV", "production") == "production",
		DataDir:        dataDir,
		TrustedProxies: proxies,
	}
}

// From returns the settings of the running application.
func From(ctx context.Context) *Services {
	return laravel.ServicesOf[*Services](ctx)
}
