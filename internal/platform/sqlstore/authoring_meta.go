package sqlstore

import (
	"context"
	"fmt"
	"io"
	"strings"
	"unicode/utf8"

	"github.com/fastygo/market/internal/authoring"
	"github.com/fastygo/market/internal/cabinet"
)

// fullItem is the cabinet view of a product: card data, prices of the
// regular and extended offers, cover and gallery.
// NewItemSaleMode is the sale mode of items created in the cabinet; empty means freeze_only
// (ADR-0037). Tests set on_sale, as the PocketBase test app did with a create hook.
var NewItemSaleMode = ""

func fullItem(ctx context.Context, rec *rec) authoring.Item {
	it := itemFromRecord(rec)
	attrs := map[string]any{}
	_ = rec.UnmarshalJSONField("attributes", &attrs)
	str := func(k string) string {
		v, _ := attrs[k].(string)
		return v
	}
	it.Meta = authoring.Meta{Title: it.Title, Slug: it.Slug, Excerpt: rec.GetString("excerpt"), Category: rec.GetString("category"),
		DemoURL: rec.GetString("demo_url"), Stack: str("stack"), Tags: str("tags"), Currency: "RUB"}
	offers, _ := findRecords(ctx, "offers", "product = {:p}", "license_type", 20, 0, P{"p": rec.Id})
	for _, o := range offers {
		if !o.GetBool("active") {
			continue
		}
		it.Meta.Currency = o.GetString("currency")
		switch o.GetString("license_type") {
		case "regular":
			it.Meta.Price = int64(o.GetInt("price_minor"))
			reg := int64(o.GetInt("regular_price_minor"))
			it.Meta.Regular = &reg
		case "extended":
			it.Meta.Extended = int64(o.GetInt("price_minor"))
		}
	}
	it.Meta.Pricing = &authoring.Pricing{Affiliate: rec.GetBool("affiliate_enabled"), From: rec.GetBool("price_from"),
		Note: rec.GetString("price_note")}
	it.SaleMode = rec.GetString("sale_mode")
	if it.SaleMode != "on_sale" {
		it.SaleMode = "freeze_only"
	}
	it.CoverURL = fileURL(ctx, rec, rec.GetString("cover"))
	it.ReviewNote = rec.GetString("review_note")
	it.Updated = rec.GetDateTime("updated")
	for _, n := range rec.GetStringSlice("images") {
		it.Images = append(it.Images, authoring.Image{Name: n, URL: fileURL(ctx, rec, n)})
	}
	return it
}

func validMeta(m *authoring.Meta) error {
	m.Title = strings.TrimSpace(m.Title)
	m.Excerpt = strings.TrimSpace(m.Excerpt)
	if m.Slug == "" {
		m.Slug = cabinet.Slugify(m.Title)
	}
	if m.Title == "" || len(m.Title) > 200 || len(m.Excerpt) > 500 || !cabinet.ValidSlug(m.Slug) ||
		m.Price < 0 || m.Extended < 0 || len(m.Stack) > 120 || len(m.Tags) > 300 {
		return authoring.ErrInvalid
	}
	if m.Regular != nil && *m.Regular != 0 && (*m.Regular < 0 || *m.Regular <= m.Price) {
		return authoring.ErrInvalid // the regular price is above the intro price
	}
	if m.DemoURL != "" && !strings.HasPrefix(m.DemoURL, "https://") && !strings.HasPrefix(m.DemoURL, "http://") {
		return authoring.ErrInvalid
	}
	if m.Currency == "" {
		m.Currency = "RUB"
	}
	if m.Pricing != nil {
		return validPricing(m.Pricing)
	}
	return nil
}

// validPricing trims the note: plain text, one line, at most 200 runes.
func validPricing(p *authoring.Pricing) error {
	p.Note = strings.TrimSpace(p.Note)
	if utf8.RuneCountInString(p.Note) > authoring.MaxPriceNote || strings.ContainsAny(p.Note, "\r\n") {
		return authoring.ErrInvalid
	}
	return nil
}

func applyPricing(rec *rec, p authoring.Pricing) {
	rec.Set("affiliate_enabled", p.Affiliate)
	rec.Set("price_from", p.From)
	rec.Set("price_note", p.Note)
}

func applyMeta(ctx context.Context, rec *rec, m authoring.Meta) error {
	if other, err := findFirstByData(ctx, "products", "slug", m.Slug); err == nil && other.Id != rec.Id {
		return authoring.ErrInvalid
	}
	if m.Category != "" {
		if _, err := findFirst(ctx, "categories", "id = {:id} && taxonomy_id = 'category'", P{"id": m.Category}); err != nil {
			return authoring.ErrInvalid
		}
	}
	attrs := map[string]any{}
	_ = rec.UnmarshalJSONField("attributes", &attrs)
	attrs["stack"], attrs["tags"] = strings.TrimSpace(m.Stack), strings.TrimSpace(m.Tags)
	rec.Set("title", m.Title)
	rec.Set("slug", m.Slug)
	rec.Set("excerpt", m.Excerpt)
	rec.Set("category", m.Category)
	rec.Set("demo_url", m.DemoURL)
	rec.Set("attributes", attrs)
	if m.Pricing != nil {
		applyPricing(rec, *m.Pricing)
	}
	if err := save(ctx, rec); err != nil {
		return err
	}
	for lic, price := range map[string]int64{"regular": m.Price, "extended": m.Extended} {
		o, err := findFirst(ctx, "offers", "product = {:p} && license_type = {:l} && currency = {:c}",
			P{"p": rec.Id, "l": lic, "c": m.Currency})
		if err != nil {
			if lic == "extended" && price == 0 {
				continue
			}
			o = newRec("offers")
			o.Load(map[string]any{"product": rec.Id, "seller": rec.GetString("seller"), "license_type": lic, "currency": m.Currency,
				"tax_category": "standard", "support_months": 6})
		}
		o.Set("price_minor", price)
		o.Set("active", lic == "regular" || price > 0)
		if lic == "regular" && m.Regular != nil {
			o.Set("regular_price_minor", *m.Regular)
		}
		if err := save(ctx, o); err != nil {
			return err
		}
	}
	return nil
}

// Create implements authoring.Store.
func (a *Authoring) Create(ctx context.Context, userID, sellerID string, m authoring.Meta) (authoring.Item, error) {
	if err := validMeta(&m); err != nil {
		return authoring.Item{}, err
	}
	var out authoring.Item
	err := runTx(ctx, "tx", func(ctx context.Context) error {
		n, err := count(ctx, `SELECT COUNT(*) FROM seller_members WHERE user_id = {:u} AND seller_id = {:s}`, P{"u": userID, "s": sellerID})
		if err != nil {
			return err
		}
		if n == 0 {
			return authoring.ErrDenied
		}
		rec := newRec("products")
		rec.Load(map[string]any{"seller": sellerID, "product_type": "plain", "status": "draft", "description_version": 0})
		if NewItemSaleMode != "" {
			rec.Set("sale_mode", NewItemSaleMode)
		}
		if m.Pricing == nil {
			applyPricing(rec, authoring.DefaultPricing)
		}
		if err := applyMeta(ctx, rec, m); err != nil {
			return err
		}
		out = fullItem(ctx, rec)
		return nil
	})
	return out, err
}

// SaveMeta implements authoring.Store.
func (a *Authoring) SaveMeta(ctx context.Context, userID, productID string, m authoring.Meta) (authoring.Item, error) {
	if err := validMeta(&m); err != nil {
		return authoring.Item{}, err
	}
	var out authoring.Item
	err := runTx(ctx, "tx", func(ctx context.Context) error {
		if err := ensureMember(ctx, userID, productID); err != nil {
			return err
		}
		rec, err := findByID(ctx, "products", productID)
		if err != nil {
			return authoring.ErrNotFound
		}
		if err := applyMeta(ctx, rec, m); err != nil {
			return err
		}
		out = fullItem(ctx, rec)
		return nil
	})
	return out, err
}

// SetCover implements authoring.Store (replaces the cover file).
func (a *Authoring) SetCover(ctx context.Context, userID, productID, filename string, r io.Reader) (authoring.Image, error) {
	var out authoring.Image
	data, err := io.ReadAll(io.LimitReader(r, authoring.MaxImageBytes+1))
	if err != nil {
		return out, fmt.Errorf("authoring: read cover: %w", err)
	}
	if int64(len(data)) > authoring.MaxImageBytes || len(data) == 0 {
		return out, authoring.ErrTooLarge
	}
	mime, ok := authoring.DetectImage(data)
	if !ok {
		return out, authoring.ErrBadImage
	}
	name := authoring.SafeImageName(filename, mime)
	var stored mediaFile
	old := ""
	err = runTx(ctx, "tx", func(ctx context.Context) error {
		if err := ensureMember(ctx, userID, productID); err != nil {
			return err
		}
		rec, err := findByID(ctx, "products", productID)
		if err != nil {
			return authoring.ErrNotFound
		}
		if stored, err = storeMedia(ctx, a.MediaDir, "products", productID, "cover", name, mime, data); err != nil {
			return err
		}
		oldID := rec.GetString("cover_media_id")
		old = rec.GetString("cover")
		rec.Set("cover_media_id", stored.ID)
		if err := save(ctx, rec); err != nil {
			return err
		}
		if oldID != "" {
			if _, err := execN(ctx, "DELETE FROM media WHERE id = {:id}", P{"id": oldID}); err != nil {
				return err
			}
		}
		out = authoring.Image{Name: stored.Path, URL: mediaURL(stored.Path)}
		return nil
	})
	if err != nil {
		removeMediaFiles(a.MediaDir, stored.Path)
		return out, err
	}
	removeMediaFiles(a.MediaDir, old)
	return out, nil
}

// Act implements authoring.Store: seller status moves. Publishing is the
// editor's decision (editorial.ModerateProduct).
func (a *Authoring) Act(ctx context.Context, userID, productID, action string) (authoring.Item, error) {
	from := map[string][]string{
		authoring.ActSubmit:   {"draft"},
		authoring.ActWithdraw: {"in_review"},
		authoring.ActUnlist:   {"published"},
		authoring.ActRelist:   {"unlisted"},
		authoring.ActArchive:  {"draft", "in_review", "published", "unlisted"},
	}
	to := map[string]string{authoring.ActSubmit: "in_review", authoring.ActWithdraw: "draft", authoring.ActUnlist: "unlisted",
		authoring.ActRelist: "in_review", authoring.ActArchive: "archived"}
	allowed, ok := from[action]
	if !ok {
		return authoring.Item{}, authoring.ErrInvalid
	}
	var out authoring.Item
	err := runTx(ctx, "tx", func(ctx context.Context) error {
		if err := ensureMember(ctx, userID, productID); err != nil {
			return err
		}
		rec, err := findByID(ctx, "products", productID)
		if err != nil {
			return authoring.ErrNotFound
		}
		okFrom := false
		for _, s := range allowed {
			okFrom = okFrom || rec.GetString("status") == s
		}
		if !okFrom {
			return authoring.ErrConflict
		}
		if action == authoring.ActSubmit && strings.TrimSpace(rec.GetString("title")) == "" {
			return authoring.ErrInvalid
		}
		rec.Set("status", to[action])
		if err := save(ctx, rec); err != nil {
			return err
		}
		out = fullItem(ctx, rec)
		return nil
	})
	return out, err
}

// Categories implements authoring.Store.
func (a *Authoring) Categories(ctx context.Context) ([]authoring.Category, error) {
	recs, err := findRecords(ctx, "categories", "taxonomy_id = 'category'", "sort,title", 500, 0, nil)
	if err != nil {
		return nil, err
	}
	out := make([]authoring.Category, 0, len(recs))
	for _, r := range recs {
		out = append(out, authoring.Category{ID: r.Id, Title: r.GetString("title")})
	}
	return out, nil
}
