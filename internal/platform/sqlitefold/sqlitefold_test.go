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
	if err := conn.QueryRow(`SELECT LOWER(?), UPPER(?), LOWER(NULL) IS NULL`, "\u0422\u0435\u043c\u0430 ÄÖ Theme", "\u0451\u043b\u043a\u0430").Scan(&lower, &upper, &null); err != nil {
		t.Fatal(err)
	}
	if lower != "\u0442\u0435\u043c\u0430 äö theme" || upper != "\u0401\u041b\u041a\u0410" || null != 1 {
		t.Fatalf("lower %q upper %q null %d", lower, upper, null)
	}
	var n int
	if err := conn.QueryRow(`SELECT COUNT(*) FROM (SELECT ? AS title) x WHERE LOWER(title) LIKE ?`, "\u041d\u043e\u0440\u0434\u0438\u0447\u0435\u0441\u043a\u0430\u044f \u0442\u0435\u043c\u0430", "%\u043d\u043e\u0440\u0434\u0438\u0447%").Scan(&n); err != nil || n != 1 {
		t.Fatalf("search: %d %v", n, err)
	}
	var num int64
	if err := conn.QueryRow(`SELECT LOWER(42)`).Scan(&num); err != nil || num != 42 {
		t.Fatalf("number: %d %v", num, err)
	}
}
