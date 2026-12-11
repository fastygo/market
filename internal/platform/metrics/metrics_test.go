package metrics_test

import (
	"database/sql"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	_ "modernc.org/sqlite"

	"github.com/fastygo/market/internal/platform/metrics"
)

func TestCheckLoopback(t *testing.T) {
	for addr, ok := range map[string]bool{
		"127.0.0.1:9091": true, "[::1]:9091": true, "localhost:9091": true,
		"0.0.0.0:9091": false, ":9091": false, "10.0.0.5:9091": false, "example.com:9091": false, "9091": false,
	} {
		if err := metrics.CheckLoopback(addr); (err == nil) != ok {
			t.Errorf("CheckLoopback(%q) err=%v, want ok=%v", addr, err, ok)
		}
	}
	if _, err := metrics.New().Listen("0.0.0.0:0"); err == nil {
		t.Fatal("Listen on a public address must fail")
	}
}

func TestDBAndTxMetrics(t *testing.T) {
	pool, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	m := metrics.New()
	m.RegisterDBStats(map[string]*sql.DB{"nonconcurrent": pool})
	r, done := m.Start(httptest.NewRequest("GET", "/", nil))
	for i := 0; i < 3; i++ {
		m.Stmt(r.Context(), "concurrent", "query", 50*time.Microsecond, nil)
	}
	if got := metrics.QueryCount(r.Context()); got != 3 {
		t.Fatalf("QueryCount = %d, want 3", got)
	}
	done("GET /{$}", 200)
	m.Render("GET /{$}", time.Millisecond)
	m.Tx("test_ok", time.Millisecond, 1, nil)
	m.TxLockWait("test_ok", time.Microsecond)
	m.Tx("test_fail", time.Millisecond, 1, errors.New("x"))

	srv := httptest.NewServer(m.Handler())
	defer srv.Close()
	res, err := http.Get(srv.URL + "/metrics")
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(res.Body)
	res.Body.Close()
	for _, want := range []string{
		`market_http_request_duration_seconds_count{code="2xx",route="GET /{$}"} 1`,
		`market_http_request_db_queries_sum{route="GET /{$}"} 3`,
		`market_ssr_render_seconds_count{route="GET /{$}"} 1`,
		`market_db_statement_seconds_count{kind="query",pool="concurrent"}`,
		`market_tx_duration_seconds_count{name="test_ok"} 1`,
		`market_tx_lock_wait_seconds_count{name="test_ok"} 1`,
		`market_tx_errors_total{name="test_fail",reason="other"} 1`,
		`go_sql_wait_duration_seconds_total{db_name="nonconcurrent"}`,
		`go_sched_goroutines_goroutines`,
		`go_gc_gomemlimit_bytes`,
		`process_resident_memory_bytes`,
	} {
		if !strings.Contains(string(body), want) {
			t.Errorf("metrics output lacks %s", want)
		}
	}
	res, err = http.Get(srv.URL + "/debug/pprof/goroutine?debug=1")
	if err != nil || res.StatusCode != 200 {
		t.Fatalf("pprof: %v %v", err, res)
	}
	res.Body.Close()
}
