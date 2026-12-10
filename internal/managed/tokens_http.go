package managed

import (
	"context"
	"encoding/json"
	"flag"
	"io"
	"net/http"
	"strings"

	laravel "go.laravel.com"
	"go.laravel.com/console"
	"go.laravel.com/web"
)

// TokenRequest is the body of POST /api/v1/tokens.
type TokenRequest struct {
	Name   string   `json:"name"`
	Scopes []string `json:"scopes"`
	Days   int      `json:"days"`
}

// IssuedToken is the answer of a token creation: the secret, once, and the stored record.
type IssuedToken struct {
	Token  string `json:"token"`
	Record Token  `json:"record"`
}

func badRequest(msg string) *web.Response {
	return web.JSON(problem{Error: "invalid", Message: msg}).WithStatus(http.StatusUnprocessableEntity)
}

func (a *api) listTokens(r *web.Request) *web.Response {
	all, err := ListTokens(r)
	if err != nil {
		return web.Fail(err)
	}
	return web.JSON(map[string]any{"data": all})
}

func (a *api) createToken(r *web.Request) *web.Response {
	var in TokenRequest
	if err := json.NewDecoder(io.LimitReader(r.Body, 64<<10)).Decode(&in); err != nil {
		return badRequest("the body must be JSON: {name, scopes, days}")
	}
	secret, t, err := Issue(r, in.Name, in.Scopes, in.Days)
	if err != nil {
		return badRequest(err.Error())
	}
	return web.Created(IssuedToken{Token: secret, Record: t}).WithHeader("Cache-Control", "no-store")
}

func (a *api) revokeToken(r *web.Request) *web.Response {
	ok, err := Revoke(r, r.PathValue("id"))
	if err != nil {
		return web.Fail(err)
	}
	if !ok {
		return notFound()
	}
	return web.NoContent()
}

// TokenCreateCommand is `managed:token-create`: the host issues the first tokens with it (Studio's
// "Connect agent"). It prints {token, record} as JSON on stdout; the secret is not stored anywhere.
type TokenCreateCommand struct {
	name, scopes string
	days         int
}

func (*TokenCreateCommand) Name() string { return "managed:token-create" }
func (*TokenCreateCommand) Description() string {
	return "Issue a managed-mode API token (prints {token, record} JSON; the secret is shown once)"
}
func (c *TokenCreateCommand) Flags(flags *flag.FlagSet) {
	flags.StringVar(&c.name, "name", "agent", "The token `name`")
	flags.StringVar(&c.scopes, "scopes", strings.Join(AgentScopes, ","), "Comma-separated `scopes`")
	flags.IntVar(&c.days, "days", DefaultTokenDays, "Expiry in `days`")
}
func (*TokenCreateCommand) Arguments() []laravel.Argument { return nil }
func (c *TokenCreateCommand) Run(ctx context.Context, con *console.Console) error {
	secret, t, err := Issue(ctx, c.name, strings.Split(c.scopes, ","), c.days)
	if err != nil {
		con.Error(err.Error())
		return console.Exit(1)
	}
	return json.NewEncoder(con.Stdout()).Encode(IssuedToken{Token: secret, Record: t})
}

// TokenListCommand is `managed:token-list` (JSON, no secrets).
type TokenListCommand struct{}

func (*TokenListCommand) Name() string { return "managed:token-list" }
func (*TokenListCommand) Description() string {
	return "List managed-mode API tokens as JSON (no secrets)"
}
func (*TokenListCommand) Flags(*flag.FlagSet)           {}
func (*TokenListCommand) Arguments() []laravel.Argument { return nil }
func (*TokenListCommand) Run(ctx context.Context, con *console.Console) error {
	all, err := ListTokens(ctx)
	if err != nil {
		return err
	}
	return json.NewEncoder(con.Stdout()).Encode(map[string]any{"data": all})
}

// TokenRevokeCommand is `managed:token-revoke ID`.
type TokenRevokeCommand struct{}

func (*TokenRevokeCommand) Name() string        { return "managed:token-revoke" }
func (*TokenRevokeCommand) Description() string { return "Revoke a managed-mode API token at once" }
func (*TokenRevokeCommand) Flags(*flag.FlagSet) {}
func (*TokenRevokeCommand) Arguments() []laravel.Argument {
	return []laravel.Argument{{Name: "ID", Description: "The token id", Required: true}}
}
func (*TokenRevokeCommand) Run(ctx context.Context, con *console.Console) error {
	ok, err := Revoke(ctx, con.Args[0])
	if err != nil {
		return err
	}
	if !ok {
		con.Error("No active token with that id.")
		return console.Exit(1)
	}
	return json.NewEncoder(con.Stdout()).Encode(map[string]bool{"revoked": true})
}
