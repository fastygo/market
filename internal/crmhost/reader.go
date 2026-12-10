package crmhost

import (
	"context"

	mcrm "github.com/fastygo/market-crm"
	"github.com/pocketbase/pocketbase/core"

	"github.com/fastygo/market/internal/crm"
)

// Reader is the crm.Reader of cmd/market: the market-crm store over the PocketBase tables,
// converted to the types of the vendored internal/crm module.
type Reader struct{ App core.App }

func (r Reader) store() mcrm.Store { return mcrm.Store{App: r.App} }

// Items implements crm.Reader.
func (r Reader) Items(ctx context.Context) ([]crm.Item, error) {
	in, err := r.store().Items(ctx)
	out := make([]crm.Item, 0, len(in))
	for _, x := range in {
		out = append(out, crm.Item(x))
	}
	return out, err
}

func mails(in []mcrm.Mail) []crm.Mail {
	if in == nil {
		return nil
	}
	out := make([]crm.Mail, 0, len(in))
	for _, m := range in {
		out = append(out, crm.Mail(m))
	}
	return out
}

func sale(s mcrm.Sale) crm.Sale {
	return crm.Sale{OrderID: s.OrderID, Number: s.Number, Email: s.Email, Status: s.Status, Product: s.Product, Title: s.Title,
		License: s.License, Total: s.Total, Currency: s.Currency, Created: s.Created, PaidAt: s.PaidAt, Licensed: s.Licensed,
		Downloads: s.Downloads, LastDownload: s.LastDownload, Marketing: s.Marketing, Mails: mails(s.Mails)}
}

func freezes(in []mcrm.Freeze) []crm.Freeze {
	if in == nil {
		return nil
	}
	out := make([]crm.Freeze, 0, len(in))
	for _, f := range in {
		out = append(out, crm.Freeze(f))
	}
	return out
}

// Sales implements crm.Reader.
func (r Reader) Sales(ctx context.Context, f crm.Filter) ([]crm.Sale, error) {
	in, err := r.store().Sales(ctx, mcrm.Filter(f))
	out := make([]crm.Sale, 0, len(in))
	for _, s := range in {
		out = append(out, sale(s))
	}
	return out, err
}

// Freezes implements crm.Reader.
func (r Reader) Freezes(ctx context.Context, product, email string) ([]crm.Freeze, error) {
	in, err := r.store().Freezes(ctx, product, email)
	return freezes(in), err
}

// Customer implements crm.Reader.
func (r Reader) Customer(ctx context.Context, email string) (crm.Customer, error) {
	in, err := r.store().Customer(ctx, email)
	c := crm.Customer{Email: in.Email, Marketing: in.Marketing, Freezes: freezes(in.Freezes), Mails: mails(in.Mails)}
	for _, s := range in.Sales {
		c.Sales = append(c.Sales, sale(s))
	}
	for _, e := range in.Timeline {
		c.Timeline = append(c.Timeline, crm.Event(e))
	}
	return c, err
}
