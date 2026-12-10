// Package migrations defines the schema, one file per migration (the same names as the Rust twin's
// database/migrations). Every table keeps the portable contract of the starter
// (docs/contracts.md): text ULID ids, ISO-8601 text timestamps, money as BIGINT minor units,
// booleans as BIGINT 0/1 and JSON as text, so the same data moves between SQLite and PostgreSQL.
// Migrations only go forward. A single-preset export (scripts/export-preset.sh) deletes the other
// presets' files; each file registers itself, so nothing else changes.
package migrations

import (
	"cmp"
	"context"
	"slices"

	"go.laravel.com/db"
	"go.laravel.com/schema"
)

// All lists the migrations, ordered by name.
var All []db.Migration

func register(name string, run func(ctx context.Context) error) {
	All = append(All, db.Migration{Name: name, Run: run})
	slices.SortFunc(All, func(a, b db.Migration) int { return cmp.Compare(a.Name, b.Name) })
}

// key is the text ULID primary key (Rust: admin::migrate::id).
func key(t *schema.Blueprint) { t.Text("id"); t.Primary("id") }

// stamps are created_at and updated_at as ISO-8601 text (Rust: admin::migrate::timestamps).
func stamps(t *schema.Blueprint) {
	t.Text("created_at")
	t.Text("updated_at")
}

// ref is a nullable text foreign key that becomes NULL when the parent goes.
//
//lint:ignore U1000 every preset but kanban uses it; a kanban-only export keeps it unused.
func ref(t *schema.Blueprint, column, table string) {
	t.Text(column).Nullable().References(table).NullOnDelete()
}

// owned is a required text foreign key deleted with its parent.
func owned(t *schema.Blueprint, column, table string) {
	t.Text(column).References(table).CascadeOnDelete()
}
