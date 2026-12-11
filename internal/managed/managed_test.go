package managed

import (
	"slices"
	"testing"

	"github.com/buildytech/mcp/contract"
)

func TestScopesAddOrdersRead(t *testing.T) {
	if !slices.Contains(Scopes, "orders:read") {
		t.Fatalf("Scopes lack orders:read: %v", Scopes)
	}
	if Scopes[len(Scopes)-1] != "tokens:write" {
		t.Fatalf("tokens:write must stay last: %v", Scopes)
	}
	for _, s := range contract.Must().ScopeNames() {
		if !slices.Contains(Scopes, s) {
			t.Fatalf("contract scope %s missing", s)
		}
	}
	if slices.Contains(AgentScopes, "tokens:write") {
		t.Fatal("agent tokens must not manage tokens")
	}
	if slices.Contains(AgentScopes, "orders:read") {
		t.Fatal("a token without a scope list must not read orders (customer emails)")
	}
	if _, err := NormalizeScopes([]string{"orders:read", "entries:read"}); err != nil {
		t.Fatal(err)
	}
	if _, err := NormalizeScopes([]string{"types:write"}); err == nil {
		t.Fatal("types:write is a starter scope, not the market's")
	}
}

func TestTokenCan(t *testing.T) {
	tok := &Token{Scopes: []string{"entries:write", "orders:read"}}
	for scope, want := range map[string]bool{"entries:read": true, "entries:write": true, "orders:read": true, "comments:read": false, "tokens:write": false} {
		if tok.Can(scope) != want {
			t.Errorf("Can(%s) = %v, want %v", scope, !want, want)
		}
	}
	var none *Token
	if none.Can("entries:read") {
		t.Error("no token reads drafts")
	}
}

// The MCP server covers the contract exactly (buildytech/mcp New refuses a missing handler).
func TestMCPCoversContract(t *testing.T) {
	if _, err := (&api{site: Site{Title: "Market", Version: "0.1.0"}}).mcpServer(); err != nil {
		t.Fatal(err)
	}
}

func TestStampsAndPaging(t *testing.T) {
	if got := stampOut("2026-12-11 10:00:00.000Z"); got != "2026-12-11T10:00:00.000Z" {
		t.Errorf("PocketBase stamp: %q", got)
	}
	if got := required("", ""); got == "" {
		t.Error("required stamps are never empty")
	}
	l := pageOf(Query{Page: 2, PerPage: 2}, []int{1, 2, 3})
	if l.Total != 3 || len(l.Data) != 1 || l.Data[0] != 3 {
		t.Errorf("page 2: %+v", l)
	}
	if l := pageOf(Query{Page: 9}, []int{1}); l.Data == nil || len(l.Data) != 0 {
		t.Errorf("past the end: %+v", l)
	}
	if normLocale("ru-RU") != "ru-RU" || normLocale("bad locale") != "en" {
		t.Error("normLocale")
	}
}
