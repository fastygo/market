package sqlstore

import (
	"strings"
	"unicode/utf8"

	"github.com/fastygo/market/internal/authoring"
)

func validPricing(p *authoring.Pricing) error {
	p.Note = strings.TrimSpace(p.Note)
	if utf8.RuneCountInString(p.Note) > authoring.MaxPriceNote || strings.ContainsAny(p.Note, "\r\n") {
		return authoring.ErrInvalid
	}
	return nil
}

func applyPricing(r *rec, p authoring.Pricing) {
	r.Set("affiliate_enabled", p.Affiliate)
	r.Set("price_from", p.From)
	r.Set("price_note", p.Note)
}
