// Package crm is the sales view and customer card of the market (ADR-0001, ADR-0039), vendored
// from github.com/fastygo/market-crm v0.1.3 (Apache-2.0, see LICENSE) without its PocketBase
// store, journal and migration: the host passes a Reader and everything else in Config.
package crm

import (
	"context"
	"net/http"
	"time"
)

// Viewer is the signed-in user of a request.
type Viewer struct {
	Email string
	Roles []string
	Super bool // PocketBase superuser: always allowed
}

// Config configures the module.
type Config struct {
	// Path is the section root, e.g. "/editor/sales".
	Path string
	// Roles may open the section (any of them); superusers always can.
	Roles []string
	// Viewer reads the signed-in user of a request; false: a guest.
	Viewer func(r *http.Request) (Viewer, bool)
	// T translates a dictionary key ("crm.*"); nil returns the key.
	T func(ctx context.Context, key string) string
	// UI renders the screens with the host components.
	UI UI
	// Money formats minor units; nil: "12.34 RUB". Zone shows times; nil: UTC.
	Money func(minor int64, currency string) string
	Zone  *time.Location
	// Log reports read errors; Now is the clock (CSV file name).
	Log func(ctx context.Context, err error)
	Now func() time.Time
}

// Allowed reports whether a viewer may open the section.
func (c Config) Allowed(v Viewer) bool {
	if v.Super {
		return true
	}
	for _, have := range v.Roles {
		for _, want := range c.Roles {
			if have == want {
				return true
			}
		}
	}
	return false
}
