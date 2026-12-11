// Package managed is the BuildY managed API of the Laravel Go market (ADR-0040 phase 2): the
// contract REST API under /api/v1 (ui8kit/contract api/openapi.json, profile managed/v1) and the
// MCP endpoint /mcp (github.com/buildytech/mcp v0.3.0), ported from fastygo/laravel-starter
// internal/managed. The starter adapts its posts and pages onto Codex records; the market stores
// Codex v0.4 entries, terms and comments already, so the adapter here only reads them, plus the
// orders (contract order.schema.json) behind the orders:read scope.
//
// The API is mounted only when BUILDY_MANAGED=1 (SQLite or PostgreSQL: unlike the starter, the
// market's tables are the contract's, so no PostgreSQL-only gate). Content stays edited in the
// panel and the cabinets (moderation, money, revisions of the market); the write routes and write
// tools of the contract answer 405 read_only here (deviation, see docs/migration-from-pocketbase.md).
package managed

import (
	"context"
	"regexp"
	"strings"

	laravel "go.laravel.com"
	"go.laravel.com/config"
	"go.laravel.com/routing"
)

const (
	// Prefix is the path of the contract API (laravel.Routes.APIPrefix).
	Prefix = "/api/v1"
	// EnvManaged turns the API on ("1").
	EnvManaged = "BUILDY_MANAGED"
	// EnvPublicRead ("1") lets requests without a token read the published, public records
	// (manifest, entries, terms, comments, menus, settings, dictionary, the contract documents).
	// Off by default: every /api/v1 route and /mcp answers 401 without a valid Bearer token.
	EnvPublicRead = "BUILDY_MANAGED_PUBLIC_READ"
	// CodexVersion is the contract version the records follow.
	CodexVersion = "0.4.0"
)

var localeRe = regexp.MustCompile(`^[a-z]{2,3}(-[A-Za-z0-9]{2,8})*$`)

// Enabled reports BUILDY_MANAGED=1.
func Enabled(env *config.Env) bool { return strings.TrimSpace(env.String(EnvManaged, "")) == "1" }

// PublicRead reports BUILDY_MANAGED_PUBLIC_READ=1 (anonymous reads of public records).
func PublicRead(env *config.Env) bool { return strings.TrimSpace(env.String(EnvPublicRead, "")) == "1" }

// Site is what the API needs to know about the running market.
type Site struct {
	// Name is the storefront brand (settings title, manifest name); a func because the storefront
	// row is read per request.
	Name func(ctx context.Context) string
	// Title is the settings title fallback (SITE_NAME or "Market").
	Title string
	// Locale is the content locale of the entries (MARKET_CONTENT_LOCALE, default en).
	Locale string
	// Version is the market version (manifest version).
	Version string
	// PublicRead lets requests without a token read public records (BUILDY_MANAGED_PUBLIC_READ=1);
	// false (the default) answers 401 to them.
	PublicRead bool
}

// normLocale returns l when it is a BCP 47 tag, else "en".
func normLocale(l string) string {
	if l = strings.TrimSpace(l); localeRe.MatchString(l) {
		return l
	}
	return "en"
}

// Register mounts the token migration, the token commands, the API routes and /mcp.
func Register(app *laravel.Registrar, s Site) {
	s.Locale = normLocale(s.Locale)
	app.Migrations(Migrations...)
	app.Commands(&TokenCreateCommand{}, &TokenListCommand{}, &TokenRevokeCommand{})
	a := &api{site: s}
	app.API(func(route *routing.Router, _ *config.Config) { a.routes(route) })
	app.Bare(func(route *routing.Router, _ *config.Config) { a.mcpRoutes(route) })
}

// Commands are the token commands (registered by Register; listed for the docs and tests).
func Commands() []laravel.Command {
	return []laravel.Command{&TokenCreateCommand{}, &TokenListCommand{}, &TokenRevokeCommand{}}
}

// Routes registers the contract routes for s (tests use the same as Register).
func Routes(route *routing.Router, s Site) {
	s.Locale = normLocale(s.Locale)
	(&api{site: s}).routes(route)
}

type api struct{ site Site }

func (a *api) routes(route *routing.Router) {
	route.Get("/manifest", a.read(a.manifest)).Name("api.manifest")
	route.Get("/openapi.json", a.read(a.openapi)).Name("api.openapi")
	route.Get("/dictionary", a.read(a.dictionary)).Name("api.dictionary")
	route.Get("/entries", a.read(a.entries)).Name("api.entries")
	route.Get("/entries/{id}", a.read(a.entry)).Name("api.entries.show")
	route.Get("/terms", a.read(a.terms)).Name("api.terms")
	route.Get("/terms/{id}", a.read(a.term)).Name("api.terms.show")
	route.Get("/taxonomies", a.read(a.taxonomies)).Name("api.taxonomies")
	route.Get("/comments", a.read(a.comments)).Name("api.comments")
	route.Get("/comments/{id}", a.read(a.comment)).Name("api.comments.show")
	route.Get("/menus", a.read(a.menus)).Name("api.menus")
	route.Get("/menus/{id}", a.read(a.menu)).Name("api.menus.show")
	route.Get("/mcp-tools.json", a.read(a.mcpTools)).Name("api.mcp_tools")
	route.Get("/settings", a.read(a.settings)).Name("api.settings")
	route.Get("/settings/{key}", require("settings:read", a.settingKey)).Name("api.settings.key")
	route.Get("/content-types", require("types:read", a.contentTypes)).Name("api.content-types")
	route.Get("/content-types/{id}", require("types:read", a.contentType)).Name("api.content-types.show")
	route.Get("/revisions", require("revisions:read", a.revisions)).Name("api.revisions")
	route.Get("/revisions/{id}", require("revisions:read", a.revision)).Name("api.revisions.show")
	route.Get("/graph", require("graph:read", a.graph)).Name("api.graph")
	route.Get("/media", require("entries:read", a.media)).Name("api.media")
	route.Get("/orders", require("orders:read", a.orders)).Name("api.orders")
	route.Get("/orders/{id}", require("orders:read", a.order)).Name("api.orders.show")
	route.Get("/tokens", require("tokens:write", a.listTokens)).Name("api.tokens")
	route.Post("/tokens", require("tokens:write", a.createToken)).Name("api.tokens.store")
	route.Delete("/tokens/{id}", require("tokens:write", a.revokeToken)).Name("api.tokens.destroy")
	// the contract's write routes: read only on the market (content has moderation and money
	// rules the panel and the cabinets apply)
	for _, w := range writeRoutes {
		h := require(w.scope, readOnly)
		switch w.method {
		case "POST":
			route.Post(w.path, h)
		case "PUT":
			route.Put(w.path, h)
		case "PATCH":
			route.Patch(w.path, h)
		case "DELETE":
			route.Delete(w.path, h)
		}
	}
}

// writeRoutes are the contract's write routes: each needs its scope and answers 405 read_only on
// the market. openapi.json lists them from this table.
var writeRoutes = []struct{ method, path, scope string }{
	{"POST", "/entries", "entries:write"}, {"PUT", "/entries/{id}", "entries:write"},
	{"PATCH", "/entries/{id}", "entries:write"}, {"DELETE", "/entries/{id}", "entries:write"},
	{"POST", "/terms", "terms:write"}, {"PUT", "/terms/{id}", "terms:write"}, {"DELETE", "/terms/{id}", "terms:write"},
	{"POST", "/comments", "comments:write"}, {"PUT", "/comments/{id}", "comments:write"},
	{"DELETE", "/comments/{id}", "comments:write"}, {"PUT", "/menus/{id}", "menus:write"},
	{"PUT", "/settings", "settings:write"}, {"PUT", "/settings/{key}", "settings:write"},
	{"POST", "/media", "media:write"}, {"DELETE", "/media/{id}", "media:write"},
	{"POST", "/content-types", "types:write"}, {"PUT", "/content-types/{id}", "types:write"},
	{"DELETE", "/content-types/{id}", "types:write"}, {"POST", "/revisions/{id}/restore", "entries:write"},
}
