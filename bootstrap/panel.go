//go:build !headless

package bootstrap

import (
	"go.laravel.com/routing"

	"github.com/fastygo/market/internal/admin"
	"github.com/fastygo/market/internal/marketadmin"
	"github.com/fastygo/market/services"
)

// panelRoutes registers the admin panel (the headless build tag leaves it out).
func panelRoutes(route *routing.Router, s *services.Services) {
	admin.Routes(route, &admin.Handlers{
		Panel:    marketadmin.NewPanel(s.SiteName),
		Settings: admin.Settings{Driver: s.AdminAuth, Production: s.Production, DataDir: s.DataDir},
	})
}
