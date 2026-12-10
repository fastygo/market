// Package sqlitefold makes SQLite's LOWER and UPPER Unicode-aware for every connection the
// modernc.org/sqlite driver opens (Laravel's SQLite driver is built on it), as they are on
// PostgreSQL. SQLite's built-in LOWER folds ASCII only, so `LOWER(title) LIKE ?` missed a capitalised
// Cyrillic title for its lowercase query (PocketBase searched an FTS5 index). The override is an application-defined function of
// the same name, which SQLite prefers to the built-in; it is deterministic, so expression indexes
// stay valid. Import it for its side effect before the first connection opens.
package sqlitefold

import (
	"database/sql/driver"
	"strings"

	"modernc.org/sqlite"
)

func init() {
	sqlite.MustRegisterDeterministicScalarFunction("lower", 1, fold(strings.ToLower))
	sqlite.MustRegisterDeterministicScalarFunction("upper", 1, fold(strings.ToUpper))
}

func fold(f func(string) string) func(*sqlite.FunctionContext, []driver.Value) (driver.Value, error) {
	return func(_ *sqlite.FunctionContext, args []driver.Value) (driver.Value, error) {
		switch v := args[0].(type) {
		case string:
			return f(v), nil
		case []byte:
			return f(string(v)), nil
		case nil:
			return nil, nil
		default:
			return v, nil
		}
	}
}
