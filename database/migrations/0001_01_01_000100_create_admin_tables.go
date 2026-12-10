package migrations

import (
	"context"

	"go.laravel.com/db"
	"go.laravel.com/schema"
)

// Admin core schema: admin users, runtime content types and records, media library.
func init() { register("0001_01_01_000100_create_admin_tables", createAdminTables) }

func createAdminTables(ctx context.Context) error {
	if err := schema.Create(ctx, "admin_users", func(t *schema.Blueprint) {
		key(t)
		t.Text("email").Unique()
		t.Text("name").Default("")
		t.Text("role").Default("editor")
		t.Text("provider").Default("local")
		t.Text("external_id").Nullable().Unique()
		t.Text("password_hash").Nullable()
		stamps(t)
	}); err != nil {
		return err
	}
	if err := schema.Create(ctx, "content_types", func(t *schema.Blueprint) {
		key(t)
		t.Text("slug").Unique()
		t.Text("name")
		t.Text("description").Default("")
		t.Text("icon").Default("database")
		t.Text("fields_json").Default("[]")
		stamps(t)
	}); err != nil {
		return err
	}
	if err := schema.Create(ctx, "content_records", func(t *schema.Blueprint) {
		key(t)
		owned(t, "type_id", "content_types")
		t.Text("title").Default("")
		t.Text("slug").Nullable()
		t.Text("status").Default("draft")
		t.Text("data_json").Default("{}")
		stamps(t)
		t.Index("type_id", "status")
		t.Unique("type_id", "slug")
	}); err != nil {
		return err
	}
	return schema.Create(ctx, "media", func(t *schema.Blueprint) {
		key(t)
		t.Text("path").Unique()
		t.Text("original_name").Default("")
		t.Text("mime").Default("")
		t.BigInteger("size").Default(db.Raw("0"))
		t.Text("alt").Default("")
		t.Text("created_at")
	})
}
