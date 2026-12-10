package sqlstore

import (
	"context"
	"database/sql"
	"fmt"
	"sort"
	"strings"

	"go.laravel.com/db"
)

// The test shim keeps the PocketBase test style of the ported tests (app.Save, core.NewRecord,
// FindRecordById, raw queries) on the SQL record layer; it exists only in tests.

// TestRecord is a record of the rec layer (PocketBase field names).
type TestRecord = rec

// TestCollection names a PocketBase collection.
type TestCollection struct{ Name string }

// TestApp is the PocketBase-like app of a test database.
type TestApp struct{ ctx context.Context }

// NewTestApp wraps the context of a test database.
func NewTestApp(ctx context.Context) *TestApp { return &TestApp{ctx: ctx} }

// FindCollectionByNameOrId returns the collection name (users, sellers, ..., _superusers).
func (a *TestApp) FindCollectionByNameOrId(name string) (*TestCollection, error) {
	return &TestCollection{Name: name}, nil
}

// NewTestRecord is core.NewRecord.
func NewTestRecord(c *TestCollection) *rec { return newRec(c.Name) }

// Collection is the record's collection.
func (r *rec) Collection() *TestCollection { return &TestCollection{Name: r.collection} }

// SetEmail sets the email of an auth record.
func (r *rec) SetEmail(e string) { r.Set("email", strings.ToLower(e)) }

// SetVerified sets the verified flag of a user.
func (r *rec) SetVerified(v bool) { r.Set("verified", v) }

// SetPassword sets the bcrypt hash of an auth record.
func (r *rec) SetPassword(p string) {
	h, err := HashPassword(p)
	if err != nil {
		panic(err)
	}
	r.Set("password", h)
}

// Save is app.Save; _superusers rows are panel admins (admin_users).
func (a *TestApp) Save(r *rec) error {
	if r.collection == "_superusers" {
		h, _ := r.f["password"].(string)
		id, err := insert(a.ctx, "admin_users", db.Values{"email": r.GetString("email"), "role": "admin", "password_hash": h})
		r.Id = id
		return err
	}
	if r.collection == "users" && r.isNew {
		if r.GetString("token_key") == "" {
			r.Set("tokenKey", newRef())
		}
	}
	return save(a.ctx, r)
}

// Delete is app.Delete.
func (a *TestApp) Delete(r *rec) error { return deleteRec(a.ctx, r) }

// FindRecordById is app.FindRecordById.
func (a *TestApp) FindRecordById(collection, id string) (*rec, error) {
	return findByID(a.ctx, collection, id)
}

// FindFirstRecordByData is app.FindFirstRecordByData.
func (a *TestApp) FindFirstRecordByData(collection, field string, v any) (*rec, error) {
	return findFirstByData(a.ctx, collection, field, v)
}

// FindFirstRecordByFilter is app.FindFirstRecordByFilter.
func (a *TestApp) FindFirstRecordByFilter(collection, filter string, params ...P) (*rec, error) {
	p := P{}
	for _, x := range params {
		for k, v := range x {
			p[k] = v
		}
	}
	return findFirst(a.ctx, collection, filter, p)
}

func hashFilter(exp P) (string, P) {
	keys := make([]string, 0, len(exp))
	for k := range exp {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var parts []string
	p := P{}
	for i, k := range keys {
		n := fmt.Sprintf("h%d", i)
		parts = append(parts, k+" = {:"+n+"}")
		p[n] = exp[k]
	}
	if len(parts) == 0 {
		return "", p
	}
	return strings.Join(parts, " && "), p
}

// FindAllRecords is app.FindAllRecords with a dbx.HashExp.
func (a *TestApp) FindAllRecords(collection string, exp P) ([]*rec, error) {
	f, p := hashFilter(exp)
	return findRecords(a.ctx, collection, f, "", 0, 0, p)
}

// CountRecords is app.CountRecords with a dbx.HashExp.
func (a *TestApp) CountRecords(collection string, exp P) (int64, error) {
	rs, err := a.FindAllRecords(collection, exp)
	return int64(len(rs)), err
}

// DB is app.DB() for raw queries (SQL column names).
func (a *TestApp) DB() *TestDB { return &TestDB{ctx: a.ctx} }

// TestDB runs raw queries.
type TestDB struct{ ctx context.Context }

// TestQuery is a dbx query.
type TestQuery struct {
	ctx context.Context
	q   string
	p   P
}

// NewQuery starts a raw query with {:name} parameters.
func (d *TestDB) NewQuery(q string) *TestQuery { return &TestQuery{ctx: d.ctx, q: q, p: P{}} }

// Bind sets parameters.
func (q *TestQuery) Bind(p P) *TestQuery {
	for k, v := range p {
		q.p[k] = v
	}
	return q
}

// Execute runs a statement.
func (q *TestQuery) Execute() (sql.Result, error) {
	s, a := bind(q.q, q.p)
	return db.Exec(q.ctx, s, a...)
}

// Row scans the first row into dst.
func (q *TestQuery) Row(dst ...any) error {
	conn := db.From(q.ctx)
	s, a := rawBind(conn, q.q, q.p)
	return conn.QueryRowContext(q.ctx, s, a...).Scan(dst...)
}

// One scans the first row into a struct.
func (q *TestQuery) One(dst any) error { return one(q.ctx, dst, q.q, q.p) }

// All scans every row into a slice.
func (q *TestQuery) All(dst any) error { return all(q.ctx, dst, q.q, q.p) }
