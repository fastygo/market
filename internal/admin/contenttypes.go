package admin

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"go.laravel.com/db"

	"github.com/fastygo/market/internal/text"
)

// ContentType is a runtime type defined in the panel; its records live in content_records.
type ContentType struct {
	ID          string  `json:"id"`
	Slug        string  `json:"slug"`
	Name        string  `json:"name"`
	Description string  `json:"description"`
	Icon        string  `json:"icon"`
	Fields      []Field `json:"fields"`
}

func contentTypeOf(row Record) *ContentType {
	if row == nil {
		return nil
	}
	ct := &ContentType{
		ID:          Display(row["id"]),
		Slug:        Display(row["slug"]),
		Name:        Display(row["name"]),
		Description: Display(row["description"]),
		Icon:        Display(row["icon"]),
	}
	if ct.Icon == "" {
		ct.Icon = "database"
	}
	_ = json.Unmarshal([]byte(Display(row["fields_json"])), &ct.Fields)
	return ct
}

// AllContentTypes lists the content types by name.
func AllContentTypes(ctx context.Context) ([]ContentType, error) {
	rows, err := Rows(ctx, db.Table("content_types").OrderBy("name").OrderBy("id"))
	if err != nil {
		return nil, err
	}
	out := make([]ContentType, 0, len(rows))
	for _, r := range rows {
		out = append(out, *contentTypeOf(r))
	}
	return out, nil
}

// FindContentType returns the type with id, or nil.
func FindContentType(ctx context.Context, id string) (*ContentType, error) {
	row, err := First(ctx, db.Table("content_types").WhereEq("id", id))
	return contentTypeOf(row), err
}

// FindContentTypeBySlug returns the type with slug, or nil.
func FindContentTypeBySlug(ctx context.Context, slug string) (*ContentType, error) {
	row, err := First(ctx, db.Table("content_types").WhereEq("slug", slug))
	return contentTypeOf(row), err
}

// StatusChoices are the draft/published states of content records.
var StatusChoices = Choices("draft", "Draft", "published", "Published")

// RecordFields are the fields a record of the type stores: the type's own, plus a status select
// (draft, published) unless the type declares one.
func (ct ContentType) RecordFields() []Field {
	fields := append([]Field(nil), ct.Fields...)
	for _, f := range fields {
		if f.Name == "status" {
			return fields
		}
	}
	return append(fields, SelectField("status", StatusChoices).WithDefault("draft").Req())
}

// TypeValues are what a content type save writes (the panel's form or the managed API).
type TypeValues struct {
	Name, Slug, Description, Icon string
	// Fields come from BuildFields.
	Fields []Field
}

// SlugTaken reports whether another content type (not except) has slug.
func SlugTaken(ctx context.Context, slug, except string) (bool, error) {
	taken := db.Table("content_types").WhereEq("slug", slug)
	if except != "" {
		taken = taken.WhereNe("id", except)
	}
	return taken.Exists(ctx)
}

// SaveContentType inserts (id "") or updates a content type and returns its id. Validation is the
// caller's.
func SaveContentType(ctx context.Context, id string, v TypeValues) (string, error) {
	raw, _ := json.Marshal(v.Fields)
	now := Now()
	icon := strings.TrimSpace(v.Icon)
	if icon == "" {
		icon = "database"
	}
	values := db.Values{"name": v.Name, "slug": v.Slug, "description": v.Description, "icon": icon, "fields_json": string(raw), "updated_at": now}
	if id != "" {
		_, err := db.Table("content_types").WhereEq("id", id).Update(ctx, values)
		return id, err
	}
	id = NewID()
	values["id"], values["created_at"] = id, now
	return id, db.Table("content_types").Insert(ctx, values)
}

// DeleteContentType removes a content type and its records.
func DeleteContentType(ctx context.Context, id string) error {
	return db.Transaction(ctx, func(ctx context.Context) error {
		if _, err := db.Table("content_records").WhereEq("type_id", id).Delete(ctx); err != nil {
			return err
		}
		_, err := db.Table("content_types").WhereEq("id", id).Delete(ctx)
		return err
	})
}

// Resource builds the admin resource of the type.
func (ct ContentType) Resource() Resource {
	fields := ct.RecordFields()
	title := "id"
	for _, f := range fields {
		if f.Kind == Text && (f.Name == "title" || f.Name == "name") {
			title = f.Name
			break
		}
	}
	if title == "id" {
		for _, f := range fields {
			if f.Kind == Text {
				title = f.Name
				break
			}
		}
	}
	table := NewTable().SortBy("created_at", true)
	n := 0
	for _, f := range fields {
		if f.Name == "status" || n == 3 {
			continue
		}
		n++
		var c Column
		switch f.Kind {
		case Boolean:
			c = BooleanColumn(f.Name)
		case Money:
			c = MoneyColumn(f.Name)
		case Image:
			c = ImageColumn(f.Name)
		case Date, Datetime:
			c = DateColumn(f.Name)
		case Number:
			c = NumberColumn(f.Name)
		case Select:
			c = BadgeColumn(f.Name)
		case Relation:
			c = NewColumn(f.Name, ColRelation)
			c.Relation = f.Relation
		default:
			c = TextColumn(f.Name)
		}
		c = c.WithLabel(f.Label).Sort()
		switch f.Kind {
		case Text, Email, Slug, Textarea, Markdown:
			c = c.Search()
		}
		table.Columns = append(table.Columns, c)
	}
	table.Columns = append(table.Columns,
		BadgeColumn("status").WithTones("published", "success", "draft", "warning").Sort(),
		DateColumn("updated_at").WithLabel("Updated").Sort(),
	)
	table = table.WithFilters(SelectFilter("status", StatusChoices)).
		WithBulk(SetAction("publish", "Publish", "status", "published"), SetAction("unpublish", "Move to draft", "status", "draft"))
	r := NewResource("content_records").WithSlug(ct.Slug).Labels(ct.Name, ct.Name).WithIcon(ct.Icon).
		InGroup("Content types").Fields(fields...).List(table).Title(title).Public("/c/" + ct.Slug + "/{id}")
	r.Source = Source{TypeID: ct.ID}
	r.ContentTypeID = ct.ID
	return r
}

// ParseOptions reads "draft:Draft, published:Published" (comma or newline separated).
func ParseOptions(text string) []Choice {
	var out []Choice
	for item := range strings.FieldsFuncSeq(text, func(r rune) bool { return r == ',' || r == '\n' }) {
		item = strings.TrimSpace(item)
		if item == "" {
			continue
		}
		if v, l, ok := strings.Cut(item, ":"); ok {
			out = append(out, Choice{Value: strings.TrimSpace(v), Label: strings.TrimSpace(l)})
		} else {
			out = append(out, Choice{Value: item, Label: item})
		}
	}
	return out
}

// OptionsText writes options back as "value:Label, ...".
func OptionsText(options []Choice) string {
	parts := make([]string, 0, len(options))
	for _, o := range options {
		parts = append(parts, o.Value+":"+o.Label)
	}
	return strings.Join(parts, ", ")
}

// ParseRelation reads "companies.name" or "type:authors.title".
func ParseRelation(text string) *RelationTarget {
	text = strings.TrimSpace(text)
	contentType := false
	if rest, ok := strings.CutPrefix(text, "type:"); ok {
		contentType, text = true, rest
	}
	target, label, ok := strings.Cut(text, ".")
	if !ok {
		label = "name"
		if contentType {
			label = "title"
		}
	}
	valid := IsIdentifier(target)
	if contentType {
		valid = IsSlug(target)
	}
	if !valid || label == "" || !IsIdentifier(label) {
		return nil
	}
	return &RelationTarget{Target: target, Label: label, ContentType: contentType}
}

// RelationText writes a relation back as text.
func RelationText(r *RelationTarget) string {
	switch {
	case r == nil:
		return ""
	case r.ContentType:
		return "type:" + r.Target + "." + r.Label
	default:
		return r.Target + "." + r.Label
	}
}

// FieldRow is one row of the field builder.
type FieldRow struct {
	Name     string `json:"name"`
	Label    string `json:"label"`
	Type     string `json:"type"`
	Required bool   `json:"required"`
	Options  string `json:"options"`
	Relation string `json:"relation"`
	Help     string `json:"help"`
}

var reservedFieldNames = []string{"id", "type_id", "created_at", "updated_at"}

// BuildFields turns builder rows into fields; empty rows are skipped.
func BuildFields(rows []FieldRow) ([]Field, Errors) {
	errs := Errors{}
	var fields []Field
	for i, row := range rows {
		name := strings.TrimSpace(row.Name)
		if name == "" {
			continue
		}
		key := fmt.Sprintf("fields.%d.", i)
		if !IsIdentifier(name) || slices.Contains(reservedFieldNames, name) {
			errs[key+"name"] = text.T("admin.field_name_rule")
			continue
		}
		if slices.ContainsFunc(fields, func(f Field) bool { return f.Name == name }) {
			errs[key+"name"] = text.T("admin.field_name_unique")
			continue
		}
		kind, ok := ParseFieldType(row.Type)
		if !ok {
			errs[key+"type"] = text.T("admin.field_type_required")
			continue
		}
		f := NewField(name, kind)
		if l := strings.TrimSpace(row.Label); l != "" {
			f.Label = l
		}
		f.Required = row.Required
		f.Help = strings.TrimSpace(row.Help)
		switch kind {
		case Select:
			f.Options = ParseOptions(row.Options)
			if len(f.Options) == 0 {
				errs[key+"options"] = "A select needs options, like draft:Draft, published:Published."
			}
		case Relation, RelationMany:
			f.Relation = ParseRelation(row.Relation)
			if f.Relation == nil {
				errs[key+"relation"] = "A relation needs a target like companies.name or type:authors.title."
			}
		case Slug:
			for _, other := range fields {
				if other.Kind == Text {
					f.Source = other.Name
					break
				}
			}
			f.Unique = true
		}
		fields = append(fields, f)
	}
	if len(fields) == 0 {
		errs["fields"] = text.T("admin.fields_required")
	}
	if len(errs) > 0 {
		return nil, errs
	}
	return fields, nil
}

// ReservedSlugs are the panel's own paths under /admin: no content type takes them.
var ReservedSlugs = []string{"types", "media", "login", "logout"}
