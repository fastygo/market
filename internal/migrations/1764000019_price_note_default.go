package migrations

import (
	"github.com/pocketbase/dbx"
	"github.com/pocketbase/pocketbase/core"
	m "github.com/pocketbase/pocketbase/migrations"
)

func init() {
	m.Register(upPriceNoteDefault, downPriceNoteDefault)
}

// DefaultPriceNoteRU is the owner-approved note of a "from" price
// (ADR-0037), the Russian text of ui.pricing.default_note.
const DefaultPriceNoteRU = "\u0421\u0442\u043e\u0438\u043c\u043e\u0441\u0442\u044c \u0432\u043d\u0435\u0434\u0440\u0435\u043d\u0438\u044f \u0443\u043a\u0430\u0437\u0430\u043d\u0430 \u00ab\u043e\u0442\u00bb. \u0418\u0442\u043e\u0433\u043e\u0432\u0430\u044f \u0446\u0435\u043d\u0430 \u0437\u0430\u0432\u0438\u0441\u0438\u0442 \u043e\u0442 \u0441\u043e\u0441\u0442\u0430\u0432\u0430 \u0440\u0430\u0431\u043e\u0442, \u0441\u0442\u0435\u043a\u0430 \u0438 \u0442\u0440\u0435\u0431\u043e\u0432\u0430\u043d\u0438\u0439 \u043a \u0441\u0435\u0440\u0432\u0435\u0440\u0443 \u0438 \u0444\u0438\u043a\u0441\u0438\u0440\u0443\u0435\u0442\u0441\u044f \u0432 \u0434\u043e\u0433\u043e\u0432\u043e\u0440\u0435 \u043f\u043e\u0441\u043b\u0435 \u0441\u043e\u0433\u043b\u0430\u0441\u043e\u0432\u0430\u043d\u0438\u044f \u0422\u0417."

// upPriceNoteDefault writes the default note into items that show a
// "from" price and have no note yet. Idempotent.
func upPriceNoteDefault(app core.App) error {
	_, err := app.DB().NewQuery("UPDATE products SET price_note = {:n} WHERE price_from = TRUE AND COALESCE(price_note, '') = ''").
		Bind(dbx.Params{"n": DefaultPriceNoteRU}).Execute()
	return err
}

// downPriceNoteDefault clears only the notes that still equal the default.
func downPriceNoteDefault(app core.App) error {
	_, err := app.DB().NewQuery("UPDATE products SET price_note = '' WHERE price_note = {:n}").
		Bind(dbx.Params{"n": DefaultPriceNoteRU}).Execute()
	return err
}
