package pbimport

import (
	"context"
	"encoding/json"
	"fmt"

	"go.laravel.com/db"

	"github.com/fastygo/market/internal/codexmap"
)

// admins turns PocketBase superusers into panel accounts (role admin, the same bcrypt hash).
func (im *importer) admins(ctx context.Context) error {
	recs, err := im.records(ctx, "_superusers")
	if err != nil {
		return err
	}
	for _, r := range recs {
		email := r.str("email")
		if email == "" {
			continue
		}
		if has, err := db.Table("admin_users").WhereEq("email", email).Exists(ctx); err != nil {
			return err
		} else if has {
			im.skip("admin_users", email, "a panel account with this email exists")
			continue
		}
		err := im.insert(ctx, "admin_users", db.Values{
			"id": r.str("id"), "email": email, "name": email, "role": "admin", "provider": "local",
			"password_hash": r.str("password"), "created_at": r.time("created"), "updated_at": r.time("updated"),
		})
		if err != nil {
			return err
		}
	}
	fmt.Fprintf(im.opt.Log, "%-20s %6d rows\n", "admin_users", im.report.Rows["admin_users"])
	return nil
}

func (im *importer) users(ctx context.Context) error {
	recs, err := im.records(ctx, "users")
	if err != nil {
		return err
	}
	for _, r := range recs {
		id := r.str("id")
		avatar, err := im.file(ctx, "users", id, "avatar", r.str("avatar"))
		if err != nil {
			return err
		}
		var hash any
		if h := r.str("password"); h != "" {
			hash = h
		}
		if err := im.insert(ctx, "users", db.Values{
			"id": id, "email": r.str("email"), "name": r.str("name"), "verified": r.bool("verified"),
			"password_hash": hash, "avatar_media_id": avatar, "locale": r.str("locale"),
			"pd_consent_version": r.str("pd_consent_version"), "marketing_opt_in": r.bool("marketing_opt_in"),
			"token_key": r.str("tokenKey"), "created_at": r.time("created"), "updated_at": r.time("updated"),
		}); err != nil {
			return err
		}
	}
	return nil
}

// CategoryTaxonomy is the Codex taxonomy of product categories.
const CategoryTaxonomy = "category"

func (im *importer) taxonomies(ctx context.Context) error {
	if has, err := db.Table("taxonomies").WhereEq("id", CategoryTaxonomy).Exists(ctx); err != nil {
		return err
	} else if has { // seeded by db:seed
		im.seen("taxonomies", CategoryTaxonomy)
		return nil
	}
	return im.insert(ctx, "taxonomies", db.Values{
		"id": CategoryTaxonomy, "name": "Categories", "hierarchical": 1, "kinds": `["product"]`,
		"created_at": codexmap.Now(), "updated_at": codexmap.Now(),
	})
}

func (im *importer) terms(ctx context.Context) error {
	recs, err := im.records(ctx, "categories")
	if err != nil {
		return err
	}
	// parents first: a child may come before its parent in rowid order
	pending := recs
	for len(pending) > 0 {
		var later []record
		for _, r := range pending {
			parent := r.str("parent")
			if parent != "" && !im.exists("terms", parent) && containsID(pending, parent) {
				later = append(later, r)
				continue
			}
			var p any
			if parent != "" && im.exists("terms", parent) {
				p = parent
			}
			meta := map[string]any{}
			if s := r.json("attribute_schema"); s != nil {
				meta["attribute_schema"] = json.RawMessage(s.(string))
			}
			if err := im.insert(ctx, "terms", db.Values{
				"id": r.str("id"), "locale": im.opt.Locale, "taxonomy_id": CategoryTaxonomy, "name": r.str("title"),
				"slug": r.str("slug"), "description": "", "parent_id": p, "position": r.int("sort"),
				"metadata": jsonText(meta), "version": 1, "created_at": r.time("created"), "updated_at": r.time("updated"),
			}); err != nil {
				return err
			}
		}
		if len(later) == len(pending) {
			break // a cycle: leave the rest out
		}
		pending = later
	}
	return nil
}

func containsID(recs []record, id string) bool {
	for _, r := range recs {
		if r.str("id") == id {
			return true
		}
	}
	return false
}

func jsonText(v map[string]any) any {
	if len(v) == 0 {
		return nil
	}
	b, _ := json.Marshal(v)
	return string(b)
}

func nullable(s string) any {
	if s == "" {
		return nil
	}
	return s
}

// entry is the common part of every Codex entry row.
func (im *importer) entry(r record, kind, status string) db.Values {
	codex, review, _ := codexmap.ToEntry(status)
	return db.Values{
		"id": r.str("id"), "locale": im.opt.Locale, "kind": kind, "status": codex, "visibility": "public",
		"slug": r.str("slug"), "title": r.str("title"), "content": "", "content_html": "", "excerpt": "",
		"author_id": nil, "seller_id": nil, "parent_id": nil, "featured_media_id": nil, "template": "",
		"position": 0, "pinned": 0, "format": "markdown", "review_state": review, "review_note": "",
		"updated_by": "", "metadata": nil, "version": 1, "published_at": nil, "deleted_at": nil,
		"created_at": r.time("created"), "updated_at": r.time("updated"),
	}
}

func (im *importer) entries(ctx context.Context) error {
	if err := im.products(ctx); err != nil {
		return err
	}
	if err := im.articles(ctx); err != nil {
		return err
	}
	if err := im.pages(ctx); err != nil {
		return err
	}
	return im.collections(ctx)
}

func (im *importer) products(ctx context.Context) error {
	recs, err := im.records(ctx, "products")
	if err != nil {
		return err
	}
	for _, r := range recs {
		id := r.str("id")
		seller, ok := im.ref("sellers", r.str("seller"))
		if !ok {
			im.skip("entries", id, "product without a seller")
			continue
		}
		v := im.entry(r, codexmap.KindProduct, r.str("status"))
		cover, err := im.file(ctx, "products", id, "cover", r.str("cover"))
		if err != nil {
			return err
		}
		v["seller_id"], v["featured_media_id"] = seller, cover
		v["content"], v["content_html"], v["excerpt"] = r.str("description"), r.str("description_html"), r.str("excerpt")
		v["review_note"], v["published_at"] = r.str("review_note"), r.time("published_at")
		if err := im.insert(ctx, "entries", v); err != nil {
			return err
		}
		var gallery []string
		for i, name := range r.list("images") {
			m, err := im.file(ctx, "products", id, fmt.Sprintf("images.%d", i), name)
			if err != nil {
				return err
			}
			if m != nil {
				gallery = append(gallery, m.(string))
			}
		}
		g, _ := json.Marshal(gallery)
		if gallery == nil {
			g = []byte("[]")
		}
		_, _, listed := codexmap.ToEntry(r.str("status"))
		if err := im.insert(ctx, "product_details", db.Values{
			"id": id, "entry_id": id, "product_type": r.str("product_type"), "demo_url": r.str("demo_url"),
			"attributes": r.json("attributes"), "gallery": string(g), "listed": boolInt(listed),
			"rating_avg": r.real("rating_avg"), "rating_count": r.int("rating_count"), "sales_count": r.int("sales_count"),
			"description_version": r.int("description_version"), "sale_mode": r.str("sale_mode"),
			"intro_until": r.time("intro_until"), "affiliate_enabled": r.bool("affiliate_enabled"),
			"price_from": r.bool("price_from"), "price_note": r.str("price_note"),
			"created_at": r.time("created"), "updated_at": r.time("updated"),
		}); err != nil {
			return err
		}
		if cat := r.str("category"); cat != "" && im.exists("terms", cat) {
			if err := im.insert(ctx, "entry_terms", db.Values{"id": id + "-" + cat, "entry_id": id, "term_id": cat, "position": 0}); err != nil {
				return err
			}
		}
	}
	return nil
}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

func (im *importer) articles(ctx context.Context) error {
	recs, err := im.records(ctx, "articles")
	if err != nil {
		return err
	}
	for _, r := range recs {
		id := r.str("id")
		v := im.entry(r, r.str("kind"), r.str("status"))
		cover, err := im.file(ctx, "articles", id, "cover", r.str("cover"))
		if err != nil {
			return err
		}
		author, _ := im.ref("users", r.str("author"))
		seller, _ := im.ref("sellers", r.str("seller"))
		v["author_id"], v["seller_id"], v["featured_media_id"] = author, seller, cover
		v["content"], v["content_html"], v["excerpt"] = r.str("body"), r.str("body_html"), r.str("excerpt")
		v["review_note"], v["published_at"] = r.str("review_note"), r.time("published_at")
		if n := r.int("version"); n > 0 {
			v["version"] = n
		}
		if err := im.insert(ctx, "entries", v); err != nil {
			return err
		}
	}
	return nil
}

func (im *importer) pages(ctx context.Context) error {
	recs, err := im.records(ctx, "pages")
	if err != nil {
		return err
	}
	for _, r := range recs {
		v := im.entry(r, codexmap.KindPage, r.str("status"))
		v["content"], v["content_html"], v["updated_by"] = r.str("body"), r.str("body_html"), r.str("updated_by")
		v["metadata"] = jsonText(map[string]any{"page_kind": r.str("kind"), "doc_version": r.str("version")})
		if r.str("status") == codexmap.Published {
			v["published_at"] = r.time("updated")
		}
		if err := im.insert(ctx, "entries", v); err != nil {
			return err
		}
	}
	return nil
}

func (im *importer) collections(ctx context.Context) error {
	recs, err := im.records(ctx, "collections")
	if err != nil {
		return err
	}
	for _, r := range recs {
		id := r.str("id")
		v := im.entry(r, codexmap.KindCollection, r.str("status"))
		img, err := im.file(ctx, "collections", id, "image", r.str("image"))
		if err != nil {
			return err
		}
		ids := []string{}
		for _, p := range r.list("products") {
			if im.exists("entries", p) {
				ids = append(ids, p)
			}
		}
		v["featured_media_id"], v["position"] = img, r.int("sort")
		v["metadata"] = jsonText(map[string]any{"eyebrow": r.str("eyebrow"), "lead": r.str("lead"), "cta": r.str("cta"),
			"tone": r.str("tone"), "product_ids": ids})
		if err := im.insert(ctx, "entries", v); err != nil {
			return err
		}
	}
	return nil
}

func (im *importer) comments(ctx context.Context) error {
	recs, err := im.records(ctx, "reviews")
	if err != nil {
		return err
	}
	for _, r := range recs {
		id := r.str("id")
		entry, ok := im.ref("entries", r.str("product"))
		if !ok {
			im.skip("comments", id, "review of a missing product")
			continue
		}
		author, _ := im.ref("users", r.str("user"))
		if err := im.insert(ctx, "comments", db.Values{
			"id": id, "locale": im.opt.Locale, "entry_id": entry, "parent_id": nil, "author_id": author,
			"author_name": r.str("author_name"), "content": r.str("body"), "status": codexmap.ToComment(r.str("status")),
			"rating": r.int("rating"), "order_id": nullable(r.str("order")), "reply": r.str("reply"),
			"reply_at": r.time("reply_at"), "metadata": nil, "version": 1,
			"created_at": r.time("created"), "updated_at": r.time("updated"),
		}); err != nil {
			return err
		}
	}
	return nil
}
