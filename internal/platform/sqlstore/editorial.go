package sqlstore

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"

	"go.laravel.com/db"

	"github.com/fastygo/market/internal/cabinet"
	"github.com/fastygo/market/internal/codexmap"
	"github.com/fastygo/market/internal/content"
	"github.com/fastygo/market/internal/editorial"
)

// Editorial implements editorial.Store on Codex entries (articles, pages, collections, the
// product moderation queue) and comments (reviews).
type Editorial struct {
	Now func() time.Time
	// Locale is the Codex locale new entries get ("und" when empty).
	Locale string
}

var _ editorial.Store = (*Editorial)(nil)

func (e *Editorial) now() string {
	if e.Now != nil {
		return codexmap.FormatTime(e.Now())
	}
	return codexmap.Now()
}

func (e *Editorial) locale() string {
	if e.Locale == "" {
		return "und"
	}
	return e.Locale
}

func renderMD(md string) (string, string, error) {
	body, err := content.Prepare(md)
	if err != nil {
		return "", "", editorial.ErrInvalid
	}
	html, err := content.Render(md)
	if err != nil {
		return "", "", editorial.ErrInvalid
	}
	return body, html, nil
}

// articleKinds is the SQL list of blog kinds.
const articleKinds = `('article', 'news', 'guide')`

type articleRow struct {
	ID          string `db:"id"`
	Slug        string `db:"slug"`
	Title       string `db:"title"`
	Excerpt     string `db:"excerpt"`
	Body        string `db:"content"`
	BodyHTML    string `db:"content_html"`
	Kind        string `db:"kind"`
	Status      string `db:"status"`
	ReviewState string `db:"review_state"`
	ReviewNote  string `db:"review_note"`
	AuthorID    string `db:"author_id"`
	SellerID    string `db:"seller_id"`
	Cover       string `db:"cover"`
	Version     int    `db:"version"`
	PublishedAt string `db:"published_at"`
	Updated     string `db:"updated_at"`
	UserName    string `db:"user_name"`
	UserEmail   string `db:"user_email"`
	SellerName  string `db:"seller_name"`
}

const articleSelect = `SELECT e.id, e.slug, e.title, e.excerpt, e.content, e.content_html, e.kind, e.status, e.review_state,
	e.review_note, COALESCE(e.author_id, '') AS author_id, COALESCE(e.seller_id, '') AS seller_id,
	COALESCE(m.path, '') AS cover, e.version, COALESCE(e.published_at, '') AS published_at,
	COALESCE(e.updated_at, '') AS updated_at, COALESCE(u.name, '') AS user_name, COALESCE(u.email, '') AS user_email,
	COALESCE(s.display_name, '') AS seller_name
	FROM entries e LEFT JOIN media m ON m.id = e.featured_media_id LEFT JOIN users u ON u.id = e.author_id
	LEFT JOIN sellers s ON s.id = e.seller_id
	WHERE e.kind IN ` + articleKinds + ` AND e.deleted_at IS NULL`

func (r articleRow) toDomain() editorial.Article {
	a := editorial.Article{ID: r.ID, Slug: r.Slug, Title: r.Title, Excerpt: r.Excerpt, Body: r.Body, BodyHTML: r.BodyHTML,
		Kind: r.Kind, Status: codexmap.FromEntry(r.Status, r.ReviewState, true), ReviewNote: r.ReviewNote,
		AuthorID: r.AuthorID, SellerID: r.SellerID, CoverURL: MediaURL(r.Cover), Version: r.Version,
		PublishedAt: codexmap.ParseTime(r.PublishedAt), Updated: codexmap.ParseTime(r.Updated)}
	a.AuthorName = r.UserName
	if a.AuthorName == "" && r.UserEmail != "" {
		a.AuthorName = strings.SplitN(r.UserEmail, "@", 2)[0]
	}
	if r.SellerName != "" {
		a.AuthorName = r.SellerName
	}
	return a
}

func (e *Editorial) articles(ctx context.Context, where, order string, limit int, args ...any) ([]editorial.Article, error) {
	rows, err := db.Select[articleRow](ctx, articleSelect+where+" ORDER BY "+order+fmt.Sprintf(" LIMIT %d", limit), args...)
	if err != nil {
		return nil, fmt.Errorf("editorial: articles: %w", err)
	}
	out := make([]editorial.Article, 0, len(rows))
	for _, r := range rows {
		out = append(out, r.toDomain())
	}
	return out, nil
}

// statusWhere is the SQL condition (and args) for a domain status of an entry.
func statusWhere(status string) (string, []any) {
	codex, review, listedFlag := codexmap.ToEntry(status)
	switch status {
	case "in_review":
		return ` AND (e.status = 'pending' OR e.review_state = 'in_review')`, nil
	case "rejected":
		return ` AND e.review_state = 'rejected'`, nil
	case "draft":
		return ` AND e.status = 'draft' AND e.review_state = ''`, nil
	}
	_ = listedFlag
	return ` AND e.status = ? AND e.review_state = ?`, []any{codex, review}
}

// PublishedArticles implements editorial.Store.
func (e *Editorial) PublishedArticles(ctx context.Context, limit int) ([]editorial.Article, error) {
	if limit <= 0 {
		limit = 500
	}
	return e.articles(ctx, ` AND e.status = 'published'`, "e.published_at DESC NULLS LAST", limit)
}

// Article implements editorial.Store (published only).
func (e *Editorial) Article(ctx context.Context, slug string) (editorial.Article, error) {
	out, err := e.articles(ctx, ` AND e.status = 'published' AND e.slug = ?`, "e.published_at DESC NULLS LAST", 1, slug)
	if err != nil {
		return editorial.Article{}, err
	}
	if len(out) == 0 {
		return editorial.Article{}, editorial.ErrNotFound
	}
	return out[0], nil
}

// MyArticles implements editorial.Store.
func (e *Editorial) MyArticles(ctx context.Context, userID string) ([]editorial.Article, error) {
	return e.articles(ctx, ` AND e.author_id = ?`, "e.updated_at DESC", 500, userID)
}

// GetArticle implements editorial.Store (any status; callers check access).
func (e *Editorial) GetArticle(ctx context.Context, id string) (editorial.Article, error) {
	out, err := e.articles(ctx, ` AND e.id = ?`, "e.id", 1, id)
	if err != nil {
		return editorial.Article{}, err
	}
	if len(out) == 0 {
		return editorial.Article{}, editorial.ErrNotFound
	}
	return out[0], nil
}

// SaveArticle implements editorial.Store: create (ID empty) or update the author's own article;
// submit sends it to review. A published or rejected article goes back to the draft when its
// author edits it.
func (e *Editorial) SaveArticle(ctx context.Context, a editorial.Article, userID string, submit bool) (editorial.Article, error) {
	a.Title = strings.TrimSpace(a.Title)
	if a.Title == "" || len(a.Title) > 200 || len(a.Excerpt) > 500 {
		return a, editorial.ErrInvalid
	}
	if a.Slug == "" {
		a.Slug = cabinet.Slugify(a.Title)
	}
	if !cabinet.ValidSlug(a.Slug) {
		return a, editorial.ErrInvalid
	}
	switch a.Kind {
	case "article", "news", "guide":
	default:
		a.Kind = "article"
	}
	body, html, err := renderMD(a.Body)
	if err != nil {
		return a, err
	}
	var id string
	err = db.Transaction(ctx, func(ctx context.Context) error {
		status := editorial.Draft
		version := 0
		if a.ID == "" {
			id = NewID()
		} else {
			cur, err := db.SelectOne[struct {
				Author  string `db:"author_id"`
				Version int    `db:"version"`
				Status  string `db:"status"`
				Review  string `db:"review_state"`
			}](ctx, `SELECT COALESCE(author_id, '') AS author_id, version, status, review_state FROM entries WHERE id = ? AND kind IN `+articleKinds, a.ID)
			if db.IsNotFound(err) {
				return editorial.ErrNotFound
			}
			if err != nil {
				return err
			}
			if cur.Author != userID {
				return editorial.ErrDenied
			}
			if cur.Version != a.Version {
				return editorial.ErrConflict
			}
			id, version, status = a.ID, cur.Version, codexmap.FromEntry(cur.Status, cur.Review, true)
		}
		taken, err := db.Table("entries").WhereIn("kind", []string{"article", "news", "guide"}).WhereEq("slug", a.Slug).WhereNe("id", id).Exists(ctx)
		if err != nil {
			return err
		}
		if taken {
			return editorial.ErrInvalid
		}
		switch {
		case submit:
			status = editorial.InReview
		case status == editorial.Published || status == editorial.Rejected:
			status = editorial.Draft
		}
		codex, review, _ := codexmap.ToEntry(status)
		v := db.Values{"slug": a.Slug, "title": a.Title, "excerpt": strings.TrimSpace(a.Excerpt), "kind": a.Kind,
			"content": body, "content_html": html, "version": version + 1, "status": codex, "review_state": review,
			"updated_at": e.now()}
		if a.ID == "" {
			v["id"], v["locale"], v["visibility"], v["format"], v["created_at"] = id, e.locale(), "public", "markdown", e.now()
			v["author_id"] = userID
			if a.SellerID != "" {
				v["seller_id"] = a.SellerID
			}
			return db.Table("entries").Insert(ctx, v)
		}
		_, err = db.Table("entries").WhereEq("id", id).Update(ctx, v)
		return err
	})
	if err != nil {
		return a, err
	}
	return e.GetArticle(ctx, id)
}

// Articles implements editorial.Store ("" lists all).
func (e *Editorial) Articles(ctx context.Context, status string) ([]editorial.Article, error) {
	if status == "" {
		return e.articles(ctx, "", "e.updated_at DESC", 500)
	}
	where, args := statusWhere(status)
	return e.articles(ctx, where, "e.updated_at DESC", 500, args...)
}

// ModerateArticle implements editorial.Store.
func (e *Editorial) ModerateArticle(ctx context.Context, id, status, note string) error {
	switch status {
	case editorial.Published, editorial.Rejected, editorial.Archived, editorial.Draft:
	default:
		return editorial.ErrInvalid
	}
	codex, review, _ := codexmap.ToEntry(status)
	v := db.Values{"status": codex, "review_state": review, "review_note": strings.TrimSpace(note), "updated_at": e.now()}
	return e.moderate(ctx, id, articleKinds, status == editorial.Published, v)
}

// moderate updates an entry of the given kinds, setting published_at on the first publication.
func (e *Editorial) moderate(ctx context.Context, id, kinds string, publish bool, v db.Values) error {
	cur, err := db.SelectOne[struct {
		PublishedAt string `db:"published_at"`
	}](ctx, `SELECT COALESCE(published_at, '') AS published_at FROM entries WHERE id = ? AND kind IN `+kinds, id)
	if db.IsNotFound(err) {
		return editorial.ErrNotFound
	}
	if err != nil {
		return err
	}
	if publish && cur.PublishedAt == "" {
		v["published_at"] = e.now()
	}
	_, err = db.Table("entries").WhereEq("id", id).Update(ctx, v)
	return err
}

type pageRow struct {
	ID       string `db:"id"`
	Slug     string `db:"slug"`
	Title    string `db:"title"`
	Body     string `db:"content"`
	BodyHTML string `db:"content_html"`
	Status   string `db:"status"`
	Metadata string `db:"metadata"`
	Updated  string `db:"updated_at"`
}

const pageSelect = `SELECT id, slug, title, content, content_html, status, COALESCE(metadata, '') AS metadata,
	COALESCE(updated_at, '') AS updated_at FROM entries WHERE kind = 'page' AND deleted_at IS NULL`

func (r pageRow) toDomain() editorial.Page {
	var meta struct {
		Kind    string `json:"page_kind"`
		Version string `json:"doc_version"`
	}
	if r.Metadata != "" {
		_ = json.Unmarshal([]byte(r.Metadata), &meta)
	}
	return editorial.Page{ID: r.ID, Slug: r.Slug, Title: r.Title, Body: r.Body, BodyHTML: r.BodyHTML, Kind: meta.Kind,
		Version: meta.Version, Status: r.Status, Updated: codexmap.ParseTime(r.Updated)}
}

// Page implements editorial.Store (published only).
func (e *Editorial) Page(ctx context.Context, slug string) (editorial.Page, error) {
	r, err := db.SelectOne[pageRow](ctx, pageSelect+` AND status = 'published' AND slug = ? LIMIT 1`, slug)
	if db.IsNotFound(err) {
		return editorial.Page{}, editorial.ErrNotFound
	}
	if err != nil {
		return editorial.Page{}, err
	}
	return r.toDomain(), nil
}

// Pages implements editorial.Store (all statuses).
func (e *Editorial) Pages(ctx context.Context) ([]editorial.Page, error) {
	rows, err := db.Select[pageRow](ctx, pageSelect+` ORDER BY slug LIMIT 500`)
	if err != nil {
		return nil, err
	}
	out := make([]editorial.Page, 0, len(rows))
	for _, r := range rows {
		out = append(out, r.toDomain())
	}
	// PocketBase listed pages by kind, then slug ("info" before "legal")
	kind := func(p editorial.Page) string {
		if p.Kind == "" {
			return "info"
		}
		return p.Kind
	}
	slices.SortStableFunc(out, func(a, b editorial.Page) int {
		return cmp.Or(strings.Compare(kind(a), kind(b)), strings.Compare(a.Slug, b.Slug))
	})
	return out, nil
}

// SavePage implements editorial.Store: create or update by slug.
func (e *Editorial) SavePage(ctx context.Context, p editorial.Page, by string) error {
	p.Title = strings.TrimSpace(p.Title)
	if !cabinet.ValidSlug(p.Slug) || p.Title == "" || len(p.Title) > 200 {
		return editorial.ErrInvalid
	}
	if p.Kind != "legal" {
		p.Kind = "info"
	}
	if p.Status != "draft" {
		p.Status = "published"
	}
	body, html, err := renderMD(p.Body)
	if err != nil {
		return err
	}
	meta, _ := json.Marshal(map[string]string{"page_kind": p.Kind, "doc_version": strings.TrimSpace(p.Version)})
	v := db.Values{"title": p.Title, "content": body, "content_html": html, "status": p.Status, "metadata": string(meta),
		"updated_by": by, "updated_at": e.now()}
	return e.upsertBySlug(ctx, codexmap.KindPage, p.Slug, p.Status == "published", v)
}

// upsertBySlug updates the entry of kind with slug or inserts it.
func (e *Editorial) upsertBySlug(ctx context.Context, kind, slug string, publish bool, v db.Values) error {
	return db.Transaction(ctx, func(ctx context.Context) error {
		cur, err := db.SelectOne[struct {
			ID          string `db:"id"`
			Version     int    `db:"version"`
			PublishedAt string `db:"published_at"`
		}](ctx, `SELECT id, version, COALESCE(published_at, '') AS published_at FROM entries WHERE kind = ? AND slug = ? LIMIT 1`, kind, slug)
		if err != nil && !db.IsNotFound(err) {
			return err
		}
		if publish && cur.PublishedAt == "" {
			v["published_at"] = e.now()
		}
		if cur.ID != "" {
			v["version"] = cur.Version + 1
			_, err = db.Table("entries").WhereEq("id", cur.ID).Update(ctx, v)
			return err
		}
		v["id"], v["kind"], v["slug"], v["locale"], v["visibility"], v["format"] = NewID(), kind, slug, e.locale(), "public", "markdown"
		v["version"], v["created_at"] = 1, e.now()
		return db.Table("entries").Insert(ctx, v)
	})
}

type collectionRow struct {
	ID       string `db:"id"`
	Slug     string `db:"slug"`
	Title    string `db:"title"`
	Status   string `db:"status"`
	Position int    `db:"position"`
	Metadata string `db:"metadata"`
	Image    string `db:"image"`
}

const collectionSelect = `SELECT e.id, e.slug, e.title, e.status, e.position, COALESCE(e.metadata, '') AS metadata,
	COALESCE(m.path, '') AS image FROM entries e LEFT JOIN media m ON m.id = e.featured_media_id
	WHERE e.kind = 'collection' AND e.deleted_at IS NULL`

type collectionMeta struct {
	Eyebrow    string   `json:"eyebrow"`
	Lead       string   `json:"lead"`
	Cta        string   `json:"cta"`
	Tone       string   `json:"tone"`
	ProductIDs []string `json:"product_ids"`
}

func (r collectionRow) toDomain() editorial.Collection {
	var m collectionMeta
	if r.Metadata != "" {
		_ = json.Unmarshal([]byte(r.Metadata), &m)
	}
	return editorial.Collection{ID: r.ID, Slug: r.Slug, Title: r.Title, Eyebrow: m.Eyebrow, Lead: m.Lead, Cta: m.Cta,
		Tone: m.Tone, Status: r.Status, ImageURL: MediaURL(r.Image), ProductIDs: m.ProductIDs, Sort: r.Position}
}

func (e *Editorial) collections(ctx context.Context, where string, args ...any) ([]editorial.Collection, error) {
	rows, err := db.Select[collectionRow](ctx, collectionSelect+where+` ORDER BY e.position, e.title LIMIT 200`, args...)
	if err != nil {
		return nil, err
	}
	out := make([]editorial.Collection, 0, len(rows))
	for _, r := range rows {
		out = append(out, r.toDomain())
	}
	return out, nil
}

// PublishedCollections implements editorial.Store.
func (e *Editorial) PublishedCollections(ctx context.Context) ([]editorial.Collection, error) {
	return e.collections(ctx, ` AND e.status = 'published'`)
}

// Collections implements editorial.Store.
func (e *Editorial) Collections(ctx context.Context) ([]editorial.Collection, error) {
	return e.collections(ctx, "")
}

// Collection implements editorial.Store (published only).
func (e *Editorial) Collection(ctx context.Context, slug string) (editorial.Collection, error) {
	out, err := e.collections(ctx, ` AND e.status = 'published' AND e.slug = ?`, slug)
	if err != nil {
		return editorial.Collection{}, err
	}
	if len(out) == 0 {
		return editorial.Collection{}, editorial.ErrNotFound
	}
	return out[0], nil
}

// SaveCollection implements editorial.Store: create or update by slug; products are given by id
// or slug.
func (e *Editorial) SaveCollection(ctx context.Context, c editorial.Collection) error {
	c.Title = strings.TrimSpace(c.Title)
	if c.Slug == "" {
		c.Slug = cabinet.Slugify(c.Title)
	}
	if !cabinet.ValidSlug(c.Slug) || c.Title == "" {
		return editorial.ErrInvalid
	}
	ids := []string{}
	for _, ref := range c.ProductIDs {
		if ref = strings.TrimSpace(ref); ref == "" {
			continue
		}
		id, err := db.SelectOne[string](ctx, `SELECT id FROM entries WHERE kind = 'product' AND (id = ? OR slug = ?) LIMIT 1`, ref, ref)
		if err == nil {
			ids = append(ids, id)
		} else if !db.IsNotFound(err) {
			return err
		}
	}
	if c.Tone != "accent" {
		c.Tone = "muted"
	}
	if c.Status != "published" {
		c.Status = "draft"
	}
	meta, _ := json.Marshal(collectionMeta{Eyebrow: c.Eyebrow, Lead: c.Lead, Cta: c.Cta, Tone: c.Tone, ProductIDs: ids})
	v := db.Values{"title": c.Title, "status": c.Status, "position": c.Sort, "metadata": string(meta), "updated_at": e.now()}
	return e.upsertBySlug(ctx, codexmap.KindCollection, c.Slug, c.Status == "published", v)
}

type reviewRow struct {
	ID      string `db:"id"`
	Product string `db:"product"`
	PTitle  string `db:"ptitle"`
	PSlug   string `db:"pslug"`
	User    string `db:"user_id"`
	Name    string `db:"author_name"`
	Rating  int    `db:"rating"`
	Body    string `db:"content"`
	Status  string `db:"status"`
	Reply   string `db:"reply"`
	Created string `db:"created_at"`
}

const reviewSelect = `SELECT c.id, c.entry_id AS product, p.title AS ptitle, p.slug AS pslug, COALESCE(c.author_id, '') AS user_id,
	c.author_name, c.rating, c.content, c.status, c.reply, COALESCE(c.created_at, '') AS created_at
	FROM comments c JOIN entries p ON p.id = c.entry_id`

func reviewsOf(rows []reviewRow) []editorial.Review {
	out := make([]editorial.Review, 0, len(rows))
	for _, r := range rows {
		out = append(out, editorial.Review{ID: r.ID, ProductID: r.Product, ProductTitle: r.PTitle, ProductSlug: r.PSlug,
			UserID: r.User, AuthorName: r.Name, Rating: r.Rating, Body: r.Body, Status: codexmap.FromComment(r.Status),
			Reply: r.Reply, Created: codexmap.ParseTime(r.Created)})
	}
	return out
}

// ProductReviews implements editorial.Store (published only).
func (e *Editorial) ProductReviews(ctx context.Context, productID string) ([]editorial.Review, error) {
	rows, err := db.Select[reviewRow](ctx, reviewSelect+` WHERE c.entry_id = ? AND c.status = 'approved' ORDER BY c.created_at DESC LIMIT 50`, productID)
	return reviewsOf(rows), err
}

// AddReview implements editorial.Store: only a buyer with a paid order of the product; one review
// per product, held for moderation.
func (e *Editorial) AddReview(ctx context.Context, r editorial.Review) error {
	if r.Rating < 1 || r.Rating > 5 || len(r.Body) > 5000 {
		return editorial.ErrInvalid
	}
	n, err := db.SelectOne[int](ctx, `SELECT COUNT(*) FROM order_lines i JOIN orders o ON o.id = i.order_id
		WHERE i.product_id = ? AND o.customer_id = ? AND o.status IN ('paid', 'fulfilled')`, r.ProductID, r.UserID)
	if err != nil {
		return err
	}
	if n == 0 {
		return editorial.ErrDenied
	}
	v := db.Values{"rating": r.Rating, "content": strings.TrimSpace(r.Body), "status": codexmap.Hold,
		"author_name": r.AuthorName, "updated_at": e.now()}
	id, err := db.SelectOne[string](ctx, `SELECT id FROM comments WHERE entry_id = ? AND author_id = ?`, r.ProductID, r.UserID)
	if err == nil {
		_, err = db.Table("comments").WhereEq("id", id).Update(ctx, v)
		return err
	}
	if !db.IsNotFound(err) {
		return err
	}
	v["id"], v["locale"], v["entry_id"], v["author_id"], v["version"], v["created_at"] = NewID(), e.locale(), r.ProductID, r.UserID, 1, e.now()
	return db.Table("comments").Insert(ctx, v)
}

// Reviews implements editorial.Store ("" lists all).
func (e *Editorial) Reviews(ctx context.Context, status string) ([]editorial.Review, error) {
	if status == "" {
		rows, err := db.Select[reviewRow](ctx, reviewSelect+` ORDER BY c.created_at DESC LIMIT 500`)
		return reviewsOf(rows), err
	}
	rows, err := db.Select[reviewRow](ctx, reviewSelect+` WHERE c.status = ? ORDER BY c.created_at DESC LIMIT 500`, codexmap.ToComment(status))
	return reviewsOf(rows), err
}

// ModerateReview implements editorial.Store and keeps the product rating.
func (e *Editorial) ModerateReview(ctx context.Context, id, status, reply string) error {
	if status != "published" && status != "rejected" && status != "pending" {
		return editorial.ErrInvalid
	}
	return db.Transaction(ctx, func(ctx context.Context) error {
		cur, err := db.SelectOne[struct {
			Entry string `db:"entry_id"`
			Reply string `db:"reply"`
		}](ctx, `SELECT entry_id, reply FROM comments WHERE id = ?`, id)
		if db.IsNotFound(err) {
			return editorial.ErrNotFound
		}
		if err != nil {
			return err
		}
		v := db.Values{"status": codexmap.ToComment(status), "updated_at": e.now()}
		if reply = strings.TrimSpace(reply); reply != cur.Reply {
			v["reply"], v["reply_at"] = reply, e.now()
		}
		if _, err := db.Table("comments").WhereEq("id", id).Update(ctx, v); err != nil {
			return err
		}
		agg, err := db.SelectOne[struct {
			N   int     `db:"n"`
			Avg float64 `db:"avg"`
		}](ctx, `SELECT COUNT(*) AS n, COALESCE(AVG(rating), 0) AS avg FROM comments WHERE entry_id = ? AND status = 'approved'`, cur.Entry)
		if err != nil {
			return err
		}
		_, err = db.Table("product_details").WhereEq("entry_id", cur.Entry).Update(ctx, db.Values{"rating_avg": agg.Avg, "rating_count": agg.N})
		return err
	})
}

// ProductQueue implements editorial.Store: products waiting for review first, then the public ones.
func (e *Editorial) ProductQueue(ctx context.Context) ([]editorial.ProductReview, error) {
	rows, err := db.Select[struct {
		ID      string `db:"id"`
		Slug    string `db:"slug"`
		Title   string `db:"title"`
		Seller  string `db:"seller"`
		Status  string `db:"status"`
		Review  string `db:"review_state"`
		Listed  bool   `db:"listed"`
		Note    string `db:"review_note"`
		Updated string `db:"updated_at"`
	}](ctx, `SELECT e.id, e.slug, e.title, s.display_name AS seller, e.status, e.review_state, d.listed, e.review_note,
		COALESCE(e.updated_at, '') AS updated_at
		FROM entries e JOIN sellers s ON s.id = e.seller_id JOIN product_details d ON d.entry_id = e.id
		WHERE e.kind = 'product' AND e.status IN ('pending', 'published')
		ORDER BY CASE e.status WHEN 'pending' THEN 0 ELSE 1 END, e.updated_at DESC LIMIT 500`)
	out := make([]editorial.ProductReview, 0, len(rows))
	for _, r := range rows {
		out = append(out, editorial.ProductReview{ID: r.ID, Slug: r.Slug, Title: r.Title, SellerName: r.Seller,
			Status: codexmap.FromEntry(r.Status, r.Review, r.Listed), ReviewNote: r.Note, Updated: codexmap.ParseTime(r.Updated)})
	}
	return out, err
}

// HasVATStatus reports whether a store's tax_profile records its VAT status (the RU tax policy
// refuses offers of a store without it).
func HasVATStatus(taxProfile string) bool {
	var prof struct {
		VATPayer *bool `json:"vat_payer"`
	}
	if taxProfile == "" || json.Unmarshal([]byte(taxProfile), &prof) != nil {
		return false
	}
	return prof.VATPayer != nil
}

// ModerateProduct implements editorial.Store: publish, send back to the draft with a note,
// unlist or archive.
func (e *Editorial) ModerateProduct(ctx context.Context, id, status, note string) error {
	switch status {
	case "published", "draft", "unlisted", "archived":
	default:
		return editorial.ErrInvalid
	}
	seller, err := db.SelectOne[struct {
		ID         string `db:"id"`
		Status     string `db:"status"`
		TaxProfile string `db:"tax_profile"`
	}](ctx, `SELECT s.id, s.status, COALESCE(s.tax_profile, '') AS tax_profile FROM entries e JOIN sellers s ON s.id = e.seller_id
		WHERE e.id = ? AND e.kind = 'product'`, id)
	if db.IsNotFound(err) {
		return editorial.ErrNotFound
	}
	if err != nil {
		return err
	}
	if status == "published" {
		if !HasVATStatus(seller.TaxProfile) {
			return editorial.ErrTaxProfile
		}
		n, err := db.SelectOne[int](ctx, `SELECT COUNT(*) FROM product_releases WHERE product_id = ? AND status = 'published' AND storage_key != ''`, id)
		if err != nil {
			return err
		}
		if n == 0 {
			return editorial.ErrNoRelease
		}
	}
	codex, review, listedFlag := codexmap.ToEntry(status)
	return db.Transaction(ctx, func(ctx context.Context) error {
		v := db.Values{"status": codex, "review_state": review, "review_note": strings.TrimSpace(note), "updated_at": e.now()}
		if err := e.moderate(ctx, id, `('product')`, codex == codexmap.Published, v); err != nil {
			return err
		}
		if _, err := db.Table("product_details").WhereEq("entry_id", id).Update(ctx, db.Values{"listed": boolInt(listedFlag)}); err != nil {
			return err
		}
		if status != "published" || seller.Status != "pending_review" {
			return nil
		}
		// the first published product opens a newly approved store
		_, err := db.Table("sellers").WhereEq("id", seller.ID).Update(ctx, db.Values{"status": "active", "updated_at": e.now()})
		return err
	})
}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

// Counts implements editorial.Store.
func (e *Editorial) Counts(ctx context.Context) (editorial.Counts, error) {
	var c editorial.Counts
	for _, q := range []struct {
		dst *int
		sql string
	}{
		{&c.Products, `SELECT COUNT(*) FROM entries WHERE kind = 'product' AND status = 'pending'`},
		{&c.Releases, `SELECT COUNT(*) FROM product_releases WHERE status = 'review'`},
		{&c.Articles, `SELECT COUNT(*) FROM entries WHERE kind IN ` + articleKinds + ` AND status = 'pending'`},
		{&c.Reviews, `SELECT COUNT(*) FROM comments WHERE status = 'hold'`},
		{&c.Applications, `SELECT COUNT(*) FROM role_applications WHERE status = 'pending'`},
	} {
		n, err := db.SelectOne[int](ctx, q.sql)
		if err != nil {
			return c, err
		}
		*q.dst = n
	}
	return c, nil
}

// Messages implements editorial.Store (database locales, ADR-0018).
func (e *Editorial) Messages(ctx context.Context, locale string) (map[string]string, error) {
	rows, err := db.Select[struct {
		Key   string `db:"key"`
		Value string `db:"value"`
	}](ctx, `SELECT "key", value FROM ui_messages WHERE locale = ?`, locale)
	out := make(map[string]string, len(rows))
	for _, r := range rows {
		out[r.Key] = r.Value
	}
	return out, err
}

// ImportMessages implements editorial.Store: upsert every key.
func (e *Editorial) ImportMessages(ctx context.Context, locale string, m map[string]string) (int, error) {
	if locale == "" || len(locale) > 16 {
		return 0, editorial.ErrInvalid
	}
	n := 0
	err := db.Transaction(ctx, func(ctx context.Context) error {
		for k, v := range m {
			stamp := e.now()
			if _, err := db.Table("ui_messages").Upsert(ctx, []db.Values{{"id": NewID(), "locale": locale, "key": k, "value": v,
				"created_at": stamp, "updated_at": stamp}}, []string{"locale", "key"}, []string{"value", "updated_at"}); err != nil {
				return err
			}
			n++
		}
		return nil
	})
	return n, err
}
