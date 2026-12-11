package managed

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"

	"go.laravel.com/db"
	"go.laravel.com/web"

	"github.com/fastygo/market/internal/codexmap"
)

// Records of the contract (Codex v0.4 with profile managed/v1); optional fields are omitted when
// empty, as the canonical form wants.

// Meta is one metadata value ({value, private?}).
type Meta struct {
	Value   any  `json:"value"`
	Private bool `json:"private,omitzero"`
}

// TermRef is one term of an entry.
type TermRef struct {
	Taxonomy string `json:"taxonomy"`
	TermID   string `json:"term_id"`
}

// Entry is a Codex entry (products, offers, sellers, pages, articles, collections).
type Entry struct {
	ID              string          `json:"id"`
	Locale          string          `json:"locale"`
	Kind            string          `json:"kind"`
	Status          string          `json:"status"`
	Visibility      string          `json:"visibility"`
	Slug            string          `json:"slug"`
	Title           string          `json:"title"`
	Version         int64           `json:"version"`
	CreatedAt       string          `json:"created_at"`
	UpdatedAt       string          `json:"updated_at"`
	Content         string          `json:"content,omitempty"`
	Excerpt         string          `json:"excerpt,omitempty"`
	AuthorID        string          `json:"author_id,omitempty"`
	ParentID        string          `json:"parent_id,omitempty"`
	FeaturedMediaID string          `json:"featured_media_id,omitempty"`
	Template        string          `json:"template,omitempty"`
	Terms           []TermRef       `json:"terms,omitempty"`
	Order           int64           `json:"order"`
	Pinned          bool            `json:"pinned"`
	Format          string          `json:"format,omitempty"`
	PublishedAt     string          `json:"published_at,omitempty"`
	Metadata        map[string]Meta `json:"metadata,omitempty"`
}

// Term is a Codex term.
type Term struct {
	ID          string `json:"id"`
	Locale      string `json:"locale"`
	TaxonomyID  string `json:"taxonomy_id"`
	Name        string `json:"name"`
	Slug        string `json:"slug"`
	Description string `json:"description,omitempty"`
	ParentID    string `json:"parent_id,omitempty"`
	Version     int64  `json:"version"`
	CreatedAt   string `json:"created_at"`
	UpdatedAt   string `json:"updated_at"`
}

// TaxonomyDefinition is the definition half of a taxonomy (taxonomy.schema.json).
type TaxonomyDefinition struct {
	ID              string   `json:"id"`
	Locale          string   `json:"locale"`
	Label           string   `json:"label"`
	Mode            string   `json:"mode"`
	AssignedToKinds []string `json:"assigned_to_kinds"`
	Public          bool     `json:"public"`
	Version         int      `json:"version"`
}

// Taxonomy is a definition with its terms.
type Taxonomy struct {
	Definition TaxonomyDefinition `json:"definition"`
	Terms      []Term             `json:"terms"`
}

// Comment is a Codex comment (the market's reviews).
type Comment struct {
	ID         string `json:"id"`
	Locale     string `json:"locale,omitempty"`
	EntryID    string `json:"entry_id"`
	ParentID   string `json:"parent_id,omitempty"`
	AuthorName string `json:"author_name,omitempty"`
	Content    string `json:"content"`
	Status     string `json:"status"`
	Version    int64  `json:"version"`
	CreatedAt  string `json:"created_at"`
	UpdatedAt  string `json:"updated_at"`
}

// MenuTarget links a menu item to a record.
type MenuTarget struct {
	Kind string `json:"kind"`
	ID   string `json:"id"`
}

// MenuItem is one item of a menu.
type MenuItem struct {
	ID     string      `json:"id"`
	Label  string      `json:"label"`
	URL    string      `json:"url"`
	Order  int64       `json:"order"`
	Target *MenuTarget `json:"target,omitempty"`
}

// Menu is a Codex menu.
type Menu struct {
	ID       string     `json:"id"`
	Location string     `json:"location"`
	Locale   string     `json:"locale"`
	Items    []MenuItem `json:"items"`
}

// Settings is the site's settings record.
type Settings struct {
	ID        string `json:"id"`
	Locale    string `json:"locale"`
	Title     string `json:"title"`
	Language  string `json:"language"`
	Version   int    `json:"version"`
	CreatedAt string `json:"created_at"`
	UpdatedAt string `json:"updated_at"`
}

// Media is one uploaded file.
type Media struct {
	ID        string `json:"id"`
	URL       string `json:"url"`
	Mime      string `json:"mime"`
	Size      int64  `json:"size"`
	Alt       string `json:"alt,omitempty"`
	Title     string `json:"title,omitempty"`
	CreatedAt string `json:"created_at,omitempty"`
}

// OrderLine is one line of an order (order.schema.json $defs.Line).
type OrderLine struct {
	ID                string `json:"id"`
	ProductID         string `json:"product_id"`
	OfferID           string `json:"offer_id,omitempty"`
	SellerID          string `json:"seller_id,omitempty"`
	Title             string `json:"title"`
	ProductSlug       string `json:"product_slug,omitempty"`
	LicenseType       string `json:"license_type,omitempty"`
	LicenseTitle      string `json:"license_title,omitempty"`
	Quantity          int64  `json:"quantity"`
	UnitPriceMinor    int64  `json:"unit_price_minor"`
	UnitDiscountMinor int64  `json:"unit_discount_minor"`
	TotalMinor        int64  `json:"total_minor"`
	TaxCategory       string `json:"tax_category,omitempty"`
	TaxRateBP         int64  `json:"tax_rate_bp"`
	TaxMode           string `json:"tax_mode,omitempty"`
	TaxMinor          int64  `json:"tax_minor"`
	SaleModel         string `json:"sale_model,omitempty"`
	CommissionMinor   int64  `json:"commission_minor"`
	SupportMonths     int64  `json:"support_months"`
}

// Order is a checkout (order.schema.json): never edited as content, read with orders:read.
type Order struct {
	ID              string      `json:"id"`
	Number          string      `json:"number"`
	Status          string      `json:"status"`
	Currency        string      `json:"currency"`
	CustomerID      string      `json:"customer_id,omitempty"`
	CustomerEmail   string      `json:"customer_email,omitempty"`
	Storefront      string      `json:"storefront,omitempty"`
	Region          string      `json:"region,omitempty"`
	CustomerCountry string      `json:"customer_country,omitempty"`
	Lines           []OrderLine `json:"lines"`
	SubtotalMinor   int64       `json:"subtotal_minor"`
	DiscountMinor   int64       `json:"discount_minor"`
	TaxMinor        int64       `json:"tax_minor"`
	TotalMinor      int64       `json:"total_minor"`
	TaxDisplay      string      `json:"tax_display"`
	TermsVersion    string      `json:"terms_version,omitempty"`
	PaidAt          string      `json:"paid_at,omitempty"`
	CancelledAt     string      `json:"cancelled_at,omitempty"`
	CancelReason    string      `json:"cancel_reason,omitempty"`
	Version         int64       `json:"version"`
	CreatedAt       string      `json:"created_at"`
	UpdatedAt       string      `json:"updated_at"`
}

// Dictionary is the UI dictionary of a locale.
type Dictionary struct {
	Locale       string            `json:"locale"`
	SourceLocale string            `json:"source_locale,omitempty"`
	Messages     map[string]string `json:"messages"`
}

// List is a page of records.
// Setting is one settings row {key, value, version, updated_at} (GET /settings/{key}, get_setting).
type Setting struct {
	Key       string `json:"key"`
	Value     any    `json:"value"`
	Version   int    `json:"version"`
	UpdatedAt string `json:"updated_at"`
}

type List[T any] struct {
	Data    []T `json:"data"`
	Page    int `json:"page"`
	PerPage int `json:"per_page"`
	Total   int `json:"total"`
}

const (
	defaultPerPage = 50
	maxPerPage     = 100
	published      = "published"
	public         = "public"
)

// ErrNotFound is a missing record (404, MCP not_found).
var ErrNotFound = errors.New("not found")

// Query is the filter of a list.
type Query struct {
	Kind     string `json:"kind,omitempty"`
	Status   string `json:"status,omitempty"`
	Locale   string `json:"locale,omitempty"`
	Q        string `json:"q,omitempty"`
	Taxonomy string `json:"taxonomy,omitempty"`
	EntryID  string `json:"entry_id,omitempty"`
	Email    string `json:"customer_email,omitempty"`
	Page     int    `json:"page,omitempty"`
	PerPage  int    `json:"per_page,omitempty"`
}

func queryOf(r *web.Request) Query {
	qs := r.URL.Query()
	page, _ := strconv.Atoi(qs.Get("page"))
	per, _ := strconv.Atoi(qs.Get("per_page"))
	return Query{Kind: strings.TrimSpace(qs.Get("kind")), Status: strings.TrimSpace(qs.Get("status")), Locale: strings.TrimSpace(qs.Get("locale")),
		Q: strings.TrimSpace(qs.Get("q")), Taxonomy: strings.TrimSpace(qs.Get("taxonomy")), EntryID: strings.TrimSpace(qs.Get("entry_id")),
		Email: strings.TrimSpace(qs.Get("customer_email")), Page: page, PerPage: per}
}

func (q Query) bounds() (page, per int) {
	page, per = max(q.Page, 1), q.PerPage
	if per < 1 {
		per = defaultPerPage
	}
	return page, min(per, maxPerPage)
}

func pageOf[T any](q Query, all []T) List[T] {
	page, per := q.bounds()
	start := min((page-1)*per, len(all))
	end := min(start+per, len(all))
	data := all[start:end]
	if data == nil {
		data = []T{}
	}
	return List[T]{Data: data, Page: page, PerPage: per, Total: len(all)}
}

// stampOut is a stored time as RFC 3339 UTC ("" when empty).
func stampOut(s string) string {
	t := codexmap.ParseTime(s)
	if t.IsZero() {
		return ""
	}
	return t.UTC().Format("2006-01-02T15:04:05.000Z")
}

// required is stampOut with a fallback for the required created_at / updated_at.
func required(s, fallback string) string {
	if v := stampOut(s); v != "" {
		return v
	}
	if v := stampOut(fallback); v != "" {
		return v
	}
	return "1970-01-01T00:00:00.000Z"
}

// placeholders returns "?, ?, ?" for n values.
func placeholders(n int) string { return strings.TrimSuffix(strings.Repeat("?, ", n), ", ") }

// ---------------------------------------------------------------- entries

type entryRow struct {
	ID          string `db:"id"`
	Locale      string `db:"locale"`
	Kind        string `db:"kind"`
	Status      string `db:"status"`
	Visibility  string `db:"visibility"`
	Slug        string `db:"slug"`
	Title       string `db:"title"`
	Content     string `db:"content"`
	Excerpt     string `db:"excerpt"`
	AuthorID    string `db:"author_id"`
	SellerID    string `db:"seller_id"`
	ParentID    string `db:"parent_id"`
	MediaID     string `db:"featured_media_id"`
	Template    string `db:"template"`
	Position    int64  `db:"position"`
	Pinned      int64  `db:"pinned"`
	Format      string `db:"format"`
	Metadata    string `db:"metadata"`
	Version     int64  `db:"version"`
	PublishedAt string `db:"published_at"`
	CreatedAt   string `db:"created_at"`
	UpdatedAt   string `db:"updated_at"`
}

const entryCols = `e.id, e.locale, e.kind, e.status, COALESCE(NULLIF(e.visibility, ''), 'public') AS visibility, e.slug, e.title,
	e.content, e.excerpt, COALESCE(e.author_id, '') AS author_id, COALESCE(e.seller_id, '') AS seller_id,
	COALESCE(e.parent_id, '') AS parent_id, COALESCE(e.featured_media_id, '') AS featured_media_id, e.template, e.position,
	e.pinned, e.format, COALESCE(e.metadata, '') AS metadata, e.version, COALESCE(e.published_at, '') AS published_at,
	COALESCE(e.created_at, '') AS created_at, COALESCE(e.updated_at, '') AS updated_at`

// entryWhere builds the filter: without entries:read only published, public, listed entries
// (an unlisted product is still served by id, as the storefront serves it by link).
func entryWhere(q Query, drafts bool, id string) (string, []any) {
	where := []string{"e.deleted_at IS NULL"}
	var args []any
	if !drafts {
		where = append(where, "e.status = 'published'", "COALESCE(NULLIF(e.visibility, ''), 'public') = 'public'")
		if id == "" {
			where = append(where, "NOT EXISTS (SELECT 1 FROM product_details d WHERE d.entry_id = e.id AND d.listed = 0)")
		}
		// an offer is public only while it is active and its product is published and public
		// (an archived or draft product must not show through its offers)
		where = append(where, `(e.kind <> 'offer' OR EXISTS (SELECT 1 FROM offers o JOIN entries p ON p.id = o.product_id
			WHERE o.id = e.id AND o.active = 1 AND p.deleted_at IS NULL AND p.status = 'published'
			AND COALESCE(NULLIF(p.visibility, ''), 'public') = 'public'))`)
	}
	if id != "" {
		where, args = append(where, "e.id = ?"), append(args, id)
	}
	if q.Kind != "" {
		where, args = append(where, "e.kind = ?"), append(args, q.Kind)
	}
	if q.Status != "" {
		where, args = append(where, "e.status = ?"), append(args, q.Status)
	}
	if q.Locale != "" {
		where, args = append(where, "e.locale IN (?, 'und')"), append(args, q.Locale)
	}
	if q.Q != "" {
		where, args = append(where, "(LOWER(e.title) LIKE ? OR LOWER(e.slug) LIKE ?)"), append(args, "%"+strings.ToLower(q.Q)+"%", "%"+strings.ToLower(q.Q)+"%")
	}
	return strings.Join(where, " AND "), args
}

func (a *api) listEntries(ctx context.Context, tok *Token, q Query) (List[Entry], error) {
	drafts := tok.Can("entries:read")
	page, per := q.bounds()
	out := List[Entry]{Data: []Entry{}, Page: page, PerPage: per}
	if !drafts && q.Status != "" && q.Status != published {
		return out, nil
	}
	where, args := entryWhere(q, drafts, "")
	if err := db.SelectOneInto(ctx, &out.Total, "SELECT COUNT(*) FROM entries e WHERE "+where, args...); err != nil {
		return out, err
	}
	var rows []entryRow
	err := db.SelectInto(ctx, &rows, "SELECT "+entryCols+" FROM entries e WHERE "+where+
		" ORDER BY e.pinned DESC, e.position, COALESCE(e.published_at, e.created_at) DESC, e.id LIMIT ? OFFSET ?",
		append(args, per, (page-1)*per)...)
	if err != nil {
		return out, err
	}
	out.Data, err = a.entriesOf(ctx, rows, drafts)
	return out, err
}

func (a *api) getEntry(ctx context.Context, tok *Token, id string) (Entry, error) {
	drafts := tok.Can("entries:read")
	where, args := entryWhere(Query{}, drafts, id)
	var rows []entryRow
	if err := db.SelectInto(ctx, &rows, "SELECT "+entryCols+" FROM entries e WHERE "+where, args...); err != nil {
		return Entry{}, err
	}
	all, err := a.entriesOf(ctx, rows, drafts)
	if err != nil || len(all) == 0 {
		return Entry{}, cmpErr(err, ErrNotFound)
	}
	return all[0], nil
}

func cmpErr(err, fallback error) error {
	if err != nil {
		return err
	}
	return fallback
}

// privateMeta are the metadata fields that are personal or business data (codex commerce manifest:
// a seller's legal ids and tax profile): served only to a token with entries:read, marked private.
var privateMeta = map[string]bool{"legal_ids": true, "tax_profile": true}

// entriesOf maps rows to entries with their terms and the typed fields of the commerce kinds.
func (a *api) entriesOf(ctx context.Context, rows []entryRow, drafts bool) ([]Entry, error) {
	out := make([]Entry, 0, len(rows))
	if len(rows) == 0 {
		return out, nil
	}
	ids := make([]any, len(rows))
	for i, r := range rows {
		ids[i] = r.ID
	}
	terms, err := termRefs(ctx, ids)
	if err != nil {
		return nil, err
	}
	extra, err := commerceMeta(ctx, rows)
	if err != nil {
		return nil, err
	}
	for _, r := range rows {
		e := Entry{ID: r.ID, Locale: r.Locale, Kind: r.Kind, Status: r.Status, Visibility: r.Visibility, Slug: r.Slug,
			Title: r.Title, Version: max(r.Version, 1), CreatedAt: required(r.CreatedAt, r.UpdatedAt), UpdatedAt: required(r.UpdatedAt, r.CreatedAt),
			Content: r.Content, Excerpt: r.Excerpt, AuthorID: r.AuthorID, ParentID: r.ParentID, FeaturedMediaID: r.MediaID,
			Template: r.Template, Terms: terms[r.ID], Order: r.Position, Pinned: r.Pinned != 0, Format: r.Format,
			PublishedAt: stampOut(r.PublishedAt)}
		if e.Locale == "" {
			e.Locale = a.site.Locale
		}
		meta := map[string]Meta{}
		var flat map[string]any
		if r.Metadata != "" && json.Unmarshal([]byte(r.Metadata), &flat) == nil {
			for k, v := range flat {
				meta[k] = Meta{Value: v}
			}
		}
		for k, v := range extra[r.ID] {
			meta[k] = Meta{Value: v}
		}
		if r.Kind == "product" && r.SellerID != "" {
			meta["seller_id"] = Meta{Value: r.SellerID}
		}
		for k, m := range meta {
			if privateMeta[k] {
				if !drafts {
					delete(meta, k)
					continue
				}
				m.Private = true
				meta[k] = m
			}
		}
		if len(meta) > 0 {
			e.Metadata = meta
		}
		out = append(out, e)
	}
	return out, nil
}

func termRefs(ctx context.Context, ids []any) (map[string][]TermRef, error) {
	var rows []struct {
		EntryID  string `db:"entry_id"`
		Taxonomy string `db:"taxonomy_id"`
		TermID   string `db:"term_id"`
	}
	err := db.SelectInto(ctx, &rows, `SELECT et.entry_id, t.taxonomy_id, t.id AS term_id FROM entry_terms et
		JOIN terms t ON t.id = et.term_id WHERE et.entry_id IN (`+placeholders(len(ids))+`) ORDER BY et.position, t.id`, ids...)
	out := map[string][]TermRef{}
	for _, r := range rows {
		out[r.EntryID] = append(out[r.EntryID], TermRef{Taxonomy: r.Taxonomy, TermID: r.TermID})
	}
	return out, err
}

// commerceMeta reads the typed columns of products, offers and sellers into the metadata fields
// the codex commerce manifest declares.
// mediaPathsOf maps media ids to their stored paths.
func mediaPathsOf(ctx context.Context, ids []any) (map[string]string, error) {
	out := map[string]string{}
	if len(ids) == 0 {
		return out, nil
	}
	var rows []struct {
		ID   string `db:"id"`
		Path string `db:"path"`
	}
	if err := db.SelectInto(ctx, &rows, `SELECT id, path FROM media WHERE id IN (`+placeholders(len(ids))+`)`, ids...); err != nil {
		return nil, err
	}
	for _, r := range rows {
		out[r.ID] = r.Path
	}
	return out, nil
}

func commerceMeta(ctx context.Context, rows []entryRow) (map[string]map[string]any, error) {
	byKind := map[string][]any{}
	for _, r := range rows {
		byKind[r.Kind] = append(byKind[r.Kind], r.ID)
	}
	out := map[string]map[string]any{}
	if ids := byKind["product"]; len(ids) > 0 {
		var ps []struct {
			ID        string  `db:"entry_id"`
			Type      string  `db:"product_type"`
			Demo      string  `db:"demo_url"`
			Attrs     string  `db:"attributes"`
			PriceFrom int64   `db:"price_from"`
			Note      string  `db:"price_note"`
			Aff       int64   `db:"affiliate_enabled"`
			Avg       float64 `db:"rating_avg"`
			Count     int64   `db:"rating_count"`
			Sales     int64   `db:"sales_count"`
			Gallery   string  `db:"gallery"`
		}
		if err := db.SelectInto(ctx, &ps, `SELECT entry_id, product_type, demo_url, COALESCE(attributes, '') AS attributes, price_from,
			price_note, affiliate_enabled, rating_avg, rating_count, sales_count, COALESCE(gallery, '') AS gallery
			FROM product_details WHERE entry_id IN (`+placeholders(len(ids))+`)`, ids...); err != nil {
			return nil, err
		}
		// what the product page shows besides the details: the cover, the gallery and the
		// published releases (version, changelog, size; the files stay behind /dl)
		covers := map[string]string{}
		for _, r := range rows {
			if r.Kind == "product" && r.MediaID != "" {
				covers[r.ID] = r.MediaID
			}
		}
		galleries := map[string][]string{}
		mediaIDs := []any{}
		for _, id := range covers {
			mediaIDs = append(mediaIDs, id)
		}
		for _, p := range ps {
			var g []string
			if p.Gallery != "" && json.Unmarshal([]byte(p.Gallery), &g) == nil && len(g) > 0 {
				galleries[p.ID] = g
				for _, id := range g {
					mediaIDs = append(mediaIDs, id)
				}
			}
		}
		paths, err := mediaPathsOf(ctx, mediaIDs)
		if err != nil {
			return nil, err
		}
		var rels []struct {
			ProductID string `db:"product_id"`
			Version   string `db:"version"`
			Changelog string `db:"changelog"`
			Size      int64  `db:"size"`
			At        string `db:"created_at"`
		}
		if err := db.SelectInto(ctx, &rels, `SELECT product_id, version, COALESCE(changelog, '') AS changelog, COALESCE(size, 0) AS size,
			COALESCE(released_at, created_at, '') AS created_at FROM product_releases WHERE status = 'published' AND product_id IN (`+
			placeholders(len(ids))+`) ORDER BY created_at DESC, id`, ids...); err != nil {
			return nil, err
		}
		releases := map[string][]map[string]any{}
		for _, x := range rels {
			releases[x.ProductID] = append(releases[x.ProductID], map[string]any{"version": x.Version, "changelog": x.Changelog,
				"size": x.Size, "published_at": stampOut(x.At)})
		}
		for _, p := range ps {
			m := map[string]any{"product_type": p.Type, "price_from": p.PriceFrom != 0, "affiliate_enabled": p.Aff != 0,
				"rating_avg": p.Avg, "rating_count": p.Count, "sales_count": p.Sales}
			if p.Demo != "" {
				m["demo_url"] = p.Demo
			}
			if p.Note != "" {
				m["price_note"] = p.Note
			}
			var attrs any
			if p.Attrs != "" && json.Unmarshal([]byte(p.Attrs), &attrs) == nil && attrs != nil {
				m["attributes"] = attrs
			}
			if path := paths[covers[p.ID]]; path != "" {
				m["cover_image"] = "/media/" + path
			}
			var gallery []string
			for _, id := range galleries[p.ID] {
				if path := paths[id]; path != "" {
					gallery = append(gallery, "/media/"+path)
				}
			}
			if len(gallery) > 0 {
				m["gallery"] = gallery
			}
			if rs := releases[p.ID]; len(rs) > 0 {
				m["releases"] = rs
			}
			out[p.ID] = m
		}
	}
	if ids := byKind["offer"]; len(ids) > 0 {
		var os []struct {
			ID       string `db:"id"`
			Product  string `db:"product_id"`
			License  string `db:"license_type"`
			Price    int64  `db:"price"`
			Regular  int64  `db:"regular_price"`
			Currency string `db:"currency"`
			TaxCat   string `db:"tax_category"`
			Support  int64  `db:"support_months"`
			Stock    *int64 `db:"stock"`
			SKU      string `db:"sku"`
			Active   int64  `db:"active"`
		}
		if err := db.SelectInto(ctx, &os, `SELECT id, product_id, license_type, price, regular_price, currency, tax_category,
			support_months, stock, sku, active FROM offers WHERE id IN (`+placeholders(len(ids))+`)`, ids...); err != nil {
			return nil, err
		}
		for _, o := range os {
			m := map[string]any{"product_id": o.Product, "license_type": o.License, "price": o.Price, "currency": o.Currency,
				"tax_category": o.TaxCat, "support_months": o.Support, "active": o.Active != 0}
			if o.Regular != 0 {
				m["regular_price"] = o.Regular
			}
			if o.Stock != nil {
				m["stock"] = *o.Stock
			}
			if o.SKU != "" {
				m["sku"] = o.SKU
			}
			out[o.ID] = m
		}
	}
	if ids := byKind["seller"]; len(ids) > 0 {
		var ss []struct {
			ID       string `db:"id"`
			Headline string `db:"headline"`
			Website  string `db:"website"`
			Operator int64  `db:"is_operator"`
			Bps      int64  `db:"commission_bps"`
			Legal    string `db:"legal_ids"`
			Tax      string `db:"tax_profile"`
			Avatar   string `db:"avatar"`
		}
		if err := db.SelectInto(ctx, &ss, `SELECT s.id, s.headline, s.website, s.is_operator, s.commission_bps, COALESCE(s.legal_ids, '') AS legal_ids,
			COALESCE(s.tax_profile, '') AS tax_profile, COALESCE(m.path, '') AS avatar
			FROM sellers s LEFT JOIN media m ON m.id = s.avatar_media_id WHERE s.id IN (`+placeholders(len(ids))+`)`, ids...); err != nil {
			return nil, err
		}
		for _, s := range ss {
			m := map[string]any{"is_operator": s.Operator != 0, "commission_bps": s.Bps}
			if s.Headline != "" {
				m["headline"] = s.Headline
			}
			if s.Website != "" {
				m["website"] = s.Website
			}
			if s.Avatar != "" {
				m["avatar_url"] = "/media/" + s.Avatar
			}
			for k, raw := range map[string]string{"legal_ids": s.Legal, "tax_profile": s.Tax} {
				var v any
				if raw != "" && json.Unmarshal([]byte(raw), &v) == nil && v != nil {
					m[k] = v
				}
			}
			out[s.ID] = m
		}
	}
	return out, nil
}

// ---------------------------------------------------------------- terms, taxonomies, comments

type termRow struct {
	ID          string `db:"id"`
	Locale      string `db:"locale"`
	TaxonomyID  string `db:"taxonomy_id"`
	Name        string `db:"name"`
	Slug        string `db:"slug"`
	Description string `db:"description"`
	ParentID    string `db:"parent_id"`
	Version     int64  `db:"version"`
	CreatedAt   string `db:"created_at"`
	UpdatedAt   string `db:"updated_at"`
}

func (a *api) termsOf(ctx context.Context, taxonomy, id, locale string) ([]Term, error) {
	where, args := []string{"1 = 1"}, []any{}
	if taxonomy != "" {
		where, args = append(where, "taxonomy_id = ?"), append(args, taxonomy)
	}
	if id != "" {
		where, args = append(where, "id = ?"), append(args, id)
	}
	if locale != "" {
		where, args = append(where, "locale = ?"), append(args, locale)
	}
	var rows []termRow
	if err := db.SelectInto(ctx, &rows, `SELECT id, locale, taxonomy_id, name, slug, description, COALESCE(parent_id, '') AS parent_id,
		version, COALESCE(created_at, '') AS created_at, COALESCE(updated_at, '') AS updated_at FROM terms WHERE `+
		strings.Join(where, " AND ")+` ORDER BY taxonomy_id, position, name, id`, args...); err != nil {
		return nil, err
	}
	out := make([]Term, 0, len(rows))
	for _, r := range rows {
		out = append(out, Term{ID: r.ID, Locale: cmpStr(r.Locale, a.site.Locale), TaxonomyID: r.TaxonomyID, Name: r.Name, Slug: r.Slug,
			Description: r.Description, ParentID: r.ParentID, Version: max(r.Version, 1),
			CreatedAt: required(r.CreatedAt, r.UpdatedAt), UpdatedAt: required(r.UpdatedAt, r.CreatedAt)})
	}
	return out, nil
}

func cmpStr(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

func (a *api) listTerms(ctx context.Context, q Query) (List[Term], error) {
	all, err := a.termsOf(ctx, q.Taxonomy, "", q.Locale)
	return pageOf(q, all), err
}

func (a *api) getTerm(ctx context.Context, id string) (Term, error) {
	all, err := a.termsOf(ctx, "", id, "")
	if err != nil || len(all) == 0 {
		return Term{}, cmpErr(err, ErrNotFound)
	}
	return all[0], nil
}

func (a *api) listTaxonomies(ctx context.Context) ([]Taxonomy, error) {
	var rows []struct {
		ID           string `db:"id"`
		Name         string `db:"name"`
		Hierarchical int64  `db:"hierarchical"`
		Kinds        string `db:"kinds"`
	}
	if err := db.SelectInto(ctx, &rows, `SELECT id, name, hierarchical, COALESCE(kinds, '') AS kinds FROM taxonomies ORDER BY id`); err != nil {
		return nil, err
	}
	out := make([]Taxonomy, 0, len(rows))
	for _, r := range rows {
		kinds := []string{}
		if r.Kinds != "" && json.Unmarshal([]byte(r.Kinds), &kinds) != nil {
			kinds = strings.Split(r.Kinds, ",")
		}
		mode := "flat"
		if r.Hierarchical != 0 {
			mode = "hierarchical"
		}
		terms, err := a.termsOf(ctx, r.ID, "", "")
		if err != nil {
			return nil, err
		}
		out = append(out, Taxonomy{Definition: TaxonomyDefinition{ID: r.ID, Locale: a.site.Locale, Label: cmpStr(r.Name, r.ID), Mode: mode,
			AssignedToKinds: kinds, Public: true, Version: 1}, Terms: terms})
	}
	return out, nil
}

func (a *api) commentsOf(ctx context.Context, all bool, entryID, id, status string) ([]Comment, error) {
	where, args := []string{"1 = 1"}, []any{}
	if !all {
		where = append(where, "c.status = 'approved'",
			"EXISTS (SELECT 1 FROM entries e WHERE e.id = c.entry_id AND e.status = 'published' AND e.deleted_at IS NULL)")
	} else if status != "" {
		where, args = append(where, "c.status = ?"), append(args, status)
	}
	if entryID != "" {
		where, args = append(where, "c.entry_id = ?"), append(args, entryID)
	}
	if id != "" {
		where, args = append(where, "c.id = ?"), append(args, id)
	}
	var rows []struct {
		ID         string `db:"id"`
		Locale     string `db:"locale"`
		EntryID    string `db:"entry_id"`
		ParentID   string `db:"parent_id"`
		AuthorName string `db:"author_name"`
		Content    string `db:"content"`
		Status     string `db:"status"`
		Version    int64  `db:"version"`
		CreatedAt  string `db:"created_at"`
		UpdatedAt  string `db:"updated_at"`
	}
	if err := db.SelectInto(ctx, &rows, `SELECT c.id, c.locale, c.entry_id, COALESCE(c.parent_id, '') AS parent_id, c.author_name, c.content,
		c.status, c.version, COALESCE(c.created_at, '') AS created_at, COALESCE(c.updated_at, '') AS updated_at
		FROM comments c WHERE `+strings.Join(where, " AND ")+` ORDER BY c.created_at DESC, c.id`, args...); err != nil {
		return nil, err
	}
	out := make([]Comment, 0, len(rows))
	for _, r := range rows {
		out = append(out, Comment{ID: r.ID, Locale: r.Locale, EntryID: r.EntryID, ParentID: r.ParentID, AuthorName: r.AuthorName,
			Content: r.Content, Status: r.Status, Version: max(r.Version, 1),
			CreatedAt: required(r.CreatedAt, r.UpdatedAt), UpdatedAt: required(r.UpdatedAt, r.CreatedAt)})
	}
	return out, nil
}

func (a *api) listComments(ctx context.Context, tok *Token, q Query) (List[Comment], error) {
	all, err := a.commentsOf(ctx, tok.Can("comments:read"), q.EntryID, "", q.Status)
	return pageOf(q, all), err
}

func (a *api) getComment(ctx context.Context, tok *Token, id string) (Comment, error) {
	all, err := a.commentsOf(ctx, tok.Can("comments:read"), "", id, "")
	if err != nil || len(all) == 0 {
		return Comment{}, cmpErr(err, ErrNotFound)
	}
	return all[0], nil
}

// ---------------------------------------------------------------- menus, settings, media

// primaryMenu is the published pages in their order (the storefront footer links them).
func (a *api) primaryMenu(ctx context.Context) (Menu, error) {
	var rows []struct {
		ID       string `db:"id"`
		Slug     string `db:"slug"`
		Title    string `db:"title"`
		Position int64  `db:"position"`
	}
	m := Menu{ID: "primary", Location: "primary", Locale: a.site.Locale, Items: []MenuItem{}}
	err := db.SelectInto(ctx, &rows, `SELECT id, slug, title, position FROM entries WHERE kind = 'page' AND status = 'published'
		AND deleted_at IS NULL ORDER BY position, title, id`)
	for i, r := range rows {
		m.Items = append(m.Items, MenuItem{ID: r.ID, Label: r.Title, URL: "/pages/" + r.Slug, Order: int64(i), Target: &MenuTarget{Kind: "page", ID: r.ID}})
	}
	return m, err
}

func (a *api) getMenu(ctx context.Context, id string) (Menu, error) {
	if id != "primary" {
		return Menu{}, ErrNotFound
	}
	return a.primaryMenu(ctx)
}

func (a *api) settingsOf(ctx context.Context) (Settings, error) {
	title := a.site.Title
	if a.site.Name != nil {
		title = cmpStr(a.site.Name(ctx), title)
	}
	var stamps struct {
		C string `db:"c"`
		U string `db:"u"`
	}
	_ = db.SelectOneInto(ctx, &stamps, `SELECT COALESCE(MIN(created_at), '') AS c, COALESCE(MAX(updated_at), '') AS u FROM storefronts`)
	return Settings{ID: "site", Locale: a.site.Locale, Title: cmpStr(title, "Market"), Language: a.site.Locale, Version: 1,
		CreatedAt: required(stamps.C, stamps.U), UpdatedAt: required(stamps.U, stamps.C)}, nil
}

// setting answers one key of the settings (title, locale, language): the market keeps them in the
// storefront row and the server env, so there are no other keys.
func (a *api) setting(ctx context.Context, key string) (Setting, error) {
	st, err := a.settingsOf(ctx)
	if err != nil {
		return Setting{}, err
	}
	values := map[string]any{"title": st.Title, "site_name": st.Title, "locale": st.Locale, "language": st.Language}
	v, ok := values[key]
	if !ok {
		return Setting{}, ErrNotFound
	}
	return Setting{Key: key, Value: v, Version: st.Version, UpdatedAt: st.UpdatedAt}, nil
}

func (a *api) listMedia(ctx context.Context, q Query) (List[Media], error) {
	var rows []struct {
		ID        string `db:"id"`
		Path      string `db:"path"`
		Name      string `db:"original_name"`
		Mime      string `db:"mime"`
		Size      int64  `db:"size"`
		Alt       string `db:"alt"`
		CreatedAt string `db:"created_at"`
	}
	if err := db.SelectInto(ctx, &rows, `SELECT id, path, COALESCE(original_name, '') AS original_name, COALESCE(mime, '') AS mime,
		COALESCE(size, 0) AS size, COALESCE(alt, '') AS alt, COALESCE(created_at, '') AS created_at FROM media ORDER BY created_at DESC, id`); err != nil {
		return List[Media]{}, err
	}
	out := make([]Media, 0, len(rows))
	for _, r := range rows {
		out = append(out, Media{ID: r.ID, URL: "/media/" + strings.TrimPrefix(r.Path, "/"), Mime: cmpStr(r.Mime, "application/octet-stream"),
			Size: r.Size, Alt: r.Alt, Title: r.Name, CreatedAt: stampOut(r.CreatedAt)})
	}
	return pageOf(q, out), nil
}

// ---------------------------------------------------------------- orders

type orderRow struct {
	ID            string `db:"id"`
	Number        string `db:"number"`
	Status        string `db:"status"`
	Currency      string `db:"currency"`
	CustomerID    string `db:"customer_id"`
	CustomerEmail string `db:"customer_email"`
	Storefront    string `db:"storefront_id"`
	Region        string `db:"region"`
	Country       string `db:"customer_country"`
	Subtotal      int64  `db:"subtotal_minor"`
	Discount      int64  `db:"discount_minor"`
	Tax           int64  `db:"tax_minor"`
	Total         int64  `db:"total_minor"`
	TaxDisplay    string `db:"tax_display"`
	Terms         string `db:"terms_version"`
	Version       int64  `db:"version"`
	PaidAt        string `db:"paid_at"`
	CancelledAt   string `db:"cancelled_at"`
	CancelReason  string `db:"cancel_reason"`
	CreatedAt     string `db:"created_at"`
	UpdatedAt     string `db:"updated_at"`
}

const orderCols = `id, number, status, currency, COALESCE(customer_id, '') AS customer_id, customer_email, storefront_id, region,
	customer_country, subtotal_minor, discount_minor, tax_minor, total_minor, tax_display, terms_version, version,
	COALESCE(paid_at, '') AS paid_at, COALESCE(cancelled_at, '') AS cancelled_at, cancel_reason,
	COALESCE(created_at, '') AS created_at, COALESCE(updated_at, '') AS updated_at`

var cancelReasons = map[string]bool{"timeout_requested": true, "provider_canceled": true, "buyer": true, "operator": true}

func (a *api) listOrders(ctx context.Context, q Query) (List[Order], error) {
	page, per := q.bounds()
	out := List[Order]{Data: []Order{}, Page: page, PerPage: per}
	where, args := []string{"1 = 1"}, []any{}
	if q.Status != "" {
		where, args = append(where, "status = ?"), append(args, q.Status)
	}
	if q.Email != "" {
		where, args = append(where, "LOWER(customer_email) = ?"), append(args, strings.ToLower(q.Email))
	}
	if q.Q != "" {
		where, args = append(where, "number LIKE ?"), append(args, "%"+q.Q+"%")
	}
	w := strings.Join(where, " AND ")
	if err := db.SelectOneInto(ctx, &out.Total, "SELECT COUNT(*) FROM orders WHERE "+w, args...); err != nil {
		return out, err
	}
	var rows []orderRow
	if err := db.SelectInto(ctx, &rows, "SELECT "+orderCols+" FROM orders WHERE "+w+" ORDER BY created_at DESC, id LIMIT ? OFFSET ?",
		append(args, per, (page-1)*per)...); err != nil {
		return out, err
	}
	var err error
	out.Data, err = ordersOf(ctx, rows)
	return out, err
}

func (a *api) getOrder(ctx context.Context, id string) (Order, error) {
	var rows []orderRow
	if err := db.SelectInto(ctx, &rows, "SELECT "+orderCols+" FROM orders WHERE id = ? OR number = ?", id, id); err != nil {
		return Order{}, err
	}
	all, err := ordersOf(ctx, rows)
	if err != nil || len(all) == 0 {
		return Order{}, cmpErr(err, ErrNotFound)
	}
	return all[0], nil
}

func ordersOf(ctx context.Context, rows []orderRow) ([]Order, error) {
	out := make([]Order, 0, len(rows))
	if len(rows) == 0 {
		return out, nil
	}
	ids := make([]any, len(rows))
	for i, r := range rows {
		ids[i] = r.ID
	}
	var lr []struct {
		OrderID      string `db:"order_id"`
		ID           string `db:"id"`
		ProductID    string `db:"product_id"`
		OfferID      string `db:"offer_id"`
		SellerID     string `db:"seller_id"`
		Title        string `db:"title"`
		Slug         string `db:"product_slug"`
		License      string `db:"license_type"`
		LicenseTitle string `db:"license_title"`
		Qty          int64  `db:"quantity"`
		Unit         int64  `db:"unit_price_minor"`
		UnitDiscount int64  `db:"unit_discount_minor"`
		Total        int64  `db:"total_minor"`
		TaxCat       string `db:"tax_category"`
		RateBP       int64  `db:"tax_rate_bp"`
		TaxMode      string `db:"tax_mode"`
		Tax          int64  `db:"tax_minor"`
		SaleModel    string `db:"sale_model"`
		Commission   int64  `db:"commission_minor"`
		Support      int64  `db:"support_months"`
	}
	if err := db.SelectInto(ctx, &lr, `SELECT order_id, id, product_id, offer_id, seller_id, title, product_slug, license_type, license_title,
		quantity, unit_price_minor, unit_discount_minor, total_minor, tax_category, tax_rate_bp, tax_mode, tax_minor, sale_model,
		commission_minor, support_months FROM order_lines WHERE order_id IN (`+placeholders(len(ids))+`) ORDER BY id`, ids...); err != nil {
		return nil, err
	}
	byOrder := map[string][]OrderLine{}
	for _, l := range lr {
		byOrder[l.OrderID] = append(byOrder[l.OrderID], OrderLine{ID: l.ID, ProductID: l.ProductID, OfferID: l.OfferID, SellerID: l.SellerID,
			Title: cmpStr(l.Title, l.Slug), ProductSlug: l.Slug, LicenseType: l.License, LicenseTitle: l.LicenseTitle, Quantity: max(l.Qty, 1),
			UnitPriceMinor: l.Unit, UnitDiscountMinor: l.UnitDiscount, TotalMinor: l.Total, TaxCategory: l.TaxCat, TaxRateBP: l.RateBP,
			TaxMode: l.TaxMode, TaxMinor: l.Tax, SaleModel: l.SaleModel, CommissionMinor: l.Commission, SupportMonths: l.Support})
	}
	for _, r := range rows {
		o := Order{ID: r.ID, Number: cmpStr(r.Number, r.ID), Status: r.Status, Currency: r.Currency, CustomerID: r.CustomerID,
			CustomerEmail: r.CustomerEmail, Storefront: r.Storefront, Region: r.Region, CustomerCountry: r.Country,
			Lines: byOrder[r.ID], SubtotalMinor: r.Subtotal, DiscountMinor: r.Discount, TaxMinor: r.Tax, TotalMinor: r.Total,
			TaxDisplay: cmpStr(r.TaxDisplay, "inclusive"), TermsVersion: r.Terms, PaidAt: stampOut(r.PaidAt),
			CancelledAt: stampOut(r.CancelledAt), Version: max(r.Version, 1),
			CreatedAt: required(r.CreatedAt, r.UpdatedAt), UpdatedAt: required(r.UpdatedAt, r.CreatedAt)}
		if cancelReasons[r.CancelReason] {
			o.CancelReason = r.CancelReason
		}
		if o.Lines == nil {
			o.Lines = []OrderLine{}
		}
		out = append(out, o)
	}
	return out, nil
}

// ---------------------------------------------------------------- answers

// Problem is an error body with a status ({error, message, field?}).
type Problem struct {
	Status  int    `json:"-"`
	Code    string `json:"error"`
	Message string `json:"message"`
	Field   string `json:"field,omitempty"`
}

func (p *Problem) Error() string { return p.Message }

// errReadOnly answers the contract's writes: content is edited in the panel and the cabinets.
var errReadOnly = &Problem{Status: http.StatusMethodNotAllowed, Code: "read_only",
	Message: "the market's managed API is read only: edit content in the admin panel or the cabinets"}

func readOnly(*web.Request) *web.Response { return answer(nil, errReadOnly) }

// errNoGraph answers GET /graph and get_graph: the market serves no content graph.
var errNoGraph = &Problem{Status: http.StatusNotImplemented, Code: "not_implemented", Message: "the market serves no content graph"}

func notFound() *web.Response {
	return web.JSON(problem{Error: "not_found", Message: "no such record"}).WithStatus(http.StatusNotFound)
}

func answer(v any, err error) *web.Response {
	if errors.Is(err, ErrNotFound) {
		return notFound()
	}
	var pe *Problem
	if errors.As(err, &pe) {
		return web.JSON(pe).WithStatus(pe.Status)
	}
	if err != nil {
		return web.Fail(err)
	}
	return web.JSON(v)
}
