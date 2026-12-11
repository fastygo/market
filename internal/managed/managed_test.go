package managed

import (
	"encoding/json"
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
	// contract 0.3.0 scopes (buildytech/mcp v0.3.0)
	if _, err := NormalizeScopes([]string{"types:read", "types:write"}); err != nil {
		t.Fatal(err)
	}
	// users:read is explicit in the contract but the market serves no users routes
	if _, err := NormalizeScopes([]string{"users:read"}); err == nil {
		t.Fatal("users:read: the market serves no users routes")
	}
	for _, s := range ExplicitScopes {
		if slices.Contains(AgentScopes, s) {
			t.Fatalf("explicit scope %s in the default agent scopes %v", s, AgentScopes)
		}
	}
}

// TestVendoredToolsMatchMCP: /api/v1/mcp-tools.json (ui8kit/contract) and the go.mod pin of
// github.com/buildytech/mcp name the same tools and scopes.
func TestVendoredToolsMatchMCP(t *testing.T) {
	var doc struct {
		Version string `json:"version"`
		Source  struct {
			Tag string `json:"tag"`
		} `json:"source"`
		Scopes []struct {
			Name string `json:"name"`
		} `json:"scopes"`
		Tools []struct {
			Name string `json:"name"`
		} `json:"tools"`
		Proposed any `json:"proposed"`
	}
	if err := json.Unmarshal(mcpToolsJSON, &doc); err != nil {
		t.Fatal(err)
	}
	c := contract.Must()
	if doc.Version != c.Version || doc.Source.Tag != "v"+c.Version {
		t.Fatalf("vendored mcp-tools.json %s (tag %s) != buildytech/mcp %s", doc.Version, doc.Source.Tag, c.Version)
	}
	if doc.Proposed != nil {
		t.Fatal("the served file carries no proposed tools")
	}
	var names []string
	for _, tool := range doc.Tools {
		names = append(names, tool.Name)
		if _, ok := handlers[tool.Name]; !ok {
			t.Errorf("no handler for the served tool %s", tool.Name)
		}
	}
	if len(names) != len(c.Tools) {
		t.Fatalf("vendored %d tools, buildytech/mcp %d", len(names), len(c.Tools))
	}
	for _, s := range doc.Scopes {
		if !slices.Contains(Scopes, s.Name) {
			t.Errorf("served scope %s is not a market scope", s.Name)
		}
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
