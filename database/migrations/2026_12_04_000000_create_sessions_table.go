package migrations

import (
	"context"

	"go.laravel.com/schema"
)

// The sessions table of the database session store. The framework's session.CreateTable types
// user_id as BIGINT, which SQLite accepts for any value but PostgreSQL rejects for the starter's
// ULID user ids, so the table is declared here with the same columns and a text user_id (the
// database store writes the id as a string). The table is "sessions" (the framework default;
// SESSION_TABLE is not supported). No cache tables: CACHE_STORE is memory, as in the Rust twin.
func init() { register("2026_12_04_000000_create_sessions_table", createSessionsTable) }

func createSessionsTable(ctx context.Context) error {
	return schema.Create(ctx, "sessions", func(t *schema.Blueprint) {
		t.Text("id").Primary()
		t.Text("user_id").Nullable().Index()
		t.Text("ip_address").Nullable()
		t.Text("user_agent").Nullable()
		t.LongText("payload")
		t.Timestamp("last_activity").Index()
	})
}
