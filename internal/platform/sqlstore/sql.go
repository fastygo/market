package sqlstore

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"regexp"
	"strconv"
	"strings"
	"time"

	"go.laravel.com/db"

	"github.com/fastygo/market/internal/codexmap"
	"github.com/fastygo/market/internal/platform/tx"
)

// This file is the small SQL toolkit of the adapter (ADR-0040): named parameters ({:name}, as the
// PocketBase adapter wrote them) bound to portable ? placeholders, conditional updates that fail
// with ErrConflict, inserts that fill id and stamps, and the write transaction helper of ADR-0007.

// P are the named parameters of a query.
type P map[string]any

var paramRe = regexp.MustCompile(`\{:(\w+)\}`)

// bind turns {:name} into ? and returns the arguments in order. Booleans become 0/1 (the BIGINT
// flags of the schema), times become stamps.
func bind(q string, p P) (string, []any) {
	var args []any
	out := paramRe.ReplaceAllStringFunc(q, func(m string) string {
		name := m[2 : len(m)-1]
		v, ok := p[name]
		if !ok {
			panic("sqlstore: missing parameter " + name)
		}
		args = append(args, arg(v))
		return "?"
	})
	return out, args
}

func arg(v any) any {
	switch x := v.(type) {
	case bool:
		if x {
			return int64(1)
		}
		return int64(0)
	case time.Time:
		if x.IsZero() {
			return nil
		}
		return stamp(x)
	case json.RawMessage:
		if len(x) == 0 {
			return nil
		}
		return string(x)
	case []byte, string, nil:
		return v
	}
	switch reflect.ValueOf(v).Kind() {
	case reflect.Map, reflect.Slice, reflect.Struct, reflect.Array:
		b, _ := json.Marshal(v)
		return string(b)
	}
	return v
}

// stamp formats t as the schema's timestamp text.
func stamp(t time.Time) string { return t.UTC().Format(codexmap.Stamp) }

// rawBind is bind for the raw database/sql calls of a connection (QueryContext, QueryRowContext),
// which do not rewrite ? placeholders: PostgreSQL gets $1, $2, ...
func rawBind(conn *db.DB, q string, p P) (string, []any) {
	s, a := bind(q, p)
	if conn.Dialect() != db.Postgres || !strings.Contains(s, "?") {
		return s, a
	}
	var out strings.Builder
	n := 0
	var quote byte
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case quote != 0:
			if c == quote {
				quote = 0
			}
		case c == '\'' || c == '"' || c == '`':
			quote = c
		case c == '?':
			n++
			out.WriteString("$" + strconv.Itoa(n))
			continue
		}
		out.WriteByte(c)
	}
	return out.String(), a
}

// one scans the first row into dst; no row is an error that matches sql.ErrNoRows.
func one(ctx context.Context, dst any, q string, p P) error {
	s, a := bind(q, p)
	return db.SelectOneInto(ctx, dst, s, a...)
}

// all scans every row into dst (a pointer to a slice).
func all(ctx context.Context, dst any, q string, p P) error {
	s, a := bind(q, p)
	return db.SelectInto(ctx, dst, s, a...)
}

// count runs a COUNT(*) query.
func count(ctx context.Context, q string, p P) (int, error) {
	var n int
	err := one(ctx, &n, q, p)
	return n, err
}

// execN runs a statement and returns the affected rows.
func execN(ctx context.Context, q string, p P) (int64, error) {
	s, a := bind(q, p)
	res, err := db.Exec(ctx, s, a...)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// ErrConflict is returned by conditional updates that matched no row (a lost race or a stale
// version); callers treat it as a no-op.
var ErrConflict = errors.New("sqlstore: conditional update matched no row")

// exec runs a conditional update and fails with ErrConflict when no row matched.
func exec(ctx context.Context, q string, p P) error {
	n, err := execN(ctx, q, p)
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrConflict
	}
	return nil
}

// insert writes a row: id (a new ULID unless given), created_at and updated_at (now unless given
// or the table has no such column, see noStamps). It returns the id.
func insert(ctx context.Context, table string, v map[string]any) (string, error) {
	row := db.Values{}
	for k, x := range v {
		row[k] = arg(x)
	}
	id, _ := row["id"].(string)
	if id == "" {
		id = NewID()
		row["id"] = id
	}
	now := codexmap.Now()
	if !noCreated[table] {
		if _, ok := row["created_at"]; !ok {
			row["created_at"] = now
		}
	}
	if !noUpdated[table] {
		if _, ok := row["updated_at"]; !ok {
			row["updated_at"] = now
		}
	}
	if err := db.Table(table).Insert(ctx, row); err != nil {
		return "", fmt.Errorf("%s: %w", table, err)
	}
	return id, nil
}

// tables without stamps (append-only rows carry created_at only).
var (
	noCreated = map[string]bool{"entry_terms": true}
	noUpdated = map[string]bool{"entry_terms": true, "ledger_entries": true}
)

// TxStats is called after every write transaction with its name, the time it took, the attempts
// and the error (metrics).
var TxStats = func(name string, took time.Duration, attempts int, err error) {}

// runTx runs fn in one short write transaction (ADR-0007 rule zero): the context is flagged as
// "in tx" so network adapters refuse to run, and the process-wide counter of open write
// transactions is kept. A nested call reuses the outer transaction.
func runTx(ctx context.Context, name string, fn func(ctx context.Context) error) error {
	if tx.InTx(ctx) && db.InTransaction(ctx) {
		return fn(ctx)
	}
	start := time.Now()
	attempts := 0
	err := db.TransactionWithAttempts(ctx, 3, func(ctx context.Context) error {
		attempts++
		tx.Enter()
		defer tx.Leave()
		return fn(tx.Mark(ctx))
	})
	TxStats(name, time.Since(start), attempts, err)
	return err
}

// placeholders builds "{:k0},{:k1},..." for ids and adds them to p.
func placeholders(p P, prefix string, ids []string) string {
	ph := make([]string, len(ids))
	for i, id := range ids {
		k := fmt.Sprintf("%s%d", prefix, i)
		p[k], ph[i] = id, "{:"+k+"}"
	}
	return strings.Join(ph, ",")
}

func ms(t time.Time) int64 { return t.UnixMilli() }

func truncate(s string, n int) string {
	if len(s) > n {
		return s[:n]
	}
	return s
}

func isNotFound(err error) bool { return db.IsNotFound(err) }

// record is a row written by newRecord; Id is its id.
type record struct{ Id string }

// newRecord inserts a row given with PocketBase collection and field names (the ported adapter
// code keeps them); pbTables and pbFields rename them to the market table and columns. Empty
// times become NULL, booleans 0/1, JSON values text.
func newRecord(ctx context.Context, collection string, data map[string]any) (*record, error) {
	table := collection
	if t, ok := pbTables[collection]; ok {
		table = t
	}
	ren, kinds := pbFields[table], colKinds[table]
	row := map[string]any{}
	for k, v := range data {
		col := k
		if c, ok := ren[k]; ok {
			col = c
		}
		switch kinds[col] {
		case "time", "ref", "media", "ntext", "json":
			if s, ok := v.(string); ok && s == "" {
				v = nil
			}
		}
		row[col] = v
	}
	id, err := insert(ctx, table, row)
	if err != nil {
		return nil, err
	}
	return &record{Id: id}, nil
}
