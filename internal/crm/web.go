package crm

import (
	"bytes"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/a-h/templ"
)

type salesView struct {
	Filter  Filter
	Tab     string
	Item    *Item
	Items   []Item
	Sales   []Sale
	Freezes []Freeze
}

// Patterns are the routes Mount adds (Go 1.22 ServeMux syntax).
func (c *Config) Patterns() []string {
	return []string{"GET " + c.Path, "GET " + c.Path + "/customer", "GET " + c.Path + "/export.csv"}
}

// Mount adds the section routes to a host mux; the host renders them in
// its own request pipeline (session, frame, headers).
func Mount(mux *http.ServeMux, s Reader, cfg *Config) {
	mux.HandleFunc("GET "+cfg.Path, cfg.guard(func(w http.ResponseWriter, r *http.Request) { cfg.sales(w, r, s) }))
	mux.HandleFunc("GET "+cfg.Path+"/customer", cfg.guard(func(w http.ResponseWriter, r *http.Request) { cfg.customer(w, r, s) }))
	mux.HandleFunc("GET "+cfg.Path+"/export.csv", cfg.guard(func(w http.ResponseWriter, r *http.Request) { cfg.export(w, r, s) }))
}

func (c *Config) guard(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		v, ok := c.Viewer(r)
		if !ok {
			http.Redirect(w, r, "/account?next="+url.QueryEscape(r.URL.Path), http.StatusSeeOther)
			return
		}
		if !c.Allowed(v) {
			c.denied(w, r)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Robots-Tag", "noindex")
		next(w, r)
	}
}

func filterOf(r *http.Request) (Filter, string) {
	q := r.URL.Query()
	f := Filter{Product: q.Get("item"), Consent: q.Get("consent") == "1"}
	if len(f.Product) > 40 {
		f.Product = ""
	}
	switch st := q.Get("state"); st {
	case StatePaid, StateUnpaid, StateNotDownloaded:
		f.State = st
	}
	tab := f.State
	if f.Consent {
		tab = "consent"
	}
	return f, tab
}

func (c *Config) sales(w http.ResponseWriter, r *http.Request, s Reader) {
	f, tab := filterOf(r)
	v := salesView{Filter: f, Tab: tab}
	var err error
	if v.Items, err = s.Items(r.Context()); err != nil {
		c.fail(w, r, err)
		return
	}
	for i := range v.Items {
		if v.Items[i].ID == f.Product {
			v.Item = &v.Items[i]
		}
	}
	if f.Product != "" && v.Item == nil {
		f.Product, v.Filter.Product = "", ""
	}
	if v.Sales, err = s.Sales(r.Context(), f); err != nil {
		c.fail(w, r, err)
		return
	}
	if v.Item != nil {
		if v.Freezes, err = s.Freezes(r.Context(), v.Item.ID, ""); err != nil {
			c.fail(w, r, err)
			return
		}
	}
	c.html(w, r, salesPage(c, r, v))
}

func (c *Config) customer(w http.ResponseWriter, r *http.Request, s Reader) {
	email := strings.TrimSpace(r.URL.Query().Get("email"))
	if email == "" || len(email) > 320 || !strings.Contains(email, "@") {
		http.Redirect(w, r, c.Path, http.StatusSeeOther)
		return
	}
	cu, err := s.Customer(r.Context(), email)
	if err != nil {
		c.fail(w, r, err)
		return
	}
	c.html(w, r, customerPage(c, r, cu))
}

// Denier is an optional UI method: the host 403 page. Without it the
// module renders a panel in the host frame.
type Denier interface {
	Denied(r *http.Request, title, text string) templ.Component
}

func (c *Config) denied(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Robots-Tag", "noindex")
	title, text := c.t(r, "crm.denied_title"), c.t(r, "crm.denied")
	var page templ.Component
	switch ui := c.UI.(type) {
	case nil:
		http.Error(w, text, http.StatusForbidden)
		return
	case Denier:
		page = ui.Denied(r, title, text)
	default:
		page = ui.Page(r, title, nil, ui.Panel(text, "", ui.Actions([]Action{{Href: "/account", Label: c.t(r, "crm.to_account"), Icon: "arrow-left"}})))
	}
	var b bytes.Buffer
	if err := page.Render(r.Context(), &b); err != nil {
		http.Error(w, text, http.StatusForbidden)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(http.StatusForbidden)
	_, _ = w.Write(b.Bytes())
}

// html renders into a buffer first, so a render error is a clean 500.
func (c *Config) html(w http.ResponseWriter, r *http.Request, page templ.Component) {
	var b bytes.Buffer
	if err := page.Render(r.Context(), &b); err != nil {
		c.fail(w, r, err)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = w.Write(b.Bytes())
}

func (c *Config) export(w http.ResponseWriter, r *http.Request, s Reader) {
	f, _ := filterOf(r)
	f.Limit = 5000
	sales, err := s.Sales(r.Context(), f)
	if err != nil {
		c.fail(w, r, err)
		return
	}
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="sales-`+c.now().Format("20060102-1504")+`.csv"`)
	_ = WriteCSV(w, sales)
}

func (c *Config) fail(w http.ResponseWriter, r *http.Request, err error) {
	if c.Log != nil {
		c.Log(r.Context(), err)
	}
	http.Error(w, c.t(r, "crm.failed"), http.StatusInternalServerError)
}

func (c *Config) now() time.Time {
	if c.Now != nil {
		return c.Now()
	}
	return time.Now()
}

func (c *Config) t(r *http.Request, key string) string {
	if c.T == nil {
		return key
	}
	return c.T(r.Context(), key)
}

func (c *Config) query(f Filter) string {
	q := url.Values{}
	if f.Product != "" {
		q.Set("item", f.Product)
	}
	if f.State != "" {
		q.Set("state", f.State)
	}
	if f.Consent {
		q.Set("consent", "1")
	}
	if len(q) == 0 {
		return ""
	}
	return "?" + q.Encode()
}

func (c *Config) exportHref(f Filter) string { return c.Path + "/export.csv" + c.query(f) }

func (c *Config) tabs(r *http.Request, f Filter) []Tab {
	base := Filter{Product: f.Product}
	tab := func(id string, ff Filter) Tab {
		return Tab{ID: id, Label: c.t(r, "crm.filter."+or(id, "all")), Href: c.Path + c.query(ff)}
	}
	return []Tab{
		tab("", base),
		tab(StatePaid, Filter{Product: f.Product, State: StatePaid}),
		tab(StateUnpaid, Filter{Product: f.Product, State: StateUnpaid}),
		tab(StateNotDownloaded, Filter{Product: f.Product, State: StateNotDownloaded}),
		tab("consent", Filter{Product: f.Product, Consent: true}),
	}
}

func or(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

func (c *Config) when(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	loc := c.Zone
	if loc == nil {
		loc = time.UTC
	}
	return t.In(loc).Format("2006-01-02 15:04")
}

func (c *Config) money(minor int64, cur string) string {
	if c.Money != nil {
		return c.Money(minor, cur)
	}
	return strconv.FormatFloat(float64(minor)/100, 'f', 2, 64) + " " + cur
}

func (c *Config) customerHref(email string) string {
	return c.Path + "/customer?email=" + url.QueryEscape(email)
}

func (c *Config) mailto(r *http.Request, email string) string {
	return "mailto:" + email + "?subject=" + url.PathEscape(c.t(r, "crm.customer.subject"))
}

func (c *Config) itemHead(r *http.Request) []string {
	return []string{c.t(r, "crm.col.item"), c.t(r, "crm.col.orders"), c.t(r, "crm.col.paid"), c.t(r, "crm.col.freezes")}
}

func (c *Config) itemRows(v salesView) [][]Cell {
	out := [][]Cell{}
	for _, it := range v.Items {
		out = append(out, []Cell{{Text: it.Title, Href: c.Path + c.query(Filter{Product: it.ID, State: v.Filter.State, Consent: v.Filter.Consent})},
			{Text: strconv.Itoa(it.Orders)}, {Text: strconv.Itoa(it.Paid)}, {Text: strconv.Itoa(it.Freezes)}})
	}
	return out
}

func (c *Config) saleHead(r *http.Request) []string {
	return []string{c.t(r, "crm.col.order"), c.t(r, "crm.col.email"), c.t(r, "crm.col.status"), c.t(r, "crm.col.item"),
		c.t(r, "crm.col.total"), c.t(r, "crm.col.license"), c.t(r, "crm.col.downloads"), c.t(r, "crm.col.mails")}
}

func tone(ok bool) string {
	if ok {
		return "success"
	}
	return "warning"
}

func (c *Config) saleRows(r *http.Request, sales []Sale) [][]Cell {
	out := [][]Cell{}
	for _, s := range sales {
		status := c.t(r, "crm.state.unpaid")
		if s.Paid() {
			status = c.t(r, "crm.state.paid")
		}
		lic := c.t(r, "crm.no")
		if s.Licensed {
			lic = c.t(r, "crm.yes")
		}
		dl := strconv.Itoa(s.Downloads)
		if !s.LastDownload.IsZero() {
			dl += " \u00b7 " + c.when(s.LastDownload)
		}
		mails := []string{}
		for _, m := range s.Mails {
			mails = append(mails, m.Topic+": "+m.Status)
		}
		email := s.Email
		if s.Marketing {
			email += " \u00b7 " + c.t(r, "crm.consent")
		}
		out = append(out, []Cell{{Text: s.Number + " \u00b7 " + c.when(s.Created)}, {Text: email, Href: c.customerHref(s.Email)},
			{Text: status, Tone: tone(s.Paid())}, {Text: s.Title}, {Text: c.money(s.Total, s.Currency)},
			{Text: lic, Tone: tone(s.Licensed)}, {Text: dl}, {Text: strings.Join(mails, ", ")}})
	}
	return out
}

func (c *Config) freezeHead(r *http.Request) []string {
	return []string{c.t(r, "crm.col.email"), c.t(r, "crm.col.item"), c.t(r, "crm.col.price"), c.t(r, "crm.col.status"), c.t(r, "crm.col.when")}
}

func (c *Config) freezeRows(r *http.Request, fs []Freeze, link bool) [][]Cell {
	out := [][]Cell{}
	for _, f := range fs {
		email := Cell{Text: f.Email}
		if link {
			email.Href = c.customerHref(f.Email)
		}
		if f.Marketing {
			email.Text += " \u00b7 " + c.t(r, "crm.consent")
		}
		out = append(out, []Cell{email, {Text: f.Title}, {Text: c.money(f.Price, f.Currency)},
			{Text: c.t(r, "crm.freeze."+f.Status), Tone: tone(f.Status == "active" || f.Status == "used")}, {Text: c.when(f.Created)}})
	}
	return out
}

func (c *Config) mailHead(r *http.Request) []string {
	return []string{c.t(r, "crm.col.when"), c.t(r, "crm.col.topic"), c.t(r, "crm.col.status"), c.t(r, "crm.col.channel"), c.t(r, "crm.col.answer")}
}

func (c *Config) mailRows(r *http.Request, ms []Mail) [][]Cell {
	out := [][]Cell{}
	for _, m := range ms {
		ans := strings.TrimSpace(m.Provider + " " + m.MessageID + " " + m.Response)
		out = append(out, []Cell{{Text: c.when(m.At)}, {Text: or(m.Subject, m.Topic)}, {Text: c.mailStatus(r, m.Status), Tone: tone(m.Status == StatusSent)},
			{Text: m.Channel}, {Text: ans}})
	}
	return out
}

func (c *Config) timelineRows(r *http.Request, ev []Event) [][]Cell {
	out := [][]Cell{}
	for _, e := range ev {
		text := e.Text
		if e.Status != "" {
			text += " \u00b7 " + c.mailStatus(r, e.Status)
		}
		out = append(out, []Cell{{Text: c.when(e.At)}, {Text: c.t(r, "crm.event."+e.Kind)}, {Text: text}})
	}
	return out
}

func (c *Config) customerMeta(r *http.Request, cu Customer) []string {
	m := []string{strconv.Itoa(len(cu.Sales)) + " " + c.t(r, "crm.customer.orders_n")}
	if cu.Marketing {
		m = append(m, c.t(r, "crm.consent"))
	}
	return m
}

// Keys is every dictionary key the module uses (hosts check coverage).
var Keys = []string{"crm.sales.title", "crm.sales.meta", "crm.sales.export", "crm.sales.filters", "crm.sales.item_lead", "crm.sales.all_items",
	"crm.sales.items", "crm.sales.items_lead", "crm.sales.orders", "crm.sales.freezes", "crm.sales.back", "crm.empty", "crm.denied", "crm.denied_title", "crm.to_account", "crm.failed",
	"crm.customer.write", "crm.customer.email", "crm.customer.copy", "crm.customer.purchases", "crm.customer.mails", "crm.customer.timeline",
	"crm.customer.subject", "crm.customer.orders_n", "crm.col.when", "crm.col.event", "crm.col.detail", "crm.col.item", "crm.col.orders",
	"crm.col.paid", "crm.col.freezes", "crm.col.order", "crm.col.email", "crm.col.status", "crm.col.total", "crm.col.license",
	"crm.col.downloads", "crm.col.mails", "crm.col.price", "crm.col.topic", "crm.col.channel", "crm.col.answer",
	"crm.filter.all", "crm.filter.paid", "crm.filter.unpaid", "crm.filter.not_downloaded", "crm.filter.consent",
	"crm.state.paid", "crm.state.unpaid", "crm.yes", "crm.no", "crm.consent",
	"crm.freeze.active", "crm.freeze.used", "crm.freeze.canceled", "crm.mail.queued", "crm.mail.sent", "crm.mail.failed",
	"crm.event.order", "crm.event.paid", "crm.event.download", "crm.event.freeze", "crm.event.freeze_confirmed", "crm.event.mail"}

func (c *Config) mailStatus(r *http.Request, st string) string {
	switch st {
	case StatusQueued:
		return c.t(r, "crm.mail.queued")
	case StatusSent:
		return c.t(r, "crm.mail.sent")
	case StatusFailed:
		return c.t(r, "crm.mail.failed")
	}
	return st
}
