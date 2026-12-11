// Package pbimport moves a PocketBase market (pb_data/data.db and pb_data/storage) into the
// Laravel Go schema (ADR-0040): every collection of the generated mapping (mapping_gen.go), files
// as media rows under $APP_DATA_DIR/media, content as Codex entries, terms and comments, the
// superusers as panel accounts. PocketBase ids are kept, so links, order numbers and purchase
// codes stay valid; bcrypt password hashes move as they are.
package pbimport

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"go.laravel.com/db"

	"github.com/fastygo/market/internal/platform/sqlstore"
	_ "modernc.org/sqlite" // the PocketBase file is read with database/sql

	"github.com/fastygo/market/internal/codexmap"
)

// Table is one market table and its PocketBase source.
type Table struct {
	Name    string
	Source  string
	Columns []Column
}

// Column is one market column: Kind is text, ntext, int, bool, real, json, time, ref or media;
// Source is the PocketBase field ("" when the column is new); Target is the referenced table.
type Column struct {
	Name, Kind, Source, Target string
	Required                   bool
}

// Options tune an import.
type Options struct {
	// PBDir is the pb_data directory (data.db and storage/).
	PBDir string
	// DataDir is $APP_DATA_DIR; files go to DataDir/media.
	DataDir string
	// FilesFrom is the folder of the release files of the PocketBase market (MARKET_FILES_DIR of
	// the old deployment; default PBDir/files). FilesDir is where the new one keeps them
	// (MARKET_FILES_DIR, default DataDir/files); empty with S3 storage: the bucket is shared as it is.
	FilesFrom, FilesDir string
	// Locale is the Codex locale of imported content ("und" when empty).
	Locale string
	// Log receives one line per table and per skipped row (nil: discard).
	Log io.Writer
}

// Report counts what was imported.
type Report struct {
	Rows    map[string]int
	Skipped map[string]int
	Files   int
	// Releases counts the release files copied to FilesDir.
	Releases int
}

// custom tables are filled by their own code, not by the generic copy.
var custom = map[string]bool{
	"media": true, "users": true, "taxonomies": true, "terms": true, "entries": true,
	"entry_terms": true, "product_details": true, "comments": true,
}

type importer struct {
	src     *sql.DB
	opt     Options
	cols    map[string]string // PocketBase collection name -> id (storage folder)
	ids     map[string]map[string]bool
	report  Report
	byTable map[string]Table
}

// Run imports the PocketBase data in opt.PBDir into the database of ctx, in one transaction. It
// refuses a database that already has market content (users, entries or orders).
func Run(ctx context.Context, opt Options) (Report, error) {
	if opt.Locale == "" {
		opt.Locale = "und"
	}
	if opt.Log == nil {
		opt.Log = io.Discard
	}
	path := filepath.Join(opt.PBDir, "data.db")
	if _, err := os.Stat(path); err != nil {
		return Report{}, fmt.Errorf("pbimport: %w", err)
	}
	src, err := sql.Open("sqlite", "file:"+filepath.ToSlash(path)+"?mode=ro")
	if err != nil {
		return Report{}, err
	}
	defer src.Close()
	// the target must be empty; the placeholder pages of db:seed (updated_by 'seed') do not count,
	// the import replaces them
	for t, where := range map[string]string{"users": "1 = 1", "orders": "1 = 1", "entries": "NOT (kind = 'page' AND updated_by = 'seed')"} {
		var n int
		if err := db.SelectOneInto(ctx, &n, `SELECT COUNT(*) FROM `+t+` WHERE `+where); err != nil {
			return Report{}, err
		}
		if n > 0 {
			return Report{}, fmt.Errorf("pbimport: table %s already has rows; import into an empty database", t)
		}
	}
	im := &importer{src: src, opt: opt, cols: map[string]string{}, ids: map[string]map[string]bool{},
		report: Report{Rows: map[string]int{}, Skipped: map[string]int{}}, byTable: map[string]Table{}}
	for _, t := range Tables {
		im.byTable[t.Name] = t
	}
	rows, err := src.QueryContext(ctx, `SELECT id, name FROM _collections`)
	if err != nil {
		return Report{}, fmt.Errorf("pbimport: not a PocketBase database: %w", err)
	}
	for rows.Next() {
		var id, name string
		if err := rows.Scan(&id, &name); err != nil {
			rows.Close()
			return Report{}, err
		}
		im.cols[name] = id
	}
	rows.Close()
	if err := os.MkdirAll(filepath.Join(opt.DataDir, "media"), 0o755); err != nil {
		return Report{}, err
	}
	err = db.Transaction(ctx, func(ctx context.Context) error {
		if err := im.admins(ctx); err != nil {
			return err
		}
		// the seeded default storefront gives way to the imported ones (no orders exist yet)
		if _, err := db.Exec(ctx, `DELETE FROM storefronts`); err != nil {
			return err
		}
		// so do the seeded placeholder pages (db:seed, updated_by 'seed'): PocketBase has its own
		if _, err := db.Exec(ctx, `DELETE FROM entries WHERE kind = 'page' AND updated_by = 'seed'`); err != nil {
			return err
		}
		for _, t := range Tables {
			var err error
			switch {
			case t.Name == "users":
				err = im.users(ctx)
			case t.Name == "taxonomies":
				err = im.taxonomies(ctx)
			case t.Name == "terms":
				err = im.terms(ctx)
			case t.Name == "entries":
				err = im.entries(ctx)
			case t.Name == "comments":
				err = im.comments(ctx)
			case custom[t.Name]:
				// media, entry_terms and product_details are written by users/entries
			default:
				err = im.generic(ctx, t)
			}
			if err != nil {
				return fmt.Errorf("pbimport: %s: %w", t.Name, err)
			}
			if t.Name != "media" {
				fmt.Fprintf(opt.Log, "%-20s %6d rows (%d skipped)\n", t.Name, im.report.Rows[t.Name], im.report.Skipped[t.Name])
			}
		}
		fmt.Fprintf(opt.Log, "%-20s %6d rows\n", "media", im.report.Files)
		// sellers and offers are also Codex entries of kind seller / offer (codex commerce manifest)
		return sqlstore.SyncKinds(ctx)
	})
	if err != nil {
		return im.report, err
	}
	// the release files (what /dl serves) are not in the database: copy them after it committed
	n, err := CopyReleaseFiles(opt.FilesFrom, opt.FilesDir, opt.PBDir)
	im.report.Releases = n
	if err != nil {
		return im.report, fmt.Errorf("pbimport: release files: %w", err)
	}
	return im.report, nil
}

// record is one PocketBase row as column -> value.
type record map[string]any

func (im *importer) hasCollection(name string) bool { _, ok := im.cols[name]; return ok }

func (im *importer) records(ctx context.Context, collection string) ([]record, error) {
	if !im.hasCollection(collection) {
		return nil, nil
	}
	rows, err := im.src.QueryContext(ctx, `SELECT * FROM "`+collection+`" ORDER BY rowid`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	names, err := rows.Columns()
	if err != nil {
		return nil, err
	}
	var out []record
	for rows.Next() {
		vals := make([]any, len(names))
		ptrs := make([]any, len(names))
		for i := range vals {
			ptrs[i] = &vals[i]
		}
		if err := rows.Scan(ptrs...); err != nil {
			return nil, err
		}
		r := record{}
		for i, n := range names {
			if b, ok := vals[i].([]byte); ok {
				vals[i] = string(b)
			}
			r[n] = vals[i]
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func (r record) str(k string) string {
	switch v := r[k].(type) {
	case nil:
		return ""
	case string:
		return v
	case float64:
		if v == float64(int64(v)) {
			return fmt.Sprint(int64(v))
		}
		return fmt.Sprint(v)
	default:
		return fmt.Sprint(v)
	}
}

func (r record) int(k string) int64 {
	switch v := r[k].(type) {
	case int64:
		return v
	case float64:
		return int64(v)
	case bool:
		if v {
			return 1
		}
	case string:
		var n int64
		_, _ = fmt.Sscan(v, &n)
		return n
	}
	return 0
}

func (r record) real(k string) float64 {
	switch v := r[k].(type) {
	case int64:
		return float64(v)
	case float64:
		return v
	}
	return 0
}

func (r record) bool(k string) int64 {
	switch v := r[k].(type) {
	case bool:
		if v {
			return 1
		}
	case int64:
		if v != 0 {
			return 1
		}
	case string:
		if v == "1" || v == "true" {
			return 1
		}
	}
	return 0
}

// time converts a PocketBase datetime to a stamp; nil when empty.
func (r record) time(k string) any {
	t := codexmap.ParseTime(r.str(k))
	if t.IsZero() {
		return nil
	}
	return codexmap.FormatTime(t)
}

// json keeps the JSON text; nil for empty or null.
func (r record) json(k string) any {
	s := strings.TrimSpace(r.str(k))
	if s == "" || s == "null" {
		return nil
	}
	return s
}

// list reads a multi-value field (a JSON array or a single value).
func (r record) list(k string) []string {
	s := strings.TrimSpace(r.str(k))
	if s == "" {
		return nil
	}
	var out []string
	if strings.HasPrefix(s, "[") {
		_ = json.Unmarshal([]byte(s), &out)
		return slices.DeleteFunc(out, func(v string) bool { return v == "" })
	}
	return []string{s}
}

func (im *importer) seen(table, id string) {
	if im.ids[table] == nil {
		im.ids[table] = map[string]bool{}
	}
	im.ids[table][id] = true
}

func (im *importer) exists(table, id string) bool { return im.ids[table][id] }

func (im *importer) skip(table, id, why string) {
	im.report.Skipped[table]++
	fmt.Fprintf(im.opt.Log, "skip %s %s: %s\n", table, id, why)
}

func (im *importer) insert(ctx context.Context, table string, v db.Values) error {
	if err := db.Table(table).Insert(ctx, v); err != nil {
		return fmt.Errorf("%s %v: %w", table, v["id"], err)
	}
	im.seen(table, fmt.Sprint(v["id"]))
	im.report.Rows[table]++
	return nil
}

// ref resolves a relation value: the id when the target row was imported, else nil (and ok=false
// when the column is required).
func (im *importer) ref(target, id string) (any, bool) {
	if id == "" {
		return nil, false
	}
	if !im.exists(target, id) {
		return nil, false
	}
	return id, true
}

// generic copies a one-to-one collection with the mapping's renames and conversions.
func (im *importer) generic(ctx context.Context, t Table) error {
	recs, err := im.records(ctx, t.Source)
	if err != nil {
		return err
	}
rows:
	for _, r := range recs {
		id := r.str("id")
		v := db.Values{"id": id}
		for _, c := range t.Columns {
			if c.Source == "" {
				continue
			}
			switch c.Kind {
			case "text":
				v[c.Name] = r.str(c.Source)
			case "ntext":
				if s := r.str(c.Source); s != "" {
					v[c.Name] = s
				} else {
					v[c.Name] = nil
				}
			case "int":
				v[c.Name] = r.int(c.Source)
			case "bool":
				v[c.Name] = r.bool(c.Source)
			case "real":
				v[c.Name] = r.real(c.Source)
			case "json":
				v[c.Name] = r.json(c.Source)
			case "time":
				v[c.Name] = r.time(c.Source)
			case "ref":
				val, ok := im.ref(c.Target, r.str(c.Source))
				if !ok && c.Required {
					im.skip(t.Name, id, fmt.Sprintf("%s %q not found in %s", c.Source, r.str(c.Source), c.Target))
					continue rows
				}
				v[c.Name] = val
			case "media":
				m, err := im.file(ctx, t.Source, id, c.Source, r.str(c.Source))
				if err != nil {
					return err
				}
				v[c.Name] = m
			}
		}
		if err := im.insert(ctx, t.Name, v); err != nil {
			return err
		}
	}
	return nil
}

// file copies one PocketBase file into the media folder and returns its media id (nil when the
// field is empty or the file is missing on disk).
func (im *importer) file(ctx context.Context, collection, recordID, field, name string) (any, error) {
	if name == "" {
		return nil, nil
	}
	src := filepath.Join(im.opt.PBDir, "storage", im.cols[collection], recordID, name)
	info, err := os.Stat(src)
	if err != nil {
		fmt.Fprintf(im.opt.Log, "missing file %s/%s/%s\n", collection, recordID, name)
		return nil, nil
	}
	flat := mediaName(recordID, name)
	if err := copyFile(src, filepath.Join(im.opt.DataDir, "media", flat)); err != nil {
		return nil, err
	}
	id := recordID + "-" + field
	if im.exists("media", id) {
		id = flat
	}
	err = im.insert(ctx, "media", db.Values{
		"id": id, "path": flat, "original_name": name, "mime": mimeOf(name), "size": info.Size(), "alt": "",
		"owner_type": collection, "owner_id": recordID, "field": field, "created_at": codexmap.Now(), "updated_at": codexmap.Now(),
	})
	if err != nil {
		return nil, err
	}
	im.report.Files++
	return id, nil
}

// mediaName is the flat file name under media/ (letters, digits, dots and dashes, under 64
// characters: the rule of /media/{file}).
func mediaName(recordID, name string) string {
	var b strings.Builder
	for _, c := range recordID + "-" + name {
		if c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '.' || c == '-' {
			b.WriteRune(c)
		} else {
			b.WriteByte('-')
		}
	}
	s := b.String()
	if len(s) > 63 {
		ext := filepath.Ext(s)
		if len(ext) > 10 {
			ext = ""
		}
		s = s[:63-len(ext)] + ext
	}
	return s
}

func mimeOf(name string) string {
	switch strings.ToLower(filepath.Ext(name)) {
	case ".png":
		return "image/png"
	case ".jpg", ".jpeg":
		return "image/jpeg"
	case ".webp":
		return "image/webp"
	case ".gif":
		return "image/gif"
	case ".svg":
		return "image/svg+xml"
	}
	return "application/octet-stream"
}

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.Create(dst)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}

// CopyReleaseFiles copies the release files of the PocketBase market into the folder the new
// deployment serves them from. from defaults to pbDir/files; nothing is copied when to is empty
// (S3 storage) or both are the same folder. Existing files of the same size are kept.
func CopyReleaseFiles(from, to, pbDir string) (int, error) {
	if from == "" {
		from = filepath.Join(pbDir, "files")
	}
	if to == "" {
		return 0, nil
	}
	if a, err := filepath.Abs(from); err == nil {
		if b, err := filepath.Abs(to); err == nil && a == b {
			return 0, nil
		}
	}
	if st, err := os.Stat(from); err != nil || !st.IsDir() {
		return 0, nil
	}
	n := 0
	err := filepath.WalkDir(from, func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		rel, err := filepath.Rel(from, path)
		if err != nil {
			return err
		}
		dst := filepath.Join(to, rel)
		if a, err := os.Stat(path); err == nil {
			if b, err := os.Stat(dst); err == nil && a.Size() == b.Size() {
				return nil
			}
		}
		if err := os.MkdirAll(filepath.Dir(dst), 0o750); err != nil {
			return err
		}
		n++
		return copyFile(path, dst)
	})
	return n, err
}
