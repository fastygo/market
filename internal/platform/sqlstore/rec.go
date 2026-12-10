package sqlstore

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"

	"go.laravel.com/db"

	"github.com/fastygo/market/internal/codexmap"
)

// rec is a row read or written with PocketBase collection and field names, so the code ported
// from platform/pb keeps its record style (Get*/Set/save). One-to-one collections map through
// pbTables/pbFields; "products" is the Codex view entries + product_details (+ entry_terms for
// the category, media for cover and images). Times read back as stamps.
type rec struct {
	collection string
	Id         string
	f          map[string]any
	dirty      map[string]bool
	isNew      bool
}

func newRec(collection string) *rec {
	return &rec{collection: collection, f: map[string]any{}, dirty: map[string]bool{}, isNew: true}
}

func (r *rec) Get(k string) any { return r.f[k] }

func (r *rec) GetString(k string) string {
	switch v := r.f[k].(type) {
	case nil:
		return ""
	case string:
		return v
	case []byte:
		return string(v)
	case time.Time:
		return stamp(v)
	default:
		return fmt.Sprint(v)
	}
}

func (r *rec) GetInt(k string) int {
	switch v := r.f[k].(type) {
	case int64:
		return int(v)
	case int:
		return v
	case float64:
		return int(v)
	case bool:
		if v {
			return 1
		}
	case string:
		n, _ := strconv.Atoi(v)
		return n
	case []byte:
		n, _ := strconv.Atoi(string(v))
		return n
	}
	return 0
}

func (r *rec) GetFloat(k string) float64 {
	switch v := r.f[k].(type) {
	case float64:
		return v
	case int64:
		return float64(v)
	case int:
		return float64(v)
	case string:
		x, _ := strconv.ParseFloat(v, 64)
		return x
	case []byte:
		x, _ := strconv.ParseFloat(string(v), 64)
		return x
	}
	return 0
}

func (r *rec) GetBool(k string) bool {
	switch v := r.f[k].(type) {
	case bool:
		return v
	case string:
		return v == "1" || v == "true"
	}
	return r.GetInt(k) != 0
}

// GetDateTime parses a time field (zero when empty).
func (r *rec) GetDateTime(k string) time.Time { return codexmap.ParseTime(r.GetString(k)) }

// GetStringSlice reads a JSON array field (images, hosts).
func (r *rec) GetStringSlice(k string) []string {
	switch v := r.f[k].(type) {
	case []string:
		return v
	case nil:
		return nil
	}
	var out []string
	_ = json.Unmarshal([]byte(r.GetString(k)), &out)
	return out
}

// UnmarshalJSONField decodes a JSON field into dst.
func (r *rec) UnmarshalJSONField(k string, dst any) error {
	switch v := r.f[k].(type) {
	case nil:
		return nil
	case string:
		if v == "" {
			return nil
		}
		return json.Unmarshal([]byte(v), dst)
	case []byte:
		if len(v) == 0 {
			return nil
		}
		return json.Unmarshal(v, dst)
	default:
		b, _ := json.Marshal(v)
		return json.Unmarshal(b, dst)
	}
}

func (r *rec) Set(k string, v any) {
	r.f[k] = v
	r.dirty[k] = true
}

// Load sets several fields.
func (r *rec) Load(m map[string]any) {
	for k, v := range m {
		r.Set(k, v)
	}
}

// --- reading --------------------------------------------------------------------------------

// scanMaps runs a query and returns every row as column -> value.
func scanMaps(ctx context.Context, q string, p P) ([]map[string]any, error) {
	conn := db.From(ctx)
	s, a := rawBind(conn, q, p)
	rows, err := conn.QueryContext(ctx, s, a...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	cols, err := rows.Columns()
	if err != nil {
		return nil, err
	}
	var out []map[string]any
	for rows.Next() {
		vals := make([]any, len(cols))
		ptrs := make([]any, len(cols))
		for i := range vals {
			ptrs[i] = &vals[i]
		}
		if err := rows.Scan(ptrs...); err != nil {
			return nil, err
		}
		m := make(map[string]any, len(cols))
		for i, c := range cols {
			if b, ok := vals[i].([]byte); ok {
				vals[i] = string(b)
			}
			m[c] = vals[i]
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

// pbProductSelect is the products view with PocketBase field names.
const pbProductSelect = `SELECT p.id, COALESCE(p.seller_id, '') AS seller, p.slug, COALESCE(d.product_type, '') AS product_type,
	COALESCE((SELECT t.term_id FROM entry_terms t WHERE t.entry_id = p.id ORDER BY t.position LIMIT 1), '') AS category,
	p.title, p.excerpt, p.content AS description, p.content_html AS description_html, ` + pbProductStatus + ` AS status,
	COALESCE((SELECT m.path FROM media m WHERE m.id = p.featured_media_id), '') AS cover, p.featured_media_id AS cover_media_id,
	COALESCE(d.demo_url, '') AS demo_url, d.attributes, COALESCE(d.rating_avg, 0) AS rating_avg,
	COALESCE(d.rating_count, 0) AS rating_count, COALESCE(d.sales_count, 0) AS sales_count, p.published_at,
	p.created_at AS created, p.updated_at AS updated, COALESCE(d.description_version, 0) AS description_version,
	d.gallery AS images, p.review_note, COALESCE(d.sale_mode, '') AS sale_mode, d.intro_until,
	COALESCE(d.affiliate_enabled, 0) AS affiliate_enabled, COALESCE(d.price_from, 0) AS price_from,
	COALESCE(d.price_note, '') AS price_note, COALESCE(d.listed, 1) AS listed, p.review_state, p.version AS entry_version
	FROM entries p LEFT JOIN product_details d ON d.entry_id = p.id `

// productFieldSQL is the SQL of a products field in a filter.
var productFieldSQL = map[string]string{
	"id": "p.id", "seller": "p.seller_id", "slug": "p.slug", "title": "p.title", "excerpt": "p.excerpt",
	"description": "p.content", "status": "(" + pbProductStatus + ")", "published_at": "p.published_at",
	"created": "p.created_at", "updated": "p.updated_at", "review_note": "p.review_note",
	"product_type": "d.product_type", "demo_url": "d.demo_url", "sale_mode": "d.sale_mode", "intro_until": "d.intro_until",
	"affiliate_enabled": "d.affiliate_enabled", "price_from": "d.price_from", "price_note": "d.price_note",
	"rating_avg": "d.rating_avg", "rating_count": "d.rating_count", "sales_count": "d.sales_count",
	"category": "(SELECT t.term_id FROM entry_terms t WHERE t.entry_id = p.id ORDER BY t.position LIMIT 1)",
}

var identRe = regexp.MustCompile(`'(?:[^']|'')*'|\{:\w+\}|[A-Za-z_][A-Za-z0-9_.]*`)

// filterSQL translates a PocketBase filter of a collection into SQL: && || true false, field
// names to columns.
func filterSQL(collection, filter string) string {
	filter = strings.NewReplacer("&&", " AND ", "||", " OR ").Replace(filter)
	table := tableOf(collection)
	ren := pbFields[table]
	return identRe.ReplaceAllStringFunc(filter, func(t string) string {
		if strings.HasPrefix(t, "'") || strings.HasPrefix(t, "{:") {
			return t
		}
		switch strings.ToLower(t) {
		case "true":
			return "1"
		case "false":
			return "0"
		case "and", "or", "not", "null", "is", "in", "like":
			return t
		}
		if collection == "products" {
			if c, ok := productFieldSQL[t]; ok {
				return c
			}
			return t
		}
		if c, ok := ren[t]; ok {
			return c
		}
		return t
	})
}

func tableOf(collection string) string {
	if t, ok := pbTables[collection]; ok {
		return t
	}
	return collection
}

// sortSQL translates a PocketBase sort ("-created,title").
func sortSQL(collection, sort string) string {
	if sort == "" {
		return ""
	}
	var parts []string
	for _, s := range strings.Split(sort, ",") {
		s = strings.TrimSpace(s)
		dir := "ASC"
		if strings.HasPrefix(s, "-") {
			dir, s = "DESC", s[1:]
		}
		s = strings.TrimPrefix(s, "+")
		parts = append(parts, filterSQL(collection, s)+" "+dir)
	}
	return " ORDER BY " + strings.Join(parts, ", ")
}

func toRec(collection string, m map[string]any) *rec {
	r := &rec{collection: collection, f: map[string]any{}, dirty: map[string]bool{}}
	if collection == "products" {
		r.f = m
		if g, ok := m["images"].(string); ok {
			r.f["images_ids"] = g
			r.f["images"] = nil // resolved lazily by productImages
		}
	} else {
		back := map[string]string{}
		for pbName, col := range pbFields[tableOf(collection)] {
			back[col] = pbName
		}
		for c, v := range m {
			if n, ok := back[c]; ok {
				r.f[n] = v
			}
			r.f[c] = v
		}
	}
	r.Id, _ = m["id"].(string)
	return r
}

// findRecords reads the records of a collection matching a PocketBase filter.
func findRecords(ctx context.Context, collection, filter, sort string, limit, offset int, p P) ([]*rec, error) {
	var q string
	if collection == "products" {
		q = pbProductSelect + "WHERE p.kind = 'product'"
	} else {
		q = "SELECT * FROM " + tableOf(collection) + " WHERE 1 = 1"
	}
	if strings.TrimSpace(filter) != "" {
		q += " AND (" + filterSQL(collection, filter) + ")"
	}
	q += sortSQL(collection, sort)
	if limit > 0 {
		q += fmt.Sprintf(" LIMIT %d", limit)
		if offset > 0 {
			q += fmt.Sprintf(" OFFSET %d", offset)
		}
	}
	if p == nil {
		p = P{}
	}
	rows, err := scanMaps(ctx, q, p)
	if err != nil {
		return nil, err
	}
	out := make([]*rec, len(rows))
	for i, m := range rows {
		out[i] = toRec(collection, m)
	}
	if collection == "products" {
		for _, r := range out {
			if err := productImages(ctx, r); err != nil {
				return nil, err
			}
		}
	}
	return out, nil
}

// findFirst reads the first record matching a filter; sql.ErrNoRows when none.
func findFirst(ctx context.Context, collection, filter string, p P) (*rec, error) {
	rs, err := findRecords(ctx, collection, filter, "", 1, 0, p)
	if err != nil {
		return nil, err
	}
	if len(rs) == 0 {
		return nil, sql.ErrNoRows
	}
	return rs[0], nil
}

func findByID(ctx context.Context, collection, id string) (*rec, error) {
	return findFirst(ctx, collection, "id = {:__id}", P{"__id": id})
}

func findFirstByData(ctx context.Context, collection, field string, value any) (*rec, error) {
	return findFirst(ctx, collection, field+" = {:__v}", P{"__v": value})
}

// productImages resolves the gallery media ids of a product to file paths (PocketBase's images).
func productImages(ctx context.Context, r *rec) error {
	var ids []string
	_ = json.Unmarshal([]byte(r.GetString("images_ids")), &ids)
	if len(ids) == 0 {
		r.f["images"] = []string{}
		return nil
	}
	p := P{}
	var rows []struct {
		ID   string `db:"id"`
		Path string `db:"path"`
	}
	if err := all(ctx, &rows, "SELECT id, path FROM media WHERE id IN ("+placeholders(p, "m", ids)+")", p); err != nil {
		return err
	}
	byID := map[string]string{}
	for _, m := range rows {
		byID[m.ID] = m.Path
	}
	paths := make([]string, 0, len(ids))
	for _, id := range ids {
		if path, ok := byID[id]; ok {
			paths = append(paths, path)
		}
	}
	r.f["images"] = paths
	return nil
}

// --- writing --------------------------------------------------------------------------------

// save writes a record: an insert for a new one, an update of the changed fields otherwise.
func save(ctx context.Context, r *rec) error {
	if r.collection == "products" {
		return saveProduct(ctx, r)
	}
	table := tableOf(r.collection)
	ren, kinds := pbFields[table], colKinds[table]
	vals := map[string]any{}
	for k := range r.dirty {
		col := k
		if c, ok := ren[k]; ok {
			col = c
		}
		if _, known := kinds[col]; !known && col != "id" {
			continue
		}
		v := r.f[k]
		switch kinds[col] {
		case "time", "ref", "media", "ntext", "json":
			if s, ok := v.(string); ok && s == "" {
				v = nil
			}
		}
		vals[col] = v
	}
	if r.isNew {
		if r.Id != "" {
			vals["id"] = r.Id
		}
		id, err := insert(ctx, table, vals)
		if err != nil {
			return err
		}
		r.Id, r.isNew, r.f["id"] = id, false, id
		r.dirty = map[string]bool{}
		return nil
	}
	if len(vals) == 0 {
		return nil
	}
	if _, ok := kinds["updated_at"]; ok {
		vals["updated_at"] = codexmap.Now()
	}
	row := db.Values{}
	for k, v := range vals {
		row[k] = arg(v)
	}
	if _, err := db.Table(table).WhereEq("id", r.Id).Update(ctx, row); err != nil {
		return fmt.Errorf("%s: %w", table, err)
	}
	r.dirty = map[string]bool{}
	return nil
}

// deleteRec deletes a record (a product with its details, terms and offers by cascade).
func deleteRec(ctx context.Context, r *rec) error {
	table := tableOf(r.collection)
	if r.collection == "products" {
		table = "entries"
	}
	_, err := db.Table(table).WhereEq("id", r.Id).Delete(ctx)
	return err
}

// product columns written by saveProduct.
var (
	productEntryCols  = map[string]string{"seller": "seller_id", "slug": "slug", "title": "title", "excerpt": "excerpt", "description": "content", "description_html": "content_html", "published_at": "published_at", "review_note": "review_note"}
	productDetailCols = map[string]string{"product_type": "product_type", "demo_url": "demo_url", "attributes": "attributes", "rating_avg": "rating_avg", "rating_count": "rating_count", "sales_count": "sales_count", "description_version": "description_version", "sale_mode": "sale_mode", "intro_until": "intro_until", "affiliate_enabled": "affiliate_enabled", "price_from": "price_from", "price_note": "price_note"}
)

// saveProduct writes a products record into entries, product_details and entry_terms. cover and
// images take media ids through cover_media_id and images_ids (see setProductFiles).
func saveProduct(ctx context.Context, r *rec) error {
	now := codexmap.Now()
	entry, detail := db.Values{}, db.Values{}
	for k := range r.dirty {
		v := r.f[k]
		if c, ok := productEntryCols[k]; ok {
			if s, ok := v.(string); ok && s == "" && (c == "published_at" || c == "seller_id") {
				v = nil
			}
			entry[c] = arg(v)
		}
		if c, ok := productDetailCols[k]; ok {
			if s, ok := v.(string); ok && s == "" && (c == "intro_until" || c == "attributes") {
				v = nil
			}
			detail[c] = arg(v)
		}
	}
	if r.dirty["status"] {
		status, review, listed := codexmap.ToEntry(r.GetString("status"))
		entry["status"], entry["review_state"], detail["listed"] = status, review, boolInt(listed)
	}
	if r.dirty["cover_media_id"] {
		entry["featured_media_id"] = nullable(r.GetString("cover_media_id"))
	}
	if r.dirty["images_ids"] {
		switch v := r.f["images_ids"].(type) {
		case string:
			detail["gallery"] = v
		default:
			b, _ := json.Marshal(v)
			detail["gallery"] = string(b)
		}
	}
	if r.isNew {
		if r.Id == "" {
			r.Id = NewID()
		}
		entry["id"], entry["kind"], entry["visibility"], entry["format"] = r.Id, codexmap.KindProduct, "public", "markdown"
		if _, ok := entry["status"]; !ok {
			entry["status"] = "draft"
		}
		for _, c := range []string{"content", "content_html", "excerpt", "template", "review_state", "review_note", "updated_by"} {
			if _, ok := entry[c]; !ok {
				entry[c] = ""
			}
		}
		entry["locale"], entry["version"], entry["position"], entry["pinned"] = "und", 1, 0, 0
		entry["created_at"], entry["updated_at"] = now, now
		if err := db.Table("entries").Insert(ctx, entry); err != nil {
			return fmt.Errorf("entries: %w", err)
		}
		detail["id"], detail["entry_id"], detail["created_at"], detail["updated_at"] = r.Id, r.Id, now, now
		if _, ok := detail["listed"]; !ok {
			detail["listed"] = 1
		}
		if _, ok := detail["gallery"]; !ok {
			detail["gallery"] = "[]"
		}
		if err := db.Table("product_details").Insert(ctx, detail); err != nil {
			return fmt.Errorf("product_details: %w", err)
		}
		r.isNew, r.f["id"] = false, r.Id
	} else {
		if len(entry) > 0 {
			entry["updated_at"] = now
			if _, err := db.Table("entries").WhereEq("id", r.Id).Update(ctx, entry); err != nil {
				return fmt.Errorf("entries: %w", err)
			}
		}
		if len(detail) > 0 {
			detail["updated_at"] = now
			if _, err := db.Table("product_details").WhereEq("entry_id", r.Id).Update(ctx, detail); err != nil {
				return fmt.Errorf("product_details: %w", err)
			}
		}
	}
	if r.dirty["category"] {
		if _, err := db.Table("entry_terms").WhereEq("entry_id", r.Id).Delete(ctx); err != nil {
			return err
		}
		if cat := r.GetString("category"); cat != "" {
			if err := db.Table("entry_terms").Insert(ctx, db.Values{"id": r.Id + "-" + cat, "entry_id": r.Id, "term_id": cat, "position": 0}); err != nil {
				return err
			}
		}
	}
	r.dirty = map[string]bool{}
	return nil
}

func nullable(s string) any {
	if s == "" {
		return nil
	}
	return s
}
