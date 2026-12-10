package admin

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"go.laravel.com/web"
)

// InputFunc validates a request with a typed input (r.Validate) and returns its values.
type InputFunc func(r *web.Request) (Record, error)

// TypedInput validates with T's Rules (r.Validate[T]) and turns T into a Record by its json tags.
// Only the keys T declares are then coerced through the form fields.
func TypedInput[T any]() InputFunc {
	return func(r *web.Request) (Record, error) {
		input, err := r.Validate[T]()
		if err != nil {
			return nil, err
		}
		return jsonRecord(input)
	}
}

// Resource is one admin section: a table (or content type) with a form and a list.
type Resource struct {
	Slug        string
	Label       string
	Plural      string
	Icon        string
	Group       string
	Sort        int
	Source      Source
	Form        []Field
	Table       Table
	TitleColumn string
	Input       InputFunc
	ReadOnly    bool
	Timestamps  bool
	// PublicURL is a pattern like /posts/{slug} for the "View" link.
	PublicURL string
	// ContentTypeID is set for runtime content types.
	ContentTypeID string
}

// NewResource is a resource over table (a plain identifier), slug table-with-dashes.
func NewResource(table string) Resource {
	if !IsIdentifier(table) {
		panic(fmt.Sprintf("admin: %q is not a plain SQL identifier", table))
	}
	label := Humanize(table)
	return Resource{
		Slug:        strings.ReplaceAll(table, "_", "-"),
		Label:       strings.TrimSuffix(label, "s"),
		Plural:      label,
		Icon:        "layers",
		Source:      Source{Table: table},
		Table:       NewTable(),
		TitleColumn: "name",
		Timestamps:  true,
	}
}

// Labels sets the singular and plural labels.
func (r Resource) Labels(singular, plural string) Resource {
	r.Label, r.Plural = singular, plural
	return r
}

// WithSlug sets the URL slug.
func (r Resource) WithSlug(slug string) Resource { r.Slug = slug; return r }

// WithIcon sets the Lucide icon name.
func (r Resource) WithIcon(icon string) Resource { r.Icon = icon; return r }

// InGroup sets the sidebar group.
func (r Resource) InGroup(group string) Resource { r.Group = group; return r }

// Order sets the sidebar order.
func (r Resource) Order(n int) Resource { r.Sort = n; return r }

// Fields sets the form.
func (r Resource) Fields(fields ...Field) Resource { r.Form = fields; return r }

// List sets the table.
func (r Resource) List(t Table) Resource { r.Table = t; return r }

// Title sets the column used as a record's title.
func (r Resource) Title(column string) Resource { r.TitleColumn = column; return r }

// WithInput validates with a typed input before coercion.
func (r Resource) WithInput(f InputFunc) Resource { r.Input = f; return r }

// ReadOnlyResource is listed but never written, by any role.
func (r Resource) ReadOnlyResource() Resource { r.ReadOnly = true; return r }

// WithoutTimestamps skips created_at/updated_at.
func (r Resource) WithoutTimestamps() Resource { r.Timestamps = false; return r }

// Public sets the public URL pattern ({slug} and {id} are replaced).
func (r Resource) Public(pattern string) Resource { r.PublicURL = pattern; return r }

// Field returns the form field name.
func (r Resource) Field(name string) (Field, bool) {
	i := slices.IndexFunc(r.Form, func(f Field) bool { return f.Name == name })
	if i < 0 {
		return Field{}, false
	}
	return r.Form[i], true
}

// PublicLink is the public URL of rec, or "".
func (r Resource) PublicLink(rec Record) string {
	url := r.PublicURL
	if url == "" {
		return ""
	}
	for _, key := range []string{"slug", "id"} {
		needle := "{" + key + "}"
		if strings.Contains(url, needle) {
			v := Display(rec[key])
			if v == "" {
				return ""
			}
			url = strings.ReplaceAll(url, needle, v)
		}
	}
	return url
}

// Widget is a dashboard stat: a resource count or a custom value.
type Widget struct {
	Label    string
	Resource string
	Value    func(ctx context.Context) (string, error)
}

// CountWidget counts the rows of a resource.
func CountWidget(label, resource string) Widget { return Widget{Label: label, Resource: resource} }

// StatWidget shows a computed value.
func StatWidget(label string, value func(ctx context.Context) (string, error)) Widget {
	return Widget{Label: label, Value: value}
}

// NavLink is an extra sidebar link.
type NavLink struct {
	Label string
	URL   string
	Icon  string
}

// Panel is the admin: brand, resources, dashboard widgets, links.
type Panel struct {
	Brand        string
	Path         string
	Resources    []Resource
	Widgets      []Widget
	Links        []NavLink
	ContentTypes bool
}

// NewPanel is an empty panel at /admin with content types on.
func NewPanel(brand string) *Panel {
	return &Panel{Brand: brand, Path: "/admin", ContentTypes: true}
}

// Add registers resources; slugs must be unique.
func (p *Panel) Add(resources ...Resource) *Panel {
	for _, r := range resources {
		if _, ok := p.Find(r.Slug); ok {
			panic(fmt.Sprintf("admin: two resources use the slug %q", r.Slug))
		}
		p.Resources = append(p.Resources, r)
	}
	return p
}

// Widget adds dashboard widgets.
func (p *Panel) Widget(widgets ...Widget) *Panel { p.Widgets = append(p.Widgets, widgets...); return p }

// Link adds a sidebar link.
func (p *Panel) Link(label, url, icon string) *Panel {
	p.Links = append(p.Links, NavLink{Label: label, URL: url, Icon: icon})
	return p
}

// Find returns the resource with slug.
func (p *Panel) Find(slug string) (Resource, bool) {
	for _, r := range p.Resources {
		if r.Slug == slug {
			return r, true
		}
	}
	return Resource{}, false
}

// jsonRecord turns a typed input into a Record by its json tags.
func jsonRecord(v any) (Record, error) {
	raw, err := json.Marshal(v)
	if err != nil {
		return nil, err
	}
	out := Record{}
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, err
	}
	return out, nil
}
