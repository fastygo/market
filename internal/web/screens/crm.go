package screens

import (
	"github.com/a-h/templ"
	"github.com/fastygo/market/internal/crm"

	"github.com/fastygo/market/ui/design"
)

// SalesPath is the sales CRM root (market-crm, ADR-0039).
const SalesPath = "/editor/sales"

// FormatMinor writes minor units like the rest of the market.
func FormatMinor(minor int64, currency string) string { return formatMinor(minor, currency) }

func crmTabs(tabs []crm.Tab) []design.TabItem {
	out := make([]design.TabItem, len(tabs))
	for i, t := range tabs {
		out[i] = design.TabItem{ID: t.ID, Label: t.Label, Href: t.Href}
	}
	return out
}

func crmRows(head []string, rows [][]crm.Cell) []Row {
	out := make([]Row, 0, len(rows))
	for _, cells := range rows {
		if len(cells) == 0 {
			continue
		}
		r := Row{Title: cells[0].Text, Href: cells[0].Href}
		for j, c := range cells[1:] {
			if c.Href != "" || c.Text == "" {
				continue
			}
			if c.Tone != "" && r.Badge == "" {
				r.Badge, r.Tone = c.Text, c.Tone
				continue
			}
			label := ""
			if j+1 < len(head) {
				label = head[j+1] + ": "
			}
			r.Lines = append(r.Lines, label+c.Text)
		}
		out = append(out, r)
	}
	return out
}

func crmLinks(cells []crm.Cell) templ.Component {
	var linked []crm.Cell
	for j, c := range cells {
		if j > 0 && c.Href != "" {
			linked = append(linked, c)
		}
	}
	if len(linked) == 0 {
		return nil
	}
	return crmCellLinks(linked)
}
