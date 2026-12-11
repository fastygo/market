package managed

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"net/http"

	"go.laravel.com/routing"
	"go.laravel.com/web"

	"github.com/buildytech/mcp/contract"
	mcp "github.com/buildytech/mcp/go"
)

// /mcp: the Model Context Protocol over streamable HTTP on the site origin. The tools, their
// descriptions, arguments and scopes, the protocol versions and the instructions come from the
// BuildY MCP contract (github.com/buildytech/mcp, contract/tools.json); the transport (JSON-RPC,
// batches, notifications, the scope check, tool errors) is its Go package. This file only maps each
// contract tool to the API function that answers it: same Bearer tokens and scopes as /api/v1,
// same records. A new tool goes into the contract first (see that repository's SKILL.md).

// MCPPath is the endpoint.
const MCPPath = mcp.Path

type handler = func(ctx context.Context, a *api, tok *Token, args mcp.Args) (any, error)

func queryArgs(args mcp.Args) Query {
	return Query{Kind: args.Str("kind"), Status: args.Str("status"), Locale: args.Str("locale"), Q: args.Str("q"),
		Taxonomy: args.Str("taxonomy"), EntryID: args.Str("entry_id"), Page: args.Int("page"), PerPage: args.Int("per_page")}
}

// handlers has one entry per contract tool (mcp.New refuses a missing or an unknown one).
func readOnlyTool(context.Context, *api, *Token, mcp.Args) (any, error) { return nil, errReadOnly }

var handlers = map[string]handler{
	"manifest": func(ctx context.Context, a *api, _ *Token, _ mcp.Args) (any, error) { return a.manifestOf(ctx) },
	"list_entries": func(ctx context.Context, a *api, tok *Token, args mcp.Args) (any, error) {
		return a.listEntries(ctx, tok, queryArgs(args))
	},
	"get_entry": func(ctx context.Context, a *api, tok *Token, args mcp.Args) (any, error) {
		return a.getEntry(ctx, tok, args.Str("id"))
	},
	"create_entry": readOnlyTool,
	"update_entry": readOnlyTool,
	"delete_entry": readOnlyTool,
	"upload_media": readOnlyTool,
	"list_media": func(ctx context.Context, a *api, _ *Token, args mcp.Args) (any, error) {
		return a.listMedia(ctx, queryArgs(args))
	},
	"list_terms": func(ctx context.Context, a *api, _ *Token, args mcp.Args) (any, error) {
		return a.listTerms(ctx, queryArgs(args))
	},
	"get_term": func(ctx context.Context, a *api, _ *Token, args mcp.Args) (any, error) {
		return a.getTerm(ctx, args.Str("id"))
	},
	"list_taxonomies": func(ctx context.Context, a *api, _ *Token, _ mcp.Args) (any, error) {
		all, err := a.listTaxonomies(ctx)
		return map[string]any{"data": all}, err
	},
	"create_term": readOnlyTool,
	"update_term": readOnlyTool,
	"delete_term": readOnlyTool,
	"list_comments": func(ctx context.Context, a *api, tok *Token, args mcp.Args) (any, error) {
		return a.listComments(ctx, tok, queryArgs(args))
	},
	"get_comment": func(ctx context.Context, a *api, tok *Token, args mcp.Args) (any, error) {
		return a.getComment(ctx, tok, args.Str("id"))
	},
	"create_comment": readOnlyTool,
	"update_comment": readOnlyTool,
	"delete_comment": readOnlyTool,
	"list_menus": func(ctx context.Context, a *api, _ *Token, _ mcp.Args) (any, error) {
		m, err := a.primaryMenu(ctx)
		return map[string]any{"data": []Menu{m}}, err
	},
	"get_menu": func(ctx context.Context, a *api, _ *Token, args mcp.Args) (any, error) {
		return a.getMenu(ctx, args.Str("id"))
	},
	"update_menu":     readOnlyTool,
	"get_settings":    func(ctx context.Context, a *api, _ *Token, _ mcp.Args) (any, error) { return a.settingsOf(ctx) },
	"update_settings": readOnlyTool,
	"get_dictionary": func(ctx context.Context, a *api, _ *Token, args mcp.Args) (any, error) {
		return a.getDictionary(ctx, args.Str("locale"))
	},
	// the market keeps no content revisions (the panel saves in place; money records are
	// append-only tables of their own) and serves no graph yet
	"list_revisions": func(_ context.Context, _ *api, _ *Token, args mcp.Args) (any, error) {
		return pageOf(queryArgs(args), []map[string]any{}), nil
	},
	"get_revision": func(context.Context, *api, *Token, mcp.Args) (any, error) { return nil, ErrNotFound },
	"get_graph":    func(context.Context, *api, *Token, mcp.Args) (any, error) { return nil, errNoGraph },
	// contract 0.3.0 (buildytech/mcp v0.3.0): the market has no runtime content types (its kinds are
	// fixed: product, seller, offer, article, page, collection), one settings row per key of
	// get_settings, and no writes
	"list_content_types": func(context.Context, *api, *Token, mcp.Args) (any, error) {
		return map[string]any{"data": []any{}}, nil
	},
	"get_content_type":    func(context.Context, *api, *Token, mcp.Args) (any, error) { return nil, ErrNotFound },
	"create_content_type": readOnlyTool,
	"update_content_type": readOnlyTool,
	"delete_content_type": readOnlyTool,
	"restore_revision":    readOnlyTool,
	"delete_media":        readOnlyTool,
	"get_setting": func(ctx context.Context, a *api, _ *Token, args mcp.Args) (any, error) {
		return a.setting(ctx, args.Str("key"))
	},
	"set_setting": readOnlyTool,
}

// Tools are the contract's MCP tools, for docs and tests.
func Tools() []contract.Tool { return contract.Must().Tools }

// mcpErrors maps the API's errors to the contract's tool errors.
func mcpErrors(err error) error {
	var pe *Problem
	switch {
	case errors.Is(err, ErrNotFound):
		return mcp.ErrNotFound
	case errors.As(err, &pe):
		return &mcp.ToolError{Body: pe, Message: pe.Message}
	}
	return nil
}

// mcpServer binds every contract tool to this site's API.
func (a *api) mcpServer() (*mcp.Server, error) {
	bound := make(map[string]mcp.Handler, len(handlers))
	for name, h := range handlers {
		bound[name] = func(ctx context.Context, tok mcp.Token, args mcp.Args) (any, error) {
			t, _ := tok.(*Token)
			return h(ctx, a, t, args)
		}
	}
	return mcp.New(mcp.Config{Title: cmpStr(a.site.Title, "Market"), Version: a.site.Version, Handlers: bound, Errors: mcpErrors})
}

func (a *api) mcpRoutes(route *routing.Router) {
	srv, err := a.mcpServer()
	if err != nil {
		panic("managed: /mcp does not cover the contract: " + err.Error())
	}
	route.Post(MCPPath, func(r *web.Request) *web.Response { return a.mcp(srv, r) }).Name("mcp")
	notAllowed := func(r *web.Request) *web.Response {
		return web.JSON(mcp.NotAllowed).WithStatus(http.StatusMethodNotAllowed).WithHeader("Allow", "POST")
	}
	route.Get(MCPPath, notAllowed)
	route.Delete(MCPPath, notAllowed)
}

func (a *api) mcp(srv *mcp.Server, r *web.Request) *web.Response {
	if !mcp.SameOrigin(r.Header.Get("Origin"), r.Host) {
		return web.JSON(mcp.CrossOrigin).WithStatus(http.StatusForbidden)
	}
	tok, res := authenticate(r)
	if res != nil {
		return res
	}
	if tok == nil {
		return unauthorized()
	}
	reply := srv.Serve(r, tok, r.Body)
	if reply.Body == nil {
		return web.NoContent().WithStatus(reply.Status)
	}
	return web.JSON(json.RawMessage(reply.Body)).WithStatus(reply.Status)
}

// mcpToolsJSON is contract/mcp-tools.json (ui8kit/contract a929cbc, buildytech/mcp v0.3.0).
//
//go:embed contract/mcp-tools.json
var mcpToolsJSON []byte
