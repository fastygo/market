//go:build !headless

package admin

import (
	"cmp"
	"fmt"
	"github.com/fastygo/market/internal/text"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"go.laravel.com/auth"
	"go.laravel.com/db"
	"go.laravel.com/middleware"
	"go.laravel.com/routing"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"github.com/fastygo/market/models"
)

// Settings are the panel's environment settings.
type Settings struct {
	// Driver is ADMIN_AUTH: local (passwords) or oidc (not implemented: 501).
	Driver string
	// Production refuses the demo password.
	Production bool
	// DataDir holds media/ (APP_DATA_DIR).
	DataDir string
}

// Handlers serves the panel.
type Handlers struct {
	Panel    *Panel
	Settings Settings
}

// Routes registers the panel under p.Path (/media/{file} is internal/uploads, registered without the
// panel too).
func Routes(route *routing.Router, h *Handlers) {
	base := h.Panel.Path
	guest := route.Prefix(base)
	guest.Get("/login", h.loginForm).Name("login")
	guest.Post("/login", h.login).Middleware(middleware.ThrottlePerMinute(10).WithBucket("admin-login")).Name("admin.login")

	r := route.Prefix(base).Name("admin.").Middleware(auth.Authenticate{}, web.MiddlewareFunc(enterPanel))
	r.Post("/logout", h.logout).Name("logout")
	r.Get("/", h.dashboard).Name("dashboard")
	r.Get("/types", h.typesIndex).Name("types.index")
	r.Get("/types/create", h.typesCreate).Name("types.create")
	r.Post("/types", h.typesStore).Name("types.store")
	r.Get("/types/{id}/edit", h.typesEdit).Name("types.edit")
	r.Post("/types/{id}", h.typesUpdate).Name("types.update")
	r.Post("/types/{id}/delete", h.typesDestroy).Name("types.destroy")
	r.Get("/media", h.mediaIndex).Name("media.index")
	r.Post("/media", h.mediaStore).Limits(web.Limits{Uploads: 11 << 20}).Name("media.store")
	r.Post("/markdown/preview", h.markdownPreview).Name("markdown.preview")
	r.Get("/r/{slug}", h.index).Name("resources.index")
	r.Get("/r/{slug}/create", h.create).Name("resources.create")
	r.Post("/r/{slug}", h.store).Name("resources.store")
	r.Post("/r/{slug}/bulk", h.bulk).Name("resources.bulk")
	r.Get("/r/{slug}/{id}/edit", h.edit).Name("resources.edit")
	r.Post("/r/{slug}/{id}", h.update).Name("resources.update")
	r.Post("/r/{slug}/{id}/delete", h.destroy).Name("resources.destroy")
	r.Post("/r/{slug}/{id}/actions/{action}", h.rowAction).Name("resources.action")
}

func enterPanel(r *web.Request, next web.Next) *web.Response {
	if err := auth.Authorize[models.AdminUser](r, EnterPanel); err != nil {
		return web.Fail(err)
	}
	return next(r)
}

func me(r *web.Request) *models.AdminUser { return models.CurrentAdmin(r) }

// ---------------------------------------------------------------- shell

// NavItem is a sidebar link.
type NavItem struct {
	Label  string
	URL    string
	Icon   string
	Active bool
}

// NavGroup is a titled list of sidebar links.
type NavGroup struct {
	Label string
	Items []NavItem
}

// Shell is the data every panel page shares.
type Shell struct {
	Brand           string
	Path            string
	Title           string
	Links           []NavLink
	Nav             []NavGroup
	System          []NavItem
	DashboardActive bool
	Me              *models.AdminUser
}

func (h *Handlers) shell(r *web.Request, active, title string) (Shell, error) {
	p := h.Panel
	var groups []NavGroup
	push := func(group string, item NavItem) {
		for i := range groups {
			if groups[i].Label == group {
				groups[i].Items = append(groups[i].Items, item)
				return
			}
		}
		groups = append(groups, NavGroup{Label: group, Items: []NavItem{item}})
	}
	resources := slices.Clone(p.Resources)
	slices.SortStableFunc(resources, func(a, b Resource) int { return cmp.Compare(a.Sort, b.Sort) })
	for _, res := range resources {
		push(cmp.Or(res.Group, text.T("admin.resources")), NavItem{Label: res.Plural, URL: p.Path + "/r/" + res.Slug, Icon: res.Icon, Active: active == res.Slug})
	}
	u := me(r)
	if p.ContentTypes {
		types, err := AllContentTypes(r)
		if err != nil {
			return Shell{}, err
		}
		for _, ct := range types {
			push(text.T("admin.content_types"), NavItem{Label: ct.Name, URL: p.Path + "/r/" + ct.Slug, Icon: ct.Icon, Active: active == ct.Slug})
		}
	}
	system := []NavItem{{Label: text.T("admin.media"), URL: p.Path + "/media", Icon: "image", Active: active == "media"}}
	if p.ContentTypes && CanManageContentTypes(u) {
		system = append(system, NavItem{Label: text.T("admin.content_types"), URL: p.Path + "/types", Icon: "database", Active: active == "types"})
	}
	// Resources grouped as "System" (Settings) join the built-in System list under one heading.
	if i := slices.IndexFunc(groups, func(g NavGroup) bool { return g.Label == text.T("admin.system") }); i >= 0 {
		system = append(groups[i].Items, system...)
		groups = slices.Delete(groups, i, i+1)
	}
	return Shell{Brand: p.Brand, Path: p.Path, Title: title, Links: p.Links, Nav: groups, System: system, DashboardActive: active == "dashboard", Me: u}, nil
}

func (h *Handlers) resolve(r *web.Request, slug string) (Resource, *web.Response) {
	if res, ok := h.Panel.Find(slug); ok {
		return res, nil
	}
	if h.Panel.ContentTypes {
		ct, err := FindContentTypeBySlug(r, slug)
		if err != nil {
			return Resource{}, web.Fail(err)
		}
		if ct != nil {
			return ct.Resource(), nil
		}
	}
	return Resource{}, web.Abort(http.StatusNotFound)
}

// ---------------------------------------------------------------- auth

// LoginInput is the sign-in form.
type LoginInput struct {
	Email    string `json:"email"`
	Password string `json:"password"`
}

// Rules validates the sign-in form.
func (f *LoginInput) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.Email, rule.Required, rule.Email, rule.Max(255)),
		rule.Field(&f.Password, rule.Required, rule.Max(1024)),
	)
}

// LoginPage is the data of admin.login.
type LoginPage struct {
	Brand  string
	Path   string
	Driver string
}

func (h *Handlers) loginForm(r *web.Request) *web.Response {
	return web.View("admin.login", LoginPage{Brand: h.Panel.Brand, Path: h.Panel.Path, Driver: h.Settings.Driver})
}

func (h *Handlers) login(r *web.Request) *web.Response {
	if h.Settings.Driver != "local" {
		return web.Abortf(http.StatusNotImplemented, "%s", text.T("admin.oidc_abort", h.Settings.Driver))
	}
	form, err := r.Validate[LoginInput]()
	if err != nil {
		return web.Fail(err)
	}
	if DefaultPasswordRefused(h.Settings.Production, form.Password) {
		return web.Invalid("password", text.T("admin.default_password_disabled"))
	}
	if err := auth.Attempt(r, strings.ToLower(strings.TrimSpace(form.Email)), form.Password, false); err != nil {
		return web.Fail(err)
	}
	return auth.RedirectIntended(h.Panel.Path)
}

func (h *Handlers) logout(r *web.Request) *web.Response {
	if err := auth.Logout(r); err != nil {
		return web.Fail(err)
	}
	return web.Redirect(h.Panel.Path + "/login")
}

// ---------------------------------------------------------------- markdown preview

// PreviewInput is the markdown preview request.
type PreviewInput struct {
	Markdown string `json:"markdown"`
}

// Rules caps the preview size.
func (f *PreviewInput) Rules() validation.Rules {
	return validation.For(f, rule.Field(&f.Markdown, rule.Max(200000)))
}

func (h *Handlers) markdownPreview(r *web.Request) *web.Response {
	in, err := r.Validate[PreviewInput]()
	if err != nil {
		return web.Fail(err)
	}
	return web.JSON(map[string]string{"html": string(RenderMarkdown(in.Markdown))})
}

// ---------------------------------------------------------------- dashboard

// Stat is a dashboard tile.
type Stat struct {
	Label string
	Value string
	URL   string
}

// ResourceCount is a dashboard resource row.
type ResourceCount struct {
	Label string
	Icon  string
	Count int
	URL   string
}

// DashboardPage is the data of admin.dashboard.
type DashboardPage struct {
	Shell
	Stats     []Stat
	Resources []ResourceCount
}

func (h *Handlers) dashboard(r *web.Request) *web.Response {
	var stats []Stat
	for _, w := range h.Panel.Widgets {
		if w.Value != nil {
			v, err := w.Value(r)
			if err != nil {
				return web.Fail(err)
			}
			stats = append(stats, Stat{Label: w.Label, Value: v})
			continue
		}
		if res, ok := h.Panel.Find(w.Resource); ok {
			n, err := res.Source.Count(r)
			if err != nil {
				return web.Fail(err)
			}
			stats = append(stats, Stat{Label: w.Label, Value: strconv.Itoa(n), URL: h.Panel.Path + "/r/" + res.Slug})
		}
	}
	var counts []ResourceCount
	for _, res := range h.Panel.Resources {
		n, err := res.Source.Count(r)
		if err != nil {
			return web.Fail(err)
		}
		counts = append(counts, ResourceCount{Label: res.Plural, Icon: res.Icon, Count: n, URL: h.Panel.Path + "/r/" + res.Slug})
	}
	sh, err := h.shell(r, "dashboard", "Dashboard")
	if err != nil {
		return web.Fail(err)
	}
	return web.View("admin.dashboard", DashboardPage{Shell: sh, Stats: stats, Resources: counts})
}

// ---------------------------------------------------------------- resource list

// Cell is one table cell.
type Cell struct {
	Kind string // text, badge, image
	Text string
	Tone string
	URL  string
}

// Row is one table row.
type Row struct {
	ID        string
	Cells     []Cell
	EditURL   string
	PublicURL string
}

// ColumnHead is one table header.
type ColumnHead struct {
	Label    string
	Sortable bool
	Active   bool
	Desc     bool
	URL      string
}

// FilterView is one filter select.
type FilterView struct {
	Name    string
	Label   string
	Options []Choice
	Value   string
}

// ActionView is a bulk or row action button.
type ActionView struct {
	Name        string
	Label       string
	Destructive bool
	URL         string
}

// ResourceView names the resource on its pages.
type ResourceView struct {
	Slug   string
	Label  string
	Plural string
	URL    string
}

// PageLink is one pagination link.
type PageLink struct {
	Number  int
	URL     string
	Current bool
}

// IndexPage is the data of admin.resources.index.
type IndexPage struct {
	Shell
	Resource   ResourceView
	Columns    []ColumnHead
	Rows       []Row
	Filters    []FilterView
	Bulk       []ActionView
	RowActions []ActionView
	Q          string
	Sort       string
	Dir        string
	Page       int
	Pages      int
	Total      int
	PageLinks  []PageLink
	PrevURL    string
	NextURL    string
	CanCreate  bool
	CanDelete  bool
}

func (h *Handlers) cells(r *web.Request, res Resource, rows []Record) ([]Row, error) {
	labels := map[string]map[string]string{}
	for _, c := range res.Table.Columns {
		if c.Relation != nil {
			opts, err := RelationOptions(r, c.Relation)
			if err != nil {
				return nil, err
			}
			m := map[string]string{}
			for _, o := range opts {
				m[o.Value] = o.Label
			}
			labels[c.Name] = m
		}
	}
	base := h.Panel.Path + "/r/" + res.Slug
	out := make([]Row, 0, len(rows))
	for _, row := range rows {
		id := Display(row["id"])
		var cells []Cell
		for _, c := range res.Table.Columns {
			raw := row[c.Name]
			shown := Display(raw)
			var cell Cell
			switch c.Kind {
			case ColMoney:
				cell = Cell{Kind: "text"}
				if n, ok := ToInt(raw); ok && raw != nil {
					cell.Text = Currency(n, cmp.Or(Display(row["currency"]), "USD"))
				}
			case ColBoolean:
				on, _ := ToInt(raw)
				cell = Cell{Kind: "badge", Text: text.T("common.no")}
				if on == 1 {
					cell = Cell{Kind: "badge", Text: text.T("common.yes"), Tone: "success"}
				}
			case ColBadge:
				cell = Cell{Kind: "badge", Text: shown, Tone: c.Tones[shown]}
			case ColDate:
				cell = Cell{Kind: "text", Text: shown[:min(10, len(shown))]}
			case ColImage:
				cell = Cell{Kind: "image", URL: shown}
			case ColRelation:
				cell = Cell{Kind: "text", Text: labels[c.Name][shown]}
			default:
				runes := []rune(shown)
				cell = Cell{Kind: "text", Text: string(runes[:min(80, len(runes))])}
			}
			cells = append(cells, cell)
		}
		out = append(out, Row{ID: id, Cells: cells, EditURL: base + "/" + id + "/edit", PublicURL: res.PublicLink(row)})
	}
	return out, nil
}

func (h *Handlers) index(r *web.Request) *web.Response {
	res, fail := h.resolve(r, r.PathValue("slug"))
	if fail != nil {
		return fail
	}
	if err := auth.Authorize[models.AdminUser](r, ViewAny(res)); err != nil {
		return web.Fail(err)
	}
	query := r.URL.Query()
	sortable := []string{"created_at", "updated_at"}
	for _, c := range res.Table.Columns {
		if c.Sortable {
			sortable = append(sortable, c.Name)
		}
	}
	sort := query.Get("sort")
	if !slices.Contains(sortable, sort) {
		sort = res.Table.SortColumn
	}
	desc := res.Table.SortDesc
	switch query.Get("dir") {
	case "asc":
		desc = false
	case "desc":
		desc = true
	}
	var filters [][2]string
	for _, f := range res.Table.Filters {
		if v := query.Get("filter[" + f.Name + "]"); v != "" {
			filters = append(filters, [2]string{f.Name, v})
		}
	}
	q := strings.TrimSpace(query.Get("q"))
	var searchCols []string
	for _, c := range res.Table.Columns {
		if c.Searchable {
			searchCols = append(searchCols, c.Name)
		}
	}
	page, _ := strconv.Atoi(query.Get("page"))
	result, err := res.Source.List(r, ListQuery{Search: q, SearchColumns: searchCols, Filters: filters, Sort: sort, Desc: desc, Page: page, PerPage: res.Table.PerPage})
	if err != nil {
		return web.Fail(err)
	}
	rows, err := h.cells(r, res, result.Rows)
	if err != nil {
		return web.Fail(err)
	}
	dir := "asc"
	if desc {
		dir = "desc"
	}
	keep := func(extra url.Values) string {
		v := url.Values{}
		if q != "" {
			v.Set("q", q)
		}
		v.Set("sort", sort)
		v.Set("dir", dir)
		for _, f := range filters {
			v.Set("filter["+f[0]+"]", f[1])
		}
		for k, vals := range extra {
			v[k] = vals
		}
		return "?" + v.Encode()
	}
	var columns []ColumnHead
	for _, c := range res.Table.Columns {
		next := "asc"
		if c.Name == sort && !desc {
			next = "desc"
		}
		columns = append(columns, ColumnHead{Label: c.Label, Sortable: c.Sortable, Active: c.Name == sort, Desc: desc, URL: keep(url.Values{"sort": {c.Name}, "dir": {next}})})
	}
	var filterViews []FilterView
	for _, f := range res.Table.Filters {
		current := ""
		for _, kv := range filters {
			if kv[0] == f.Name {
				current = kv[1]
			}
		}
		filterViews = append(filterViews, FilterView{Name: "filter[" + f.Name + "]", Label: f.Label, Options: f.Options, Value: current})
	}
	u := me(r)
	canCreate, canDelete, canUpdate := CanCreate(u, res), CanDelete(u, res), CanUpdate(u, res)
	var bulk []ActionView
	for _, a := range res.Table.BulkActions {
		if a.Destructive && !canDelete || !a.Destructive && !canUpdate {
			continue
		}
		bulk = append(bulk, ActionView{Name: a.Name, Label: a.Label, Destructive: a.Destructive})
	}
	var links []PageLink
	for i := 1; i <= result.Pages; i++ {
		links = append(links, PageLink{Number: i, URL: keep(url.Values{"page": {strconv.Itoa(i)}}), Current: i == result.Page})
	}
	pageView := IndexPage{
		Resource: ResourceView{Slug: res.Slug, Label: res.Label, Plural: res.Plural, URL: h.Panel.Path + "/r/" + res.Slug},
		Columns:  columns, Rows: rows, Filters: filterViews, Bulk: bulk, Q: q, Sort: sort, Dir: dir,
		Page: result.Page, Pages: result.Pages, Total: result.Total, PageLinks: links,
		CanCreate: canCreate, CanDelete: canDelete,
	}
	if result.Page > 1 {
		pageView.PrevURL = keep(url.Values{"page": {strconv.Itoa(result.Page - 1)}})
	}
	if result.Page < result.Pages {
		pageView.NextURL = keep(url.Values{"page": {strconv.Itoa(result.Page + 1)}})
	}
	if canUpdate {
		for _, a := range res.Table.RowActions {
			pageView.RowActions = append(pageView.RowActions, ActionView{Name: a.Name, Label: a.Label})
		}
	}
	sh, err := h.shell(r, res.Slug, res.Plural)
	if err != nil {
		return web.Fail(err)
	}
	pageView.Shell = sh
	return web.View("admin.resources.index", pageView)
}

// ---------------------------------------------------------------- resource form

// FormPage is the data of admin.resources.form.
type FormPage struct {
	Shell
	Resource   ResourceView
	Fields     []FieldView
	Editing    bool
	ID         string
	Action     string
	DeleteURL  string
	CanDelete  bool
	PublicURL  string
	Media      []string
	RowActions []ActionView
	PreviewURL string
	HasUpload  bool
}

func oldInput(r *web.Request, name string) (any, bool) {
	if !r.HasSession() {
		return nil, false
	}
	return r.Session().OldInput(name)
}

func (h *Handlers) formFields(r *web.Request, res Resource, rec Record) ([]FieldView, error) {
	var out []FieldView
	for _, f := range res.Form {
		options := f.Options
		if (f.Kind == Relation || f.Kind == RelationMany) && f.Relation != nil {
			opts, err := RelationOptions(r, f.Relation)
			if err != nil {
				return nil, err
			}
			options = opts
		}
		value := FormValue(f, rec[f.Name])
		if old, ok := oldInput(r, f.Name); ok {
			switch f.Kind {
			case Boolean:
				t, _ := textOf(old)
				value = t == "1" || t == "on" || t == "true"
			case RelationMany:
				value = ListOf(old)
			default:
				t, _ := textOf(old)
				value = t
			}
		}
		fv := FieldView{Name: f.Name, ID: "field-" + f.Name, Label: f.Label, Kind: string(f.Kind), Required: f.Required, Help: f.Help, Placeholder: f.Placeholder, Wide: f.Wide, Source: f.Source}
		switch v := value.(type) {
		case bool:
			fv.Checked = v
		case []string:
			for _, o := range options {
				fv.Options = append(fv.Options, OptionView{Value: o.Value, Label: o.Label, Selected: slices.Contains(v, o.Value)})
			}
		default:
			fv.Value = Display(v)
		}
		if f.Kind != RelationMany {
			for _, o := range options {
				fv.Options = append(fv.Options, OptionView{Value: o.Value, Label: o.Label, Selected: o.Value == fv.Value})
			}
		}
		if f.Kind == Markdown || f.Kind == Textarea || f.Kind == JSON {
			fv.Wide = true
		}
		out = append(out, fv)
	}
	return out, nil
}

func (h *Handlers) renderForm(r *web.Request, res Resource, rec Record) *web.Response {
	editing := rec != nil
	if rec == nil {
		rec = Record{}
	}
	fields, err := h.formFields(r, res, rec)
	if err != nil {
		return web.Fail(err)
	}
	id := Display(rec["id"])
	base := h.Panel.Path + "/r/" + res.Slug
	title := text.T("admin.new_named", strings.ToLower(res.Label))
	if editing {
		title = cmp.Or(Display(rec[res.TitleColumn]), text.T("admin.edit_named", res.Label))
	}
	media, err := db.Table("media").OrderByDesc("created_at").OrderByDesc("id").Limit(200).Pluck[string](r, "path")
	if err != nil {
		return web.Fail(err)
	}
	sh, err := h.shell(r, res.Slug, title)
	if err != nil {
		return web.Fail(err)
	}
	page := FormPage{
		Shell:      sh,
		Resource:   ResourceView{Slug: res.Slug, Label: res.Label, Plural: res.Plural, URL: base},
		Fields:     fields,
		Editing:    editing,
		ID:         id,
		Action:     base,
		Media:      media,
		PreviewURL: h.Panel.Path + "/markdown/preview",
	}
	if editing {
		u := me(r)
		page.Action = base + "/" + id
		page.DeleteURL = base + "/" + id + "/delete"
		page.CanDelete = CanDelete(u, res)
		page.PublicURL = res.PublicLink(rec)
		if CanUpdate(u, res) {
			for _, a := range res.Table.RowActions {
				page.RowActions = append(page.RowActions, ActionView{Name: a.Name, Label: a.Label, URL: base + "/" + id + "/actions/" + a.Name})
			}
		}
	}
	return web.View("admin.resources.form", page)
}

func (h *Handlers) create(r *web.Request) *web.Response {
	res, fail := h.resolve(r, r.PathValue("slug"))
	if fail != nil {
		return fail
	}
	if err := auth.Authorize[models.AdminUser](r, Create(res)); err != nil {
		return web.Fail(err)
	}
	return h.renderForm(r, res, nil)
}

func (h *Handlers) edit(r *web.Request) *web.Response {
	res, fail := h.resolve(r, r.PathValue("slug"))
	if fail != nil {
		return fail
	}
	if err := auth.Authorize[models.AdminUser](r, Update(res)); err != nil {
		return web.Fail(err)
	}
	rec, err := res.Source.Find(r, r.PathValue("id"))
	if err != nil {
		return web.Fail(err)
	}
	if rec == nil {
		return web.Abort(http.StatusNotFound)
	}
	return h.renderForm(r, res, rec)
}

// ErrorsResponse turns field errors into the framework's validation failure, in form order.
func ErrorsResponse(fields []Field, errs Errors) *web.Response {
	var out validation.Errors
	seen := map[string]bool{}
	for _, f := range fields {
		if msg, ok := errs[f.Name]; ok {
			out.Add(f.Name, msg)
			seen[f.Name] = true
		}
	}
	keys := make([]string, 0, len(errs))
	for k := range errs {
		if !seen[k] {
			keys = append(keys, k)
		}
	}
	slices.Sort(keys)
	for _, k := range keys {
		out.Add(k, errs[k])
	}
	return web.InvalidErrors(out)
}

func (h *Handlers) validated(r *web.Request, res Resource, id string) (Record, *web.Response) {
	var input Record
	fields := res.Form
	if res.Input != nil {
		in, err := res.Input(r)
		if err != nil {
			return nil, web.Fail(err)
		}
		input = in
		fields = slices.DeleteFunc(slices.Clone(res.Form), func(f Field) bool { _, ok := in[f.Name]; return !ok })
	} else {
		in, err := r.Bind[map[string]any]()
		if err != nil {
			return nil, web.Fail(err)
		}
		input = in
	}
	rec, errs := Coerce(fields, input)
	if errs != nil {
		return nil, ErrorsResponse(fields, errs)
	}
	errs = Errors{}
	for _, f := range fields {
		if !f.Unique {
			continue
		}
		v := rec[f.Name]
		if v == nil || v == "" {
			continue
		}
		taken, err := res.Source.Taken(r, f.Name, v, id)
		if err != nil {
			return nil, web.Fail(err)
		}
		if taken {
			errs[f.Name] = text.T("admin.unique_taken", strings.ToLower(f.Label))
		}
	}
	if len(errs) > 0 {
		return nil, ErrorsResponse(fields, errs)
	}
	return rec, nil
}

func (h *Handlers) store(r *web.Request) *web.Response {
	res, fail := h.resolve(r, r.PathValue("slug"))
	if fail != nil {
		return fail
	}
	if err := auth.Authorize[models.AdminUser](r, Create(res)); err != nil {
		return web.Fail(err)
	}
	rec, fail := h.validated(r, res, "")
	if fail != nil {
		return fail
	}
	id, err := res.Source.Insert(r, rec, res.Timestamps)
	if err != nil {
		return web.Fail(err)
	}
	return web.Redirect(h.Panel.Path+"/r/"+res.Slug+"/"+id+"/edit").With("status", text.T("admin.created", res.Label))
}

func (h *Handlers) update(r *web.Request) *web.Response {
	res, fail := h.resolve(r, r.PathValue("slug"))
	if fail != nil {
		return fail
	}
	if err := auth.Authorize[models.AdminUser](r, Update(res)); err != nil {
		return web.Fail(err)
	}
	id := r.PathValue("id")
	current, err := res.Source.Find(r, id)
	if err != nil {
		return web.Fail(err)
	}
	if current == nil {
		return web.Abort(http.StatusNotFound)
	}
	rec, fail := h.validated(r, res, id)
	if fail != nil {
		return fail
	}
	if err := res.Source.Update(r, id, rec, res.Timestamps); err != nil {
		return web.Fail(err)
	}
	return web.Redirect(h.Panel.Path+"/r/"+res.Slug+"/"+id+"/edit").With("status", text.T("admin.saved", res.Label))
}

func (h *Handlers) destroy(r *web.Request) *web.Response {
	res, fail := h.resolve(r, r.PathValue("slug"))
	if fail != nil {
		return fail
	}
	if err := auth.Authorize[models.AdminUser](r, Delete(res)); err != nil {
		return web.Fail(err)
	}
	if _, err := res.Source.Delete(r, []string{r.PathValue("id")}); err != nil {
		return web.Fail(err)
	}
	return web.Redirect(h.Panel.Path+"/r/"+res.Slug).With("status", text.T("admin.deleted", res.Label))
}

func (h *Handlers) runAction(r *web.Request, res Resource, name string, ids []string, bulk bool) (string, *web.Response) {
	actions := res.Table.RowActions
	if bulk {
		actions = res.Table.BulkActions
	}
	i := slices.IndexFunc(actions, func(a Action) bool { return a.Name == name })
	if i < 0 {
		return "", web.Abort(http.StatusNotFound)
	}
	a := actions[i]
	switch a.Kind {
	case ActionDelete:
		if err := auth.Authorize[models.AdminUser](r, Delete(res)); err != nil {
			return "", web.Fail(err)
		}
		n, err := res.Source.Delete(r, ids)
		if err != nil {
			return "", web.Fail(err)
		}
		return text.T("admin.deleted_count", n), nil
	default:
		if err := auth.Authorize[models.AdminUser](r, Update(res)); err != nil {
			return "", web.Fail(err)
		}
		n, err := res.Source.SetColumn(r, ids, a.Column, a.Value, res.Timestamps)
		if err != nil {
			return "", web.Fail(err)
		}
		return fmt.Sprintf("%s: %d record(s) updated.", a.Label, n), nil
	}
}

func (h *Handlers) bulk(r *web.Request) *web.Response {
	res, fail := h.resolve(r, r.PathValue("slug"))
	if fail != nil {
		return fail
	}
	input, err := r.Bind[map[string]any]()
	if err != nil {
		return web.Fail(err)
	}
	ids := ListOf(input["ids"])
	back := h.Panel.Path + "/r/" + res.Slug
	if len(ids) == 0 {
		return web.Redirect(back).With("status", text.T("admin.select_one"))
	}
	msg, fail := h.runAction(r, res, Display(input["action"]), ids, true)
	if fail != nil {
		return fail
	}
	return web.Redirect(back).With("status", msg)
}

func (h *Handlers) rowAction(r *web.Request) *web.Response {
	res, fail := h.resolve(r, r.PathValue("slug"))
	if fail != nil {
		return fail
	}
	id := r.PathValue("id")
	msg, fail := h.runAction(r, res, r.PathValue("action"), []string{id}, false)
	if fail != nil {
		return fail
	}
	return web.Redirect(h.Panel.Path+"/r/"+res.Slug+"/"+id+"/edit").With("status", msg)
}

// ---------------------------------------------------------------- media

// MediaDir is $APP_DATA_DIR/media.
func (h *Handlers) MediaDir() string { return MediaDir(h.Settings.DataDir) }

// MediaExtensions are the accepted upload types (SVG is refused: it can carry script).
var MediaExtensions = []string{"png", "jpg", "jpeg", "gif", "webp", "pdf", "txt", "csv", "zip"}

// MaxMediaBytes is the upload limit (10 MB).
const MaxMediaBytes = 10 << 20

// MediaInput is the upload form.
type MediaInput struct {
	File *web.Upload `json:"file"`
	Alt  string      `json:"alt"`
}

// Rules validates the alt text; the file is checked by the handler.
func (f *MediaInput) Rules() validation.Rules {
	return validation.For(f, rule.Field(&f.Alt, rule.Max(255)))
}

// MediaPage is the data of admin.media.
type MediaPage struct {
	Shell
	Items     []Record
	CanUpload bool
}

func (h *Handlers) mediaIndex(r *web.Request) *web.Response {
	items, err := Rows(r, db.Table("media").OrderByDesc("created_at").OrderByDesc("id").Limit(200))
	if err != nil {
		return web.Fail(err)
	}
	sh, err := h.shell(r, "media", text.T("admin.media"))
	if err != nil {
		return web.Fail(err)
	}
	return web.View("admin.media", MediaPage{Shell: sh, Items: items, CanUpload: CanUploadMedia(me(r))})
}

func (h *Handlers) mediaStore(r *web.Request) *web.Response {
	if err := auth.Authorize[models.AdminUser](r, UploadMedia); err != nil {
		return web.Fail(err)
	}
	in, err := r.Validate[MediaInput]()
	if err != nil {
		return web.Fail(err)
	}
	if in.File == nil {
		return web.Invalid("file", text.T("admin.choose_file"))
	}
	if in.File.Size > MaxMediaBytes {
		return web.Invalid("file", text.T("admin.file_too_large"))
	}
	ext := strings.ToLower(strings.TrimPrefix(filepath.Ext(in.File.Name), "."))
	if !slices.Contains(MediaExtensions, ext) {
		return web.Invalid("file", text.T("admin.file_types", strings.Join(MediaExtensions, ", ")))
	}
	id := NewID()
	name := strings.ToLower(id) + "." + ext
	dir := h.MediaDir()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return web.Fail(err)
	}
	src, err := in.File.Open()
	if err != nil {
		return web.Fail(err)
	}
	defer src.Close()
	dst, err := os.OpenFile(filepath.Join(dir, name), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		return web.Fail(err)
	}
	if _, err := io.Copy(dst, src); err != nil {
		_ = dst.Close()
		return web.Fail(err)
	}
	if err := dst.Close(); err != nil {
		return web.Fail(err)
	}
	err = db.Table("media").Insert(r, db.Values{
		"id": id, "path": "/media/" + name, "original_name": in.File.Name,
		"mime": cmp.Or(in.File.ContentType(), "application/octet-stream"), "size": in.File.Size,
		"alt": in.Alt, "created_at": Now(),
	})
	if err != nil {
		return web.Fail(err)
	}
	return web.Redirect(h.Panel.Path+"/media").With("status", text.T("admin.uploaded", "/media/"+name))
}

// Signed is the middleware of logged-in app pages outside the panel (the pipeline, the
// boards): a panel account is required, guests go to the login page.
func Signed() []web.Middleware {
	return []web.Middleware{auth.Authenticate{}, web.MiddlewareFunc(enterPanel)}
}
