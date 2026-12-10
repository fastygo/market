package admin

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"go.laravel.com/db"
)

// Rows runs a query builder query and returns every row as a Record. Laravel Go scans rows into
// structs; the panel works on tables it only knows at run time, so it reads them generically.
func Rows(ctx context.Context, q *db.Query) ([]Record, error) {
	query, args, err := q.ToSQL(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := db.From(ctx).QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	cols, err := rows.Columns()
	if err != nil {
		return nil, err
	}
	var out []Record
	for rows.Next() {
		values := make([]any, len(cols))
		ptrs := make([]any, len(cols))
		for i := range values {
			ptrs[i] = &values[i]
		}
		if err := rows.Scan(ptrs...); err != nil {
			return nil, err
		}
		rec := make(Record, len(cols))
		for i, c := range cols {
			rec[c] = normalize(values[i])
		}
		out = append(out, rec)
	}
	return out, rows.Err()
}

// First returns the first row of q, or nil.
func First(ctx context.Context, q *db.Query) (Record, error) {
	rows, err := Rows(ctx, q.Limit(1))
	if err != nil || len(rows) == 0 {
		return nil, err
	}
	return rows[0], nil
}

func normalize(v any) any {
	switch x := v.(type) {
	case []byte:
		return string(x)
	case int:
		return int64(x)
	case int32:
		return int64(x)
	case bool:
		if x {
			return int64(1)
		}
		return int64(0)
	case fmt.Stringer:
		return x.String()
	}
	return v
}

func values(rec Record) db.Values {
	out := db.Values{}
	for k, v := range rec {
		out[k] = v
	}
	return out
}

// Source is where a resource keeps its rows: a table, or the records of a content type.
type Source struct {
	// Table is the table name (a plain identifier) for table resources.
	Table string
	// TypeID is set for content type records (stored in content_records.data_json).
	TypeID string
}

// ListQuery is one table page request.
type ListQuery struct {
	Search        string
	SearchColumns []string
	Filters       [][2]string
	Sort          string
	Desc          bool
	Page          int
	PerPage       int
}

// Page is one page of rows.
type Page struct {
	Rows  []Record
	Total int
	Page  int
	Pages int
}

func (s Source) records() bool { return s.TypeID != "" }

func document(row Record) Record {
	doc := Record{}
	if raw, ok := row["data_json"].(string); ok {
		_ = json.Unmarshal([]byte(raw), &doc)
	}
	for k, v := range doc {
		if f, ok := v.(float64); ok && f == float64(int64(f)) {
			doc[k] = int64(f)
		}
	}
	for _, k := range []string{"id", "type_id", "created_at", "updated_at"} {
		if v, ok := row[k]; ok {
			doc[k] = v
		}
	}
	return doc
}

// All returns every row (content records: every document of the type).
func (s Source) All(ctx context.Context) ([]Record, error) {
	if !s.records() {
		return Rows(ctx, db.Table(s.Table).OrderBy("id"))
	}
	rows, err := Rows(ctx, db.Table("content_records").WhereEq("type_id", s.TypeID).OrderByDesc("created_at").OrderByDesc("id"))
	if err != nil {
		return nil, err
	}
	out := make([]Record, 0, len(rows))
	for _, r := range rows {
		out = append(out, document(r))
	}
	return out, nil
}

func eqValue(value string) any {
	if value == "0" || value == "1" {
		return int64(value[0] - '0')
	}
	return value
}

func compareValues(a, b any) int {
	ai, aok := ToInt(a)
	bi, bok := ToInt(b)
	if _, isStr := a.(string); !isStr && aok && bok {
		return cmp.Compare(ai, bi)
	}
	switch {
	case a == nil && b != nil:
		return -1
	case a != nil && b == nil:
		return 1
	}
	return strings.Compare(strings.ToLower(Display(a)), strings.ToLower(Display(b)))
}

// List returns one filtered, searched and sorted page.
func (s Source) List(ctx context.Context, q ListQuery) (Page, error) {
	per := max(q.PerPage, 1)
	page := max(q.Page, 1)
	if !s.records() {
		build := func() *db.Query {
			b := db.Table(s.Table)
			if q.Search != "" && len(q.SearchColumns) > 0 {
				b = b.WhereGroup(func(g *db.Query) *db.Query {
					for i, c := range q.SearchColumns {
						if i == 0 {
							g = g.WhereLike(c, "%"+q.Search+"%", false)
						} else {
							g = g.OrWhereLike(c, "%"+q.Search+"%", false)
						}
					}
					return g
				})
			}
			for _, f := range q.Filters {
				b = b.WhereEq(f[0], eqValue(f[1]))
			}
			return b
		}
		total, err := build().Count(ctx)
		if err != nil {
			return Page{}, err
		}
		order := build()
		if q.Desc {
			order = order.OrderByDesc(q.Sort)
		} else {
			order = order.OrderBy(q.Sort)
		}
		rows, err := Rows(ctx, order.OrderByDesc("id").Limit(per).Offset((page-1)*per))
		if err != nil {
			return Page{}, err
		}
		return Page{Rows: rows, Total: total, Page: page, Pages: max(1, (total+per-1)/per)}, nil
	}
	docs, err := s.All(ctx)
	if err != nil {
		return Page{}, err
	}
	if q.Search != "" {
		needle := strings.ToLower(q.Search)
		docs = slices.DeleteFunc(docs, func(d Record) bool {
			for _, c := range q.SearchColumns {
				if strings.Contains(strings.ToLower(Display(d[c])), needle) {
					return false
				}
			}
			return true
		})
	}
	for _, f := range q.Filters {
		docs = slices.DeleteFunc(docs, func(d Record) bool { return Display(d[f[0]]) != f[1] })
	}
	slices.SortStableFunc(docs, func(a, b Record) int {
		c := compareValues(a[q.Sort], b[q.Sort])
		if q.Desc {
			return -c
		}
		return c
	})
	total := len(docs)
	start := min((page-1)*per, total)
	end := min(start+per, total)
	return Page{Rows: docs[start:end], Total: total, Page: page, Pages: max(1, (total+per-1)/per)}, nil
}

// Count returns the number of rows.
func (s Source) Count(ctx context.Context) (int, error) {
	if s.records() {
		return db.Table("content_records").WhereEq("type_id", s.TypeID).Count(ctx)
	}
	return db.Table(s.Table).Count(ctx)
}

// Find returns one row by id, or nil.
func (s Source) Find(ctx context.Context, id string) (Record, error) {
	if s.records() {
		row, err := First(ctx, db.Table("content_records").WhereEq("type_id", s.TypeID).WhereEq("id", id))
		if err != nil || row == nil {
			return nil, err
		}
		return document(row), nil
	}
	return First(ctx, db.Table(s.Table).WhereEq("id", id))
}

// Taken reports whether another row (not except) has value in column.
func (s Source) Taken(ctx context.Context, column string, value any, except string) (bool, error) {
	if s.records() {
		docs, err := s.All(ctx)
		if err != nil {
			return false, err
		}
		for _, d := range docs {
			if Display(d[column]) == Display(value) && Display(d["id"]) != except {
				return true, nil
			}
		}
		return false, nil
	}
	q := db.Table(s.Table).WhereEq(column, value)
	if except != "" {
		q = q.WhereNe("id", except)
	}
	return q.Exists(ctx)
}

func recordColumns(rec Record) db.Values {
	data := Record{}
	for k, v := range rec {
		data[k] = v
	}
	title := Display(rec["title"])
	if title == "" {
		title = Display(rec["name"])
	}
	status := Display(rec["status"])
	if status == "" {
		status = "draft"
	}
	raw, _ := json.Marshal(data)
	out := db.Values{"title": title, "status": status, "data_json": string(raw)}
	if slug := Display(rec["slug"]); slug != "" {
		out["slug"] = slug
	} else {
		out["slug"] = nil
	}
	return out
}

// Revise, when set, sees every row the panel writes: after a create or an update, and before a
// delete (op is "create", "update" or "delete"; table is "content_records" for runtime types). The
// BuildY managed add-on sets it to bump the row's version and keep a revision, so an admin save is
// in the same history as an API, MCP or Studio save. Nil elsewhere.
var Revise func(ctx context.Context, table string, ids []string, op string)

func (s Source) storage() string {
	if s.records() {
		return "content_records"
	}
	return s.Table
}

func (s Source) revise(ctx context.Context, ids []string, op string) {
	if Revise != nil && len(ids) > 0 {
		Revise(ctx, s.storage(), ids, op)
	}
}

// Insert stores a new row and returns its id.
func (s Source) Insert(ctx context.Context, rec Record, timestamps bool) (string, error) {
	id := Display(rec["id"])
	if id == "" {
		id = NewID()
	}
	now := Now()
	if s.records() {
		v := recordColumns(rec)
		v["id"], v["type_id"], v["created_at"], v["updated_at"] = id, s.TypeID, now, now
		if err := db.Table("content_records").Insert(ctx, v); err != nil {
			return id, err
		}
		s.revise(ctx, []string{id}, "create")
		return id, nil
	}
	v := values(rec)
	v["id"] = id
	if timestamps {
		if _, ok := v["created_at"]; !ok {
			v["created_at"] = now
		}
		if _, ok := v["updated_at"]; !ok {
			v["updated_at"] = now
		}
	}
	if err := db.Table(s.Table).Insert(ctx, v); err != nil {
		return id, err
	}
	s.revise(ctx, []string{id}, "create")
	return id, nil
}

// Update changes one row.
func (s Source) Update(ctx context.Context, id string, rec Record, timestamps bool) error {
	if s.records() {
		current, err := s.Find(ctx, id)
		if err != nil {
			return err
		}
		merged := Record{}
		for k, v := range current {
			if k != "id" && k != "type_id" && k != "created_at" && k != "updated_at" {
				merged[k] = v
			}
		}
		for k, v := range rec {
			merged[k] = v
		}
		v := recordColumns(merged)
		v["updated_at"] = Now()
		if _, err = db.Table("content_records").WhereEq("type_id", s.TypeID).WhereEq("id", id).Update(ctx, v); err != nil {
			return err
		}
		s.revise(ctx, []string{id}, "update")
		return nil
	}
	v := values(rec)
	delete(v, "id")
	if timestamps {
		v["updated_at"] = Now()
	}
	if len(v) == 0 {
		return nil
	}
	if _, err := db.Table(s.Table).WhereEq("id", id).Update(ctx, v); err != nil {
		return err
	}
	s.revise(ctx, []string{id}, "update")
	return nil
}

// Delete removes rows by id and returns how many went.
func (s Source) Delete(ctx context.Context, ids []string) (int64, error) {
	if len(ids) == 0 {
		return 0, nil
	}
	s.revise(ctx, ids, "delete")
	if s.records() {
		return db.Table("content_records").WhereEq("type_id", s.TypeID).WhereIn("id", ids).Delete(ctx)
	}
	return db.Table(s.Table).WhereIn("id", ids).Delete(ctx)
}

// SetColumn sets column to value on rows.
func (s Source) SetColumn(ctx context.Context, ids []string, column string, value any, timestamps bool) (int64, error) {
	if s.records() {
		var n int64
		for _, id := range ids {
			if err := s.Update(ctx, id, Record{column: value}, true); err != nil {
				return n, err
			}
			n++
		}
		return n, nil
	}
	v := db.Values{column: value}
	if timestamps {
		v["updated_at"] = Now()
	}
	n, err := db.Table(s.Table).WhereIn("id", ids).Update(ctx, v)
	if err == nil {
		s.revise(ctx, ids, "update")
	}
	return n, err
}

// RelationOptions lists the rows a relation may point at, sorted by label.
func RelationOptions(ctx context.Context, rel *RelationTarget) ([]Choice, error) {
	var rows []Record
	var err error
	if rel.ContentType {
		ct, ferr := FindContentTypeBySlug(ctx, rel.Target)
		if ferr != nil || ct == nil {
			return nil, ferr
		}
		rows, err = Source{TypeID: ct.ID}.All(ctx)
	} else {
		if !IsIdentifier(rel.Target) || !IsIdentifier(rel.Label) {
			return nil, fmt.Errorf("admin: relation %s.%s is not a plain identifier", rel.Target, rel.Label)
		}
		rows, err = Rows(ctx, db.Table(rel.Target).Select("id", rel.Label))
	}
	if err != nil {
		return nil, err
	}
	out := make([]Choice, 0, len(rows))
	for _, r := range rows {
		id := Display(r["id"])
		label := Display(r[rel.Label])
		if label == "" {
			label = id
		}
		out = append(out, Choice{Value: id, Label: label})
	}
	slices.SortFunc(out, func(a, b Choice) int { return strings.Compare(strings.ToLower(a.Label), strings.ToLower(b.Label)) })
	return out, nil
}
