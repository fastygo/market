package admin

import (
	"strings"

	"github.com/fastygo/market/internal/text"
)

// FieldType is one of the form field kinds the panel knows. Adding one: see .cursor/skills/add-field-type.
type FieldType string

// The field types, in the order the content type builder lists them.
const (
	Text         FieldType = "text"
	Email        FieldType = "email"
	URL          FieldType = "url"
	Textarea     FieldType = "textarea"
	Markdown     FieldType = "markdown"
	Number       FieldType = "number"
	Money        FieldType = "money"
	Select       FieldType = "select"
	Relation     FieldType = "relation"
	RelationMany FieldType = "relation_many"
	Boolean      FieldType = "boolean"
	Date         FieldType = "date"
	Datetime     FieldType = "datetime"
	Image        FieldType = "image"
	File         FieldType = "file"
	Slug         FieldType = "slug"
	JSON         FieldType = "json"
	Color        FieldType = "color"
)

// FieldTypes lists every field type.
var FieldTypes = []FieldType{Text, Email, URL, Textarea, Markdown, Number, Money, Select, Relation, RelationMany, Boolean, Date, Datetime, Image, File, Slug, JSON, Color}

// ParseFieldType returns the type with this name.
func ParseFieldType(name string) (FieldType, bool) {
	for _, t := range FieldTypes {
		if string(t) == name {
			return t, true
		}
	}
	return "", false
}

// Choice is one option of a select field or filter.
type Choice struct {
	Value string `json:"value"`
	Label string `json:"label"`
}

// Choices builds options from value/label pairs.
func Choices(pairs ...string) []Choice {
	out := make([]Choice, 0, len(pairs)/2)
	for i := 0; i+1 < len(pairs); i += 2 {
		out = append(out, Choice{Value: pairs[i], Label: pairs[i+1]})
	}
	return out
}

// RelationTarget points a relation field at a table (label column) or a content type (label field).
type RelationTarget struct {
	Target      string `json:"target"`
	Label       string `json:"label"`
	ContentType bool   `json:"content_type"`
}

// Field describes one form input: static resources and runtime content types share it.
type Field struct {
	Name        string          `json:"name"`
	Label       string          `json:"label"`
	Kind        FieldType       `json:"kind"`
	Required    bool            `json:"required,omitempty"`
	Help        string          `json:"help,omitempty"`
	Placeholder string          `json:"placeholder,omitempty"`
	Options     []Choice        `json:"options,omitempty"`
	Relation    *RelationTarget `json:"relation,omitempty"`
	Source      string          `json:"source,omitempty"`
	Min         *float64        `json:"min,omitempty"`
	Max         *float64        `json:"max,omitempty"`
	MaxLength   int             `json:"max_length,omitempty"`
	Unique      bool            `json:"unique,omitempty"`
	Default     string          `json:"default,omitempty"`
	Wide        bool            `json:"wide,omitempty"`
}

// NewField builds a field of kind; the label is the humanized name.
func NewField(name string, kind FieldType) Field {
	return Field{Name: name, Label: Humanize(name), Kind: kind}
}

// SelectField is a select with fixed options.
func SelectField(name string, options []Choice) Field {
	f := NewField(name, Select)
	f.Options = options
	return f
}

// SlugField is a slug filled from source when left empty; slugs are unique.
func SlugField(name, source string) Field {
	f := NewField(name, Slug)
	f.Source = source
	f.Unique = true
	return f
}

// RelationField stores one id of table, labelled by its label column.
func RelationField(name, table, label string) Field {
	f := NewField(name, Relation)
	f.Relation = &RelationTarget{Target: table, Label: label}
	return f
}

// RelationManyField stores a JSON array of ids of table.
func RelationManyField(name, table, label string) Field {
	f := NewField(name, RelationMany)
	f.Relation = &RelationTarget{Target: table, Label: label}
	return f
}

// WithLabel sets the label.
func (f Field) WithLabel(label string) Field { f.Label = label; return f }

// Req marks the field required.
func (f Field) Req() Field { f.Required = true; return f }

// WithHelp sets the help text.
func (f Field) WithHelp(help string) Field { f.Help = help; return f }

// WithPlaceholder sets the placeholder.
func (f Field) WithPlaceholder(p string) Field { f.Placeholder = p; return f }

// MaxLen limits the length in characters.
func (f Field) MaxLen(n int) Field { f.MaxLength = n; return f }

// AtLeast sets the minimum number (money: in units, not cents).
func (f Field) AtLeast(n float64) Field { f.Min = &n; return f }

// AtMost sets the maximum number.
func (f Field) AtMost(n float64) Field { f.Max = &n; return f }

// Uniq requires a value no other row has.
func (f Field) Uniq() Field { f.Unique = true; return f }

// Full makes the input span the whole form row.
func (f Field) Full() Field { f.Wide = true; return f }

// WithDefault sets the value used when the input is empty.
func (f Field) WithDefault(v string) Field { f.Default = v; return f }

// Humanize turns snake_case into "Snake case".
func Humanize(name string) string {
	s := strings.TrimSuffix(strings.TrimSuffix(name, "_id"), "_ids")
	s = strings.ReplaceAll(s, "_", " ")
	if s == "" {
		return s
	}
	return strings.ToUpper(s[:1]) + s[1:]
}

// ColumnType is how a table cell is shown.
type ColumnType string

// The column types.
const (
	ColText     ColumnType = "text"
	ColBadge    ColumnType = "badge"
	ColBoolean  ColumnType = "boolean"
	ColMoney    ColumnType = "money"
	ColNumber   ColumnType = "number"
	ColDate     ColumnType = "date"
	ColImage    ColumnType = "image"
	ColRelation ColumnType = "relation"
)

// Column is one table column.
type Column struct {
	Name       string
	Label      string
	Kind       ColumnType
	Sortable   bool
	Searchable bool
	Tones      map[string]string
	Relation   *RelationTarget
}

// NewColumn builds a column of kind.
func NewColumn(name string, kind ColumnType) Column {
	return Column{Name: name, Label: Humanize(name), Kind: kind}
}

// TextColumn shows text (cut to 80 characters).
func TextColumn(name string) Column { return NewColumn(name, ColText) }

// BadgeColumn shows a badge; Tones maps values to badge tones.
func BadgeColumn(name string) Column { return NewColumn(name, ColBadge) }

// BooleanColumn shows Yes/No.
func BooleanColumn(name string) Column { return NewColumn(name, ColBoolean) }

// MoneyColumn shows cents as money in the row's currency.
func MoneyColumn(name string) Column { return NewColumn(name, ColMoney) }

// NumberColumn shows a number.
func NumberColumn(name string) Column { return NewColumn(name, ColNumber) }

// DateColumn shows the date part.
func DateColumn(name string) Column { return NewColumn(name, ColDate) }

// ImageColumn shows a thumbnail.
func ImageColumn(name string) Column { return NewColumn(name, ColImage) }

// RelationColumn shows the label of the related row.
func RelationColumn(name, table, label string) Column {
	c := NewColumn(name, ColRelation)
	c.Relation = &RelationTarget{Target: table, Label: label}
	return c
}

// WithLabel sets the header.
func (c Column) WithLabel(label string) Column { c.Label = label; return c }

// Sort makes the column sortable.
func (c Column) Sort() Column { c.Sortable = true; return c }

// Search makes the column searchable.
func (c Column) Search() Column { c.Searchable = true; return c }

// WithTones maps values to badge tones (success, warning, danger, info) as value/tone pairs.
func (c Column) WithTones(pairs ...string) Column {
	c.Tones = map[string]string{}
	for i := 0; i+1 < len(pairs); i += 2 {
		c.Tones[pairs[i]] = pairs[i+1]
	}
	return c
}

// Filter is a select filter above the table.
type Filter struct {
	Name    string
	Label   string
	Options []Choice
}

// SelectFilter filters by one of options.
func SelectFilter(name string, options []Choice) Filter {
	return Filter{Name: name, Label: Humanize(name), Options: options}
}

// BooleanFilter filters by 1/0.
func BooleanFilter(name string) Filter {
	return Filter{Name: name, Label: Humanize(name), Options: Choices("1", text.T("common.yes"), "0", text.T("common.no"))}
}

// ActionKind is what an action does.
type ActionKind int

// Action kinds.
const (
	// ActionDelete deletes the rows.
	ActionDelete ActionKind = iota
	// ActionSet sets one column to a value.
	ActionSet
)

// Action is a bulk or row action.
type Action struct {
	Name        string
	Label       string
	Destructive bool
	Kind        ActionKind
	Column      string
	Value       any
}

// DeleteAction deletes the selected rows.
func DeleteAction() Action {
	return Action{Name: "delete", Label: text.T("admin.delete"), Destructive: true, Kind: ActionDelete}
}

// SetAction sets column to value on the selected rows.
func SetAction(name, label, column string, value any) Action {
	return Action{Name: name, Label: label, Kind: ActionSet, Column: column, Value: value}
}

// Table is the list view of a resource.
type Table struct {
	Columns     []Column
	Filters     []Filter
	BulkActions []Action
	RowActions  []Action
	SortColumn  string
	SortDesc    bool
	PerPage     int
}

// NewTable has the delete bulk action, newest first, 20 rows per page.
func NewTable(columns ...Column) Table {
	return Table{Columns: columns, BulkActions: []Action{DeleteAction()}, SortColumn: "created_at", SortDesc: true, PerPage: 20}
}

// WithFilters adds filters.
func (t Table) WithFilters(filters ...Filter) Table {
	t.Filters = append(t.Filters, filters...)
	return t
}

// WithBulk adds bulk actions.
func (t Table) WithBulk(actions ...Action) Table {
	t.BulkActions = append(t.BulkActions, actions...)
	return t
}

// WithRowActions adds row actions.
func (t Table) WithRowActions(actions ...Action) Table {
	t.RowActions = append(t.RowActions, actions...)
	return t
}

// SortBy sets the default order.
func (t Table) SortBy(column string, desc bool) Table {
	t.SortColumn, t.SortDesc = column, desc
	return t
}

// Paginate sets rows per page (1–200).
func (t Table) Paginate(n int) Table { t.PerPage = min(max(n, 1), 200); return t }
