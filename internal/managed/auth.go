package managed

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"go.laravel.com/web"
)

type tokenKey struct{}

// Handler is a route handler of the API.
type Handler = func(r *web.Request) *web.Response

// problem is the JSON error body of the API (and of MCP tool errors).
type problem struct {
	Error   string `json:"error"`
	Message string `json:"message"`
	Scope   string `json:"scope,omitempty"`
}

func unauthorized() *web.Response {
	return web.JSON(problem{Error: "unauthorized", Message: "a valid Bearer token is required (missing, unknown, revoked or expired)"}).
		WithStatus(http.StatusUnauthorized).WithHeader("WWW-Authenticate", `Bearer realm="buildy"`)
}

func forbidden(scope string) *web.Response {
	return web.JSON(problem{Error: "forbidden", Message: "the token lacks the scope " + scope, Scope: scope}).WithStatus(http.StatusForbidden)
}

// bearer reads the token of an Authorization header ("" = none). Tokens in query strings are not read.
func bearer(r *http.Request) (string, bool) {
	h := strings.TrimSpace(r.Header.Get("Authorization"))
	if h == "" {
		return "", true
	}
	scheme, secret, ok := strings.Cut(h, " ")
	if !ok || !strings.EqualFold(scheme, "Bearer") || strings.TrimSpace(secret) == "" {
		return "", false
	}
	return strings.TrimSpace(secret), true
}

// authenticate answers the request's token: nil without an Authorization header (the public), or
// a 401 response for a malformed, unknown, revoked or expired one.
func authenticate(r *web.Request) (*Token, *web.Response) {
	secret, ok := bearer(r.Request)
	if !ok {
		return nil, unauthorized()
	}
	if secret == "" {
		return nil, nil
	}
	tok, err := Authenticate(r, secret)
	if errors.Is(err, ErrBadToken) {
		return nil, unauthorized()
	}
	if err != nil {
		return nil, web.Fail(err)
	}
	return tok, nil
}

// auth wraps a handler: it authenticates the request and keeps the token for tokenFrom.
func auth(next Handler) Handler {
	return func(r *web.Request) *web.Response {
		tok, res := authenticate(r)
		if res != nil {
			return res
		}
		if tok != nil {
			r = r.WithContext(context.WithValue(r.Context(), tokenKey{}, tok))
		}
		return next(r)
	}
}

// read wraps a read route: like auth, and without a token it answers 401 unless the site allows
// public reads (Site.PublicRead, BUILDY_MANAGED_PUBLIC_READ=1).
func (a *api) read(next Handler) Handler {
	return auth(func(r *web.Request) *web.Response {
		if !a.site.PublicRead && tokenFrom(r) == nil {
			return unauthorized()
		}
		return next(r)
	})
}

// require wraps a handler that needs a token with scope: 401 without a token, 403 without the scope.
func require(scope string, next Handler) Handler {
	return auth(func(r *web.Request) *web.Response {
		tok := tokenFrom(r)
		if tok == nil {
			return unauthorized()
		}
		if !tok.Can(scope) {
			return forbidden(scope)
		}
		return next(r)
	})
}

// tokenFrom is the token auth kept (nil = the public).
func tokenFrom(ctx context.Context) *Token {
	t, _ := ctx.Value(tokenKey{}).(*Token)
	return t
}
