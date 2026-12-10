package sqlstore_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"go.laravel.com/db"

	"github.com/fastygo/market/internal/licensing"
	"github.com/fastygo/market/internal/mail"
	"github.com/fastygo/market/internal/ordering"
	"github.com/fastygo/market/internal/payments"
	"github.com/fastygo/market/internal/payments/fakegw"
	"github.com/fastygo/market/internal/platform/sqlstore"
	"github.com/fastygo/market/internal/platform/tx"
	"github.com/fastygo/market/internal/region/ru"
	"github.com/fastygo/market/internal/taxdocs"
	"github.com/fastygo/market/internal/taxdocs/fakeissuer"
	"github.com/fastygo/market/tests"
)

type clock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *clock) Now() time.Time { c.mu.Lock(); defer c.mu.Unlock(); return c.t }
func (c *clock) Add(d time.Duration) {
	c.mu.Lock()
	c.t = c.t.Add(d)
	c.mu.Unlock()
}

type rig struct {
	ctx    context.Context
	app    *sqlstore.TestApp
	svc    *ordering.Service
	gw     *fakegw.Gateway
	clock  *clock
	buyer  string
	offer  string
	emails atomic.Int64
}

func newRig(t *testing.T) *rig {
	t.Helper()
	c := tests.New(t)
	ctx := c.Context()
	if err := sqlstore.SeedCatalog(ctx); err != nil {
		t.Fatal(err)
	}
	u, err := sqlstore.CreateUser(ctx, "buyer@example.com", "test-password-123", false)
	if err != nil {
		t.Fatal(err)
	}
	var off string
	if err := db.SelectOneInto(ctx, &off, `SELECT o.id FROM offers o JOIN entries e ON e.id = o.product_id WHERE e.slug = 'aurora-theme'`); err != nil {
		t.Fatal(err)
	}
	r := &rig{ctx: ctx, app: sqlstore.NewTestApp(ctx), gw: fakegw.New([]byte("test-secret")), clock: &clock{t: time.Now().UTC()}, buyer: u.ID, offer: off}
	r.svc = &ordering.Service{
		Store: &sqlstore.Orders{}, Tax: ru.TaxPolicy{},
		Gateways:         map[string]payments.Gateway{"fake": r.gw},
		RequiredConsents: []string{"terms"},
		Now:              r.clock.Now,
		Lease:            time.Minute,
		MaxAttempts:      3,
		Outbox: map[string]ordering.OutboxHandler{"email.purchase": func(ctx context.Context, key string, _ json.RawMessage) error {
			if err := tx.AssertNoTx(ctx); err != nil {
				return err
			}
			r.emails.Add(1)
			return nil
		}},
	}
	return r
}

func (r *rig) checkout(t *testing.T, key string) ordering.OrderView {
	t.Helper()
	v, err := r.svc.Checkout(r.ctx, r.req(key))
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func (r *rig) req(key string) ordering.CheckoutRequest {
	return ordering.CheckoutRequest{StorefrontCode: "default", BuyerID: r.buyer, BuyerEmail: "buyer@example.com",
		IdempotencyKey: key, OfferIDs: []string{r.offer}, Method: "card", Consents: []ordering.Consent{{Document: "terms", Version: "1"}}}
}

func (r *rig) n(t *testing.T, q string) int {
	t.Helper()
	n := 0
	if err := db.SelectOneInto(r.ctx, &n, q); err != nil {
		t.Fatal(err)
	}
	return n
}

func (r *rig) status(t *testing.T, orderID string) (string, string) {
	t.Helper()
	v, err := r.svc.Store.OrderForBuyer(r.ctx, orderID, r.buyer)
	if err != nil {
		t.Fatal(err)
	}
	return string(v.Status), string(v.PaymentStatus)
}

// effects asserts exactly one set of paid effects.
func (r *rig) effects(t *testing.T) {
	t.Helper()
	if e, l, o := r.n(t, "SELECT COUNT(*) FROM entitlements"), r.n(t, "SELECT COUNT(*) FROM ledger_entries"), r.n(t, "SELECT COUNT(*) FROM outbox"); e != 1 || l != 3 || o != 1 {
		t.Fatalf("effects: entitlements %d ledger %d outbox %d", e, l, o)
	}
	if s := r.n(t, "SELECT COALESCE(SUM(amount_minor), 1) FROM ledger_entries"); s != 0 {
		t.Fatalf("ledger not balanced: %d", s)
	}
}

func (r *rig) webhook(t *testing.T, eventID, ppid string) bool {
	t.Helper()
	body, sig := r.gw.Webhook(eventID, ppid, payments.StateSucceeded)
	_ = sig
	dup, err := r.svc.AcceptWebhook(r.ctx, "fake", payments.Event{EventID: eventID, Type: "payment.succeeded", ProviderPaymentID: ppid, Payload: body})
	if err != nil {
		t.Fatal(err)
	}
	return dup
}

func TestCheckoutHappyPath(t *testing.T) {
	r := newRig(t)
	ctx := r.ctx
	v := r.checkout(t, "k1")
	if v.Status != ordering.OrderAwaitingPayment || v.PaymentStatus != ordering.PaymentPending || v.ConfirmationURL == "" {
		t.Fatalf("after checkout: %+v", v)
	}
	if len(v.Number) != 13 || v.Number[:2] != "M-" || v.Total.Minor != 290000 {
		t.Fatalf("number/total: %+v", v)
	}
	var item struct {
		Tax  int64  `db:"tax_minor"`
		Rate int    `db:"tax_rate_bp"`
		Code string `db:"tax_code"`
	}
	_ = db.SelectOneInto(r.ctx, &item, "SELECT tax_minor, tax_rate_bp, tax_code FROM order_lines")
	if item.Rate != 2200 || item.Tax != 52295 || item.Code != "vat22" {
		t.Fatalf("line tax snapshot %+v", item)
	}
	if r.n(t, "SELECT COUNT(*) FROM consents WHERE document = 'terms'") != 1 {
		t.Fatal("terms consent not stored")
	}
	r.gw.SetState(v.ProviderPaymentID, payments.StateSucceeded)
	r.webhook(t, "evt-1", v.ProviderPaymentID)
	if did, err := r.svc.ProcessInboxOnce(ctx); err != nil || !did {
		t.Fatal(did, err)
	}
	if o, p := r.status(t, v.OrderID); o != "paid" || p != "succeeded" {
		t.Fatalf("status %s %s", o, p)
	}
	r.effects(t)
	if did, err := r.svc.ProcessOutboxOnce(ctx); err != nil || !did || r.emails.Load() != 1 {
		t.Fatalf("outbox %v %v emails %d", did, err, r.emails.Load())
	}
	if r.n(t, "SELECT COUNT(*) FROM outbox WHERE status = 'done'") != 1 {
		t.Fatal("outbox row not done")
	}
}

// ADR-0013 #1: checkout retried with the same key -> one order, one payment.
func TestCheckoutSameKeyConcurrent(t *testing.T) {
	r := newRig(t)
	var wg sync.WaitGroup
	ids := make([]string, 8)
	for i := range ids {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			v, err := r.svc.Checkout(db.Concurrent(r.ctx), r.req("same"))
			if err != nil {
				t.Error(err)
				return
			}
			ids[i] = v.OrderID
		}(i)
	}
	wg.Wait()
	for _, id := range ids {
		if id != ids[0] {
			t.Fatalf("different orders: %v", ids)
		}
	}
	if r.n(t, "SELECT COUNT(*) FROM orders") != 1 || r.n(t, "SELECT COUNT(*) FROM payments") != 1 || r.gw.Payments() != 1 {
		t.Fatal("same key must give one order and one payment")
	}
	r.checkout(t, "other")
	if r.n(t, "SELECT COUNT(*) FROM orders") != 2 {
		t.Fatal("a new key is a new order")
	}
}

// ADR-0013 #2: crash after CreatePayment, before storing the provider id ->
// retry or reconciliation heal it, no second provider payment.
func TestCrashAfterCreatePayment(t *testing.T) {
	for _, heal := range []string{"retry", "reconcile"} {
		t.Run(heal, func(t *testing.T) {
			r := newRig(t)
			crash := errors.New("crash")
			r.svc.AfterCreatePayment = func() error { return crash }
			if _, err := r.svc.Checkout(r.ctx, r.req("k")); !errors.Is(err, crash) {
				t.Fatalf("want crash, got %v", err)
			}
			r.svc.AfterCreatePayment = nil
			if r.n(t, "SELECT COUNT(*) FROM payments WHERE status = 'created' AND provider_payment_id = ''") != 1 {
				t.Fatal("payment must stay created without provider id")
			}
			if heal == "retry" {
				r.checkout(t, "k")
			} else {
				r.clock.Add(11 * time.Minute)
				if n, err := r.svc.Reconcile(r.ctx); err != nil || n != 1 {
					t.Fatalf("reconcile %d %v", n, err)
				}
			}
			if r.n(t, "SELECT COUNT(*) FROM payments WHERE status = 'pending' AND provider_payment_id != ''") != 1 || r.gw.Payments() != 1 {
				t.Fatal("not healed or second provider payment")
			}
			if r.n(t, "SELECT COUNT(*) FROM orders WHERE status = 'awaiting_payment'") != 1 {
				t.Fatal("order must be awaiting_payment")
			}
		})
	}
}

// ADR-0013 #3: webhook, return URL and reconciliation process the same
// payment concurrently -> one transition, one entitlement, one ledger txn.
func TestConcurrentApply(t *testing.T) {
	r := newRig(t)
	v := r.checkout(t, "k")
	ppid := v.ProviderPaymentID
	r.gw.SetState(ppid, payments.StateSucceeded)
	r.webhook(t, "evt-1", ppid)
	r.clock.Add(11 * time.Minute)
	ctx := r.ctx
	var wg sync.WaitGroup
	errs := make(chan error, 12)
	for i := 0; i < 4; i++ {
		wg.Add(3)
		go func() { defer wg.Done(); _, err := r.svc.ProcessInboxOnce(db.Concurrent(ctx)); errs <- err }()
		go func() { defer wg.Done(); _, err := r.svc.Return(db.Concurrent(ctx), r.buyer, v.OrderID); errs <- err }()
		go func() { defer wg.Done(); _, err := r.svc.Reconcile(db.Concurrent(ctx)); errs <- err }()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	if o, p := r.status(t, v.OrderID); o != "paid" || p != "succeeded" {
		t.Fatalf("status %s %s", o, p)
	}
	r.effects(t)
	var ver struct {
		O int `db:"o"`
		P int `db:"p"`
	}
	_ = db.SelectOneInto(r.ctx, &ver, `SELECT o.version AS o, p.version AS p FROM orders o JOIN payments p ON p.order_id = o.id`)
	// Codex rows start at version 1 (PocketBase's status_version started at 0): created ->
	// awaiting/pending and pending -> paid/succeeded are the two transitions of each row
	if ver.O != 3 || ver.P != 3 {
		t.Fatalf("one transition each expected, versions %+v", ver)
	}
}

// ADR-0013 #4: order cancelled, provider later reports succeeded -> paid.
func TestLateSuccessAfterCancel(t *testing.T) {
	r := newRig(t)
	v := r.checkout(t, "k")
	ppid := v.ProviderPaymentID
	r.gw.SetState(ppid, payments.StateCanceled)
	if _, err := r.svc.Apply(r.ctx, "fake", ppid); err != nil {
		t.Fatal(err)
	}
	if o, _ := r.status(t, v.OrderID); o != "cancelled" {
		t.Fatalf("want cancelled, got %s", o)
	}
	r.gw.SetState(ppid, payments.StateSucceeded)
	if _, err := r.svc.Reconcile(r.ctx); err != nil {
		t.Fatal(err)
	}
	if o, p := r.status(t, v.OrderID); o != "paid" || p != "succeeded" {
		t.Fatalf("late success: %s %s", o, p)
	}
	r.effects(t)
}

// ADR-0013 #7: inbox and outbox workers re-run after a crash (expired
// lease) -> no double ledger entries; the email effect is re-run with the
// same idempotency key.
func TestWorkersRerunAfterExpiredLease(t *testing.T) {
	r := newRig(t)
	ctx := r.ctx
	v := r.checkout(t, "k")
	ppid := v.ProviderPaymentID
	r.gw.SetState(ppid, payments.StateSucceeded)
	r.webhook(t, "evt-1", ppid)
	st := r.svc.Store
	if _, ok, err := st.ClaimEvent(ctx, r.clock.Now(), time.Minute); err != nil || !ok {
		t.Fatal(ok, err)
	}
	// worker crashed after the claim; within the lease nobody else takes it
	if did, _ := r.svc.ProcessInboxOnce(ctx); did {
		t.Fatal("leased event must not be claimed twice")
	}
	r.clock.Add(2 * time.Minute)
	if did, err := r.svc.ProcessInboxOnce(ctx); err != nil || !did {
		t.Fatal(did, err)
	}
	r.effects(t)
	keys := map[string]int{}
	r.svc.Outbox["email.purchase"] = func(ctx context.Context, key string, _ json.RawMessage) error { keys[key]++; return nil }
	if _, ok, err := st.ClaimOutbox(ctx, r.clock.Now(), time.Minute); err != nil || !ok {
		t.Fatal(ok, err)
	}
	r.clock.Add(2 * time.Minute)
	if did, err := r.svc.ProcessOutboxOnce(ctx); err != nil || !did {
		t.Fatal(did, err)
	}
	if len(keys) != 1 || r.n(t, "SELECT COUNT(*) FROM outbox WHERE status = 'done'") != 1 {
		t.Fatalf("outbox rerun: %v", keys)
	}
	r.effects(t)
}

// ADR-0013 #9: duplicate webhook -> accepted (2xx), processed once.
func TestDuplicateWebhook(t *testing.T) {
	r := newRig(t)
	v := r.checkout(t, "k")
	ppid := v.ProviderPaymentID
	r.gw.SetState(ppid, payments.StateSucceeded)
	if r.webhook(t, "evt-1", ppid) || !r.webhook(t, "evt-1", ppid) {
		t.Fatal("second delivery must be reported as duplicate")
	}
	for {
		did, err := r.svc.ProcessInboxOnce(r.ctx)
		if err != nil {
			t.Fatal(err)
		}
		if !did {
			break
		}
	}
	if r.n(t, "SELECT COUNT(*) FROM payment_events WHERE status = 'processed'") != 1 || r.gw.Calls("fetch") != 1 {
		t.Fatal("duplicate processed twice")
	}
	r.effects(t)
}

// ADR-0013 #10: paid order with missing effects -> reconciliation replays.
func TestReconcileReplaysMissingEffects(t *testing.T) {
	r := newRig(t)
	v := r.checkout(t, "k")
	ppid := v.ProviderPaymentID
	r.gw.SetState(ppid, payments.StateSucceeded)
	if _, err := r.svc.Apply(r.ctx, "fake", ppid); err != nil {
		t.Fatal(err)
	}
	// simulate a lost entitlement (raw SQL bypasses hooks)
	if _, err := db.Exec(r.ctx, "DELETE FROM entitlements"); err != nil {
		t.Fatal(err)
	}
	n, err := r.svc.Reconcile(r.ctx)
	if err != nil || n != 1 {
		t.Fatalf("reconcile %d %v", n, err)
	}
	r.effects(t)
}

// Rule zero (ADR-0007, review r2): no write transaction is open during a
// provider call, and the writer is free while the provider is slow.
func TestRuleZeroNoTxDuringProviderCalls(t *testing.T) {
	r := newRig(t)
	ctx := r.ctx
	var calls atomic.Int64
	r.gw.BeforeCall = func(ctx context.Context, op string) error {
		calls.Add(1)
		if tx.Open() != 0 || tx.InTx(ctx) {
			return fmt.Errorf("%s called with a write tx open", op)
		}
		done := make(chan error, 1)
		go func() {
			done <- db.Transaction(db.Concurrent(r.ctx), func(ctx context.Context) error {
				_, err := db.Exec(ctx, "UPDATE storefronts SET updated_at = updated_at")
				return err
			})
		}()
		select {
		case err := <-done:
			return err
		case <-time.After(2 * time.Second):
			return fmt.Errorf("%s: writer blocked during provider call", op)
		}
	}
	v := r.checkout(t, "k")
	r.gw.SetState(v.ProviderPaymentID, payments.StateSucceeded)
	if _, err := r.svc.Return(ctx, r.buyer, v.OrderID); err != nil {
		t.Fatal(err)
	}
	if calls.Load() < 2 {
		t.Fatal("gateway not called")
	}
	r.effects(t)
}

func TestCheckoutFreeGrantsImmediately(t *testing.T) {
	r := newRig(t)
	r.svc.Gateways = map[string]payments.Gateway{} // no provider at all
	if err := db.SelectOneInto(r.ctx, &r.offer, `SELECT o.id FROM offers o JOIN entries e ON e.id = o.product_id WHERE e.slug = 'forms-lite'`); err != nil {
		t.Fatal(err)
	}
	ctx := r.ctx
	req := r.req("client-key-a")
	req.Method = "card" // ignored for a free cart
	v, err := r.svc.Checkout(ctx, req)
	if err != nil {
		t.Fatal(err)
	}
	if v.Status != ordering.OrderPaid || v.PaymentStatus != ordering.PaymentSucceeded || v.Total.Minor != 0 || v.ConfirmationURL != "" || v.Provider != "free" {
		t.Fatalf("free checkout: %+v", v)
	}
	if e, l, o := r.n(t, "SELECT COUNT(*) FROM entitlements"), r.n(t, "SELECT COUNT(*) FROM ledger_entries"), r.n(t, "SELECT COUNT(*) FROM outbox"); e != 1 || l != 0 || o != 1 {
		t.Fatalf("free effects: entitlements %d ledger %d outbox %d", e, l, o)
	}
	var paidAt string
	if err := db.SelectOneInto(r.ctx, &paidAt, "SELECT COALESCE(paid_at, '') FROM orders WHERE id = ?", v.OrderID); err != nil || paidAt == "" {
		t.Fatalf("paid_at: %q %v", paidAt, err)
	}
	// a different client key still returns the same order (stable free key)
	v2, err := r.svc.Checkout(ctx, r.req("client-key-b"))
	if err != nil {
		t.Fatal(err)
	}
	if v2.OrderID != v.OrderID {
		t.Fatalf("expected one free order, got %s then %s", v.OrderID, v2.OrderID)
	}
	if r.n(t, "SELECT COUNT(*) FROM orders") != 1 || r.n(t, "SELECT COUNT(*) FROM entitlements") != 1 {
		t.Fatal("repeated free checkout created more rows")
	}
	if did, err := r.svc.ProcessOutboxOnce(ctx); err != nil || !did || r.emails.Load() != 1 {
		t.Fatalf("outbox %v %v emails %d", did, err, r.emails.Load())
	}
}

// Regression (load test 2026-11-25): every free order after the first one
// failed with "payments: provider_payment_id: Value must be unique"
// because the free payment id was a constant.
func TestCheckoutFreeManyOrders(t *testing.T) {
	r := newRig(t)
	r.svc.Gateways = map[string]payments.Gateway{}
	ctx := r.ctx
	if _, err := db.Exec(r.ctx, `UPDATE offers SET price = 0`); err != nil {
		t.Fatal(err)
	}
	var offs []string
	if err := db.SelectInto(r.ctx, &offs, "SELECT id FROM offers ORDER BY id"); err != nil || len(offs) < 2 {
		t.Fatalf("offers %d %v", len(offs), err)
	}
	seen := map[string]bool{}
	for i, off := range offs[:2] {
		r.offer = off
		v, err := r.svc.Checkout(ctx, r.req("k"+off))
		if err != nil {
			t.Fatalf("free order %d: %v", i+1, err)
		}
		if v.Status != ordering.OrderPaid || seen[v.OrderID] {
			t.Fatalf("free order %d: %+v", i+1, v)
		}
		seen[v.OrderID] = true
	}
	if r.n(t, "SELECT COUNT(DISTINCT provider_payment_id) FROM payments WHERE provider = 'free'") != 2 {
		t.Fatal("free payments must have distinct provider ids")
	}
}

// ADR-0033: a failed attempt on the same checkout key starts a new
// payment row on the same order, not a second order.
func TestFailedPaymentRetrySameOrder(t *testing.T) {
	r := newRig(t)
	ctx := r.ctx
	v := r.checkout(t, "k")
	firstPay, firstPPID := v.PaymentID, v.ProviderPaymentID
	r.gw.SetState(firstPPID, payments.StateFailed)
	if _, err := r.svc.Apply(ctx, "fake", firstPPID); err != nil {
		t.Fatal(err)
	}
	if o, p := r.status(t, v.OrderID); o != "cancelled" || p != "failed" {
		t.Fatalf("after fail: %s %s", o, p)
	}
	if r.n(t, "SELECT COUNT(*) FROM payments") != 1 || r.n(t, "SELECT attempt FROM payments") != 1 {
		t.Fatal("first attempt must be 1")
	}
	v2, err := r.svc.Checkout(ctx, r.req("k"))
	if err != nil {
		t.Fatal(err)
	}
	if v2.OrderID != v.OrderID {
		t.Fatalf("retry must keep the order, got %s then %s", v.OrderID, v2.OrderID)
	}
	if v2.PaymentID == firstPay || v2.ProviderPaymentID == firstPPID || v2.PaymentStatus != ordering.PaymentPending || v2.ConfirmationURL == "" {
		t.Fatalf("expected a new pending attempt: %+v", v2)
	}
	if v2.Status != ordering.OrderAwaitingPayment {
		t.Fatalf("reopened order: %s", v2.Status)
	}
	if r.n(t, "SELECT COUNT(*) FROM payments") != 2 || r.gw.Payments() != 2 {
		t.Fatal("retry must add exactly one new attempt")
	}
	if r.n(t, "SELECT COUNT(*) FROM payments WHERE attempt = 2 AND status = 'pending'") != 1 {
		t.Fatal("second attempt number")
	}
	if r.str(t, "SELECT status FROM payments WHERE id = '"+firstPay+"'") != "failed" {
		t.Fatal("first attempt must stay failed")
	}
	// a third checkout while the new attempt is pending must not add another
	v3, err := r.svc.Checkout(ctx, r.req("k"))
	if err != nil {
		t.Fatal(err)
	}
	if v3.PaymentID != v2.PaymentID || r.n(t, "SELECT COUNT(*) FROM payments") != 2 || r.gw.Payments() != 2 {
		t.Fatal("pending retry must be idempotent")
	}
}

// Two distinct events for the same successful payment are both accepted,
// but apply runs once (one entitlement, one ledger txn).
func TestDuplicateEventsSamePayment(t *testing.T) {
	r := newRig(t)
	v := r.checkout(t, "k")
	ppid := v.ProviderPaymentID
	r.gw.SetState(ppid, payments.StateSucceeded)
	if r.webhook(t, "evt-a", ppid) || r.webhook(t, "evt-b", ppid) {
		t.Fatal("distinct event ids must not be reported as duplicates")
	}
	ctx := r.ctx
	for {
		did, err := r.svc.ProcessInboxOnce(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if !did {
			break
		}
	}
	if r.n(t, "SELECT COUNT(*) FROM payment_events WHERE status = 'processed'") != 2 {
		t.Fatal("both events must be processed")
	}
	if o, p := r.status(t, v.OrderID); o != "paid" || p != "succeeded" {
		t.Fatalf("status %s %s", o, p)
	}
	r.effects(t)
}

// docsRig is the checkout rig with RU receipts and the fake issuer.
func docsRig(t *testing.T) (*rig, *fakeissuer.Issuer) {
	t.Helper()
	r := newRig(t)
	iss := fakeissuer.New()
	r.svc.Store = &sqlstore.Orders{TaxDocs: ru.Receipts{}, IssuerCode: iss.Code()}
	r.svc.Issuer = iss
	r.svc.TaxDocMaxAttempts = 3
	return r, iss
}

// paid runs checkout and the provider success; returns order and provider ids.
func (r *rig) paid(t *testing.T, key string) (string, string) {
	t.Helper()
	v := r.checkout(t, key)
	ppid := r.ppid(t, v.OrderID)
	r.gw.SetState(ppid, payments.StateSucceeded)
	if _, err := r.svc.Apply(r.ctx, "fake", ppid); err != nil {
		t.Fatal(err)
	}
	if o, _ := r.status(t, v.OrderID); o != "paid" {
		t.Fatalf("order %s", o)
	}
	return v.OrderID, ppid
}

func (r *rig) ppid(t *testing.T, orderID string) string {
	t.Helper()
	var id string
	if err := db.SelectOneInto(r.ctx, &id, `SELECT provider_payment_id FROM payments WHERE order_id = '`+orderID+`'`); err != nil {
		t.Fatal(err)
	}
	return id
}

func (r *rig) str(t *testing.T, q string) string {
	t.Helper()
	s := ""
	if err := db.SelectOneInto(r.ctx, &s, q); err != nil {
		t.Fatal(err)
	}
	return s
}

// drain runs the outbox until it is empty, moving the clock past backoff.
func (r *rig) drain(t *testing.T) {
	t.Helper()
	for i := 0; i < 20; i++ {
		did, _ := r.svc.ProcessOutboxOnce(r.ctx)
		if !did && r.n(t, "SELECT COUNT(*) FROM outbox WHERE status IN ('pending', 'processing')") == 0 {
			return
		}
		r.clock.Add(time.Hour)
	}
	t.Fatal("outbox did not drain")
}

func (r *rig) balanced(t *testing.T) {
	t.Helper()
	if s := r.n(t, "SELECT COALESCE(SUM(amount_minor), 0) FROM ledger_entries"); s != 0 {
		t.Fatalf("ledger not balanced: %d", s)
	}
	if n := r.n(t, "SELECT COUNT(*) FROM (SELECT txn_id FROM ledger_entries GROUP BY txn_id HAVING SUM(amount_minor) != 0)"); n != 0 {
		t.Fatalf("%d unbalanced txns", n)
	}
}

// ADR-0013 #6 (full): refund command -> provider refund, entitlement
// refunded, ledger reversal, return receipt; repeated command is a no-op.
func TestRefundCommand(t *testing.T) {
	r, iss := docsRig(t)
	ctx := r.ctx
	orderID, _ := r.paid(t, "k")
	r.drain(t)
	if r.str(t, "SELECT status FROM tax_documents WHERE kind = 'receipt'") != "issued" {
		t.Fatal("sale receipt not issued")
	}
	dl := &sqlstore.Downloads{}
	tgt, err := dl.DownloadTarget(ctx, r.buyer, "aurora-theme")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.svc.RefundOrder(ctx, orderID, "bogus", "", "op"); !errors.Is(err, ordering.ErrReason) {
		t.Fatalf("want ErrReason, got %v", err)
	}
	ref, err := r.svc.RefundOrder(ctx, orderID, ordering.ReasonBuyerRequest, "buyer asked", "operator@example.com")
	if err != nil {
		t.Fatal(err)
	}
	if ref.Status != "succeeded" {
		t.Fatalf("refund %+v", ref)
	}
	if o, p := r.status(t, orderID); o != "refunded" || p != "refunded" {
		t.Fatalf("status %s %s", o, p)
	}
	if r.str(t, "SELECT status FROM entitlements") != ordering.EntitlementRefunded {
		t.Fatal("entitlement not refunded")
	}
	// a download token issued before the refund is rejected on re-check
	if _, err := dl.Recheck(ctx, tgt.EntitlementID, tgt.ReleaseID); !errors.Is(err, licensing.ErrNoEntitlement) {
		t.Fatalf("recheck after refund: %v", err)
	}
	if r.n(t, "SELECT COUNT(*) FROM ledger_entries WHERE ref_type = 'refund'") != 3 {
		t.Fatal("no ledger reversal")
	}
	r.balanced(t)
	if r.str(t, "SELECT provider || '/' || reason || '/' || note FROM refunds") != "fake/buyer_request/buyer asked" {
		t.Fatal("refund row fields")
	}
	if r.gw.Calls("refund") != 1 {
		t.Fatal("one provider refund call")
	}
	// the outbox copy of the command and a second command are no-ops
	r.drain(t)
	if _, err := r.svc.RefundOrder(ctx, orderID, ordering.ReasonOperator, "", "op"); !errors.Is(err, ordering.ErrNotRefundable) {
		t.Fatalf("second refund: %v", err)
	}
	if r.gw.Calls("refund") != 1 || r.n(t, "SELECT COUNT(*) FROM refunds") != 1 {
		t.Fatal("refund repeated")
	}
	if r.str(t, "SELECT status || '/' || operation FROM tax_documents WHERE kind = 'receipt_return'") != "issued/income_return" {
		t.Fatal("return receipt not issued")
	}
	if iss.Calls() != 2 {
		t.Fatalf("issuer calls %d", iss.Calls())
	}
	// a late provider event changes nothing
	if _, err := r.svc.Apply(ctx, "fake", r.ppid(t, orderID)); err != nil {
		t.Fatal(err)
	}
	if r.n(t, "SELECT COUNT(*) FROM ledger_entries") != 6 {
		t.Fatal("ledger changed on replayed event")
	}
}

// A refund whose provider call fails stays pending and is retried by the
// outbox with the same key.
func TestRefundRetriedByOutbox(t *testing.T) {
	r, _ := docsRig(t)
	ctx := r.ctx
	orderID, _ := r.paid(t, "k")
	failOnce(r, "refund")
	if _, err := r.svc.RefundOrder(ctx, orderID, ordering.ReasonOperator, "", "op"); err == nil {
		t.Fatal("want provider error")
	}
	if r.str(t, "SELECT status FROM refunds") != "pending" {
		t.Fatal("refund must stay pending")
	}
	r.drain(t)
	if o, _ := r.status(t, orderID); o != "refunded" {
		t.Fatalf("order %s", o)
	}
	if r.n(t, "SELECT COUNT(*) FROM ledger_entries WHERE ref_type = 'refund'") != 3 {
		t.Fatal("reversal written once")
	}
}

// ADR-0013 #8: chargeback -> downloads suspended; won -> restored; lost ->
// revoked with a dispute ledger txn and a return receipt.
func TestDispute(t *testing.T) {
	for _, outcome := range []string{"won", "lost"} {
		t.Run(outcome, func(t *testing.T) {
			r, _ := docsRig(t)
			ctx := r.ctx
			orderID, ppid := r.paid(t, "k")
			r.gw.SetState(ppid, payments.StateDisputed)
			if _, err := r.svc.Apply(ctx, "fake", ppid); err != nil {
				t.Fatal(err)
			}
			if o, p := r.status(t, orderID); o != "disputed" || p != "disputed" {
				t.Fatalf("status %s %s", o, p)
			}
			if r.str(t, "SELECT status FROM entitlements") != ordering.EntitlementDisputed {
				t.Fatal("entitlement not suspended")
			}
			dl := &sqlstore.Downloads{}
			if _, err := dl.DownloadTarget(ctx, r.buyer, "aurora-theme"); !errors.Is(err, licensing.ErrNoEntitlement) {
				t.Fatalf("downloads must stop during a dispute: %v", err)
			}
			if r.n(t, "SELECT COUNT(*) FROM alerts WHERE kind = 'dispute_opened'") != 1 {
				t.Fatal("no dispute alert")
			}
			want := ordering.EntitlementActive
			if outcome == "won" {
				r.gw.SetState(ppid, payments.StateSucceeded)
			} else {
				r.gw.SetState(ppid, payments.StateRefunded)
				want = ordering.EntitlementRevoked
			}
			if _, err := r.svc.Apply(ctx, "fake", ppid); err != nil {
				t.Fatal(err)
			}
			if r.str(t, "SELECT status FROM entitlements") != want {
				t.Fatalf("entitlement %s", r.str(t, "SELECT status FROM entitlements"))
			}
			r.balanced(t)
			if _, err := dl.DownloadTarget(ctx, r.buyer, "aurora-theme"); (err == nil) != (outcome == "won") {
				t.Fatalf("downloads after %s: %v", outcome, err)
			}
			if outcome == "won" {
				if o, _ := r.status(t, orderID); o != "paid" || r.n(t, "SELECT COUNT(*) FROM ledger_entries") != 3 {
					t.Fatal("won: order paid, sale ledger only")
				}
				return
			}
			if o, _ := r.status(t, orderID); o != "refunded" {
				t.Fatalf("lost: order %s", o)
			}
			if r.n(t, "SELECT COUNT(*) FROM ledger_entries WHERE txn_id = 'pay:"+r.str(t, "SELECT id FROM payments")+":dispute:1'") != 3 {
				t.Fatal("no dispute ledger txn")
			}
			if r.str(t, "SELECT reason || '/' || status FROM refunds") != "dispute_lost/succeeded" {
				t.Fatal("dispute refund row")
			}
			if r.n(t, "SELECT COUNT(*) FROM tax_documents WHERE kind = 'receipt_return'") != 1 {
				t.Fatal("no return receipt")
			}
		})
	}
}

// Paid but not completable (product archived meanwhile) -> refund_pending
// and an automatic full refund; no delivery.
func TestAutoRefundNotCompletable(t *testing.T) {
	r, _ := docsRig(t)
	ctx := r.ctx
	v := r.checkout(t, "k")
	if _, err := db.Exec(r.ctx, "UPDATE entries SET status = 'archived' WHERE kind = 'product' AND slug = 'aurora-theme'"); err != nil {
		t.Fatal(err)
	}
	ppid := r.ppid(t, v.OrderID)
	r.gw.SetState(ppid, payments.StateSucceeded)
	if _, err := r.svc.Apply(ctx, "fake", ppid); err != nil {
		t.Fatal(err)
	}
	if o, _ := r.status(t, v.OrderID); o != "refund_pending" {
		t.Fatalf("order %s", o)
	}
	if r.n(t, "SELECT COUNT(*) FROM entitlements") != 0 || r.n(t, "SELECT COUNT(*) FROM alerts WHERE kind = 'not_completable'") != 1 {
		t.Fatal("no delivery and an alert expected")
	}
	r.drain(t)
	if o, p := r.status(t, v.OrderID); o != "refunded" || p != "refunded" {
		t.Fatalf("status %s %s", o, p)
	}
	if r.str(t, "SELECT reason FROM refunds") != ordering.ReasonNotCompletable {
		t.Fatal("reason")
	}
	r.balanced(t)
	if r.n(t, "SELECT COUNT(*) FROM tax_documents WHERE status = 'issued'") != 2 {
		t.Fatal("sale and return receipts expected")
	}
}

// Timeout cron: cancel requested at the provider, order cancelled only on
// its confirmation; a payment that succeeded meanwhile becomes paid.
func TestTimeoutCancel(t *testing.T) {
	r, _ := docsRig(t)
	ctx := r.ctx
	cancelled := r.checkout(t, "a")
	late := r.checkout(t, "b")
	if n, err := r.svc.RequestTimeouts(ctx); err != nil || n != 0 {
		t.Fatalf("too early: %d %v", n, err)
	}
	r.clock.Add(31 * time.Minute)
	failOnce(r, "cancel")
	if n, err := r.svc.RequestTimeouts(ctx); err != nil || n != 2 {
		t.Fatalf("timeouts %d %v", n, err)
	}
	r.gw.SetState(r.ppid(t, late.OrderID), payments.StateSucceeded)
	if did, _ := r.svc.ProcessOutboxOnce(ctx); !did {
		t.Fatal("outbox idle")
	}
	if r.n(t, "SELECT COUNT(*) FROM orders WHERE status = 'cancelled'") != 0 {
		t.Fatal("cancelled without provider confirmation")
	}
	r.drain(t)
	if o, p := r.status(t, cancelled.OrderID); o != "cancelled" || p != "canceled" {
		t.Fatalf("cancelled: %s %s", o, p)
	}
	if r.str(t, "SELECT cancel_reason FROM orders WHERE id = '"+cancelled.OrderID+"'") != "timeout_requested" {
		t.Fatal("cancel reason")
	}
	if o, _ := r.status(t, late.OrderID); o != "paid" {
		t.Fatalf("late: %s", o)
	}
	if n, _ := r.svc.RequestTimeouts(ctx); n != 0 {
		t.Fatal("requested twice")
	}
}

// ADR-0013 #5: the register fails -> the document stays pending and the
// outbox retries; at the attempt cap it is failed with an alert. Money
// and delivery do not wait for documents.
func TestTaxDocRetryAndAlert(t *testing.T) {
	t.Run("recovers", func(t *testing.T) {
		r, iss := docsRig(t)
		iss.FailTimes = 2
		r.paid(t, "k")
		if r.n(t, "SELECT COUNT(*) FROM entitlements WHERE status = 'active'") != 1 {
			t.Fatal("delivery must not wait for the receipt")
		}
		r.drain(t)
		if r.str(t, "SELECT status || '/' || attempts FROM tax_documents") != "issued/3" {
			t.Fatalf("doc %s", r.str(t, "SELECT status || '/' || attempts FROM tax_documents"))
		}
		if r.str(t, "SELECT number FROM tax_documents") == "" {
			t.Fatal("number not stored")
		}
	})
	t.Run("fails", func(t *testing.T) {
		r, iss := docsRig(t)
		iss.AlwaysFail = true
		r.paid(t, "k")
		r.drain(t)
		if r.str(t, "SELECT status FROM tax_documents") != "failed" || r.n(t, "SELECT COUNT(*) FROM alerts WHERE kind = 'taxdoc_failed'") != 1 {
			t.Fatal("failed document must raise an alert")
		}
		if iss.Calls() != 3 {
			t.Fatalf("calls %d", iss.Calls())
		}
	})
	t.Run("async", func(t *testing.T) {
		r, iss := docsRig(t)
		iss.Async = true
		r.paid(t, "k")
		r.drain(t)
		if r.str(t, "SELECT status FROM tax_documents") != "pending" {
			t.Fatal("async register: pending")
		}
		r.clock.Add(11 * time.Minute)
		if _, err := r.svc.Reconcile(r.ctx); err != nil {
			t.Fatal(err)
		}
		if r.str(t, "SELECT status FROM tax_documents") != "issued" {
			t.Fatal("reconcile must fetch the document")
		}
	})
}

// failOnce makes the next provider call of op fail.
func failOnce(r *rig, op string) {
	left := 1
	r.gw.BeforeCall = func(_ context.Context, o string) error {
		if o == op && left > 0 {
			left--
			return errors.New("provider unavailable")
		}
		return nil
	}
}

// emailCalls replaces the purchase mail handler with one returning err.
func (r *rig) emailFails(err error) *int {
	calls := 0
	r.svc.Outbox["email.purchase"] = func(context.Context, string, json.RawMessage) error { calls++; return err }
	return &calls
}

// A provider ErrPermanent is not retried: the outbox row is dead after
// one attempt and the worker reports it.
func TestOutboxPermanentMailNotRetried(t *testing.T) {
	r := newRig(t)
	calls := r.emailFails(fmt.Errorf("%w: 550 mailbox unavailable", mail.ErrPermanent))
	r.paid(t, "k")
	_, err := r.svc.ProcessOutboxOnce(r.ctx)
	if err == nil || !strings.Contains(err.Error(), "permanently") || !ordering.IsPermanent(err) {
		t.Fatalf("worker must report the permanent failure: %v", err)
	}
	r.drain(t)
	if *calls != 1 {
		t.Fatalf("permanent error retried: %d calls", *calls)
	}
	if s := r.str(t, "SELECT status || '/' || attempts FROM outbox WHERE topic = 'email.purchase'"); s != "dead/1" {
		t.Fatalf("outbox row %s", s)
	}
	if !strings.Contains(r.str(t, "SELECT last_error FROM outbox WHERE topic = 'email.purchase'"), "550") {
		t.Fatal("last_error not stored")
	}
}

// Transient errors (SMTP down, auth failure, missing sender: fixable in
// the admin UI) keep the backoff and the attempt cap.
func TestOutboxTransientMailRetried(t *testing.T) {
	t.Run("dead", func(t *testing.T) { outboxTransientDead(t) })
	t.Run("recovers", func(t *testing.T) { outboxTransientRecovers(t) })
}

func outboxTransientDead(t *testing.T) {
	r := newRig(t)
	calls := r.emailFails(errors.New("pbmail: no sender address"))
	r.paid(t, "k")
	r.drain(t)
	if *calls != 3 {
		t.Fatalf("transient error must be retried up to MaxAttempts: %d calls", *calls)
	}
	if s := r.str(t, "SELECT status || '/' || attempts FROM outbox WHERE topic = 'email.purchase'"); s != "dead/3" {
		t.Fatalf("outbox row %s", s)
	}
}

// a transient failure that recovers ends done
func outboxTransientRecovers(t *testing.T) {
	r2 := newRig(t)
	n := 0
	r2.svc.Outbox["email.purchase"] = func(context.Context, string, json.RawMessage) error {
		n++
		if n == 1 {
			return errors.New("dial tcp: i/o timeout")
		}
		return nil
	}
	r2.paid(t, "k")
	r2.drain(t)
	if s := r2.str(t, "SELECT status || '/' || attempts FROM outbox WHERE topic = 'email.purchase'"); s != "done/2" {
		t.Fatalf("outbox row %s", s)
	}
}

// A refund the provider rejects with ErrPermanent is failed with an
// alert at once; neither the command nor the outbox calls again.
func TestRefundPermanentFailsWithAlert(t *testing.T) {
	r, _ := docsRig(t)
	ctx := r.ctx
	orderID, _ := r.paid(t, "k")
	calls := 0
	r.gw.BeforeCall = func(_ context.Context, op string) error {
		if op == "refund" {
			calls++
			return fmt.Errorf("%w: refund amount exceeds payment", payments.ErrPermanent)
		}
		return nil
	}
	if _, err := r.svc.RefundOrder(ctx, orderID, ordering.ReasonOperator, "", "op"); !errors.Is(err, payments.ErrPermanent) {
		t.Fatalf("want permanent provider error, got %v", err)
	}
	if r.str(t, "SELECT status FROM refunds") != "failed" || r.n(t, "SELECT COUNT(*) FROM alerts WHERE kind = 'refund_failed'") != 1 {
		t.Fatal("permanent refund error must fail the refund with an alert")
	}
	r.drain(t)
	if calls != 1 {
		t.Fatalf("permanent refund retried: %d calls", calls)
	}
	if o, _ := r.status(t, orderID); o != "paid" {
		t.Fatalf("order %s", o)
	}
}

type permIssuer struct {
	taxdocs.Issuer
	calls int
}

func (p *permIssuer) Issue(context.Context, taxdocs.Document) (taxdocs.Result, error) {
	p.calls++
	return taxdocs.Result{}, fmt.Errorf("%w: receipt needs the buyer email", payments.ErrPermanent)
}

// A tax document rejected with ErrPermanent is failed with an alert on
// the first attempt instead of after the cap.
func TestTaxDocPermanentFailsAtOnce(t *testing.T) {
	r, iss := docsRig(t)
	p := &permIssuer{Issuer: iss}
	r.svc.Issuer = p
	r.paid(t, "k")
	r.drain(t)
	if p.calls != 1 {
		t.Fatalf("permanent issuer error retried: %d calls", p.calls)
	}
	if r.str(t, "SELECT status || '/' || attempts FROM tax_documents") != "failed/1" || r.n(t, "SELECT COUNT(*) FROM alerts WHERE kind = 'taxdoc_failed'") != 1 {
		t.Fatal("failed document must raise an alert")
	}
}
