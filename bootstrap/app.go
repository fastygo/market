// Package bootstrap configures the Laravel Go application of the market (ADR-0040): the
// starter's kernel (sessions, panel accounts, SQLite or PostgreSQL, migrations, the admin panel)
// with the market storefront (internal/web, templ on UI8Kit) mounted as plain net/http routes.
package bootstrap

import (
	"context"
	"html/template"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/fastygo/market/internal/crm"

	laravel "go.laravel.com"
	"go.laravel.com/auth"
	"go.laravel.com/config"
	"go.laravel.com/db"
	"go.laravel.com/db/postgres"
	"go.laravel.com/db/sqlite"
	"go.laravel.com/middleware"
	"go.laravel.com/routing"

	"github.com/fastygo/market/commands"
	"github.com/fastygo/market/database/migrations"
	"github.com/fastygo/market/database/seeders"
	"github.com/fastygo/market/internal/admin"
	"github.com/fastygo/market/internal/i18n"
	"github.com/fastygo/market/internal/managed"
	"github.com/fastygo/market/internal/marketapp"
	"github.com/fastygo/market/internal/media"
	"github.com/fastygo/market/internal/ordering"
	"github.com/fastygo/market/internal/pbimport"
	_ "github.com/fastygo/market/internal/platform/sqlitefold" // Unicode LOWER/UPPER on SQLite
	"github.com/fastygo/market/internal/platform/sqlstore"
	"github.com/fastygo/market/internal/ui8kit/blocks"
	"github.com/fastygo/market/internal/version"
	"github.com/fastygo/market/internal/viewfuncs"
	"github.com/fastygo/market/internal/web"
	"github.com/fastygo/market/models"
	"github.com/fastygo/market/resources"
	"github.com/fastygo/market/services"
	"github.com/fastygo/market/ui/dict"
)

// Options are the application's options.
func Options() laravel.Options {
	return laravel.Options{
		Routes: laravel.Routes{Health: "/healthz", APIPrefix: managed.Prefix},
		Middleware: func(m *laravel.Middleware, cfg *config.Config) {
			m.Web.Append(auth.Session[models.AdminUser]{})
		},
		Users:     []laravel.UserProvider{laravel.Users[models.AdminUser](models.AdminUsers{})},
		Views:     resources.Views,
		ViewFuncs: func(ctx context.Context) template.FuncMap { return blocks.Funcs() },

		Drivers:    []db.Driver{sqlite.Driver, postgres.Driver},
		Migrations: migrations.All,
		Seeders:    seeders.All,
		Commands: append(commands.All, &pbimport.Command{DataDir: func(ctx context.Context) string {
			return services.From(ctx).DataDir
		}, FilesDir: releaseFilesDir}, &pbimport.VerifyCommand{FilesDir: releaseFilesDir}),

		Configure: func(cfg *config.Config, env *config.Env) { cfg.Database.Default = "" },
		Services:  laravel.BuildServices(services.New),
		Register:  register,
	}
}

func register(app *laravel.Registrar) error {
	s := services.Read(app.Env())
	app.Middleware(func(m *laravel.Middleware) {
		m.Proxies = s.TrustedProxies
		// the panel's security headers; the storefront sets its own (nonce CSP) in internal/web
		m.Web.Prepend(middleware.SecurityHeaders{})
	})
	app.Assets("ui8kit", resources.Assets)
	app.Assets("ui", resources.Public)
	app.ViewFuncs(viewfuncs.Funcs)
	app.ViewFuncs(func(context.Context) template.FuncMap {
		return template.FuncMap{
			"asset_path": func(namespace, file string) string { return resources.AssetPath(s.AssetURL, namespace, file) },
			"ui_asset":   func(file string) string { return resources.UIAsset(s.AssetURL, file) },
		}
	})
	app.Web(func(route *routing.Router, cfg *config.Config) {
		// /media/{file} is always served; the panel only when ADMIN_ENABLED is not false (and never
		// in a headless build: panelRoutes is empty there).
		admin.SupportRoutes(route, s.DataDir)
		if s.AdminEnabled {
			panelRoutes(route, s)
		}
	})
	// the money path (ADR-0040 phase 2): ordering, payments, licensing, receipts, price freezes,
	// mail and the buyer cabinet on the SQL adapters, with their workers and cron jobs as ticks
	repo := &sqlstore.Catalog{}
	com, err := marketapp.Build(marketapp.Options{DataDir: s.DataDir, Log: slog.Default(), Getenv: func(k string) string { return app.Env().String(k, "") }, Brand: func(ctx context.Context) string {
		sf, err := repo.Storefront(ctx, s.Storefront)
		if err != nil {
			return ""
		}
		return sf.BrandName
	}})
	if err != nil {
		return err
	}
	app.Ticks(com.Ticks()...)
	// sellers and offers saved in the panel get their Codex entries row at once (kind seller / offer)
	admin.Revise = func(ctx context.Context, table string, ids []string, op string) {
		if err := sqlstore.SyncKindsOnSave(ctx, table, ids, op); err != nil {
			slog.Warn("sync kinds on save", "table", table, "err", err)
		}
	}
	// the BuildY managed API (/api/v1, /mcp) when BUILDY_MANAGED=1: Codex entries, terms,
	// comments and the orders, read only (internal/managed)
	if managed.Enabled(app.Env()) {
		managed.Register(app, managed.Site{Title: "Market", Locale: s.ContentLocale, Version: version.Version,
			Name: func(ctx context.Context) string {
				sf, err := repo.Storefront(ctx, s.Storefront)
				if err != nil {
					return ""
				}
				return sf.BrandName
			}})
	}
	store := &storefront{s: s, com: com}
	// The storefront keeps its own CSRF, sessions and headers (ADR-0027, ADR-0032), so it lives
	// outside the web stack; ServeMux precedence leaves /admin, /media/{file}, /vendor and
	// /healthz to the framework.
	app.Bare(func(route *routing.Router, _ *config.Config) {
		route.Handle("/{path...}", store)
	})
	return nil
}

// storefront builds the market storefront on the first request, when the request context carries
// the database (the ui_messages overlay and the cover variants need it).
type storefront struct {
	s    *services.Services
	com  *marketapp.Commerce
	once sync.Once
	h    http.Handler
	err  error
}

func (st *storefront) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	st.once.Do(func() { st.h, st.err = Storefront(r.Context(), st.s, st.com) })
	if st.err != nil {
		slog.Error("storefront", "err", st.err)
		http.Error(w, http.StatusText(http.StatusInternalServerError), http.StatusInternalServerError)
		return
	}
	st.h.ServeHTTP(w, r)
}

// Storefront builds the market storefront handler on the SQL adapters (phase 1 of ADR-0040: the
// catalog, the blog, pages, collections and covers; phase 2: the money path from com, nil for
// a catalog-only handler).
func Storefront(ctx context.Context, s *services.Services, com *marketapp.Commerce) (*web.Handler, error) {
	en, err := i18n.Parse(dict.EN)
	if err != nil {
		return nil, err
	}
	mediaDir := admin.MediaDir(s.DataDir)
	covers := media.NewStore(filepath.Join(mediaDir, "covers"))
	repo := &sqlstore.Catalog{MediaDir: mediaDir, Covers: covers}
	ed := &sqlstore.Editorial{Locale: s.ContentLocale}
	dictUI := en
	if loc := s.Locale; loc != "" && loc != en.Locale {
		// ui_messages overlay (market i18n import), read once at start as on PocketBase
		if m, err := ed.Messages(ctx, loc); err != nil {
			slog.Warn("ui messages", "locale", loc, "err", err)
		} else {
			dictUI = en.Overlay(loc, m)
			if r := en.Check(m); len(r.Missing) > 0 {
				slog.Warn("ui messages: keys fall back to English", "locale", loc, "missing", len(r.Missing))
			}
		}
	}
	// sellers and offers created in the panel get their Codex entries row (kind seller / offer)
	if err := sqlstore.SyncKinds(ctx); err != nil {
		slog.Warn("sync commerce kinds", "err", err)
	}
	// WebP cover variants of every product (derived once; the panel derives new ones on save later)
	if srcs, err := repo.CoverSources(ctx); err != nil {
		slog.Warn("cover webp list", "err", err)
	} else {
		go func() {
			for _, src := range srcs {
				if err := covers.Derive(src); err != nil {
					slog.Warn("cover webp", "product", src.ProductID, "err", err)
				}
			}
		}()
	}
	var wc *web.Commerce
	if com != nil {
		com.SetDict(dictUI)
		wc = com.Web
		com.ServeMetrics()
		if sf, err := com.Orders.Store.Storefront(ctx, s.Storefront); err != nil {
			slog.Warn("storefront for gateway check", "code", s.Storefront, "err", err)
		} else {
			for _, w := range ordering.MissingGateways(sf.Providers, com.Orders.Gateways) {
				slog.Warn("storefront method has no gateway", "storefront", s.Storefront, "detail", w)
			}
		}
	}
	h := web.New(web.Handler{Catalog: repo, Storefronts: repo, StorefrontCode: s.Storefront, Dict: dictUI, Commerce: wc,
		Log: slog.Default(), BaseURL: s.PublicURL, Covers: covers, Editorial: ed, Now: time.Now})
	if com != nil {
		// sales CRM (ADR-0039, vendored market-crm) inside the storefront pipeline
		sales := h.SalesConfig()
		h.Extend(func(m *http.ServeMux) { crm.Mount(m, sqlstore.CRM{}, sales) })
	}
	return h, nil
}

// releaseFilesDir is where this deployment keeps release files (MARKET_FILES_DIR, default
// $APP_DATA_DIR/files); "" with S3 storage, where the bucket is shared as it is.
func releaseFilesDir(ctx context.Context) string {
	cfg, err := marketapp.LoadConfig(os.Getenv, services.From(ctx).DataDir)
	if err != nil || cfg.S3 != nil {
		return ""
	}
	return cfg.FilesDir
}
