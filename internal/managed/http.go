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

// openapi is the site's own OpenAPI 3.1 document: every route this market serves under /api/v1,
// with its scope. The full contract is ui8kit/contract api/openapi.json.
func (a *api) openapi(r *web.Request) *web.Response { return web.JSON(a.openapiDoc()) }

func (a *api) openapiDoc() map[string]any {
	ref := func(name string) map[string]any {
		return map[string]any{"$ref": "https://schema.buildy.tw/" + name + ".schema.json"}
	}
	obj := map[string]any{"type": "object"}
	list := func(name string) map[string]any {
		return map[string]any{"type": "object", "required": []string{"data", "page", "per_page", "total"}, "properties": map[string]any{
			"data": map[string]any{"type": "array", "items": ref(name)}, "page": map[string]any{"type": "integer"},
			"per_page": map[string]any{"type": "integer"}, "total": map[string]any{"type": "integer"}}}
	}
	problem := map[string]any{"description": "Error", "content": map[string]any{"application/json": map[string]any{"schema": map[string]any{"$ref": "#/components/schemas/Problem"}}}}
	paths := map[string]map[string]any{}
	opID := func(method, path string) string {
		id := strings.ToLower(method)
		for _, part := range strings.Split(strings.Trim(path, "/"), "/") {
			part = strings.NewReplacer("{", "by_", "}", "", ".", "_", "-", "_").Replace(part)
			id += "_" + part
		}
		return id
	}
	add := func(method, path, summary, scope string, ok map[string]any, okCode string) {
		ps := []map[string]any{}
		for _, part := range strings.Split(path, "/") {
			if strings.HasPrefix(part, "{") {
				ps = append(ps, map[string]any{"name": strings.Trim(part, "{}"), "in": "path", "required": true, "schema": map[string]any{"type": "string"}})
			}
		}
		resp := map[string]any{"401": problem, "403": problem, "404": problem}
		switch {
		case okCode != "" && ok != nil:
			resp[okCode] = map[string]any{"description": "OK", "content": map[string]any{"application/json": map[string]any{"schema": ok}}}
		case okCode != "":
			resp[okCode] = map[string]any{"description": "Done"}
		}
		op := map[string]any{"operationId": opID(method, path), "summary": summary, "parameters": ps, "responses": resp}
		switch {
		case scope != "":
			op["security"] = []map[string]any{{"bearer": []string{scope}}}
			op["description"] = "Needs a token with " + scope + "."
		case a.site.PublicRead:
			op["security"] = []map[string]any{{"bearer": []string{}}, {}}
			op["description"] = "Anonymous requests see published, public records (BUILDY_MANAGED_PUBLIC_READ=1)."
		}
		if paths[path] == nil {
			paths[path] = map[string]any{}
		}
		paths[path][strings.ToLower(method)] = op
	}
	get := func(path, summary, scope string, ok map[string]any) { add("GET", path, summary, scope, ok, "200") }
	get("/manifest", "Get the manifest (resources, scopes, codex manifests)", "", obj)
	get("/openapi.json", "This document", "", obj)
	get("/dictionary", "Get the UI dictionary", "", obj)
	get("/entries", "List entries (kind, status, q, page, per_page)", "", list("entry"))
	get("/entries/{id}", "Get an entry (id or slug)", "", ref("entry"))
	get("/terms", "List terms", "", list("term"))
	get("/terms/{id}", "Get a term", "", ref("term"))
	get("/taxonomies", "List taxonomies", "", obj)
	get("/comments", "List comments", "", list("comment"))
	get("/comments/{id}", "Get a comment", "", ref("comment"))
	get("/menus", "List menus", "", obj)
	get("/menus/{id}", "Get a menu", "", ref("menu"))
	get("/mcp-tools.json", "The MCP tools of POST /mcp (ui8kit/contract mcp-tools.json)", "", obj)
	get("/settings", "Get the settings", "", ref("settings"))
	get("/settings/{key}", "Get one setting (title, locale, language)", "settings:read", obj)
	get("/content-types", "List runtime content types (none on the market)", "types:read", obj)
	get("/content-types/{id}", "Get a runtime content type (none on the market)", "types:read", obj)
	get("/revisions", "List revisions (none on the market)", "revisions:read", obj)
	get("/revisions/{id}", "Get a revision", "revisions:read", obj)
	add("GET", "/graph", "Content graph (not served: 501)", "graph:read", nil, "")
	get("/media", "List media", "entries:read", list("media"))
	get("/orders", "List orders", "orders:read", list("order"))
	get("/orders/{id}", "Get an order (id or number)", "orders:read", ref("order"))
	get("/tokens", "List managed tokens", "tokens:write", obj)
	add("POST", "/tokens", "Create a managed token (the secret is shown once)", "tokens:write", obj, "201")
	add("DELETE", "/tokens/{id}", "Revoke a managed token", "tokens:write", nil, "204")
	paths["/tokens"]["post"].(map[string]any)["requestBody"] = map[string]any{"required": true, "content": map[string]any{"application/json": map[string]any{"schema": map[string]any{
		"type": "object", "required": []string{"name"}, "properties": map[string]any{"name": map[string]any{"type": "string"},
			"scopes": map[string]any{"type": "array", "items": map[string]any{"type": "string"}}, "days": map[string]any{"type": "integer"}}}}}}
	for _, w := range writeRoutes {
		add(w.method, w.path, "Read only on the market: answers 405 read_only", w.scope, nil, "")
		op := paths[w.path][strings.ToLower(w.method)].(map[string]any)
		op["responses"].(map[string]any)["405"] = problem
	}
	pathsAny := map[string]any{}
	for k, v := range paths {
		pathsAny[k] = v
	}
	anon := "Every route needs a Bearer token (401 without one)."
	if a.site.PublicRead {
		anon = "Routes without a scope also answer anonymous requests with published, public records."
	}
	return map[string]any{
		"openapi": "3.1.0",
		"info": map[string]any{"title": "Market managed API", "version": cmpStr(a.site.Version, "0.0.0"),
			"license": map[string]any{"name": "Apache-2.0", "identifier": "Apache-2.0"},
			"description": "Codex " + CodexVersion + " records of this market (read only). " + anon +
				" Tokens: `market managed:token-create`. A token without entries:read sees what the storefront shows; " +
				"orders need orders:read (never in the default agent scopes). MCP: POST /mcp (streamable HTTP, same token). " +
				"Full contract: https://github.com/ui8kit/contract/blob/main/api/openapi.json"},
		"servers":  []map[string]any{{"url": Prefix}},
		"security": []map[string]any{{"bearer": []string{}}},
		"paths":    pathsAny,
		"components": map[string]any{
			"securitySchemes": map[string]any{"bearer": map[string]any{"type": "http", "scheme": "bearer", "description": "A managed token (bty_...)"}},
			"schemas": map[string]any{"Problem": map[string]any{"type": "object", "required": []string{"error"}, "properties": map[string]any{
				"error": map[string]any{"type": "string"}, "message": map[string]any{"type": "string"}, "scope": map[string]any{"type": "string"}}}},
		},
	}
}
