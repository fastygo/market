//go:build !headless

package admin

import (
	"github.com/fastygo/market/internal/text"
	"net/http"
	"slices"
	"strings"

	"go.laravel.com/auth"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"github.com/fastygo/market/models"
)

// TypeInput is the content type form.
type TypeInput struct {
	Name        string     `json:"name"`
	Slug        string     `json:"slug"`
	Description string     `json:"description"`
	Icon        string     `json:"icon"`
	Fields      []FieldRow `json:"fields"`
}

// Rules validates the content type form.
func (f *TypeInput) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.Name, rule.Required, rule.Max(120)),
		rule.Field(&f.Slug, rule.Required, rule.Max(64), rule.Regex(`^[a-z0-9]+(-[a-z0-9]+)*$`)),
		rule.Field(&f.Description, rule.Max(500)),
		rule.Field(&f.Icon, rule.Max(40)),
	)
}

// TypeView is the content type in the form.
type TypeView struct {
	ID          string
	Name        string
	Slug        string
	Description string
	Icon        string
	Fields      []FieldRow
}

// TypeSummary is one row of the content type list.
type TypeSummary struct {
	ID          string
	Name        string
	Slug        string
	Description string
	Icon        string
	Fields      int
	Records     int
	EditURL     string
	RecordsURL  string
}

// TypesPage is the data of admin.types.index.
type TypesPage struct {
	Shell
	Types []TypeSummary
}

// TypeFormPage is the data of admin.types.form.
type TypeFormPage struct {
	Shell
	Type       TypeView
	Action     string
	Editing    bool
	DeleteURL  string
	FieldTypes []Choice
}

func (h *Handlers) authorizeTypes(r *web.Request) *web.Response {
	if !h.Panel.ContentTypes {
		return web.Abort(http.StatusNotFound)
	}
	if err := auth.Authorize[models.AdminUser](r, ManageContentTypes); err != nil {
		return web.Fail(err)
	}
	return nil
}

func (h *Handlers) typesIndex(r *web.Request) *web.Response {
	if fail := h.authorizeTypes(r); fail != nil {
		return fail
	}
	types, err := AllContentTypes(r)
	if err != nil {
		return web.Fail(err)
	}
	var out []TypeSummary
	for _, ct := range types {
		n, err := Source{TypeID: ct.ID}.Count(r)
		if err != nil {
			return web.Fail(err)
		}
		out = append(out, TypeSummary{ID: ct.ID, Name: ct.Name, Slug: ct.Slug, Description: ct.Description, Icon: ct.Icon, Fields: len(ct.Fields), Records: n,
			EditURL: h.Panel.Path + "/types/" + ct.ID + "/edit", RecordsURL: h.Panel.Path + "/r/" + ct.Slug})
	}
	sh, err := h.shell(r, "types", text.T("admin.content_types"))
	if err != nil {
		return web.Fail(err)
	}
	return web.View("admin.types.index", TypesPage{Shell: sh, Types: out})
}

func fieldTypeChoices() []Choice {
	out := make([]Choice, 0, len(FieldTypes))
	for _, t := range FieldTypes {
		out = append(out, Choice{Value: string(t), Label: strings.ReplaceAll(string(t), "_", " ")})
	}
	return out
}

func (h *Handlers) typesForm(r *web.Request, ct *ContentType) *web.Response {
	title := text.T("admin.new_content_type")
	page := TypeFormPage{Action: h.Panel.Path + "/types", FieldTypes: fieldTypeChoices()}
	if ct != nil {
		title = ct.Name
		page.Editing = true
		page.Action = h.Panel.Path + "/types/" + ct.ID
		page.DeleteURL = page.Action + "/delete"
		page.Type = TypeView{ID: ct.ID, Name: ct.Name, Slug: ct.Slug, Description: ct.Description, Icon: ct.Icon}
		for _, f := range ct.Fields {
			page.Type.Fields = append(page.Type.Fields, FieldRow{Name: f.Name, Label: f.Label, Type: string(f.Kind), Required: f.Required,
				Options: OptionsText(f.Options), Relation: RelationText(f.Relation), Help: f.Help})
		}
	} else {
		page.Type = TypeView{Icon: "database", Fields: []FieldRow{
			{Name: "title", Label: text.T("admin.title"), Type: "text", Required: true},
			{Name: "slug", Label: text.T("admin.slug"), Type: "slug"},
			{Name: "body", Label: text.T("admin.body"), Type: "markdown"},
		}}
	}
	sh, err := h.shell(r, "types", title)
	if err != nil {
		return web.Fail(err)
	}
	page.Shell = sh
	return web.View("admin.types.form", page)
}

func (h *Handlers) typesCreate(r *web.Request) *web.Response {
	if fail := h.authorizeTypes(r); fail != nil {
		return fail
	}
	return h.typesForm(r, nil)
}

func (h *Handlers) typesEdit(r *web.Request) *web.Response {
	if fail := h.authorizeTypes(r); fail != nil {
		return fail
	}
	ct, err := FindContentType(r, r.PathValue("id"))
	if err != nil {
		return web.Fail(err)
	}
	if ct == nil {
		return web.Abort(http.StatusNotFound)
	}
	return h.typesForm(r, ct)
}

func (h *Handlers) saveType(r *web.Request, id string) (string, *web.Response) {
	in, err := r.Validate[TypeInput]()
	if err != nil {
		return "", web.Fail(err)
	}
	fields, errs := BuildFields(in.Fields)
	if errs != nil {
		return "", ErrorsResponse(nil, errs)
	}
	if _, ok := h.Panel.Find(in.Slug); ok || slices.Contains(ReservedSlugs, in.Slug) {
		return "", web.Invalid("slug", text.T("admin.slug_reserved"))
	}
	exists, err := SlugTaken(r, in.Slug, id)
	if err != nil {
		return "", web.Fail(err)
	}
	if exists {
		return "", web.Invalid("slug", text.T("admin.slug_taken"))
	}
	id, err = SaveContentType(r, id, TypeValues{Name: in.Name, Slug: in.Slug, Description: in.Description, Icon: in.Icon, Fields: fields})
	if err != nil {
		return "", web.Fail(err)
	}
	return id, nil
}

func (h *Handlers) typesStore(r *web.Request) *web.Response {
	if fail := h.authorizeTypes(r); fail != nil {
		return fail
	}
	id, fail := h.saveType(r, "")
	if fail != nil {
		return fail
	}
	return web.Redirect(h.Panel.Path+"/types/"+id+"/edit").With("status", text.T("admin.type_created"))
}

func (h *Handlers) typesUpdate(r *web.Request) *web.Response {
	if fail := h.authorizeTypes(r); fail != nil {
		return fail
	}
	id := r.PathValue("id")
	ct, err := FindContentType(r, id)
	if err != nil {
		return web.Fail(err)
	}
	if ct == nil {
		return web.Abort(http.StatusNotFound)
	}
	if _, fail := h.saveType(r, id); fail != nil {
		return fail
	}
	return web.Redirect(h.Panel.Path+"/types/"+id+"/edit").With("status", text.T("admin.type_saved"))
}

func (h *Handlers) typesDestroy(r *web.Request) *web.Response {
	if fail := h.authorizeTypes(r); fail != nil {
		return fail
	}
	id := r.PathValue("id")
	if err := DeleteContentType(r, id); err != nil {
		return web.Fail(err)
	}
	return web.Redirect(h.Panel.Path+"/types").With("status", text.T("admin.type_deleted"))
}
