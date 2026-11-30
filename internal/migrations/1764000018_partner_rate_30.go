package migrations

import (
	"github.com/pocketbase/pocketbase/core"
	m "github.com/pocketbase/pocketbase/migrations"
)

func init() {
	m.Register(upPartnerRate30, downPartnerRate30)
}

// upPartnerRate30 moves partners still at the old 10% default to the new
// 30% default (ADR-0038: 15% platform + 15% seller). Custom rates (any
// other value) are kept. Idempotent.
func upPartnerRate30(app core.App) error {
	_, err := app.DB().NewQuery("UPDATE partners SET rate_bps = 3000 WHERE rate_bps = 1000").Execute()
	return err
}

// downPartnerRate30 cannot tell a raised default from a rate set to 30%
// by hand, so it changes nothing.
func downPartnerRate30(core.App) error { return nil }
