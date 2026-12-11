// Package viewfuncs holds the html/template view functions of the Laravel views (document,
// errors, forms) and, in the default build, of the admin panel (panel.go) (copied from the starter's internal/site, without the preset layout data).
package viewfuncs

import (
	"context"
	"fmt"
	"html/template"
	"strconv"
	"strings"

	"github.com/fastygo/market/internal/text"
	"github.com/fastygo/market/internal/ui8kit/compose"
	"github.com/fastygo/market/internal/ui8kit/icons"
)

var iconAliases = map[string]string{
	"chart": "chart-column", "message": "message-square", "cart": "shopping-cart", "dollar": "dollar-sign",
	"kanban": "square-kanban", "file": "file-text", "dashboard": "layout-dashboard", "logout": "log-out",
	"external": "external-link", "trash-2": "trash", "building-2": "building",
}

// Icon renders a Lucide icon by name (the starter's short names are aliased).
func Icon(name string, size ...int) (template.HTML, error) {
	if alias, ok := iconAliases[name]; ok {
		name = alias
	}
	s := 16
	if len(size) > 0 {
		s = size[0]
	}
	// An unknown name (content type icons are typed by editors) draws an empty icon frame.
	return icons.LucideIcon(icons.LucideIconProps{Name: name, Size: s})
}

// Funcs are the app's view functions (added next to blocks.Funcs through Registrar.ViewFuncs):
// icon, rc (a kit recipe's classes), themeToggle, money, date, markdown, plus small helpers.
func Funcs(ctx context.Context) template.FuncMap {
	m := template.FuncMap{
		// t is the ui dictionary (resources/lang/en.json): {{t "shop.total_of" (money .Total)}}.
		"t": text.T,
		// locale is the dictionary's locale, the document's lang.
		"locale": func() string { return text.Locale },
		// hasText reports whether the dictionary has a key (optional messages, such as error hints).
		"hasText": text.Has,
		"icon":    Icon,
		"rc": func(id string, kv ...string) string {
			values := map[string]string{}
			for i := 0; i+1 < len(kv); i += 2 {
				values[kv[i]] = kv[i+1]
			}
			return compose.Rc(id, values)
		},
		"themeToggle": func() (template.HTML, error) {
			return compose.ThemeToggle(compose.ThemeToggleProps{Variant: "ghost", AriaLabel: text.T("site.dark_theme")})
		},
		// badgeClass maps a table tone (success, info, warning, danger, outline) to the kit's badge recipe.
		"badgeClass": BadgeClass,
		// text and str show a stored value as text (as admin.Display: nil is empty).
		"text":      display,
		"str":       display,
		"itoa":      func(v int64) string { return strconv.FormatInt(v, 10) },
		"add":       func(a, b int) int { return a + b },
		"sub":       func(a, b int) int { return a - b },
		"upper":     strings.ToUpper,
		"hasPrefix": strings.HasPrefix,
		"lower":     strings.ToLower,
		"trim":      strings.TrimSpace,
		"replace":   strings.ReplaceAll,
		// minInt is min(n, limit), or empty when n is 0 (a multi-select's size).
		"minInt": func(n, limit, empty int) int {
			if n == 0 {
				return empty
			}
			return min(n, limit)
		},
		"seq": func(n int) []int {
			out := make([]int, n)
			for i := range out {
				out[i] = i + 1
			}
			return out
		},
	}
	panelFuncs(m)
	return m
}

// BadgeClass maps a tone to the classes of the kit's badge recipe: success is the filled
// badge, info the muted one, warning and outline the outlined one, danger the destructive one.
func BadgeClass(tone string) string {
	variant := map[string]string{"success": "default", "info": "secondary", "warning": "outline", "outline": "outline", "danger": "destructive"}[tone]
	if variant == "" {
		variant = "secondary"
	}
	return compose.Rc("badge", map[string]string{"variant": variant})
}

// display shows a value as text: nil is empty, numbers without exponent (same as admin.Display).
func display(v any) string {
	switch x := v.(type) {
	case nil:
		return ""
	case string:
		return x
	case []byte:
		return string(x)
	case float64:
		return strconv.FormatFloat(x, 'f', -1, 64)
	case int64:
		return strconv.FormatInt(x, 10)
	}
	return fmt.Sprint(v)
}
