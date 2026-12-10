package crm

import (
	"net/http"

	"github.com/a-h/templ"
)

// Tab is one filter tab.
type Tab struct{ ID, Label, Href string }

// Cell is a table cell: text, an optional link and an optional badge tone
// ("success", "warning", "destructive", "neutral"; "" plain text).
type Cell struct{ Text, Href, Tone string }

// Action is a link button.
type Action struct{ Href, Label, Icon string }

// UI renders the module screens with the host components (ADR-0001): the
// module composes only these, so the host design system and stylesheet
// cover every class.
type UI interface {
	// Page is the full page in the host frame (cabinet sidebar, header).
	Page(r *http.Request, title string, meta []string, body templ.Component) templ.Component
	Panel(title, lead string, body templ.Component) templ.Component
	Tabs(label, current string, tabs []Tab) templ.Component
	Table(head []string, rows [][]Cell, empty string) templ.Component
	Actions(items []Action) templ.Component
	Copy(title, label, value, cta string) templ.Component
}
