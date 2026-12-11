//go:build !headless

package bootstrap

import (
	"context"
	"log/slog"

	"go.laravel.com/routing"

	"github.com/fastygo/market/internal/admin"
	"github.com/fastygo/market/internal/marketadmin"
	"github.com/fastygo/market/internal/platform/sqlstore"
	"github.com/fastygo/market/services"
)

// panelRoutes registers the admin panel (the headless build tag leaves it out).
func panelRoutes(route *routing.Router, s *services.Services) {
	admin.Routes(route, &admin.Handlers{
		Panel:    marketadmin.NewPanel(s.SiteName),
		Settings: admin.Settings{Driver: s.AdminAuth, Production: s.Production, DataDir: s.DataDir},
	})
}

// panelHooks connects the panel to the market: sellers and offers saved in the panel get their
// Codex entries row at once (kind seller / offer).
func panelHooks() {
	admin.Revise = func(ctx context.Context, table string, ids []string, op string) {
		if err := sqlstore.SyncKindsOnSave(ctx, table, ids, op); err != nil {
			slog.Warn("sync kinds on save", "table", table, "err", err)
		}
	}
}
