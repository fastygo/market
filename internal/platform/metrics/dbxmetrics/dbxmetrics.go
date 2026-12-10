// Package dbxmetrics hooks the statement timers of the metrics package into the dbx pools of
// PocketBase (cmd/market); the Laravel Go binary does not link it.
package dbxmetrics

import (
	"context"
	"database/sql"
	"time"

	"github.com/pocketbase/dbx"

	"github.com/fastygo/market/internal/platform/metrics"
)

// InstrumentDB hooks the statement timers into PocketBase's two pools
// ("concurrent" readers, "nonconcurrent" = the single writer connection)
// and exports database/sql pool stats: for the writer pool,
// go_sql_wait_duration_seconds_total is the time spent queueing for the
// one write connection. Existing log funcs (dev mode) are kept.
func InstrumentDB(m *metrics.Metrics, pools map[string]*dbx.DB) {
	stats := map[string]*sql.DB{}
	for name, db := range pools {
		if db == nil {
			continue
		}
		name := name
		prevQ, prevE := db.QueryLogFunc, db.ExecLogFunc
		db.QueryLogFunc = func(ctx context.Context, t time.Duration, s string, rows *sql.Rows, err error) {
			m.Stmt(ctx, name, "query", t, err)
			if prevQ != nil {
				prevQ(ctx, t, s, rows, err)
			}
		}
		db.ExecLogFunc = func(ctx context.Context, t time.Duration, s string, res sql.Result, err error) {
			m.Stmt(ctx, name, "exec", t, err)
			if prevE != nil {
				prevE(ctx, t, s, res, err)
			}
		}
		stats[name] = db.DB()
	}
	m.RegisterDBStats(stats)
}
