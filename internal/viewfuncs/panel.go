//go:build !headless

package viewfuncs

import (
	"html/template"
	"strings"

	"github.com/fastygo/market/internal/admin"
)

// panelFuncs adds the admin panel's view functions (values, money, markdown, form fields); the
// headless build has no panel views and leaves them out.
func panelFuncs(m template.FuncMap) {
	for k, v := range (template.FuncMap{
		"money": func(cents any, currency ...string) string {
			n, _ := admin.ToInt(cents)
			cur := "USD"
			if len(currency) > 0 && currency[0] != "" {
				cur = currency[0]
			}
			return admin.Currency(n, cur)
		},
		"day": func(v any) string {
			s := admin.Display(v)
			if len(s) >= 10 {
				return s[:10]
			}
			return s
		},
		// markdown renders sanitized HTML (goldmark + bluemonday; raw HTML is shown as text):
		// the one documented template.HTML of the starter.
		"markdown": func(v any) template.HTML { return admin.RenderMarkdown(admin.Display(v)) },
		"int": func(v any) int64 {
			n, _ := admin.ToInt(v)
			return n
		},
		"mul": func(a, b any) int64 {
			x, _ := admin.ToInt(a)
			y, _ := admin.ToInt(b)
			return x * y
		},
		"title":     admin.Humanize,
		"inputType": InputType,
		"field":     Field,
		"initial": func(v any) string {
			s := []rune(strings.TrimSpace(admin.Display(v)))
			if len(s) == 0 {
				return "?"
			}
			return strings.ToUpper(string(s[0]))
		},
	}) {
		m[k] = v
	}
}

// Field builds one panel form control for admin.field outside a resource (the content type
// editor): name, label, value, required, help, placeholder, then an optional kind and slug source.
func Field(name, label string, value any, required bool, help, placeholder string, extra ...string) admin.FieldView {
	f := admin.FieldView{Name: name, ID: "field-" + name, Label: label, Kind: "text", Required: required,
		Help: help, Placeholder: placeholder, Value: admin.Display(value)}
	if len(extra) > 0 && extra[0] != "" {
		f.Kind = extra[0]
	}
	if len(extra) > 1 {
		f.Source = extra[1]
	}
	return f
}

// InputType is the <input type> of a panel field kind.
func InputType(kind string) string {
	switch kind {
	case "email", "url", "number", "date", "color":
		return kind
	case "datetime":
		return "datetime-local"
	}
	return "text"
}
