package ordering

import (
	"errors"
	"testing"

	"github.com/fastygo/market/internal/payments"
	"github.com/fastygo/market/internal/platform/money"
)

func offer(price int64, model SaleModel, bps int) Offer {
	return Offer{ID: "o", SellerID: "s1", Price: money.Money{Minor: price, Currency: "RUB"}, Active: true, ProductPublished: true, OnSale: true, SaleModel: model, CommissionBPS: bps}
}

var vat22 = TaxResolution{RateBP: 2200, Mode: TaxInclusive, Code: "vat22"}

func TestLineTaxVectors(t *testing.T) {
	cases := []struct {
		line int64
		r    TaxResolution
		want int64
	}{
		{290000, vat22, 52295},
		{10001, TaxResolution{RateBP: 2000, Mode: TaxExclusive}, 2000}, // 2000.2
		{5, TaxResolution{RateBP: 1000, Mode: TaxExclusive}, 1},        // 0.5 half up
		{money.MaxMinor, vat22, 1624249045936900},                      // no overflow
		{1000, TaxResolution{Mode: TaxExempt}, 0},
		{1000, TaxResolution{Mode: TaxNone}, 0},
	}
	for _, c := range cases {
		got, err := LineTax(c.line, c.r)
		if err != nil || got != c.want {
			t.Errorf("LineTax(%d, %+v) = %d %v, want %d", c.line, c.r, got, err, c.want)
		}
	}
	if _, err := LineTax(-1, vat22); !errors.Is(err, ErrAmountRange) {
		t.Error("negative line must fail")
	}
}

func TestPriceAndInvariants(t *testing.T) {
	lines, tot, err := Price("RUB", DisplayInclusive, []Offer{offer(290000, Principal, 0), offer(149000, Principal, 0)}, []TaxResolution{vat22, vat22})
	if err != nil {
		t.Fatal(err)
	}
	if tot.Subtotal != 439000 || tot.Sum != 439000 || tot.Discount != 0 {
		t.Fatalf("totals %+v", tot)
	}
	var tax int64
	for _, l := range lines {
		tax += l.TaxMinor
	}
	if tot.Tax != tax || tot.Tax != 52295+26869 {
		t.Fatalf("tax %d, sum of lines %d", tot.Tax, tax)
	}
	// exclusive adds tax to the total
	_, ex, _ := Price("EUR", DisplayExclusive, []Offer{{Price: money.Money{Minor: 10000, Currency: "EUR"}, Active: true, ProductPublished: true, OnSale: true}}, []TaxResolution{{RateBP: 2000, Mode: TaxExclusive}})
	if ex.Sum != 12000 || ex.Tax != 2000 {
		t.Fatalf("exclusive %+v", ex)
	}
	if _, _, err := Price("EUR", DisplayInclusive, []Offer{offer(1, Principal, 0)}, []TaxResolution{vat22}); !errors.Is(err, ErrCurrencyMismatch) {
		t.Error("currency mismatch")
	}
	o := offer(1, Principal, 0)
	o.Active = false
	if _, _, err := Price("RUB", DisplayInclusive, []Offer{o}, []TaxResolution{vat22}); !errors.Is(err, ErrOfferInactive) {
		t.Error("inactive offer")
	}
	if _, _, err := Price("RUB", DisplayInclusive, nil, nil); !errors.Is(err, ErrEmptyCart) {
		t.Error("empty")
	}
}

func TestPostingRules(t *testing.T) {
	// principal, inclusive VAT
	lines, _, _ := Price("RUB", DisplayInclusive, []Offer{offer(290000, Principal, 0)}, []TaxResolution{vat22})
	es := PostPayment("p1", "RUB", lines, nil)
	if !Balanced(es) || len(es) != 3 {
		t.Fatalf("principal %+v", es)
	}
	want := map[string]int64{AccProviderClearing: 290000, AccPlatformRevenue: -(290000 - 52295), AccTaxPayable: -52295}
	for _, e := range es {
		if want[e.Account] != e.Amount || e.TxnID != "pay:p1:succeeded" {
			t.Errorf("%+v", e)
		}
	}
	// agent: 10001 at 1500 bps -> commission 1500 (1500.15), remainder to the platform
	lines, _, _ = Price("RUB", DisplayInclusive, []Offer{offer(10001, Agent, 1500)}, []TaxResolution{{Mode: TaxNone}})
	if lines[0].Commission != 1500 {
		t.Fatalf("commission %d", lines[0].Commission)
	}
	es = PostPayment("p2", "RUB", lines, func(l Line) int64 { tax, _ := LineTax(l.Commission, vat22); return tax })
	if !Balanced(es) {
		t.Fatalf("agent unbalanced %+v", es)
	}
	got := map[string]int64{}
	for _, e := range es {
		got[e.Account] = e.Amount
		if e.Account == AccSellerPayable && e.Seller != "s1" {
			t.Error("seller_payable needs the seller")
		}
	}
	if got[AccSellerPayable] != -(10001-1500) || got[AccTaxPayable] != -270 || got[AccPlatformRevenue] != -(1500-270) {
		t.Fatalf("agent postings %+v", got)
	}
	// zero exponent currency, free product: clearing row kept, still balanced
	lines, _, _ = Price("JPY", DisplayInclusive, []Offer{{Price: money.Money{Minor: 0, Currency: "JPY"}, Active: true, ProductPublished: true, OnSale: true}}, []TaxResolution{{Mode: TaxNone}})
	es = PostPayment("p3", "JPY", lines, nil)
	if !Balanced(es) || len(es) != 1 {
		t.Fatalf("free %+v", es)
	}
}

func TestTransitions(t *testing.T) {
	ok := []struct{ from, to PaymentStatus }{
		{PaymentCreated, PaymentPending}, {PaymentPending, PaymentSucceeded}, {PaymentCanceled, PaymentSucceeded},
		{PaymentSucceeded, PaymentRefunded}, {PaymentSucceeded, PaymentDisputed}, {PaymentDisputed, PaymentSucceeded},
	}
	for _, c := range ok {
		if ch, err := PaymentTransition(c.from, c.to); err != nil || !ch {
			t.Errorf("%s -> %s: %v", c.from, c.to, err)
		}
	}
	if ch, err := PaymentTransition(PaymentSucceeded, PaymentSucceeded); err != nil || ch {
		t.Error("same status is a no-op")
	}
	for _, c := range []struct{ from, to PaymentStatus }{{PaymentSucceeded, PaymentPending}, {PaymentRefunded, PaymentSucceeded}, {PaymentSucceeded, PaymentCanceled}} {
		if _, err := PaymentTransition(c.from, c.to); !errors.Is(err, ErrTransition) {
			t.Errorf("%s -> %s must fail", c.from, c.to)
		}
	}
	type oc struct {
		from OrderStatus
		p    PaymentStatus
		to   OrderStatus
		ch   bool
	}
	for _, c := range []oc{
		{OrderPending, PaymentPending, OrderAwaitingPayment, true},
		{OrderAwaitingPayment, PaymentSucceeded, OrderPaid, true},
		{OrderCancelled, PaymentSucceeded, OrderPaid, true}, // late success
		{OrderPaid, PaymentSucceeded, OrderPaid, false},
		{OrderAwaitingPayment, PaymentCanceled, OrderCancelled, true},
		{OrderPaid, PaymentCanceled, OrderPaid, false},
	} {
		to, ch, err := OrderOnPayment(c.from, c.p)
		if err != nil || to != c.to || ch != c.ch {
			t.Errorf("%+v: got %s %v %v", c, to, ch, err)
		}
	}
}

func TestRefundDisputeTransitionsAndReverse(t *testing.T) {
	for _, c := range []struct {
		from OrderStatus
		p    PaymentStatus
		to   OrderStatus
	}{
		{OrderPaid, PaymentDisputed, OrderDisputed},
		{OrderDisputed, PaymentSucceeded, OrderPaid},
		{OrderDisputed, PaymentRefunded, OrderRefunded},
		{OrderPaid, PaymentRefunded, OrderRefunded},
		{OrderRefundPending, PaymentRefunded, OrderRefunded},
		{OrderRefundPending, PaymentSucceeded, OrderRefundPending},
	} {
		to, _, err := OrderOnPayment(c.from, c.p)
		if err != nil || to != c.to {
			t.Errorf("%s on %s: %s %v", c.from, c.p, to, err)
		}
	}
	lines, _, _ := Price("RUB", DisplayInclusive, []Offer{offer(290000, Principal, 0)}, []TaxResolution{vat22})
	sale := PostPayment("p1", "RUB", lines, nil)
	rev := Reverse(sale, RefundTxnID("p1", "r1"), "refund", "r1")
	if !Balanced(rev) || len(rev) != len(sale) || rev[0].TxnID != "pay:p1:refund:r1" || rev[0].Amount != -sale[0].Amount {
		t.Fatalf("%+v", rev)
	}
	if DisputeTxnID("p1", 1) != "pay:p1:dispute:1" {
		t.Fatal("dispute txn id")
	}
	if ok, why := Completable(true, []ProductState{{Status: "archived", HasPublishedRel: true}}); ok || why != "product_archived" {
		t.Fatal(why)
	}
	if ok, why := Completable(false, nil); ok || why != "amount_mismatch" {
		t.Fatal(why)
	}
	if ok, _ := Completable(true, []ProductState{{Status: "published", HasPublishedRel: true}}); !ok {
		t.Fatal("published product is completable")
	}
}

func TestMissingGateways(t *testing.T) {
	gws := map[string]payments.Gateway{"yookassa": nil}
	got := MissingGateways(map[string]string{"card": "yookassa"}, gws)
	if len(got) != 0 {
		t.Fatalf("configured provider: %v", got)
	}
	got = MissingGateways(map[string]string{"card": "missing", "sbp": "also-missing"}, gws)
	if len(got) != 2 {
		t.Fatalf("want 2 warnings, got %v", got)
	}
}

func TestCanRetryAttempt(t *testing.T) {
	if !CanRetryAttempt(OrderCancelled, PaymentFailed) || !CanRetryAttempt(OrderCancelled, PaymentCanceled) {
		t.Fatal("cancelled + failed/canceled must be retryable")
	}
	if CanRetryAttempt(OrderPaid, PaymentFailed) || CanRetryAttempt(OrderCancelled, PaymentPending) {
		t.Fatal("paid or still-pending must not be retryable")
	}
	to, err := ReopenAfterFailedAttempt(OrderCancelled)
	if err != nil || to != OrderPending {
		t.Fatalf("%s %v", to, err)
	}
	if _, err := ReopenAfterFailedAttempt(OrderPaid); err == nil {
		t.Fatal("must not reopen a paid order")
	}
}

func TestPriceSaleModeAndFrozenPrice(t *testing.T) {
	o := offer(290000, Principal, 0)
	o.OnSale = false
	if _, _, err := Price("RUB", DisplayInclusive, []Offer{o}, []TaxResolution{vat22}); !errors.Is(err, ErrNotOnSale) {
		t.Fatalf("freeze_only item must not be sold, got %v", err)
	}
	free := offer(0, Principal, 0)
	free.OnSale = false
	if _, _, err := Price("RUB", DisplayInclusive, []Offer{free}, []TaxResolution{vat22}); !errors.Is(err, ErrNotOnSale) {
		t.Fatalf("free freeze_only item must not be sold, got %v", err)
	}
	o = offer(390000, Principal, 0)
	o.FreezeID, o.Frozen = "fr1", 290000
	lines, tot, err := Price("RUB", DisplayInclusive, []Offer{o}, []TaxResolution{vat22})
	if err != nil || lines[0].UnitPrice != 290000 || lines[0].FreezeID != "fr1" || tot.Sum != 290000 || tot.Discount != 0 {
		t.Fatalf("frozen price: %+v %+v %v", lines, tot, err)
	}
	o = offer(190000, Principal, 0) // current price is lower: it wins
	o.FreezeID, o.Frozen = "fr1", 290000
	lines, _, _ = Price("RUB", DisplayInclusive, []Offer{o}, []TaxResolution{vat22})
	if lines[0].UnitPrice != 190000 {
		t.Fatalf("min(frozen, current) expected, got %d", lines[0].UnitPrice)
	}
}

func TestAffiliateReferral(t *testing.T) {
	ref := map[string]any{"partner": "p1"}
	on, off := Offer{Affiliate: true}, Offer{}
	if AffiliateReferral([]Offer{on}, ref) == nil {
		t.Fatal("affiliate item lost the referral")
	}
	if AffiliateReferral([]Offer{on, off}, ref) != nil {
		t.Fatal("flagship item kept the referral")
	}
}
