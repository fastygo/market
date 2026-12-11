package managed

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"go.laravel.com/db"

	"go.laravel.com/str"

	"github.com/buildytech/mcp/contract"
)

// Scopes are the token scopes: the BuildY MCP contract's (github.com/buildytech/mcp v0.3.0, incl.
// types:read / types:write) and the market's own orders:read (the order routes; ui8kit/contract
// openapi.json lists them), before tokens:write. A :write scope implies the :read scope of the
// same resource.
var Scopes = withMarketScopes(contract.Must().ScopeNames())

// marketScopes are the scopes of market routes the MCP contract has no tool for: orders:read
// (GET /orders, GET /orders/{id}: customer emails are personal data, so no anonymous read).
var marketScopes = []string{"orders:read"}

func withMarketScopes(names []string) []string {
	out := slices.DeleteFunc(slices.Clone(names), func(s string) bool { return slices.Contains(marketScopes, s) })
	at := slices.Index(out, "tokens:write")
	if at < 0 {
		at = len(out)
	}
	return slices.Insert(out, at, marketScopes...)
}

// ExplicitScopes are given only when asked for by name (ui8kit/contract EXPLICIT_SCOPES_V1):
// personal data of customers (orders:read) and users (users:read; the market serves no users
// routes) and token management. A token created without a scope list never has them.
var ExplicitScopes = []string{"orders:read", "users:read", "tokens:write"}

// AgentScopes are the scopes of a day-to-day content agent (a token created without a scope list):
// every scope but ExplicitScopes.
var AgentScopes = slices.DeleteFunc(slices.Clone(Scopes), func(s string) bool { return slices.Contains(ExplicitScopes, s) })

const (
	// TokenPrefix starts every secret ("bty_" + 10-char lookup prefix + "_" + secret).
	TokenPrefix = "bty_"
	// DefaultTokenDays is the default expiry.
	DefaultTokenDays = 90
	// MaxTokenDays is the longest expiry a token can have.
	MaxTokenDays = 365
	tokensTable  = "api_tokens"
	alphabet     = "abcdefghijklmnopqrstuvwxyz0123456789"
)

// Token is a stored token as the API lists it: never the secret, never the hash.
type Token struct {
	ID         string   `json:"id"`
	Name       string   `json:"name"`
	Prefix     string   `json:"prefix"`
	Scopes     []string `json:"scopes"`
	ExpiresAt  string   `json:"expires_at"`
	RevokedAt  string   `json:"revoked_at,omitempty"`
	LastUsedAt string   `json:"last_used_at,omitempty"`
	CreatedAt  string   `json:"created_at"`
}

// Can reports whether the token grants scope (a :write scope grants the matching :read).
func (t *Token) Can(scope string) bool {
	if t == nil {
		return false
	}
	if slices.Contains(t.Scopes, scope) {
		return true
	}
	if res, ok := strings.CutSuffix(scope, ":read"); ok {
		return slices.Contains(t.Scopes, res+":write")
	}
	return false
}

// ErrBadToken is a missing, malformed, unknown, revoked or expired token (401).
var ErrBadToken = errors.New("invalid or expired token")

func random(n int) string {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	out := make([]byte, n)
	for i, c := range b {
		out[i] = alphabet[int(c)%len(alphabet)]
	}
	return string(out)
}

func hashOf(secret string) string {
	sum := sha256.Sum256([]byte(secret))
	return hex.EncodeToString(sum[:])
}

// NormalizeScopes checks and sorts scopes (empty = an error).
func NormalizeScopes(in []string) ([]string, error) {
	var out []string
	for _, s := range in {
		s = strings.TrimSpace(s)
		if s == "" {
			continue
		}
		if !slices.Contains(Scopes, s) {
			return nil, fmt.Errorf("unknown scope %q (known: %s)", s, strings.Join(Scopes, ", "))
		}
		if !slices.Contains(out, s) {
			out = append(out, s)
		}
	}
	if len(out) == 0 {
		return nil, errors.New("a token needs at least one scope")
	}
	slices.Sort(out)
	return out, nil
}

func stampAt(t time.Time) string { return t.UTC().Format("2006-01-02T15:04:05Z") }

// Issue creates a token and answers its secret (shown once; only its SHA-256 is stored).
func Issue(ctx context.Context, name string, scopes []string, days int) (string, Token, error) {
	name = strings.TrimSpace(name)
	if name == "" || len(name) > 100 {
		return "", Token{}, errors.New("a token needs a name of 1 to 100 characters")
	}
	scopes, err := NormalizeScopes(scopes)
	if err != nil {
		return "", Token{}, err
	}
	if days <= 0 {
		days = DefaultTokenDays
	}
	if days > MaxTokenDays {
		return "", Token{}, fmt.Errorf("a token expires in at most %d days", MaxTokenDays)
	}
	now := time.Now()
	prefix := random(10)
	secret := TokenPrefix + prefix + "_" + random(40)
	t := Token{ID: str.ULID(), Name: name, Prefix: TokenPrefix + prefix, Scopes: scopes,
		ExpiresAt: stampAt(now.Add(time.Duration(days) * 24 * time.Hour)), CreatedAt: stampAt(now)}
	raw, _ := json.Marshal(scopes)
	err = db.Table(tokensTable).Insert(ctx, db.Values{
		"id": t.ID, "name": t.Name, "prefix": t.Prefix, "token_hash": hashOf(secret), "scopes": string(raw),
		"expires_at": t.ExpiresAt, "created_at": t.CreatedAt,
	})
	if err != nil {
		return "", Token{}, err
	}
	return secret, t, nil
}

// tokenRow is one row of the tokens table.
type tokenRow struct {
	ID         string         `db:"id"`
	Name       string         `db:"name"`
	Prefix     string         `db:"prefix"`
	TokenHash  string         `db:"token_hash"`
	Scopes     sql.NullString `db:"scopes"`
	ExpiresAt  sql.NullString `db:"expires_at"`
	RevokedAt  sql.NullString `db:"revoked_at"`
	LastUsedAt sql.NullString `db:"last_used_at"`
	CreatedAt  sql.NullString `db:"created_at"`
}

const tokenColumns = "id, name, prefix, token_hash, scopes, expires_at, revoked_at, last_used_at, created_at"

func tokenOf(rec tokenRow) Token {
	t := Token{ID: rec.ID, Name: rec.Name, Prefix: rec.Prefix, ExpiresAt: rec.ExpiresAt.String,
		RevokedAt: rec.RevokedAt.String, LastUsedAt: rec.LastUsedAt.String, CreatedAt: rec.CreatedAt.String}
	_ = json.Unmarshal([]byte(rec.Scopes.String), &t.Scopes)
	if t.Scopes == nil {
		t.Scopes = []string{}
	}
	return t
}

// ListTokens answers every token, newest first (revoked and expired ones too).
func ListTokens(ctx context.Context) ([]Token, error) {
	var rows []tokenRow
	if err := db.SelectInto(ctx, &rows, "SELECT "+tokenColumns+" FROM "+tokensTable+" ORDER BY created_at DESC, id DESC"); err != nil {
		return nil, err
	}
	out := make([]Token, 0, len(rows))
	for _, rec := range rows {
		out = append(out, tokenOf(rec))
	}
	return out, nil
}

// Revoke revokes a token at once (false when there is no such active token).
func Revoke(ctx context.Context, id string) (bool, error) {
	n, err := db.Table(tokensTable).WhereEq("id", id).WhereNull("revoked_at").Update(ctx, db.Values{"revoked_at": stampAt(time.Now())})
	return n > 0, err
}

// Authenticate answers the active token of a bearer secret, or ErrBadToken.
func Authenticate(ctx context.Context, secret string) (*Token, error) {
	secret = strings.TrimSpace(secret)
	rest, ok := strings.CutPrefix(secret, TokenPrefix)
	if !ok || len(rest) != 51 || rest[10] != '_' {
		return nil, ErrBadToken
	}
	var recs []tokenRow
	if err := db.SelectInto(ctx, &recs, "SELECT "+tokenColumns+" FROM "+tokensTable+" WHERE prefix = ? LIMIT 1", TokenPrefix+rest[:10]); err != nil {
		return nil, err
	}
	if len(recs) == 0 || subtle.ConstantTimeCompare([]byte(recs[0].TokenHash), []byte(hashOf(secret))) != 1 {
		return nil, ErrBadToken
	}
	t := tokenOf(recs[0])
	now := time.Now()
	if t.RevokedAt != "" || t.ExpiresAt <= stampAt(now) {
		return nil, ErrBadToken
	}
	// last_used_at at most once a minute: a busy agent does not write on every read.
	if t.LastUsedAt == "" || t.LastUsedAt < stampAt(now.Add(-time.Minute)) {
		t.LastUsedAt = stampAt(now)
		_, _ = db.Table(tokensTable).WhereEq("id", t.ID).Update(ctx, db.Values{"last_used_at": t.LastUsedAt})
	}
	return &t, nil
}
