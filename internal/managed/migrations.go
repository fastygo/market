package managed

import (
	"context"

	"go.laravel.com/db"
	"go.laravel.com/schema"
)

// Migrations are the API's tables (the starter's api_tokens, same columns).
var Migrations = []db.Migration{
	{Name: "2026_12_11_100001_managed_create_api_tokens", Run: createAPITokens},
}

func createAPITokens(ctx context.Context) error {
	if ok, err := schema.HasTable(ctx, tokensTable); err != nil || ok {
		return err
	}
	return schema.Create(ctx, tokensTable, func(t *schema.Blueprint) {
		t.Text("id").Primary()
		t.Text("name")
		t.Text("prefix").Unique()
		t.Text("token_hash")
		t.Text("scopes").Default("[]")
		t.Text("expires_at")
		t.Text("revoked_at").Nullable()
		t.Text("last_used_at").Nullable()
		t.Text("created_at")
	})
}
