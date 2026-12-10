package sqlitefold

import (
	"database/sql"
	"testing"

	_ "modernc.org/sqlite"
)

func TestLowerFoldsUnicode(t *testing.T) {
	conn, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	var lower, upper string
	var null int
	if err := conn.QueryRow(`SELECT LOWER('Тема ÄÖ Theme'), UPPER('ёлка'), LOWER(NULL) IS NULL`).Scan(&lower, &upper, &null); err != nil {
		t.Fatal(err)
	}
	if lower != "тема äö theme" || upper != "ЁЛКА" || null != 1 {
		t.Fatalf("lower %q upper %q null %d", lower, upper, null)
	}
	var n int
	if err := conn.QueryRow(`SELECT COUNT(*) FROM (SELECT 'Нордическая тема' AS title) x WHERE LOWER(title) LIKE ?`, "%нордич%").Scan(&n); err != nil || n != 1 {
		t.Fatalf("search: %d %v", n, err)
	}
	var num int64
	if err := conn.QueryRow(`SELECT LOWER(42)`).Scan(&num); err != nil || num != 42 {
		t.Fatalf("number: %d %v", num, err)
	}
}
