package sqlstore

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/fastygo/market/internal/ordering"
	"github.com/fastygo/market/internal/payments"
	"github.com/fastygo/market/internal/platform/money"
	"github.com/fastygo/market/internal/taxdocs"
)

// This file is the apply side of the money path: one transaction per
// provider answer, with every in-tx effect (ADR-0007 "Effects").

func loadPay(ctx context.Context, where string, p P) (payRow, error) {
	var r payRow
	err := one(ctx, &r, paySelect+where, p)
	if errors.Is(err, sql.ErrNoRows) {
		return r, ordering.ErrNotFound
	}
	return r, err
}

func orderStatus(ctx context.Context, orderID string) (ordering.OrderStatus, error) {
	var s string
	err := one(ctx, &s, "SELECT status FROM orders WHERE id = {:id}", P{"id": orderID})
	return ordering.OrderStatus(s), err
}

// moveOrder applies the order side of a payment status (conditional on the
// current status_version, read in the same tx).
func moveOrder(ctx context.Context, orderID string, p ordering.PaymentStatus, now time.Time) (ordering.OrderStatus, error) {
	var o struct {
		Status string `db:"status"`
		V      int    `db:"version"`
	}
	if err := one(ctx, &o, "SELECT status, version FROM orders WHERE id = {:id}", P{"id": orderID}); err != nil {
		return "", err
	}
	to, changed, err := ordering.OrderOnPayment(ordering.OrderStatus(o.Status), p)
	if err != nil || !changed {
		return to, err
	}
	return to, setOrder(ctx, orderID, o.Status, o.V, to, now)
}

func setOrder(ctx context.Context, orderID, from string, version int, to ordering.OrderStatus, now time.Time) error {
	set := ""
	switch to {
	case ordering.OrderPaid:
		set = ", paid_at = {:now}"
	case ordering.OrderCancelled:
		set = ", cancelled_at = {:now}, cancel_reason = CASE WHEN cancel_reason = 'timeout_requested' THEN cancel_reason ELSE 'provider_canceled' END"
	}
	return exec(ctx, `UPDATE orders SET status = {:to}, version = version + 1, updated_at = {:now}`+set+
		` WHERE id = {:id} AND status = {:from} AND version = {:v}`,
		P{"id": orderID, "from": from, "v": version, "to": string(to), "now": stamp(now)})
}

func setPayment(ctx context.Context, paymentID string, to ordering.PaymentStatus, now time.Time) (bool, error) {
	var p struct {
		Status string `db:"status"`
		V      int    `db:"version"`
	}
	if err := one(ctx, &p, "SELECT status, version FROM payments WHERE id = {:id}", P{"id": paymentID}); err != nil {
		return false, err
	}
	changed, err := ordering.PaymentTransition(ordering.PaymentStatus(p.Status), to)
	if err != nil || !changed {
		return false, err
	}
	return true, exec(ctx, `UPDATE payments SET status = {:to}, version = version + 1, updated_at = {:now}
		WHERE id = {:id} AND status = {:from} AND version = {:v}`,
		P{"to": string(to), "now": stamp(now), "id": paymentID, "from": p.Status, "v": p.V})
}

func setEntitlements(ctx context.Context, orderID, to string, from []string, now time.Time) error {
	p := P{"o": orderID, "to": to, "now": stamp(now)}
	in := ""
	for i, f := range from {
		k := fmt.Sprintf("f%d", i)
		p[k] = f
		if in != "" {
			in += ","
		}
		in += "{:" + k + "}"
	}
	_, err := execN(ctx, `UPDATE entitlements SET status = {:to}, updated_at = {:now}
		WHERE order_line_id IN (SELECT id FROM order_lines WHERE order_id = {:o}) AND status IN (`+in+`)`, p)
	return err
}

func alert(ctx context.Context, kind, refType, refID, msg string) error {
	n, err := count(ctx, "SELECT COUNT(*) FROM alerts WHERE kind = {:k} AND ref_type = {:t} AND ref_id = {:id}", P{"k": kind, "t": refType, "id": refID})
	if err != nil || n > 0 {
		return err
	}
	slog.Warn("alert", "kind", kind, "ref_type", refType, "ref_id", refID, "message", msg)
	_, err = newRecord(ctx, "alerts", map[string]any{"kind": kind, "ref_type": refType, "ref_id": refID, "message": truncate(msg, 500)})
	return err
}

func outbox(ctx context.Context, topic, key string, payload any, now time.Time) error {
	n, err := count(ctx, "SELECT COUNT(*) FROM outbox WHERE idempotency_key = {:k}", P{"k": key})
	if err != nil || n > 0 {
		return err
	}
	_, err = newRecord(ctx, "outbox", map[string]any{"topic": topic, "idempotency_key": key, "payload": payload,
		"status": "pending", "attempts": 0, "next_attempt_at": ms(now)})
	return err
}

// ApplyPayment implements ordering.Store: the provider status (from
// FetchPayment or CancelPayment) moves the payment and the order and writes
// the effects in the same transaction.
func (s *Orders) ApplyPayment(ctx context.Context, provider string, st payments.Status, now time.Time) (ordering.Applied, error) {
	var a ordering.Applied
	err := runTx(ctx, "payment.apply", func(ctx context.Context) error {
		r, err := loadPay(ctx, "WHERE p.provider = {:pr} AND p.provider_payment_id = {:id}", P{"pr": provider, "id": st.ProviderPaymentID})
		if err != nil {
			return err
		}
		prev := ordering.PaymentStatus(r.Status)
		to := ordering.PaymentStatus(st.State)
		a = ordering.Applied{OrderID: r.Order, Payment: prev, Order: ordering.OrderStatus(r.OStatus)}
		changed, err := setPayment(ctx, r.ID, to, now)
		if err != nil {
			return err
		}
		if changed {
			a.Payment, a.Changed = to, true
		}
		n := 0
		switch a.Payment {
		case ordering.PaymentSucceeded:
			n, err = s.onSucceeded(ctx, r, st, now)
		case ordering.PaymentDisputed:
			if changed {
				err = s.onDisputed(ctx, r, now)
			}
		case ordering.PaymentRefunded:
			if changed {
				err = s.onRefunded(ctx, r, prev, now)
			}
		case ordering.PaymentCanceled, ordering.PaymentFailed:
			_, err = moveOrder(ctx, r.Order, a.Payment, now)
		case ordering.PaymentPending:
			_, err = moveOrder(ctx, r.Order, a.Payment, now)
		}
		if err != nil {
			return err
		}
		a.EffectsWritten = n
		o, err := orderStatus(ctx, r.Order)
		if o != a.Order {
			a.Order, a.Changed = o, true
		}
		return err
	})
	return a, err
}

// onSucceeded: money arrived. Sale effects (ledger, receipt) always; the
// order becomes paid with delivery (entitlements, email) when it can be
// completed, otherwise refund_pending with an automatic full refund.
func (s *Orders) onSucceeded(ctx context.Context, r payRow, st payments.Status, now time.Time) (int, error) {
	o, err := orderStatus(ctx, r.Order)
	if err != nil {
		return 0, err
	}
	switch o {
	case ordering.OrderPending, ordering.OrderAwaitingPayment, ordering.OrderCancelled:
		amountOK := st.Amount.Currency == "" || (st.Amount.Minor == r.Amount && st.Amount.Currency == r.Currency)
		ps, err := productStates(ctx, r.Order)
		if err != nil {
			return 0, err
		}
		if ok, why := ordering.Completable(amountOK, ps); !ok {
			var v int
			if err := one(ctx, &v, "SELECT version FROM orders WHERE id = {:id}", P{"id": r.Order}); err != nil {
				return 0, err
			}
			if err := setOrder(ctx, r.Order, string(o), v, ordering.OrderRefundPending, now); err != nil {
				return 0, err
			}
			amount := r.Amount
			if !amountOK && st.Amount.Currency == r.Currency {
				amount = st.Amount.Minor
			}
			if _, err := requestRefundTx(ctx, r, ordering.ReasonNotCompletable, why, "system", amount, now); err != nil {
				return 0, err
			}
			if err := alert(ctx, "not_completable", "order", r.Order, why); err != nil {
				return 0, err
			}
			return s.saleEffects(ctx, r, now)
		}
		if _, err := moveOrder(ctx, r.Order, ordering.PaymentSucceeded, now); err != nil {
			return 0, err
		}
	case ordering.OrderDisputed: // dispute won
		if _, err := moveOrder(ctx, r.Order, ordering.PaymentSucceeded, now); err != nil {
			return 0, err
		}
		if err := setEntitlements(ctx, r.Order, ordering.EntitlementActive, []string{ordering.EntitlementDisputed}, now); err != nil {
			return 0, err
		}
	}
	n, err := s.saleEffects(ctx, r, now)
	if err != nil {
		return n, err
	}
	if o, err = orderStatus(ctx, r.Order); err != nil || o != ordering.OrderPaid {
		return n, err
	}
	m, err := deliveryEffects(ctx, r.Order, now)
	return n + m, err
}

func (s *Orders) onDisputed(ctx context.Context, r payRow, now time.Time) error {
	if _, err := moveOrder(ctx, r.Order, ordering.PaymentDisputed, now); err != nil {
		return err
	}
	if err := setEntitlements(ctx, r.Order, ordering.EntitlementDisputed, []string{ordering.EntitlementActive}, now); err != nil {
		return err
	}
	return alert(ctx, "dispute_opened", "payment", r.ID, "chargeback opened; downloads suspended")
}

// onRefunded: the provider reports the money returned. A pending refund
// row is confirmed; from disputed without a refund it is a lost dispute;
// otherwise a refund made outside the engine is recorded.
func (s *Orders) onRefunded(ctx context.Context, r payRow, prev ordering.PaymentStatus, now time.Time) error {
	var refID string
	err := one(ctx, &refID, "SELECT id FROM refunds WHERE payment_id = {:p} AND status = 'pending'", P{"p": r.ID})
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	if refID != "" {
		return s.completeRefund(ctx, r, refID, "", now)
	}
	reason := ordering.ReasonProviderInitiated
	if prev == ordering.PaymentDisputed {
		reason = ordering.ReasonDisputeLost
	}
	ref, err := insertRefund(ctx, r, reason, "reported by the provider", "provider", r.Amount, "succeeded", now)
	if err != nil {
		return err
	}
	return s.completeRefund(ctx, r, ref, "", now)
}

// completeRefund writes the refund effects: refund succeeded, payment and
// order refunded, entitlements refunded (revoked for a lost dispute),
// ledger reversal of the sale txn, return tax document.
func (s *Orders) completeRefund(ctx context.Context, r payRow, refundID, providerRefundID string, now time.Time) error {
	var ref struct {
		Reason string `db:"reason"`
	}
	if err := one(ctx, &ref, "SELECT reason FROM refunds WHERE id = {:id}", P{"id": refundID}); err != nil {
		return err
	}
	if _, err := execN(ctx, `UPDATE refunds SET status = 'succeeded', provider_refund_id = CASE WHEN {:prid} != '' THEN {:prid} ELSE provider_refund_id END,
		updated_at = {:now} WHERE id = {:id} AND status IN ('pending', 'succeeded')`, P{"id": refundID, "prid": providerRefundID, "now": stamp(now)}); err != nil {
		return err
	}
	if _, err := setPayment(ctx, r.ID, ordering.PaymentRefunded, now); err != nil {
		return err
	}
	if _, err := moveOrder(ctx, r.Order, ordering.PaymentRefunded, now); err != nil {
		return err
	}
	entTo, txn := ordering.EntitlementRefunded, ordering.RefundTxnID(r.ID, refundID)
	if ref.Reason == ordering.ReasonDisputeLost {
		n, err := count(ctx, "SELECT COUNT(DISTINCT txn_id) FROM ledger_entries WHERE ref_type = 'dispute' AND txn_id LIKE {:p}", P{"p": "pay:" + r.ID + ":dispute:%"})
		if err != nil {
			return err
		}
		entTo, txn = ordering.EntitlementRevoked, ordering.DisputeTxnID(r.ID, n+1)
	}
	if err := setEntitlements(ctx, r.Order, entTo, []string{ordering.EntitlementActive, ordering.EntitlementDisputed}, now); err != nil {
		return err
	}
	if err := reverseSale(ctx, r.ID, txn, refundID, ref.Reason == ordering.ReasonDisputeLost); err != nil {
		return err
	}
	if s.TaxDocs != nil {
		if kind, op, ok := s.TaxDocs.ForRefund(); ok {
			return s.insertTaxDoc(ctx, kind, op, r, refundID, now)
		}
	}
	return nil
}

func reverseSale(ctx context.Context, paymentID, txn, refundID string, dispute bool) error {
	n, err := count(ctx, "SELECT COUNT(*) FROM ledger_entries WHERE txn_id = {:t}", P{"t": txn})
	if err != nil || n > 0 {
		return err
	}
	var rows []struct {
		Account  string `db:"account"`
		Seller   string `db:"seller"`
		Amount   int64  `db:"amount_minor"`
		Currency string `db:"currency"`
	}
	if err := all(ctx, &rows, "SELECT account, COALESCE(seller_id, '') AS seller, amount_minor, currency FROM ledger_entries WHERE txn_id = {:t}", P{"t": ordering.PaymentTxnID(paymentID)}); err != nil {
		return err
	}
	sale := make([]ordering.Entry, len(rows))
	for i, e := range rows {
		sale[i] = ordering.Entry{Account: e.Account, Seller: e.Seller, Amount: e.Amount, Currency: e.Currency}
	}
	refType := "refund"
	if dispute {
		refType = "dispute"
	}
	for _, e := range ordering.Reverse(sale, txn, refType, refundID) {
		if _, err := newRecord(ctx, "ledger_entries", map[string]any{"txn_id": e.TxnID, "account": e.Account, "seller": e.Seller,
			"amount_minor": e.Amount, "currency": e.Currency, "ref_type": e.RefType, "ref_id": e.RefID}); err != nil {
			return err
		}
	}
	return nil
}

func productStates(ctx context.Context, orderID string) ([]ordering.ProductState, error) {
	var rows []struct {
		Status string `db:"status"`
		Rel    int    `db:"rel"`
	}
	err := all(ctx, &rows, `SELECT COALESCE(`+pbProductStatus+`, 'missing') AS status,
		(SELECT COUNT(*) FROM product_releases r WHERE r.product_id = i.product_id AND r.status = 'published' AND r.storage_key != '') AS rel
		FROM order_lines i LEFT JOIN entries p ON p.id = i.product_id LEFT JOIN product_details d ON d.entry_id = p.id
		WHERE i.order_id = {:o}`, P{"o": orderID})
	out := make([]ordering.ProductState, len(rows))
	for i, r := range rows {
		out[i] = ordering.ProductState{Status: r.Status, HasPublishedRel: r.Rel > 0}
	}
	return out, err
}

type itemRow struct {
	ID            string `db:"id"`
	Seller        string `db:"seller"`
	Product       string `db:"product"`
	LicenseType   string `db:"license_type"`
	Title         string `db:"title_snapshot"`
	Qty           int    `db:"qty"`
	UnitPrice     int64  `db:"unit_price_minor"`
	LineMinor     int64  `db:"line_minor"`
	TaxMinor      int64  `db:"tax_minor"`
	TaxMode       string `db:"tax_mode"`
	TaxCode       string `db:"tax_code"`
	SaleModel     string `db:"sale_model"`
	Commission    int64  `db:"commission_minor"`
	SupportMonths int    `db:"support_months"`
	Offer         string `db:"offer"`
}

type orderRow struct {
	Buyer    string `db:"customer_id"`
	Email    string `db:"customer_email"`
	Currency string `db:"currency"`
	Number   string `db:"number"`
	Region   string `db:"region"`
	Total    int64  `db:"total_minor"`
}

func loadOrder(ctx context.Context, orderID string) (orderRow, []itemRow, error) {
	var o orderRow
	if err := one(ctx, &o, "SELECT COALESCE(customer_id, '') AS customer_id, customer_email, currency, number, region, total_minor FROM orders WHERE id = {:id}", P{"id": orderID}); err != nil {
		return o, nil, err
	}
	var items []itemRow
	err := all(ctx, &items, `SELECT id, seller_id AS seller, product_id AS product, license_type, title AS title_snapshot, quantity AS qty, unit_price_minor, total_minor AS line_minor, tax_minor,
		tax_mode, tax_code, sale_model, commission_minor, support_months, offer_id AS offer FROM order_lines WHERE order_id = {:id} ORDER BY id`, P{"id": orderID})
	return o, items, err
}

// saleEffects: the payment's ledger txn and its sale tax document; each
// guarded by its unique key, so a replay is a no-op.
func (s *Orders) saleEffects(ctx context.Context, r payRow, now time.Time) (int, error) {
	ord, items, err := loadOrder(ctx, r.Order)
	if err != nil {
		return 0, err
	}
	written := 0
	txn := ordering.PaymentTxnID(r.ID)
	n, err := count(ctx, "SELECT COUNT(*) FROM ledger_entries WHERE txn_id = {:t}", P{"t": txn})
	if err != nil {
		return 0, err
	}
	if n == 0 {
		lines := make([]ordering.Line, len(items))
		for i, it := range items {
			lines[i] = ordering.Line{LineMinor: it.LineMinor, TaxMinor: it.TaxMinor, Commission: it.Commission,
				Tax:   ordering.TaxResolution{Mode: ordering.TaxMode(it.TaxMode)},
				Offer: ordering.Offer{SellerID: it.Seller, SaleModel: ordering.SaleModel(it.SaleModel)}}
		}
		entries := ordering.PostPayment(r.ID, ord.Currency, lines, nil)
		if !ordering.Balanced(entries) {
			return 0, fmt.Errorf("pb: unbalanced ledger txn %s", txn)
		}
		for _, e := range entries {
			if _, err := newRecord(ctx, "ledger_entries", map[string]any{"txn_id": e.TxnID, "account": e.Account, "seller": e.Seller,
				"amount_minor": e.Amount, "currency": e.Currency, "ref_type": e.RefType, "ref_id": e.RefID}); err != nil {
				return written, err
			}
			written++
		}
	}
	if s.TaxDocs != nil {
		if kind, op, ok := s.TaxDocs.ForSale(); ok {
			before, _ := count(ctx, "SELECT COUNT(*) FROM tax_documents WHERE payment_id = {:p}", P{"p": r.ID})
			if err := s.insertTaxDoc(ctx, kind, op, r, "", now); err != nil {
				return written, err
			}
			after, _ := count(ctx, "SELECT COUNT(*) FROM tax_documents WHERE payment_id = {:p}", P{"p": r.ID})
			written += after - before
		}
	}
	return written, nil
}

// deliveryEffects: entitlements and the purchase email (paid orders only).
func deliveryEffects(ctx context.Context, orderID string, now time.Time) (int, error) {
	ord, items, err := loadOrder(ctx, orderID)
	if err != nil {
		return 0, err
	}
	written := 0
	for _, it := range items {
		n, err := count(ctx, "SELECT COUNT(*) FROM entitlements WHERE order_line_id = {:id}", P{"id": it.ID})
		if err != nil {
			return written, err
		}
		if n > 0 {
			continue
		}
		data := map[string]any{
			"user": ord.Buyer, "seller": it.Seller, "order_item": it.ID, "product": it.Product, "order_id": orderID, "offer_id": it.Offer,
			"license_type": it.LicenseType, "purchase_code": uuid4(), "status": ordering.EntitlementActive,
			"support_months_snapshot": it.SupportMonths, "granted_at": stamp(now),
		}
		if it.SupportMonths > 0 {
			data["support_until"] = stamp(now.AddDate(0, it.SupportMonths, 0))
		}
		if _, err := newRecord(ctx, "entitlements", data); err != nil {
			return written, err
		}
		written++
	}
	// a frozen price was used: the freeze is spent (ADR-0037)
	if _, err := execN(ctx, `UPDATE price_freezes SET status = 'used', used_at = {:t}, used_order = {:o}, updated_at = {:t}
		WHERE status = 'active' AND id IN (SELECT freeze_id FROM order_lines WHERE order_id = {:o} AND freeze_id != '')`, P{"t": stamp(now), "o": orderID}); err != nil {
		return written, err
	}
	before, _ := count(ctx, "SELECT COUNT(*) FROM outbox", nil)
	if err := outbox(ctx, "email.purchase", "email:order:"+orderID+":paid",
		map[string]any{"order_id": orderID, "number": ord.Number, "email": ord.Email}, now); err != nil {
		return written, err
	}
	after, _ := count(ctx, "SELECT COUNT(*) FROM outbox", nil)
	return written + after - before, nil
}

// insertTaxDoc writes a pending document (sale when refundID is empty) and
// its outbox issue command.
func (s *Orders) insertTaxDoc(ctx context.Context, kind taxdocs.Kind, op string, r payRow, refundID string, now time.Time) error {
	q, key := "SELECT COUNT(*) FROM tax_documents WHERE payment_id = {:p} AND kind = {:k} AND refund_id IS NULL", "taxdoc:payment:"+r.ID
	if refundID != "" {
		q, key = "SELECT COUNT(*) FROM tax_documents WHERE refund_id = {:r} AND kind = {:k}", "taxdoc:refund:"+refundID
	}
	n, err := count(ctx, q, P{"p": r.ID, "r": refundID, "k": string(kind)})
	if err != nil || n > 0 {
		return err
	}
	ord, items, err := loadOrder(ctx, r.Order)
	if err != nil {
		return err
	}
	src := make([]taxdocs.SourceLine, len(items))
	seller := ""
	for i, it := range items {
		src[i] = taxdocs.SourceLine{Title: it.Title, Qty: it.Qty, Price: it.UnitPrice, Amount: it.LineMinor, TaxMode: it.TaxMode,
			TaxCode: it.TaxCode, TaxMinor: it.TaxMinor, Agent: it.SaleModel == string(ordering.Agent)}
		seller = it.Seller
	}
	doc, err := taxdocs.Build(s.TaxDocs, kind, op, ord.Currency, ord.Email, ord.Total, src)
	if err != nil {
		return err
	}
	issuer := s.IssuerCode
	if issuer == "" {
		issuer = "none"
	}
	rec, err := newRecord(ctx, "tax_documents", map[string]any{
		"payment": r.ID, "refund": refundID, "order": r.Order, "seller": seller, "region": ord.Region,
		"kind": string(kind), "operation": op, "issuer": issuer, "status": string(taxdocs.StatusPending),
		"lines": doc.Lines, "total_minor": doc.Total, "currency": doc.Currency, "buyer_email": doc.BuyerEmail, "attempts": 0,
	})
	if err != nil {
		return err
	}
	return outbox(ctx, ordering.TopicTaxDoc, key, map[string]any{"doc_id": rec.Id}, now)
}

// SaleDocument implements ordering.Store: the sale tax document built from
// the order snapshot (read only), sent with the payment to providers that
// register it inline. nil when the region needs no document.
func (s *Orders) SaleDocument(ctx context.Context, orderID string) (*taxdocs.Document, error) {
	if s.TaxDocs == nil {
		return nil, nil
	}
	kind, op, ok := s.TaxDocs.ForSale()
	if !ok {
		return nil, nil
	}
	ord, items, err := loadOrder(ctx, orderID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ordering.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	src := make([]taxdocs.SourceLine, len(items))
	for i, it := range items {
		src[i] = taxdocs.SourceLine{Title: it.Title, Qty: it.Qty, Price: it.UnitPrice, Amount: it.LineMinor, TaxMode: it.TaxMode,
			TaxCode: it.TaxCode, TaxMinor: it.TaxMinor, Agent: it.SaleModel == string(ordering.Agent)}
	}
	doc, err := taxdocs.Build(s.TaxDocs, kind, op, ord.Currency, ord.Email, ord.Total, src)
	if err != nil {
		return nil, err
	}
	doc.IdempotencyKey = "taxdoc:order:" + orderID
	return &doc, nil
}

// ReplayEffects implements ordering.Store (reconciliation step 3).
func (s *Orders) ReplayEffects(ctx context.Context, orderID string, now time.Time) (ordering.Applied, error) {
	var a ordering.Applied
	err := runTx(ctx, "payment.replay", func(ctx context.Context) error {
		r, err := loadPay(ctx, `WHERE p.order_id = {:o} AND p.status = 'succeeded'`, P{"o": orderID})
		if err != nil {
			return err
		}
		a = ordering.Applied{OrderID: orderID, Order: ordering.OrderStatus(r.OStatus), Payment: ordering.PaymentSucceeded}
		n, err := s.saleEffects(ctx, r, now)
		if err != nil || a.Order != ordering.OrderPaid {
			a.EffectsWritten = n
			return err
		}
		m, err := deliveryEffects(ctx, orderID, now)
		a.EffectsWritten = n + m
		return err
	})
	return a, err
}

// insertRefund writes a refunds row; the key is unique per attempt.
func insertRefund(ctx context.Context, r payRow, reason, note, by string, amount int64, status string, now time.Time) (string, error) {
	n, err := count(ctx, "SELECT COUNT(*) FROM refunds WHERE payment_id = {:p}", P{"p": r.ID})
	if err != nil {
		return "", err
	}
	var pay struct {
		Provider string `db:"provider"`
		Seller   string `db:"seller_id"`
	}
	if err := one(ctx, &pay, "SELECT provider, seller_id FROM payments WHERE id = {:id}", P{"id": r.ID}); err != nil {
		return "", err
	}
	prov, seller := pay.Provider, pay.Seller
	rec, err := newRecord(ctx, "refunds", map[string]any{
		"payment": r.ID, "order": r.Order, "seller": seller, "amount_minor": amount, "currency": r.Currency,
		"provider": prov, "reason_code": reason, "note": truncate(note, 1000), "idempotency_key": fmt.Sprintf("refund:%s:%d", r.ID, n+1),
		"status": status, "requested_by": by, "attempts": 0,
	})
	if err != nil {
		return "", err
	}
	return rec.Id, nil
}

// requestRefundTx returns the live refund of the payment or creates one
// with its outbox command (in the caller's transaction).
func requestRefundTx(ctx context.Context, r payRow, reason, note, by string, amount int64, now time.Time) (string, error) {
	var id string
	err := one(ctx, &id, "SELECT id FROM refunds WHERE payment_id = {:p} AND status != 'failed'", P{"p": r.ID})
	if err == nil {
		return id, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return "", err
	}
	if id, err = insertRefund(ctx, r, reason, note, by, amount, "pending", now); err != nil {
		return "", err
	}
	return id, outbox(ctx, ordering.TopicRefund, "refund:"+id, map[string]any{"refund_id": id}, now)
}

// RequestRefund implements ordering.Store.
func (s *Orders) RequestRefund(ctx context.Context, orderID, reason, note, by string, now time.Time) (ordering.RefundRef, error) {
	var id string
	err := runTx(ctx, "refund.request", func(ctx context.Context) error {
		r, err := loadPay(ctx, `WHERE p.order_id = {:o} AND p.status IN ('succeeded', 'disputed')`, P{"o": orderID})
		if errors.Is(err, ordering.ErrNotFound) {
			return ordering.ErrNotRefundable
		}
		if err != nil {
			return err
		}
		switch ordering.OrderStatus(r.OStatus) {
		case ordering.OrderPaid, ordering.OrderFulfilled, ordering.OrderDisputed, ordering.OrderRefundPending:
		default:
			return ordering.ErrNotRefundable
		}
		id, err = requestRefundTx(ctx, r, reason, note, by, r.Amount, now)
		return err
	})
	if err != nil {
		return ordering.RefundRef{}, err
	}
	return s.Refund(ctx, id)
}

// Refund implements ordering.Store.
func (s *Orders) Refund(ctx context.Context, id string) (ordering.RefundRef, error) {
	var r struct {
		ID       string `db:"id"`
		Order    string `db:"order_id"`
		Payment  string `db:"payment"`
		Provider string `db:"provider"`
		PPID     string `db:"ppid"`
		Key      string `db:"idempotency_key"`
		Status   string `db:"status"`
		Reason   string `db:"reason"`
		Amount   int64  `db:"amount_minor"`
		Currency string `db:"currency"`
	}
	err := one(ctx, &r, `SELECT r.id, r.order_id AS order_id, r.payment_id AS payment, r.provider, p.provider_payment_id AS ppid,
		r.idempotency_key, r.status, r.reason, r.amount_minor, r.currency
		FROM refunds r JOIN payments p ON p.id = r.payment_id WHERE r.id = {:id}`, P{"id": id})
	if errors.Is(err, sql.ErrNoRows) {
		return ordering.RefundRef{}, ordering.ErrNotFound
	}
	return ordering.RefundRef{ID: r.ID, OrderID: r.Order, PaymentID: r.Payment, Provider: r.Provider, ProviderPaymentID: r.PPID,
		Key: r.Key, Status: r.Status, Reason: r.Reason, Amount: money.Money{Minor: r.Amount, Currency: r.Currency}}, err
}

// ApplyRefund implements ordering.Store.
func (s *Orders) ApplyRefund(ctx context.Context, id string, res payments.RefundResult, callErr error, now time.Time) (ordering.Applied, error) {
	var a ordering.Applied
	err := runTx(ctx, "refund.apply", func(ctx context.Context) error {
		var ref struct {
			Payment string `db:"payment"`
			Status  string `db:"status"`
		}
		if err := one(ctx, &ref, "SELECT payment_id AS payment, status FROM refunds WHERE id = {:id}", P{"id": id}); err != nil {
			return err
		}
		if ref.Status != "pending" {
			return nil
		}
		p := P{"id": id, "now": stamp(now), "prid": res.ProviderRefundID, "err": ""}
		switch {
		case ordering.IsPermanent(callErr):
			// the provider rejected the refund for good: no retry
			p["err"] = truncate(callErr.Error(), 500)
			if err := exec(ctx, `UPDATE refunds SET status = 'failed', attempts = attempts + 1, updated_at = {:now},
				last_error = {:err} WHERE id = {:id}`, p); err != nil {
				return err
			}
			return alert(ctx, "refund_failed", "refund", id, truncate(callErr.Error(), 500))
		case callErr != nil || res.State == payments.StatePending || res.State == "":
			if callErr != nil {
				p["err"] = truncate(callErr.Error(), 500)
			}
			return exec(ctx, `UPDATE refunds SET attempts = attempts + 1, last_error = {:err}, updated_at = {:now},
				provider_refund_id = CASE WHEN {:prid} != '' THEN {:prid} ELSE provider_refund_id END WHERE id = {:id}`, p)
		case res.State == payments.StateSucceeded:
			r, err := loadPay(ctx, "WHERE p.id = {:id}", P{"id": ref.Payment})
			if err != nil {
				return err
			}
			if err := s.completeRefund(ctx, r, id, res.ProviderRefundID, now); err != nil {
				return err
			}
			o, err := orderStatus(ctx, r.Order)
			a = ordering.Applied{OrderID: r.Order, Order: o, Payment: ordering.PaymentRefunded, Changed: true}
			return err
		default:
			if err := exec(ctx, `UPDATE refunds SET status = 'failed', attempts = attempts + 1, updated_at = {:now},
				last_error = 'provider rejected the refund' WHERE id = {:id}`, p); err != nil {
				return err
			}
			return alert(ctx, "refund_failed", "refund", id, "provider rejected the refund")
		}
	})
	return a, err
}

// RequestTimeoutCancels implements ordering.Store.
func (s *Orders) RequestTimeoutCancels(ctx context.Context, now time.Time, olderThan time.Duration) (int, error) {
	n := 0
	err := runTx(ctx, "timeout.request", func(ctx context.Context) error {
		var rows []struct {
			Order    string `db:"order_id"`
			Payment  string `db:"payment_id"`
			Provider string `db:"provider"`
			PPID     string `db:"ppid"`
		}
		if err := all(ctx, &rows, `SELECT o.id AS order_id, p.id AS payment_id, p.provider, p.provider_payment_id AS ppid
			FROM orders o JOIN payments p ON p.order_id = o.id
			WHERE o.status = 'awaiting_payment' AND o.cancel_reason = '' AND o.created_at < {:before}
			  AND p.status = 'pending' AND p.provider_payment_id != '' LIMIT 200`, P{"before": stamp(now.Add(-olderThan))}); err != nil {
			return err
		}
		for _, r := range rows {
			if err := exec(ctx, "UPDATE orders SET cancel_reason = 'timeout_requested', updated_at = {:now} WHERE id = {:id} AND cancel_reason = ''",
				P{"id": r.Order, "now": stamp(now)}); err != nil {
				return err
			}
			if err := outbox(ctx, ordering.TopicCancel, "cancel:"+r.Payment,
				map[string]any{"Provider": r.Provider, "ProviderPaymentID": r.PPID}, now); err != nil {
				return err
			}
			n++
		}
		return nil
	})
	return n, err
}

// TaxDocument implements ordering.Store.
func (s *Orders) TaxDocument(ctx context.Context, id string) (ordering.TaxDoc, error) {
	var r struct {
		ID       string `db:"id"`
		Kind     string `db:"kind"`
		Op       string `db:"operation"`
		Status   string `db:"status"`
		Ext      string `db:"external_id"`
		Lines    string `db:"lines"`
		Total    int64  `db:"total_minor"`
		Currency string `db:"currency"`
		Email    string `db:"buyer_email"`
		Ref      string `db:"provider_ref"`
	}
	err := one(ctx, &r, `SELECT d.id, d.kind, d.operation, d.status, d.external_id, COALESCE(d.lines, '[]') AS lines, d.total_minor, d.currency, d.buyer_email,
		CASE WHEN d.refund_id IS NOT NULL THEN COALESCE(r.provider_refund_id, '') ELSE COALESCE(p.provider_payment_id, '') END AS provider_ref
		FROM tax_documents d LEFT JOIN payments p ON p.id = d.payment_id LEFT JOIN refunds r ON r.id = d.refund_id
		WHERE d.id = {:id}`, P{"id": id})
	if errors.Is(err, sql.ErrNoRows) {
		return ordering.TaxDoc{}, ordering.ErrNotFound
	}
	if err != nil {
		return ordering.TaxDoc{}, err
	}
	d := taxdocs.Document{ID: r.ID, Kind: taxdocs.Kind(r.Kind), Operation: r.Op, Currency: r.Currency, Total: r.Total,
		BuyerEmail: r.Email, IdempotencyKey: "taxdoc:" + r.ID, ProviderRef: r.Ref}
	if err := json.Unmarshal([]byte(r.Lines), &d.Lines); err != nil {
		return ordering.TaxDoc{}, err
	}
	return ordering.TaxDoc{ID: r.ID, Status: r.Status, ExternalID: r.Ext, Doc: d}, nil
}

// ApplyTaxDoc implements ordering.Store.
func (s *Orders) ApplyTaxDoc(ctx context.Context, id string, res taxdocs.Result, callErr error, now time.Time, maxAttempts int) (bool, error) {
	retry := false
	err := runTx(ctx, "taxdoc.apply", func(ctx context.Context) error {
		var d struct {
			Status   string `db:"status"`
			Attempts int    `db:"attempts"`
		}
		if err := one(ctx, &d, "SELECT status, attempts FROM tax_documents WHERE id = {:id}", P{"id": id}); err != nil {
			return err
		}
		if d.Status != string(taxdocs.StatusPending) {
			return nil
		}
		p := P{"id": id, "now": stamp(now)}
		if callErr != nil || res.Status == taxdocs.StatusFailed {
			msg := "register rejected the document"
			if callErr != nil {
				msg = callErr.Error()
			}
			p["err"] = truncate(msg, 500)
			if d.Attempts+1 >= maxAttempts || res.Status == taxdocs.StatusFailed || ordering.IsPermanent(callErr) {
				if err := exec(ctx, `UPDATE tax_documents SET status = 'failed', attempts = attempts + 1, last_error = {:err}, updated_at = {:now} WHERE id = {:id}`, p); err != nil {
					return err
				}
				return alert(ctx, "taxdoc_failed", "tax_document", id, msg)
			}
			retry = true
			return exec(ctx, `UPDATE tax_documents SET attempts = attempts + 1, last_error = {:err}, updated_at = {:now} WHERE id = {:id}`, p)
		}
		attrs, _ := json.Marshal(res.Attrs)
		p["ext"], p["num"], p["attrs"] = res.ExternalID, res.Number, string(attrs)
		if res.Status == taxdocs.StatusIssued {
			return exec(ctx, `UPDATE tax_documents SET status = 'issued', external_id = {:ext}, number = {:num}, attrs = {:attrs},
				issued_at = {:now}, attempts = attempts + 1, last_error = '', updated_at = {:now} WHERE id = {:id}`, p)
		}
		return exec(ctx, `UPDATE tax_documents SET external_id = {:ext}, attempts = attempts + 1, updated_at = {:now} WHERE id = {:id}`, p)
	})
	return retry, err
}
