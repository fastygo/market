//go:build headless

package seeders

import (
	"context"

	"github.com/fastygo/market/services"
)

// seedFirstAdmin seeds nothing in the headless build: there is no panel to sign in to (a later
// default build of the same database seeds the first admin then).
func seedFirstAdmin(context.Context, *services.Services) error { return nil }
