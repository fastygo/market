package managed

import (
	"context"
	_ "embed"
	"encoding/json"
	"strings"

	"go.laravel.com/db"
	"go.laravel.com/web"

	"github.com/fastygo/market/internal/i18n"
	"github.com/fastygo/market/ui/dict"
)

func (a *api) entries(r *web.Request) *web.Response {
	return answer(a.listEntries(r, tokenFrom(r), queryOf(r)))
}
func (a *api) entry(r *web.Request) *web.Response {
	return answer(a.getEntry(r, tokenFrom(r), r.PathValue("id")))
}
func (a *api) terms(r *web.Request) *web.Response { return answer(a.listTerms(r, queryOf(r))) }
func (a *api) term(r *web.Request) *web.Response  { return answer(a.getTerm(r, r.PathValue("id"))) }
func (a *api) taxonomies(r *web.Request) *web.Response {
	all, err := a.listTaxonomies(r)
	return answer(map[string]any{"data": all}, err)
}
func (a *api) comments(r *web.Request) *web.Response {
	return answer(a.listComments(r, tokenFrom(r), queryOf(r)))
}
func (a *api) comment(r *web.Request) *web.Response {
	return answer(a.getComment(r, tokenFrom(r), r.PathValue("id")))
}
func (a *api) menus(r *web.Request) *web.Response {
	m, err := a.primaryMenu(r)
	return answer(map[string]any{"data": []Menu{m}}, err)
}
func (a *api) menu(r *web.Request) *web.Response     { return answer(a.getMenu(r, r.PathValue("id"))) }
func (a *api) settings(r *web.Request) *web.Response { return answer(a.settingsOf(r)) }
func (a *api) settingKey(r *web.Request) *web.Response {
	return answer(a.setting(r, r.PathValue("key")))
}

// contentTypes: the market has no runtime content types (fixed kinds), so the list is empty.
func (a *api) contentTypes(*web.Request) *web.Response {
	return web.JSON(map[string]any{"data": []any{}})
}
func (a *api) contentType(*web.Request) *web.Response { return notFound() }

// revisions: the market keeps no content revisions.
func (a *api) revisions(r *web.Request) *web.Response {
	return web.JSON(pageOf(queryOf(r), []map[string]any{}))
}
func (a *api) revision(*web.Request) *web.Response { return notFound() }
func (a *api) graph(*web.Request) *web.Response    { return answer(nil, errNoGraph) }

// mcpTools is the vendored ui8kit/contract mcp-tools.json: the tools POST /mcp implements.
func (a *api) mcpTools(*web.Request) *web.Response {
	return web.JSON(json.RawMessage(mcpToolsJSON)).WithHeader("Cache-Control", "public, max-age=300")
}
func (a *api) media(r *web.Request) *web.Response { return answer(a.listMedia(r, queryOf(r))) }
func (a *api) orders(r *web.Request) *web.Response {
	return answer(a.listOrders(r, queryOf(r)))
}
func (a *api) order(r *web.Request) *web.Response { return answer(a.getOrder(r, r.PathValue("id"))) }
func (a *api) dictionary(r *web.Request) *web.Response {
	return answer(a.getDictionary(r, r.URL.Query().Get("locale")))
}
func (a *api) manifest(r *web.Request) *web.Response { return answer(a.manifestOf(r)) }

// getDictionary is the built-in English dictionary, overlaid with the ui_messages rows of locale
// (i18n:import); a locale with no rows other than en is a 404.
func (a *api) getDictionary(ctx context.Context, locale string) (Dictionary, error) {
	en, err := i18n.Parse(dict.EN)
	if err != nil {
		return Dictionary{}, err
	}
	locale = strings.TrimSpace(locale)
	if locale == "" {
		locale = en.Locale
	}
	out := Dictionary{Locale: locale, SourceLocale: en.Locale, Messages: make(map[string]string, len(en.Messages))}
	for k, v := range en.Messages {
		out.Messages[k] = v
	}
	if locale == en.Locale {
		return out, nil
	}
	var rows []struct {
		Key   string `db:"key"`
		Value string `db:"value"`
	}
	if err := db.SelectInto(ctx, &rows, `SELECT "key", value FROM ui_messages WHERE locale = ?`, locale); err != nil {
		return Dictionary{}, err
	}
	if len(rows) == 0 {
		return Dictionary{}, ErrNotFound
	}
	for _, r := range rows {
		out.Messages[r.Key] = r.Value
	}
	return out, nil
}

// commerceManifest is the codex commerce manifest (fastygo/codex conformance/fixtures): the
// product, offer and seller kinds with their metadata fields.
//
//go:embed commerce.manifest.json
var commerceManifest []byte

// Manifest is the site's manifest: the content kinds and the commerce kinds.
type Manifest struct {
	Name      string            `json:"name"`
	Version   string            `json:"version"`
	Resources []json.RawMessage `json:"resources"`
}

var contentKinds = []struct{ id, label string }{
	{"page", "Pages"}, {"article", "Articles"}, {"news", "News"}, {"guide", "Guides"}, {"collection", "Collections"},
}

func (a *api) manifestOf(ctx context.Context) (Manifest, error) {
	var commerce struct {
		Resources []json.RawMessage `json:"resources"`
	}
	if err := json.Unmarshal(commerceManifest, &commerce); err != nil {
		return Manifest{}, err
	}
	name := a.site.Title
	if a.site.Name != nil {
		name = cmpStr(a.site.Name(ctx), name)
	}
	m := Manifest{Name: cmpStr(name, "Market"), Version: cmpStr(a.site.Version, "0.0.0"), Resources: commerce.Resources}
	fields := []map[string]any{{"id": "title", "label": "Title", "type": "text", "required": true},
		{"id": "slug", "label": "Slug", "type": "string", "required": true},
		{"id": "content", "label": "Content", "type": "markdown"}, {"id": "excerpt", "label": "Excerpt", "type": "textarea"}}
	for _, k := range contentKinds {
		res := map[string]any{"record": map[string]any{"id": k.id, "label": k.label, "schema_version": "1", "owner_module": "content",
			"scope": "tenant", "visibility": "public", "fields": fields}}
		if k.id != "page" && k.id != "collection" {
			res["taxonomies"] = []string{"category", "tag"}
		}
		raw, _ := json.Marshal(res)
		m.Resources = append(m.Resources, raw)
	}
	return m, nil
}

// openapi is the site's short self-description; the full document is ui8kit/contract
// api/openapi.json.
func (a *api) openapi(r *web.Request) *web.Response {
	ref := func(name string) map[string]any {
		return map[string]any{"$ref": "https://schema.buildy.tw/" + name + ".schema.json"}
	}
	list := func(name string) map[string]any {
		return map[string]any{"type": "object", "required": []string{"data", "page", "per_page", "total"}, "properties": map[string]any{
			"data": map[string]any{"type": "array", "items": ref(name)}, "page": map[string]any{"type": "integer"},
			"per_page": map[string]any{"type": "integer"}, "total": map[string]any{"type": "integer"}}}
	}
	get := func(summary, scope string, body map[string]any, param string) map[string]any {
		ps := []map[string]any{}
		if param != "" {
			ps = append(ps, map[string]any{"name": param, "in": "path", "required": true, "schema": map[string]any{"type": "string"}})
		}
		op := map[string]any{"summary": summary, "parameters": ps, "responses": map[string]any{
			"200": map[string]any{"description": "OK", "content": map[string]any{"application/json": map[string]any{"schema": body}}},
			"401": map[string]any{"description": "Unauthorized"}, "404": map[string]any{"description": "Not found"}}}
		if scope != "" {
			op["security"] = []map[string]any{{"bearer": []string{scope}}}
		}
		return map[string]any{"get": op}
	}
	doc := map[string]any{
		"openapi": "3.1.0",
		"info": map[string]any{"title": "Market managed API", "version": cmpStr(a.site.Version, "0.0.0"),
			"description": "Codex " + CodexVersion + " records of this market (read only). Without a token: published content only; " +
				"orders need a token with orders:read (never in the default agent scopes). Write routes answer 405 read_only. Full document: https://github.com/ui8kit/contract/blob/main/api/openapi.json"},
		"servers": []map[string]any{{"url": Prefix}},
		"paths": map[string]any{
			"/entries":        get("List entries", "", list("entry"), ""),
			"/entries/{id}":   get("Get an entry", "", ref("entry"), "id"),
			"/terms":          get("List terms", "", list("term"), ""),
			"/terms/{id}":     get("Get a term", "", ref("term"), "id"),
			"/comments":       get("List comments", "", list("comment"), ""),
			"/menus/{id}":     get("Get a menu", "", ref("menu"), "id"),
			"/settings":       get("Get the settings", "", ref("settings"), ""),
			"/settings/{key}": get("Get one setting (title, locale, language)", "settings:read", map[string]any{"type": "object"}, "key"),
			"/taxonomies":     get("List taxonomies", "", map[string]any{"type": "object"}, ""),
			"/menus":          get("List menus", "", map[string]any{"type": "object"}, ""),
			"/media":          get("List media", "entries:read", list("media"), ""),
			"/dictionary":     get("Get the UI dictionary", "", map[string]any{"type": "object"}, ""),
			"/manifest":       get("Get the manifest", "", map[string]any{"type": "object"}, ""),
			"/mcp-tools.json": get("The MCP tools of POST /mcp (ui8kit/contract mcp-tools.json)", "", map[string]any{"type": "object"}, ""),
			"/content-types":  get("List runtime content types (none on the market)", "types:read", map[string]any{"type": "object"}, ""),
			"/revisions":      get("List revisions (none on the market)", "revisions:read", map[string]any{"type": "object"}, ""),
			"/orders":         get("List orders", "orders:read", list("order"), ""),
			"/orders/{id}":    get("Get an order (id or number)", "orders:read", ref("order"), "id"),
		},
		"components": map[string]any{"securitySchemes": map[string]any{"bearer": map[string]any{"type": "http", "scheme": "bearer"}}},
	}
	return web.JSON(doc)
}
