package web

import (
	"context"
	"io"
	"net/http"
	"time"

	"github.com/a-h/templ"
	"github.com/fastygo/market/internal/crm"

	"github.com/fastygo/market/internal/cabinet"
	"github.com/fastygo/market/internal/web/screens"
)

// msk shows CRM times in Moscow time.
var msk = time.FixedZone("MSK", 3*3600)

// SalesConfig is the market-crm configuration (ADR-0039): /editor/sales
// for chief editors and superusers, rendered with the market screens in
// the editor cabinet. Mount it with Extend and route its Patterns.
func (h *Handler) SalesConfig() *crm.Config {
	return &crm.Config{
		Path:  screens.SalesPath,
		Roles: []string{string(cabinet.ChiefEditor)},
		Viewer: func(r *http.Request) (crm.Viewer, bool) {
			p, signed := h.principal(r)
			if !signed {
				return crm.Viewer{}, false
			}
			v := crm.Viewer{Email: p.Email}
			if p.Has(cabinet.ChiefEditor) {
				v.Roles = []string{string(cabinet.ChiefEditor)}
			}
			return v, true
		},
		T: func(_ context.Context, key string) string {
			if h.Dict == nil {
				return key
			}
			return h.Dict.T(key)
		},
		UI:    crmUI{h: h},
		Money: screens.FormatMinor,
		Zone:  msk,
		Log:   func(_ context.Context, err error) { h.Log.Error("crm", "err", err) },
		Now:   h.Now,
	}
}

// Extend adds routes to the handler mux (modules such as market-crm).
func (h *Handler) Extend(mount func(m *http.ServeMux)) { mount(h.mux) }

// crmUI renders the CRM blocks with the market components.
type crmUI struct{ h *Handler }

func (u crmUI) Page(r *http.Request, title string, meta []string, body templ.Component) templ.Component {
	return templ.ComponentFunc(func(ctx context.Context, w io.Writer) error {
		s, _, err := u.h.shell(r.Context(), title, "account")
		if err != nil {
			return err
		}
		if n := nonceFrom(r.Context()); n != "" {
			ctx = templ.WithNonce(ctx, n)
		}
		return screens.CRMPage(s, title, meta, body).Render(ctx, w)
	})
}

// Denied implements crm.Denier: the market notice page with status 403.
func (u crmUI) Denied(r *http.Request, title, msg string) templ.Component {
	return templ.ComponentFunc(func(ctx context.Context, w io.Writer) error {
		s, _, err := u.h.shell(r.Context(), title, "account")
		if err != nil {
			return err
		}
		if n := nonceFrom(r.Context()); n != "" {
			ctx = templ.WithNonce(ctx, n)
		}
		return screens.CRMDenied(s, title, msg).Render(ctx, w)
	})
}

var _ crm.Denier = crmUI{}

func (crmUI) Panel(title, lead string, body templ.Component) templ.Component {
	return screens.CRMPanel(title, lead, body)
}

func (crmUI) Tabs(label, current string, tabs []crm.Tab) templ.Component {
	return screens.CRMTabs(label, current, tabs)
}

func (crmUI) Table(head []string, rows [][]crm.Cell, empty string) templ.Component {
	return screens.CRMTable(head, rows, empty)
}

func (crmUI) Actions(items []crm.Action) templ.Component { return screens.CRMActions(items) }

func (crmUI) Copy(title, label, value, cta string) templ.Component {
	return screens.CRMCopy(title, label, value, cta)
}
