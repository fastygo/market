package pb_test

import (
	"context"
	"errors"
	"github.com/fastygo/market/internal/authoring"
	"strings"
	"testing"
	"time"

	"github.com/pocketbase/dbx"

	"github.com/fastygo/market/internal/freeze"
	"github.com/fastygo/market/internal/ordering"
	"github.com/fastygo/market/internal/payments"
	"github.com/fastygo/market/internal/platform/pb"
)

func freezeRig(t *testing.T) (*rig, *pb.Freezes, string) {
	t.Helper()
	r := newRig(t)
	fz := &pb.Freezes{App: r.app, Now: r.clock.Now}
	r.svc.Freezes = fz
	prod, _ := r.app.FindFirstRecordByData("products", "slug", "aurora-theme")
	prod.Set("sale_mode", "freeze_only")
	if err := r.app.Save(prod); err != nil {
		t.Fatal(err)
	}
	return r, fz, prod.Id
}

func TestFreezeRequestConfirmAndCheckout(t *testing.T) {
	r, fz, prodID := freezeRig(t)
	ctx := context.Background()
	if _, err := r.svc.Checkout(ctx, r.req("k0")); !errors.Is(err, ordering.ErrNotOnSale) {
		t.Fatalf("freeze_only checkout: %v", err)
	}
	if _, err := fz.Request(ctx, freeze.Request{Email: "not-an-email", ProductSlug: "aurora-theme"}); !errors.Is(err, freeze.ErrBadRequest) {
		t.Fatal(err)
	}
	first, err := fz.Request(ctx, freeze.Request{Email: "Buyer@Example.com", ProductSlug: "aurora-theme", Marketing: true})
	if err != nil || first.Kind != freeze.OutcomeConfirm || first.Token == "" || first.Item.Price.Minor != 290000 {
		t.Fatalf("request: %+v %v", first, err)
	}
	// a second request replaces the pending one; the old link stops working
	out, err := fz.Request(ctx, freeze.Request{Email: "buyer@example.com", ProductSlug: "aurora-theme"})
	if err != nil || out.Kind != freeze.OutcomeConfirm {
		t.Fatal(out, err)
	}
	if _, err := fz.Confirm(ctx, first.Token); !errors.Is(err, freeze.ErrNotFound) {
		t.Fatalf("replaced token: %v", err)
	}
	if r.n(t, "SELECT COUNT(*) FROM price_freezes WHERE token_hash = '"+freeze.HashToken(out.Token)+"'") != 1 {
		t.Fatal("token is stored hashed")
	}
	got, err := fz.Confirm(ctx, out.Token)
	if err != nil || got.Status != freeze.Active || len(got.Items) != 1 {
		t.Fatalf("confirm: %+v %v", got, err)
	}
	if _, err := fz.Confirm(ctx, out.Token); !errors.Is(err, freeze.ErrNotFound) {
		t.Fatalf("token reuse: %v", err)
	}
	again, err := fz.Request(ctx, freeze.Request{Email: "buyer@example.com", ProductSlug: "aurora-theme"})
	if err != nil || again.Kind != freeze.OutcomeHasActive || again.Token != "" {
		t.Fatalf("has active: %+v %v", again, err)
	}

	// the regular price comes into force; the freeze keeps the intro price
	if _, err := r.app.DB().NewQuery("UPDATE offers SET regular_price_minor = 390000 WHERE product = {:p}").Bind(dbx.Params{"p": prodID}).Execute(); err != nil {
		t.Fatal(err)
	}
	if _, err := r.app.DB().NewQuery("UPDATE products SET intro_until = '2026-01-01 00:00:00.000Z' WHERE id = {:p}").Bind(dbx.Params{"p": prodID}).Execute(); err != nil {
		t.Fatal(err)
	}
	if n, err := fz.PromoteRegularPrices(ctx); err != nil || n != 1 {
		t.Fatal(n, err)
	}
	if n, _ := fz.PromoteRegularPrices(ctx); n != 0 {
		t.Fatal("promote is idempotent")
	}
	queued, err := fz.SetSaleMode(ctx, prodID, freeze.ModeOnSale)
	if err != nil || queued != 1 || r.n(t, "SELECT COUNT(*) FROM outbox WHERE topic = 'email.freeze_on_sale'") != 1 {
		t.Fatal(queued, err)
	}
	if q, _ := fz.SetSaleMode(ctx, prodID, freeze.ModeOnSale); q != 0 {
		t.Fatal("same mode queues nothing")
	}
	email, item, done, err := fz.OnSaleMail(ctx, got.ID, prodID)
	if err != nil || done || email != "buyer@example.com" || item.Price.Minor != 290000 {
		t.Fatal(email, item, done, err)
	}

	v := r.checkout(t, "k1")
	if v.Total.Minor != 290000 {
		t.Fatalf("frozen price not used: %d", v.Total.Minor)
	}
	ppid := r.ppid(t, v.OrderID)
	r.gw.SetState(ppid, payments.StateSucceeded)
	if _, err := r.svc.Apply(ctx, "fake", ppid); err != nil {
		t.Fatal(err)
	}
	if st := r.str(t, "SELECT status FROM price_freezes WHERE id = '"+got.ID+"'"); st != freeze.Used {
		t.Fatalf("freeze after purchase: %s", st)
	}
	if _, _, done, _ := fz.OnSaleMail(ctx, got.ID, prodID); !done {
		t.Fatal("a used freeze gets no on-sale mail")
	}
	// without an active freeze the regular price applies
	v2 := r.checkout(t, "k2")
	if v2.Total.Minor != 390000 {
		t.Fatalf("regular price: %d", v2.Total.Minor)
	}
}

func TestFreezeExpiryCleanupAndEditor(t *testing.T) {
	r, fz, _ := freezeRig(t)
	ctx := context.Background()
	out, err := fz.Request(ctx, freeze.Request{Email: "late@example.com", ProductSlug: "aurora-theme"})
	if err != nil {
		t.Fatal(err)
	}
	list, _ := fz.List(ctx, freeze.Pending, 10)
	if len(list) != 1 {
		t.Fatal(list)
	}
	if err := fz.Decide(ctx, list[0].ID, freeze.ActExtend, "editor", ""); err != nil {
		t.Fatal(err)
	}
	r.clock.Add(47 * time.Hour)
	if n, _ := fz.Cleanup(ctx); n != 0 {
		t.Fatal("extended link is still valid")
	}
	r.clock.Add(2 * time.Hour)
	if _, err := fz.Confirm(ctx, out.Token); !errors.Is(err, freeze.ErrExpired) {
		t.Fatalf("expired: %v", err)
	}
	if n, err := fz.Cleanup(ctx); err != nil || n != 1 || r.n(t, "SELECT COUNT(*) FROM price_freeze_items") != 0 {
		t.Fatal(n, err)
	}

	out, _ = fz.Request(ctx, freeze.Request{Email: "late@example.com", ProductSlug: "aurora-theme"})
	got, err := fz.Confirm(ctx, out.Token)
	if err != nil {
		t.Fatal(err)
	}
	if err := fz.Decide(ctx, got.ID, freeze.ActExtend, "editor", ""); !errors.Is(err, freeze.ErrBadAction) {
		t.Fatal(err)
	}
	if err := fz.Decide(ctx, got.ID, freeze.ActCancel, "editor", "asked by the buyer"); err != nil {
		t.Fatal(err)
	}
	if lines, _ := fz.ActiveLines(ctx, "late@example.com"); len(lines) != 0 {
		t.Fatal("canceled freeze still active")
	}
	if err := fz.Decide(ctx, got.ID, freeze.ActRestore, "editor", ""); err != nil {
		t.Fatal(err)
	}
	if lines, _ := fz.ActiveLines(ctx, "late@example.com"); len(lines) != 1 {
		t.Fatal("restored freeze not active")
	}
	if _, err := fz.SetSaleMode(ctx, got.Items[0].ProductID, "bogus"); !errors.Is(err, freeze.ErrBadRequest) {
		t.Fatal(err)
	}
	if err := fz.Decide(ctx, "nope", freeze.ActCancel, "editor", ""); !errors.Is(err, freeze.ErrNotFound) {
		t.Fatal(err)
	}
}

func TestSellerSaleModeNeedsMembership(t *testing.T) {
	r, _, prodID := freezeRig(t)
	a := &pb.Authoring{App: r.app}
	if _, err := a.SetSaleMode(context.Background(), r.buyer, prodID, freeze.ModeOnSale); err == nil {
		t.Fatal("a non-member switched the sale mode")
	}
	if st := r.str(t, "SELECT sale_mode FROM products WHERE id = '"+prodID+"'"); st != freeze.ModeFreezeOnly {
		t.Fatalf("mode changed: %s", st)
	}
}

// A free item has no price to freeze: the request is refused and the
// product page shows no freeze card (catalog.Product.FreezeOnly).
func TestFreezeRefusesFreeItems(t *testing.T) {
	r, fz, prodID := freezeRig(t)
	if _, err := r.app.DB().NewQuery("UPDATE offers SET price_minor = 0 WHERE product = {:p}").Bind(dbx.Params{"p": prodID}).Execute(); err != nil {
		t.Fatal(err)
	}
	if _, err := fz.Request(context.Background(), freeze.Request{Email: "free@example.com", ProductSlug: "aurora-theme"}); !errors.Is(err, freeze.ErrNotFrozen) {
		t.Fatalf("free item freeze: %v", err)
	}
	p, err := (&pb.Catalog{App: r.app}).Product(context.Background(), "RUB", "aurora-theme")
	if err != nil || p.OnSale || p.FreezeOnly() {
		t.Fatalf("free item: %v on_sale=%v freeze_only=%v price=%d", err, p.OnSale, p.FreezeOnly(), p.Price.Minor)
	}
}

// Price flags (ADR-0037, ADR-0038): a flagship item without the partner
// program and with a "from" price and a note.
func TestItemPricingFlags(t *testing.T) {
	r, fz, prodID := freezeRig(t)
	ctx := context.Background()
	cat := &pb.Catalog{App: r.app}
	p, _ := cat.Product(ctx, "RUB", "aurora-theme")
	if !p.Affiliate || p.PriceFrom || p.PriceNote != "" {
		t.Fatalf("defaults %+v", p)
	}
	if err := fz.SetPricing(ctx, prodID, authoring.Pricing{From: true, Note: "  <b>Setup</b> included  "}); err != nil {
		t.Fatal(err)
	}
	p, _ = cat.Product(ctx, "RUB", "aurora-theme")
	if p.Affiliate || !p.PriceFrom || p.PriceNote != "<b>Setup</b> included" {
		t.Fatalf("flags %+v", p)
	}
	offer, _ := r.app.FindFirstRecordByFilter("offers", "product = {:p} && license_type = 'regular'", dbx.Params{"p": prodID})
	offers, err := (&pb.Orders{App: r.app}).Offers(ctx, []string{offer.Id})
	if err != nil || len(offers) != 1 || offers[0].Affiliate {
		t.Fatalf("offer affiliate: %v %+v", err, offers)
	}
	if ordering.AffiliateReferral(offers, map[string]any{"partner": "x"}) != nil {
		t.Fatal("flagship order keeps the partner")
	}
	if err := fz.SetPricing(ctx, prodID, authoring.Pricing{Note: strings.Repeat("a", 201)}); !errors.Is(err, freeze.ErrBadRequest) {
		t.Fatalf("long note: %v", err)
	}
	out, err := fz.Request(ctx, freeze.Request{Email: "from@example.com", ProductSlug: "aurora-theme"})
	if err != nil || !out.Item.From {
		t.Fatalf("freeze of a from price: %v %+v", err, out.Item)
	}
}
