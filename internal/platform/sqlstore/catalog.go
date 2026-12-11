// Package sqlstore holds the Laravel Go adapters of the market (ADR-0040): repositories that
// implement the interfaces of the domain packages on the market schema (Codex entries, terms and
// comments plus the commerce tables), through go.laravel.com/db on SQLite or PostgreSQL. It
// was ported from the PocketBase adapter (removed) one interface at a time.
package sqlstore

import (
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"

	"go.laravel.com/db"

	"github.com/fastygo/market/internal/catalog"
	"github.com/fastygo/market/internal/codexmap"
	"github.com/fastygo/market/internal/media"
	"github.com/fastygo/market/internal/platform/money"
	"github.com/fastygo/market/internal/storefront"
)

// Catalog implements catalog.Reader and storefront.Reader.
type Catalog struct {
	// MediaDir is $APP_DATA_DIR/media (originals of covers and galleries).
	MediaDir string
	Covers   *media.Store
}

var (
	_ catalog.Reader    = (*Catalog)(nil)
	_ storefront.Reader = (*Catalog)(nil)
)

type productRow struct {
	ID              string  `db:"id"`
	Slug            string  `db:"slug"`
	Title           string  `db:"title"`
	Excerpt         string  `db:"excerpt"`
	Description     string  `db:"description"`
	DescriptionHTML string  `db:"description_html"`
	ProductType     string  `db:"product_type"`
	DemoURL         string  `db:"demo_url"`
	Cover           string  `db:"cover"`
	CatSlug         string  `db:"cat_slug"`
	CatTitle        string  `db:"cat_title"`
	SellerName      string  `db:"seller_name"`
	SellerSlug      string  `db:"seller_slug"`
	PriceMinor      *int64  `db:"price_minor"`
	Attributes      string  `db:"attributes"`
	RatingAvg       float64 `db:"rating_avg"`
	RatingCount     int     `db:"rating_count"`
	PublishedAt     string  `db:"published_at"`
	UpdatedAt       string  `db:"updated_at"`
	SaleMode        string  `db:"sale_mode"`
	IntroUntil      string  `db:"intro_until"`
	Affiliate       bool    `db:"affiliate_enabled"`
	PriceFrom       bool    `db:"price_from"`
	PriceNote       string  `db:"price_note"`
	Gallery         string  `db:"gallery"`
}

// minPrice is the lowest active offer in the storefront currency (one correlated subquery per
// returned row, no N+1).
const minPrice = `(SELECT MIN(o.price) FROM offers o WHERE o.product_id = e.id AND o.active = 1 AND o.currency = ?)`

// productSelect reads public products: Codex entries of kind product, published and listed.
// The first ? is the currency of minPrice.
const productSelect = `
SELECT e.id, e.slug, e.title, e.excerpt, e.content AS description, e.content_html AS description_html,
       d.product_type, d.demo_url, COALESCE(m.path, '') AS cover,
       COALESCE(t.slug, '') AS cat_slug, COALESCE(t.name, '') AS cat_title,
       s.display_name AS seller_name, s.slug AS seller_slug,
       COALESCE(d.attributes, '') AS attributes, d.rating_avg, d.rating_count,
       COALESCE(e.published_at, '') AS published_at, COALESCE(e.updated_at, '') AS updated_at, d.sale_mode, COALESCE(d.intro_until, '') AS intro_until,
       d.affiliate_enabled, d.price_from, d.price_note, COALESCE(d.gallery, '') AS gallery,
       ` + minPrice + ` AS price_minor
FROM entries e
JOIN product_details d ON d.entry_id = e.id
JOIN sellers s ON s.id = e.seller_id
LEFT JOIN media m ON m.id = e.featured_media_id
LEFT JOIN entry_terms et ON et.entry_id = e.id
LEFT JOIN terms t ON t.id = et.term_id AND t.taxonomy_id = 'category'
WHERE e.kind = 'product' AND e.status = 'published' AND e.deleted_at IS NULL`

// listed leaves unlisted products (reachable by link only) out of lists.
const listed = ` AND d.listed = 1`

func (r productRow) toDomain(currency string, c *Catalog) catalog.Product {
	p := catalog.Product{
		ID: r.ID, Slug: r.Slug, Title: r.Title, Excerpt: r.Excerpt, Description: r.Description,
		DescriptionHTML: r.DescriptionHTML, ProductType: r.ProductType, DemoURL: r.DemoURL,
		SellerName: r.SellerName, SellerSlug: r.SellerSlug,
		Category: catalog.Category{Slug: r.CatSlug, Title: r.CatTitle},
		OnSale:   r.SaleMode == "on_sale", IntroUntil: codexmap.ParseTime(r.IntroUntil),
		Affiliate: r.Affiliate, PriceFrom: r.PriceFrom, PriceNote: r.PriceNote,
	}
	if p.ProductType == "" {
		p.ProductType = catalog.DefaultProductType
	}
	if r.Cover != "" {
		p.CoverURL = MediaURL(r.Cover)
		if c.Covers != nil {
			p.CoverSrcset = c.Covers.Srcset(r.ID, r.Cover)
		}
	}
	if r.PriceMinor != nil {
		p.Price, p.HasOffer = money.Money{Minor: *r.PriceMinor, Currency: currency}, true
	}
	var attrs map[string]any
	if r.Attributes != "" && json.Unmarshal([]byte(r.Attributes), &attrs) == nil {
		p.Stack, _ = attrs["stack"].(string)
		if tags, _ := attrs["tags"].(string); tags != "" {
			for _, t := range strings.Split(tags, ",") {
				if t = strings.TrimSpace(t); t != "" {
					p.Tags = append(p.Tags, t)
				}
			}
		}
	}
	p.Rating, p.RatingCount = r.RatingAvg, r.RatingCount
	p.PublishedAt = codexmap.ParseTime(r.PublishedAt)
	p.UpdatedAt = codexmap.ParseTime(r.UpdatedAt)
	return p
}

// MediaURL is the public URL of a media file (served by admin.SupportRoutes).
func MediaURL(path string) string {
	if path == "" {
		return ""
	}
	return "/media/" + path
}

// listSelect is productSelect without the description (only the product page shows it).
var listSelect = strings.Replace(productSelect, "e.content AS description, e.content_html AS description_html,",
	"'' AS description, '' AS description_html,", 1)

// Products lists published, listed products, newest first.
func (c *Catalog) Products(ctx context.Context, currency string, f catalog.Filter) ([]catalog.Product, error) {
	q := listSelect + listed
	args := []any{currency}
	if f.Category != "" {
		q += ` AND t.slug = ?`
		args = append(args, f.Category)
	}
	if f.Seller != "" {
		q += ` AND s.slug = ?`
		args = append(args, f.Seller)
	}
	if f.Exclude != "" {
		q += ` AND e.slug != ?`
		args = append(args, f.Exclude)
	}
	if query := searchTerm(f.Query); strings.TrimSpace(f.Query) != "" && query == "" {
		q += ` AND 1 = 0` // only punctuation: nothing to search for
	} else if query != "" {
		// FTS5 is SQLite-only; the portable search is a case-insensitive substring over the title,
		// the excerpt, the category and the store name (ADR-0040).
		like := "%" + query + "%"
		q += ` AND (LOWER(e.title) LIKE ? OR LOWER(e.excerpt) LIKE ? OR LOWER(COALESCE(t.name, '')) LIKE ? OR LOWER(s.display_name) LIKE ?)`
		args = append(args, like, like, like, like)
	}
	if f.Free {
		q += ` AND ` + minPrice + ` = 0`
		args = append(args, currency)
	}
	if f.MinPrice > 0 {
		q += ` AND ` + minPrice + ` >= ?`
		args = append(args, currency, f.MinPrice)
	}
	if f.MaxPrice > 0 {
		q += ` AND ` + minPrice + ` <= ?`
		args = append(args, currency, f.MaxPrice)
	}
	if len(f.IDs) > 0 {
		q += ` AND e.id IN (` + strings.TrimSuffix(strings.Repeat("?,", len(f.IDs)), ",") + `)`
		for _, id := range f.IDs {
			args = append(args, id)
		}
	}
	switch f.Sort {
	case "price":
		q += ` ORDER BY price_minor ASC, e.published_at DESC NULLS LAST`
	case "-price":
		q += ` ORDER BY price_minor DESC, e.published_at DESC NULLS LAST`
	case "popular":
		q += ` ORDER BY d.sales_count DESC, e.published_at DESC NULLS LAST`
	case "rating":
		q += ` ORDER BY d.rating_avg DESC, d.rating_count DESC, e.published_at DESC NULLS LAST`
	default:
		q += ` ORDER BY e.published_at DESC NULLS LAST, e.created_at DESC`
	}
	limit := f.Limit
	if limit <= 0 || limit > 100 {
		limit = 100
	}
	q += fmt.Sprintf(` LIMIT %d`, limit)
	if f.Offset > 0 && f.Offset <= catalog.PageSize*(catalog.MaxPage-1) {
		q += fmt.Sprintf(` OFFSET %d`, f.Offset)
	}
	rows, err := db.Select[productRow](ctx, q, args...)
	if err != nil {
		return nil, fmt.Errorf("catalog: products: %w", err)
	}
	out := make([]catalog.Product, 0, len(rows))
	for _, r := range rows {
		out = append(out, r.toDomain(currency, c))
	}
	return out, nil
}

// searchTerm is the lower-cased query (at most 100 characters) or "" when it has no letters or
// digits; LIKE wildcards in it are matched literally by removing them.
func searchTerm(q string) string {
	q = strings.ToValidUTF8(strings.TrimSpace(q), "")
	if r := []rune(q); len(r) > 100 {
		q = string(r[:100])
	}
	q = strings.NewReplacer("%", "", "_", "").Replace(strings.ToLower(q))
	if strings.IndexFunc(q, func(r rune) bool { return r >= '0' && r <= '9' || r >= 'a' && r <= 'z' || r > 127 }) < 0 {
		return ""
	}
	return q
}

// Product loads one published product by slug (listed or not).
func (c *Catalog) Product(ctx context.Context, currency, slug string) (catalog.Product, error) {
	r, err := db.SelectOne[productRow](ctx, productSelect+` AND e.slug = ? LIMIT 1`, currency, slug)
	if db.IsNotFound(err) {
		return catalog.Product{}, catalog.ErrNotFound
	}
	if err != nil {
		return catalog.Product{}, fmt.Errorf("catalog: product: %w", err)
	}
	p := r.toDomain(currency, c)
	var gallery []string
	if r.Gallery != "" && json.Unmarshal([]byte(r.Gallery), &gallery) == nil && len(gallery) > 0 {
		paths, err := mediaPaths(ctx, gallery)
		if err != nil {
			return p, err
		}
		for _, id := range gallery {
			if path := paths[id]; path != "" {
				p.Images = append(p.Images, MediaURL(path))
			}
		}
	}
	offers, err := db.Select[struct {
		License string `db:"license_type"`
		Price   int64  `db:"price"`
		Support int    `db:"support_months"`
		Regular int64  `db:"regular_price"`
	}](ctx, `SELECT license_type, price, support_months, regular_price FROM offers
		WHERE product_id = ? AND active = 1 AND currency = ? ORDER BY price`, r.ID, currency)
	if err != nil {
		return p, fmt.Errorf("catalog: offers: %w", err)
	}
	for _, o := range offers {
		off := catalog.Offer{License: o.License, Price: money.Money{Minor: o.Price, Currency: currency}, SupportMonths: o.Support}
		if o.Regular > o.Price {
			off.Regular = money.Money{Minor: o.Regular, Currency: currency}
		}
		p.Offers = append(p.Offers, off)
	}
	rels, err := db.Select[struct {
		Version   string `db:"version"`
		Changelog string `db:"changelog"`
		Size      int64  `db:"size"`
		At        string `db:"created_at"`
	}](ctx, `SELECT version, changelog, size, COALESCE(created_at, '') AS created_at FROM product_releases
		WHERE product_id = ? AND status = 'published' ORDER BY created_at DESC LIMIT 10`, r.ID)
	if err != nil {
		return p, fmt.Errorf("catalog: releases: %w", err)
	}
	for _, x := range rels {
		p.Releases = append(p.Releases, catalog.Release{Version: x.Version, Changelog: x.Changelog, Size: x.Size, At: codexmap.ParseTime(x.At)})
	}
	return p, nil
}

// mediaPaths maps media ids to their file paths.
func mediaPaths(ctx context.Context, ids []string) (map[string]string, error) {
	rows, err := db.Select[struct {
		ID   string `db:"id"`
		Path string `db:"path"`
	}](ctx, `SELECT id, path FROM media WHERE id IN (`+strings.TrimSuffix(strings.Repeat("?,", len(ids)), ",")+`)`, anySlice(ids)...)
	out := make(map[string]string, len(rows))
	for _, r := range rows {
		out[r.ID] = r.Path
	}
	return out, err
}

func anySlice(s []string) []any {
	out := make([]any, len(s))
	for i, v := range s {
		out[i] = v
	}
	return out
}

type categoryRow struct {
	Slug  string `db:"slug"`
	Title string `db:"title"`
}

// Categories lists the product categories (Codex terms of the category taxonomy) by position.
func (c *Catalog) Categories(ctx context.Context) ([]catalog.Category, error) {
	rows, err := db.Select[categoryRow](ctx, `SELECT slug, name AS title FROM terms WHERE taxonomy_id = 'category' ORDER BY position, name`)
	if err != nil {
		return nil, fmt.Errorf("catalog: categories: %w", err)
	}
	out := make([]catalog.Category, 0, len(rows))
	for _, r := range rows {
		out = append(out, catalog.Category(r))
	}
	return out, nil
}

// Category loads one category by slug.
func (c *Catalog) Category(ctx context.Context, slug string) (catalog.Category, error) {
	r, err := db.SelectOne[categoryRow](ctx, `SELECT slug, name AS title FROM terms WHERE taxonomy_id = 'category' AND slug = ? LIMIT 1`, slug)
	if db.IsNotFound(err) {
		return catalog.Category{}, catalog.ErrNotFound
	}
	if err != nil {
		return catalog.Category{}, fmt.Errorf("catalog: category: %w", err)
	}
	return catalog.Category(r), nil
}

// Storefront loads the storefront row by code.
func (c *Catalog) Storefront(ctx context.Context, code string) (storefront.Storefront, error) {
	r, err := db.SelectOne[struct {
		Code          string `db:"code"`
		Currency      string `db:"currency"`
		DefaultLocale string `db:"default_locale"`
		CommerceMode  string `db:"commerce_mode"`
		Brand         string `db:"brand"`
	}](ctx, `SELECT code, currency, default_locale, commerce_mode, COALESCE(brand, '') AS brand FROM storefronts WHERE code = ? LIMIT 1`, code)
	if err != nil {
		return storefront.Storefront{}, fmt.Errorf("storefront %q: %w", code, err)
	}
	var brand storefront.Brand
	if r.Brand != "" {
		_ = json.Unmarshal([]byte(r.Brand), &brand)
	}
	return storefront.Storefront{Code: r.Code, BrandName: brand.Name, Skin: brand.Skin, Currency: r.Currency,
		DefaultLocale: r.DefaultLocale, CommerceMode: r.CommerceMode, Brand: brand}, nil
}

// Seller loads an active store's public profile by slug.
func (c *Catalog) Seller(ctx context.Context, slug string) (catalog.Seller, error) {
	r, err := db.SelectOne[struct {
		ID          string `db:"id"`
		Slug        string `db:"slug"`
		DisplayName string `db:"display_name"`
		Headline    string `db:"headline"`
		Bio         string `db:"bio"`
		Avatar      string `db:"avatar"`
		Website     string `db:"website"`
		JoinedAt    string `db:"joined_at"`
		Items       int    `db:"items"`
	}](ctx, `SELECT s.id, s.slug, s.display_name, s.headline, s.bio, COALESCE(m.path, '') AS avatar, s.website,
		COALESCE(s.joined_at, '') AS joined_at,
		(SELECT COUNT(*) FROM entries e WHERE e.seller_id = s.id AND e.kind = 'product' AND e.status = 'published') AS items
		FROM sellers s LEFT JOIN media m ON m.id = s.avatar_media_id WHERE s.slug = ? AND s.status = 'active' LIMIT 1`, slug)
	if db.IsNotFound(err) {
		return catalog.Seller{}, catalog.ErrNotFound
	}
	if err != nil {
		return catalog.Seller{}, fmt.Errorf("catalog: seller: %w", err)
	}
	return catalog.Seller{ID: r.ID, Slug: r.Slug, DisplayName: r.DisplayName, Headline: r.Headline, Bio: r.Bio,
		AvatarURL: MediaURL(r.Avatar), Website: r.Website, JoinedAt: codexmap.ParseTime(r.JoinedAt), ItemsCount: r.Items}, nil
}

// CoverSources lists the product cover originals so serve can derive the WebP variants.
func (c *Catalog) CoverSources(ctx context.Context) ([]media.Source, error) {
	rows, err := db.Select[struct {
		ID   string `db:"id"`
		Path string `db:"path"`
	}](ctx, `SELECT e.id, m.path FROM entries e JOIN media m ON m.id = e.featured_media_id WHERE e.kind = 'product'`)
	if err != nil {
		return nil, fmt.Errorf("catalog: cover sources: %w", err)
	}
	out := make([]media.Source, 0, len(rows))
	for _, r := range rows {
		out = append(out, media.Source{ProductID: r.ID, Name: r.Path, Path: filepath.Join(c.MediaDir, r.Path)})
	}
	return out, nil
}
