package screens

import (
	"strconv"
	"time"

	"github.com/fastygo/market/internal/freeze"
)

// FreezeView is the price freeze form on the product page (ADR-0037).
type FreezeView struct {
	Enabled     bool
	CSRF, Email string
}

// FreezeNoticeView is a freeze result page: sent, confirm, done or an error.
type FreezeNoticeView struct {
	TitleKey, TextKey string
	Email, Href       string
	Items             []freeze.Item
	Token, CSRF       string // the confirm form
	Done              bool
}

// FreezeQueueView is /editor/freezes.
type FreezeQueueView struct {
	Status  string
	Freezes []freeze.Freeze
	Items   []freeze.SaleItem
	CSRF    string
}

var msk = time.FixedZone("MSK", 3*3600)

// introEnd is the day the regular price starts, in Moscow time.
func introEnd(t time.Time) string {
	if t.IsZero() {
		t = freeze.IntroUntilDefault
	}
	return t.In(msk).Format("2006-01-02")
}

func freezeRows(s Shell, fs []freeze.Freeze) []Row {
	out := make([]Row, 0, len(fs))
	for _, f := range fs {
		row := Row{Title: f.Email, Meta: fmtDate(f.Created), Badge: itemStatus(s, f.Status), Tone: statusTone(f.Status)}
		for _, it := range f.Items {
			row.Lines = append(row.Lines, it.Title+" \u00b7 "+Money(it.Price))
		}
		switch f.Status {
		case freeze.Pending:
			row.Lines = append(row.Lines, tpl(s.T("ui.freeze.link_until"), f.Expires.In(msk).Format("2006-01-02 15:04")))
		case freeze.Active:
			row.Lines = append(row.Lines, tpl(s.T("ui.freeze.confirmed_at"), fmtDate(f.Confirmed)))
		case freeze.Used:
			row.Lines = append(row.Lines, tpl(s.T("ui.freeze.used_at"), fmtDate(f.Used)))
		}
		if f.Marketing {
			row.Lines = append(row.Lines, s.T("ui.freeze.marketing_yes"))
		}
		if f.Note != "" {
			row.Lines = append(row.Lines, f.Note)
		}
		if f.DecidedBy != "" {
			row.Lines = append(row.Lines, tpl(s.T("ui.freeze.decided_by"), f.DecidedBy))
		}
		out = append(out, row)
	}
	return out
}

func freezeActions(f freeze.Freeze) []string {
	switch f.Status {
	case freeze.Pending:
		return []string{freeze.ActExtend, freeze.ActCancel}
	case freeze.Active:
		return []string{freeze.ActCancel}
	case freeze.Canceled:
		return []string{freeze.ActRestore}
	}
	return nil
}

func saleItemRows(s Shell, items []freeze.SaleItem) []Row {
	out := make([]Row, 0, len(items))
	for _, it := range items {
		row := Row{Title: it.Title, Href: ProductHref(it.Slug), Meta: it.Seller + " \u00b7 " + Money(it.Price),
			Badge: modeLabel(s, it.Mode), Tone: pickStr(it.Mode == freeze.ModeOnSale, "success", "warning")}
		row.Lines = append(row.Lines, tpl(s.T("ui.freeze.active_n"), strconv.Itoa(it.Freezes)))
		out = append(out, row)
	}
	return out
}

func otherMode(mode string) string {
	if mode == freeze.ModeOnSale {
		return freeze.ModeFreezeOnly
	}
	return freeze.ModeOnSale
}

func regularInput(v *int64) string {
	if v == nil || *v == 0 {
		return ""
	}
	return minorInput(*v)
}

func modeLabel(s Shell, mode string) string { return s.T("ui.freeze.mode_" + mode) }

// switchLabel names the action that leaves mode.
func switchLabel(s Shell, mode string) string { return s.T("ui.freeze.switch_" + otherMode(mode)) }

func freezeActLabel(s Shell, act string) string { return s.T("ui.freeze.act_" + act) }
