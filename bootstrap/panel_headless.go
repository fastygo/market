//go:build headless

package bootstrap

import (
	"go.laravel.com/routing"

	"github.com/fastygo/market/services"
)

// panelRoutes is empty in a headless build: no /admin routes, views or handlers.
func panelRoutes(*routing.Router, *services.Services) {}

// panelHooks is empty in a headless build.
func panelHooks() {}
