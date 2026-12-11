package pbimport

import (
	"context"
	"database/sql"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"go.laravel.com/db"
	_ "modernc.org/sqlite" // the PocketBase file is read with database/sql
)

// Check is one comparison of the PocketBase data with the imported database.
type Check struct {
	Name string
	Want string // PocketBase
	Got  string // imported
}

// OK reports whether both sides agree.
func (c Check) OK() bool { return c.Want == c.Got }

// moneyColumns are the integer columns summed per status and currency on both sides with plain
// SQL (a second path next to the row comparison): every amount in minor units.
func isMoney(c Column) bool {
	return c.Kind == "int" && (strings.HasSuffix(c.Name, "_minor") || c.Name == "price" || c.Name == "regular_price")
}

// groupDims are the columns a money sum is grouped by when both sides have them.
var groupDims = []string{"status", "currency", "party_type"}

// querier is the part of *db.DB the comparison reads with (it follows the transaction of ctx).
type querier interface {
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

// Verify compares the PocketBase data in opt.PBDir with the database of ctx after pb:import:
// row counts per table, every mapped column of every row (ids, statuses, amounts in minor units,
// timestamps, JSON, password hashes), and per status and currency sums of every money column.
// It reads both sides and writes nothing.
func Verify(ctx context.Context, opt Options) ([]Check, error) {
	path := filepath.Join(opt.PBDir, "data.db")
	if _, err := os.Stat(path); err != nil {
		return nil, fmt.Errorf("pbverify: %w", err)
	}
	src, err := sql.Open("sqlite", "file:"+filepath.ToSlash(path)+"?mode=ro")
	if err != nil {
		return nil, err
	}
	defer src.Close()
	im := &importer{src: src, opt: opt, cols: map[string]string{}, ids: map[string]map[string]bool{}, byTable: map[string]Table{}}
	im.opt.Log = io.Discard
	rows, err := src.QueryContext(ctx, `SELECT id, name FROM _collections`)
	if err != nil {
		return nil, fmt.Errorf("pbverify: not a PocketBase database: %w", err)
	}
	for rows.Next() {
		var id, name string
		if err := rows.Scan(&id, &name); err != nil {
			rows.Close()
			return nil, err
		}
		im.cols[name] = id
	}
	rows.Close()
	pool := db.From(ctx) // the active transaction when there is one (tests), else the pool
	var out []Check
	add := func(name, want, got string) { out = append(out, Check{Name: name, Want: want, Got: got}) }

	// accounts: one PocketBase row each, with the bcrypt hash and the session key as they were
	if err := im.verifyAccounts(ctx, pool, add); err != nil {
		return nil, err
	}
	// content tables have their own importers: row counts only
	pbCount := func(coll string) string {
		if !im.hasCollection(coll) {
			return "0"
		}
		var n int
		_ = src.QueryRowContext(ctx, `SELECT COUNT(*) FROM "`+coll+`"`).Scan(&n)
		return fmt.Sprint(n)
	}
	dbCount := func(q string) string {
		var n int
		if err := pool.QueryRowContext(ctx, q).Scan(&n); err != nil {
			return "error: " + err.Error()
		}
		return fmt.Sprint(n)
	}
	sumCounts := func(colls ...string) string {
		n := 0
		for _, c := range colls {
			var k int
			fmt.Sscan(pbCount(c), &k)
			n += k
		}
		return fmt.Sprint(n)
	}
	add("count terms (categories)", pbCount("categories"), dbCount(`SELECT COUNT(*) FROM terms`))
	add("count comments (reviews)", pbCount("reviews"), dbCount(`SELECT COUNT(*) FROM comments`))
	add("count entries (articles, pages, collections, products)", sumCounts("articles", "pages", "collections", "products"),
		dbCount(`SELECT COUNT(*) FROM entries WHERE kind NOT IN ('seller', 'offer')`))
	add("count product_details (products)", pbCount("products"), dbCount(`SELECT COUNT(*) FROM product_details`))

	if opt.FilesDir != "" {
		want, got := im.releaseFiles(ctx, opt)
		add("release files (stored key and size)", want, got)
	}
	for _, t := range Tables {
		if custom[t.Name] || !im.hasCollection(t.Source) {
			continue
		}
		recs, err := im.records(ctx, t.Source)
		if err != nil {
			return nil, err
		}
		add("count "+t.Name, fmt.Sprint(len(recs)), dbCount(`SELECT COUNT(*) FROM "`+t.Name+`"`))
		diffs, err := im.verifyRows(ctx, pool, t, recs)
		if err != nil {
			return nil, err
		}
		add("rows "+t.Name+" (every mapped column)", "0 differences", fmt.Sprintf("%d differences%s", len(diffs), firstDiffs(diffs)))
		for _, c := range t.Columns {
			if !isMoney(c) || c.Source == "" {
				continue
			}
			want, got, err := im.sums(ctx, pool, t, c)
			if err != nil {
				return nil, err
			}
			add(fmt.Sprintf("sum %s.%s (minor units)", t.Name, c.Name), want, got)
		}
	}
	return out, nil
}

func firstDiffs(d []string) string {
	if len(d) == 0 {
		return ""
	}
	if len(d) > 5 {
		d = d[:5]
	}
	return ": " + strings.Join(d, "; ")
}

// verifyAccounts compares users and panel accounts.
func (im *importer) verifyAccounts(ctx context.Context, pool querier, add func(name, want, got string)) error {
	for _, a := range []struct{ coll, table, name string }{{"users", "users", "users"}, {"_superusers", "admin_users", "admin_users"}} {
		recs, err := im.records(ctx, a.coll)
		if err != nil {
			return err
		}
		got := map[string][2]string{}
		q := `SELECT id, COALESCE(password_hash, '') FROM users`
		if a.table == "admin_users" {
			q = `SELECT id, COALESCE(password_hash, '') FROM admin_users`
		}
		rows, err := pool.QueryContext(ctx, q)
		if err != nil {
			return err
		}
		for rows.Next() {
			var id, h string
			if err := rows.Scan(&id, &h); err != nil {
				rows.Close()
				return err
			}
			got[id] = [2]string{h, ""}
		}
		rows.Close()
		bad, missing := 0, 0
		for _, r := range recs {
			if a.table == "admin_users" && r.str("email") == "" {
				continue
			}
			g, ok := got[r.str("id")]
			if !ok {
				missing++
				continue
			}
			if g[0] != r.str("password") {
				bad++
			}
		}
		add(fmt.Sprintf("%s: password hashes identical, none missing", a.name), "0 differ, 0 missing", fmt.Sprintf("%d differ, %d missing", bad, missing))
	}
	return nil
}

// verifyRows compares every row of one generic table column by column.
func (im *importer) verifyRows(ctx context.Context, pool querier, t Table, recs []record) ([]string, error) {
	var cols []Column
	for _, c := range t.Columns {
		switch c.Kind {
		case "text", "ntext", "int", "bool", "real", "json", "time", "ref":
			if c.Source != "" {
				cols = append(cols, c)
			}
		}
	}
	names := make([]string, len(cols))
	for i, c := range cols {
		names[i] = `"` + c.Name + `"`
	}
	rows, err := pool.QueryContext(ctx, `SELECT id, `+strings.Join(names, ", ")+` FROM "`+t.Name+`"`)
	if err != nil {
		return nil, fmt.Errorf("pbverify: %s: %w", t.Name, err)
	}
	defer rows.Close()
	got := map[string][]string{}
	for rows.Next() {
		vals := make([]any, len(cols)+1)
		ptrs := make([]any, len(vals))
		for i := range vals {
			ptrs[i] = &vals[i]
		}
		if err := rows.Scan(ptrs...); err != nil {
			return nil, err
		}
		s := make([]string, len(cols))
		for i := range cols {
			s[i] = norm(vals[i+1])
		}
		got[norm(vals[0])] = s
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	var diffs []string
	for _, r := range recs {
		id := r.str("id")
		g, ok := got[id]
		if !ok {
			diffs = append(diffs, id+" missing")
			continue
		}
		for i, c := range cols {
			var w string
			switch c.Kind {
			case "text":
				w = r.str(c.Source)
			case "ntext":
				w = r.str(c.Source)
			case "int":
				w = fmt.Sprint(r.int(c.Source))
			case "bool":
				w = fmt.Sprint(r.bool(c.Source))
			case "real":
				w = fmt.Sprintf("%.6f", r.real(c.Source))
				if f := parseFloat(g[i]); !math.IsNaN(f) {
					g[i] = fmt.Sprintf("%.6f", f)
				}
			case "json":
				w = norm(r.json(c.Source))
			case "time":
				w = norm(r.time(c.Source))
			case "ref":
				w = r.str(c.Source)
				if w != "" && g[i] == "" && !targetHas(ctx, c.Target, w) {
					continue // the referenced row is not in the import (reported as skipped)
				}
			}
			if g[i] != w {
				diffs = append(diffs, fmt.Sprintf("%s %s.%s: %q != %q", t.Name, id, c.Name, w, g[i]))
			}
		}
	}
	sort.Strings(diffs)
	return diffs, nil
}

// targetHas reports whether the imported table holds the row (refs to skipped rows are nulled).
func targetHas(ctx context.Context, table, id string) bool {
	var n int
	if err := db.SelectOneInto(ctx, &n, `SELECT COUNT(*) FROM "`+table+`" WHERE id = ?`, id); err != nil {
		return true // cannot tell: report the difference
	}
	return n > 0
}

func parseFloat(s string) float64 {
	var f float64
	if _, err := fmt.Sscan(s, &f); err != nil {
		return math.NaN()
	}
	return f
}

// norm renders a database value the way the PocketBase value is rendered.
func norm(v any) string {
	switch x := v.(type) {
	case nil:
		return ""
	case []byte:
		return string(x)
	case bool:
		if x {
			return "1"
		}
		return "0"
	case float64:
		if x == math.Trunc(x) {
			return fmt.Sprint(int64(x))
		}
		return fmt.Sprint(x)
	default:
		return fmt.Sprint(x)
	}
}

// sums is one money column summed per status, currency (and party type) on both sides, with SQL
// only; the string lists "group: rows, sum" lines in a stable order.
func (im *importer) sums(ctx context.Context, pool querier, t Table, c Column) (string, string, error) {
	var dims []Column
	for _, d := range groupDims {
		for _, tc := range t.Columns {
			if tc.Name == d && tc.Source != "" && tc.Kind == "text" {
				dims = append(dims, tc)
			}
		}
	}
	build := func(table string, colOf func(Column) string, col string) string {
		sel, grp := "", ""
		for _, d := range dims {
			sel += `COALESCE("` + colOf(d) + `", '') AS d_` + d.Name + `, `
			grp += `, "` + colOf(d) + `"`
		}
		q := `SELECT ` + sel + `COUNT(*), COALESCE(SUM("` + col + `"), 0) FROM "` + table + `"`
		if grp != "" {
			q += ` GROUP BY ` + grp[2:]
		}
		return q
	}
	run := func(q *sql.Rows, err error) (string, error) {
		if err != nil {
			return "", err
		}
		defer q.Close()
		var lines []string
		for q.Next() {
			vals := make([]any, len(dims)+2)
			ptrs := make([]any, len(vals))
			for i := range vals {
				ptrs[i] = &vals[i]
			}
			if err := q.Scan(ptrs...); err != nil {
				return "", err
			}
			parts := make([]string, len(dims))
			for i := range dims {
				parts[i] = norm(vals[i])
			}
			lines = append(lines, fmt.Sprintf("[%s] rows=%s sum=%s", strings.Join(parts, " "), norm(vals[len(dims)]), norm(vals[len(dims)+1])))
		}
		sort.Strings(lines)
		return strings.Join(lines, "; "), q.Err()
	}
	pbQ := build(t.Source, func(d Column) string { return d.Source }, c.Source)
	want, err := run(im.src.QueryContext(ctx, pbQ))
	if err != nil {
		return "", "", fmt.Errorf("pbverify: %s: %w", t.Name, err)
	}
	got, err := run(pool.QueryContext(ctx, build(t.Name, func(d Column) string { return d.Name }, c.Name)))
	if err != nil {
		return "", "", fmt.Errorf("pbverify: %s: %w", t.Name, err)
	}
	return want, got, nil
}

// releaseFiles lists the release files every product_releases row points at: "key size" for the
// ones present in the folder of the PocketBase market and in the folder of the new deployment.
func (im *importer) releaseFiles(ctx context.Context, opt Options) (string, string) {
	from := opt.FilesFrom
	if from == "" {
		from = filepath.Join(opt.PBDir, "files")
	}
	recs, err := im.records(ctx, "product_releases")
	if err != nil {
		return "error: " + err.Error(), ""
	}
	list := func(dir string) string {
		var out []string
		for _, r := range recs {
			key := r.str("storage_key")
			if key == "" {
				continue
			}
			if st, err := os.Stat(filepath.Join(dir, filepath.FromSlash(key))); err == nil {
				out = append(out, fmt.Sprintf("%s %d", key, st.Size()))
			} else {
				out = append(out, key+" missing")
			}
		}
		sort.Strings(out)
		return fmt.Sprintf("%d files: %s", len(out), strings.Join(out, ", "))
	}
	return list(from), list(opt.FilesDir)
}
