package sqlstore

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/fastygo/market/internal/ordering"
	"github.com/fastygo/market/internal/payments"
	"github.com/fastygo/market/internal/platform/money"
	"github.com/fastygo/market/internal/taxdocs"
)

// Orders implements ordering.Store on SQL (ADR-0040; ported from platform/pb). Every write
// method is one runTx; no method calls the network.
type Orders struct {
	// TaxDocs is the region document policy (nil: no documents) and
	// IssuerCode names the configured DocumentIssuer.
	TaxDocs    taxdocs.Policy
	IssuerCode string
}

var _ ordering.Store = (*Orders)(nil)

// Store errors.
var (
	ErrProviderID = errors.New("sqlstore: payment already has a different provider id")
)

func uuid4() string {
	var b [16]byte
	_, _ = rand.Read(b[:])
	b[6] = b[6]&0x0f | 0x40
	b[8] = b[8]&0x3f | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
}

// Storefront implements ordering.Store.
func (s *Orders) Storefront(ctx context.Context, code string) (ordering.Storefront, error) {
	var r struct {
		ID        string         `db:"id"`
		Region    string         `db:"region"`
		Currency  string         `db:"currency"`
		Prefix    string         `db:"order_number_prefix"`
		Mode      string         `db:"commerce_mode"`
		Display   string         `db:"tax_display"`
		Providers sql.NullString `db:"enabled_providers"`
	}
	if err := one(ctx, &r, `SELECT id, region, currency, order_number_prefix, commerce_mode, tax_display, enabled_providers
		FROM storefronts WHERE code = {:c}`, P{"c": code}); err != nil {
		return ordering.Storefront{}, ordering.ErrNotFound
	}
	providers := map[string]string{}
	_ = json.Unmarshal([]byte(r.Providers.String), &providers)
	return ordering.Storefront{
		ID: r.ID, Code: code, Region: r.Region, Currency: r.Currency,
		OrderPrefix: r.Prefix, Mode: r.Mode,
		Display: ordering.TaxDisplay(r.Display), Providers: providers,
	}, nil
}

type offerRow struct {
	ID            string `db:"id"`
	Product       string `db:"product"`
	Seller        string `db:"seller"`
	LicenseType   string `db:"license_type"`
	PriceMinor    int64  `db:"price_minor"`
	Currency      string `db:"currency"`
	TaxCategory   string `db:"tax_category"`
	SupportMonths int    `db:"support_months"`
	Active        bool   `db:"active"`
	Slug          string `db:"slug"`
	Title         string `db:"title"`
	Status        string `db:"status"`
	SaleModel     string `db:"sale_model"`
	CommissionBPS int    `db:"commission_bps"`
	TaxProfile    string `db:"tax_profile"`
	Releases      int    `db:"releases"`
	SaleMode      string `db:"sale_mode"`
	Affiliate     bool   `db:"affiliate_enabled"`
}

// Offers implements ordering.Store (read, before any write tx).
func (s *Orders) Offers(ctx context.Context, ids []string) ([]ordering.Offer, error) {
	if len(ids) == 0 || len(ids) > 20 {
		return nil, ordering.ErrNotFound
	}
	p := P{}
	ph := make([]string, len(ids))
	for i, id := range ids {
		k := fmt.Sprintf("o%d", i)
		p[k], ph[i] = id, "{:"+k+"}"
	}
	var rows []offerRow
	err := all(ctx, &rows, `SELECT o.id, o.product_id AS product, o.seller_id AS seller, o.license_type, o.price AS price_minor,
		o.currency, o.tax_category, o.support_months, o.active, p.slug, p.title,
		`+pbProductStatus+` AS status,
		COALESCE(d.sale_mode, '') AS sale_mode, COALESCE(d.affiliate_enabled, 0) AS affiliate_enabled,
		COALESCE(s.sale_model, '') AS sale_model, COALESCE(s.commission_bps, 0) AS commission_bps,
		COALESCE(s.tax_profile, '{}') AS tax_profile,
		(SELECT COUNT(*) FROM product_releases r WHERE r.product_id = o.product_id AND r.status = 'published' AND r.storage_key != '') AS releases
		FROM offers o JOIN entries p ON p.id = o.product_id LEFT JOIN product_details d ON d.entry_id = p.id
		JOIN sellers s ON s.id = o.seller_id
		WHERE o.id IN (`+strings.Join(ph, ",")+`)`, p)
	if err != nil {
		return nil, err
	}
	byID := map[string]offerRow{}
	for _, r := range rows {
		byID[r.ID] = r
	}
	out := make([]ordering.Offer, 0, len(ids))
	for _, id := range ids {
		r, ok := byID[id]
		if !ok {
			return nil, ordering.ErrNotFound
		}
		var prof struct {
			VATPayer *bool `json:"vat_payer"`
		}
		_ = json.Unmarshal([]byte(r.TaxProfile), &prof)
		model := ordering.SaleModel(r.SaleModel)
		if model == "" {
			model = ordering.Principal
		}
		out = append(out, ordering.Offer{
			ID: r.ID, ProductID: r.Product, ProductSlug: r.Slug, ProductTitle: r.Title, SellerID: r.Seller,
			LicenseType: r.LicenseType, LicenseTitle: r.LicenseType, TaxCategory: r.TaxCategory,
			Price: money.Money{Minor: r.PriceMinor, Currency: r.Currency}, SupportMonths: r.SupportMonths,
			Active:           r.Active && r.Releases > 0, // nothing to deliver: not for sale
			ProductPublished: r.Status == "published", SaleModel: model, OnSale: r.SaleMode == "on_sale", Affiliate: r.Affiliate,
			CommissionBPS: r.CommissionBPS, SellerTax: ordering.SellerTax{VATPayer: prof.VATPayer},
		})
	}
	return out, nil
}

type viewRow struct {
	ID         string         `db:"id"`
	Number     string         `db:"number"`
	Status     string         `db:"status"`
	Buyer      string         `db:"customer_id"`
	Total      int64          `db:"total_minor"`
	Currency   string         `db:"currency"`
	PaymentID  sql.NullString `db:"pid"`
	PaymentKey sql.NullString `db:"pkey"`
	PStatus    sql.NullString `db:"pstatus"`
	Provider   sql.NullString `db:"provider"`
	Method     sql.NullString `db:"method"`
	PPID       sql.NullString `db:"ppid"`
	ConfURL    sql.NullString `db:"conf_url"`
}

func orderView(ctx context.Context, orderID string) (ordering.OrderView, error) {
	var r viewRow
	err := one(ctx, &r, `SELECT o.id, o.number, o.status, COALESCE(o.customer_id, '') AS customer_id, o.total_minor, o.currency,
		p.id AS pid, p.idempotency_key AS pkey, p.status AS pstatus, p.provider, p.method,
		p.provider_payment_id AS ppid, p.confirmation_url AS conf_url
		FROM orders o LEFT JOIN payments p ON p.order_id = o.id
		WHERE o.id = {:id} ORDER BY p.created_at DESC, p.attempt DESC LIMIT 1`, P{"id": orderID})
	if errors.Is(err, sql.ErrNoRows) {
		return ordering.OrderView{}, ordering.ErrNotFound
	}
	if err != nil {
		return ordering.OrderView{}, err
	}
	return ordering.OrderView{
		OrderID: r.ID, Number: r.Number, Status: ordering.OrderStatus(r.Status), BuyerID: r.Buyer,
		Total: money.Money{Minor: r.Total, Currency: r.Currency}, PaymentID: r.PaymentID.String,
		PaymentKey: r.PaymentKey.String, PaymentStatus: ordering.PaymentStatus(r.PStatus.String),
		Provider: r.Provider.String, Method: r.Method.String, ProviderPaymentID: r.PPID.String,
		ConfirmationURL: r.ConfURL.String,
	}, nil
}

// PlaceOrder implements ordering.Store: tx 1 of the checkout protocol.
func (s *Orders) PlaceOrder(ctx context.Context, o ordering.NewOrder) (ordering.OrderView, error) {
	var v ordering.OrderView
	err := runTx(ctx, "checkout.place", func(ctx context.Context) error {
		var existing string
		err := one(ctx, &existing, "SELECT id FROM orders WHERE idempotency_key = {:k}", P{"k": o.OrderKey})
		if err == nil {
			v, err = orderView(ctx, existing)
			return err
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		if o.PaidImmediately {
			for _, l := range o.Lines {
				var already string
				err := one(ctx, &already, `SELECT o.id FROM entitlements e
					JOIN order_lines i ON i.id = e.order_line_id
					JOIN orders o ON o.id = i.order_id
					WHERE e.customer_id = {:u} AND e.product_id = {:p} AND e.status = 'active'
					ORDER BY e.granted_at DESC LIMIT 1`, P{"u": o.BuyerID, "p": l.Offer.ProductID})
				if err == nil && already != "" {
					v, err = orderView(ctx, already)
					return err
				}
				if err != nil && !errors.Is(err, sql.ErrNoRows) {
					return err
				}
			}
		}
		year := o.Now.UTC().Format("2006")
		prefix := o.Storefront.OrderPrefix + "-" + year + "-"
		n, err := count(ctx, "SELECT COUNT(*) FROM orders WHERE number LIKE {:p}", P{"p": prefix + "%"})
		if err != nil {
			return err
		}
		orderFields := map[string]any{
			"number": fmt.Sprintf("%s%06d", prefix, n+1), "buyer": o.BuyerID, "buyer_email": o.BuyerEmail,
			"status": string(ordering.OrderPending), "currency": o.Totals.Currency, "storefront": o.Storefront.ID,
			"region": o.Storefront.Region, "subtotal_minor": o.Totals.Subtotal, "discount_minor": o.Totals.Discount,
			"tax_minor": o.Totals.Tax, "total_minor": o.Totals.Sum, "tax_display": string(o.Storefront.Display),
			"idempotency_key": o.OrderKey, "terms_version": o.TermsVersion, "snapshot_digest": o.Digest, "status_version": 1,
		}
		if len(o.Referral) > 0 {
			orderFields["referral"] = o.Referral
		}
		if o.PaidImmediately {
			orderFields["status"] = string(ordering.OrderPaid)
			orderFields["paid_at"] = stamp(o.Now)
		}
		ord, err := newRecord(ctx, "orders", orderFields)
		if err != nil {
			return err
		}
		for _, l := range o.Lines {
			if _, err := newRecord(ctx, "order_items", map[string]any{
				"order": ord.Id, "seller": l.Offer.SellerID, "product": l.Offer.ProductID, "offer": l.Offer.ID,
				"license_type": l.Offer.LicenseType, "title_snapshot": l.Offer.ProductTitle, "product_slug": l.Offer.ProductSlug,
				"license_title": l.Offer.LicenseTitle, "unit_price_minor": l.UnitPrice, "unit_discount_minor": l.UnitDiscount,
				"qty": l.Qty, "line_minor": l.LineMinor, "tax_category": l.Offer.TaxCategory, "tax_rate_bp": l.Tax.RateBP,
				"tax_mode": string(l.Tax.Mode), "tax_code": l.Tax.Code, "tax_minor": l.TaxMinor, "sale_model": string(l.Offer.SaleModel),
				"support_months": l.Offer.SupportMonths, "license_terms_version": l.Offer.LicenseTermsVersion,
				"currency": o.Totals.Currency, "commission_minor": l.Commission, "freeze_id": l.FreezeID,
			}); err != nil {
				return err
			}
		}
		payFields := map[string]any{
			"order": ord.Id, "seller": o.SellerID, "provider": o.Provider, "method": o.Method,
			"status": string(ordering.PaymentCreated), "amount_minor": o.Totals.Sum, "currency": o.Totals.Currency,
			"idempotency_key": o.PaymentKey, "attempt": 1, "legal_entity": o.LegalEntity,
			"status_version": 1, "next_reconcile_at": ms(o.Now.Add(10 * time.Minute)),
		}
		if o.PaidImmediately {
			payFields["status"] = string(ordering.PaymentSucceeded)
			// unique per order: (provider, provider_payment_id) is a
			// unique index, a constant would allow one free order per shop
			payFields["provider_payment_id"] = "free:" + ord.Id
			payFields["next_reconcile_at"] = 0
		}
		if _, err := newRecord(ctx, "payments", payFields); err != nil {
			return err
		}
		for _, c := range o.Consents {
			if _, err := newRecord(ctx, "consents", map[string]any{
				"user": o.BuyerID, "document": c.Document, "version": c.Version,
				"accepted_at": stamp(o.Now), "ip_hash": o.IPHash, "order_key": o.OrderKey,
			}); err != nil {
				return err
			}
		}
		if o.PaidImmediately {
			if _, err := deliveryEffects(ctx, ord.Id, o.Now); err != nil {
				return err
			}
		}
		v, err = orderView(ctx, ord.Id)
		return err
	})
	return v, err
}

// StartNextAttempt implements ordering.Store (ADR-0033).
func (s *Orders) StartNextAttempt(ctx context.Context, orderID, provider, method, sellerID, legalEntity string, now time.Time) (ordering.OrderView, error) {
	var v ordering.OrderView
	err := runTx(ctx, "checkout.retry", func(ctx context.Context) error {
		cur, err := orderView(ctx, orderID)
		if err != nil {
			return err
		}
		if !ordering.CanRetryAttempt(cur.Status, cur.PaymentStatus) {
			v = cur
			return nil
		}
		to, err := ordering.ReopenAfterFailedAttempt(cur.Status)
		if err != nil {
			return err
		}
		var agg struct {
			N        int            `db:"n"`
			Base     sql.NullString `db:"base"`
			Amount   sql.NullInt64  `db:"amount"`
			Currency sql.NullString `db:"currency"`
			Seller   sql.NullString `db:"seller"`
		}
		err = one(ctx, &agg, `SELECT COUNT(*) AS n,
			(SELECT idempotency_key FROM payments WHERE order_id = {:o} ORDER BY created_at ASC, attempt ASC LIMIT 1) AS base,
			(SELECT amount_minor FROM payments WHERE order_id = {:o} ORDER BY created_at DESC, attempt DESC LIMIT 1) AS amount,
			(SELECT currency FROM payments WHERE order_id = {:o} ORDER BY created_at DESC, attempt DESC LIMIT 1) AS currency,
			(SELECT seller_id FROM payments WHERE order_id = {:o} ORDER BY created_at DESC, attempt DESC LIMIT 1) AS seller
			FROM payments WHERE order_id = {:o}`, P{"o": orderID})
		if err != nil {
			return err
		}
		n, base, amount, currency, seller := agg.N, agg.Base.String, agg.Amount.Int64, agg.Currency.String, agg.Seller.String
		attempt := n + 1
		key := base
		if attempt > 1 {
			key = fmt.Sprintf("%s:%d", base, attempt)
		}
		if sellerID == "" {
			sellerID = seller
		}
		if cur.Status != to {
			if err := exec(ctx, `UPDATE orders SET status = {:to}, version = version + 1, updated_at = {:now},
				cancelled_at = NULL, cancel_reason = ''
				WHERE id = {:id} AND status = {:from}`,
				P{"to": string(to), "now": stamp(now), "id": orderID, "from": string(cur.Status)}); err != nil {
				return err
			}
		}
		if _, err := newRecord(ctx, "payments", map[string]any{
			"order": orderID, "seller": sellerID, "provider": provider, "method": method,
			"status": string(ordering.PaymentCreated), "amount_minor": amount, "currency": currency,
			"idempotency_key": key, "attempt": attempt, "legal_entity": legalEntity,
			"status_version": 1, "next_reconcile_at": ms(now.Add(10 * time.Minute)),
		}); err != nil {
			return err
		}
		v, err = orderView(ctx, orderID)
		return err
	})
	return v, err
}

type payRow struct {
	ID       string `db:"id"`
	Order    string `db:"order_id"`
	Status   string `db:"status"`
	Version  int    `db:"version"`
	PPID     string `db:"provider_payment_id"`
	Amount   int64  `db:"amount_minor"`
	Currency string `db:"currency"`
	OStatus  string `db:"ostatus"`
	OVersion int    `db:"oversion"`
}

const paySelect = `SELECT p.id, p.order_id AS order_id, p.status, p.version, p.provider_payment_id,
	p.amount_minor, p.currency, o.status AS ostatus, o.version AS oversion
	FROM payments p JOIN orders o ON o.id = p.order_id `

// AttachProvider implements ordering.Store: tx 2 of the checkout protocol.
func (s *Orders) AttachProvider(ctx context.Context, paymentID, ppid, url string) (ordering.OrderView, error) {
	var v ordering.OrderView
	err := runTx(ctx, "checkout.attach", func(ctx context.Context) error {
		var r payRow
		if err := one(ctx, &r, paySelect+"WHERE p.id = {:id}", P{"id": paymentID}); err != nil {
			return err
		}
		if r.PPID != "" && r.PPID != ppid {
			return ErrProviderID
		}
		now := time.Now()
		if r.Status == string(ordering.PaymentCreated) {
			if err := exec(ctx, `UPDATE payments SET status = 'pending', provider_payment_id = {:ppid}, confirmation_url = {:url},
				version = version + 1, updated_at = {:now}
				WHERE id = {:id} AND status = 'created' AND version = {:v}`,
				P{"ppid": ppid, "url": url, "now": stamp(now), "id": r.ID, "v": r.Version}); err != nil {
				return err
			}
			if _, err := moveOrder(ctx, r.Order, ordering.PaymentPending, now); err != nil {
				return err
			}
		}
		var err error
		v, err = orderView(ctx, r.Order)
		return err
	})
	return v, err
}

// OrderForBuyer implements ordering.Store.
func (s *Orders) OrderForBuyer(ctx context.Context, orderID, buyerID string) (ordering.OrderView, error) {
	v, err := orderView(ctx, orderID)
	if err != nil {
		return v, err
	}
	if v.BuyerID != buyerID {
		return ordering.OrderView{}, ordering.ErrNotFound
	}
	return v, nil
}

// Order implements ordering.Store: an order by id without an owner check
// (the public return page shows only its status).
func (s *Orders) Order(ctx context.Context, orderID string) (ordering.OrderView, error) {
	return orderView(ctx, orderID)
}

// AcceptEvent implements ordering.Store: one short insert into the inbox.
func (s *Orders) AcceptEvent(ctx context.Context, provider string, ev payments.Event, now time.Time) (bool, error) {
	dup := false
	err := runTx(ctx, "inbox.accept", func(ctx context.Context) error {
		n, err := count(ctx, "SELECT COUNT(*) FROM payment_events WHERE provider = {:p} AND event_id = {:e}", P{"p": provider, "e": ev.EventID})
		if err != nil || n > 0 {
			dup = n > 0
			return err
		}
		payload := json.RawMessage(ev.Payload)
		if !json.Valid(payload) {
			b, _ := json.Marshal(string(ev.Payload))
			payload = b
		}
		_, err = newRecord(ctx, "payment_events", map[string]any{
			"provider": provider, "event_id": ev.EventID, "type": ev.Type, "provider_payment_id": ev.ProviderPaymentID,
			"payload": payload, "verified": true, "status": "received", "attempts": 0, "locked_until": 0, "received_at": stamp(now),
		})
		return err
	})
	return dup, err
}

// ClaimEvent implements ordering.Store: received (or expired processing)
// -> processing with a lease, in its own short tx.
func (s *Orders) ClaimEvent(ctx context.Context, now time.Time, lease time.Duration) (ordering.InboxItem, bool, error) {
	var it ordering.InboxItem
	found := false
	err := runTx(ctx, "inbox.claim", func(ctx context.Context) error {
		var r struct {
			ID       string `db:"id"`
			Provider string `db:"provider"`
			PPID     string `db:"provider_payment_id"`
			Attempts int    `db:"attempts"`
		}
		p := P{"now": ms(now)}
		err := one(ctx, &r, `SELECT id, provider, provider_payment_id, attempts FROM payment_events
			WHERE status = 'received' OR (status = 'processing' AND locked_until < {:now})
			ORDER BY created_at LIMIT 1`, p)
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		p["id"], p["until"] = r.ID, ms(now.Add(lease))
		if err := exec(ctx, `UPDATE payment_events SET status = 'processing', locked_until = {:until}, attempts = attempts + 1
			WHERE id = {:id} AND (status = 'received' OR (status = 'processing' AND locked_until < {:now}))`, p); err != nil {
			return err
		}
		it, found = ordering.InboxItem{ID: r.ID, Provider: r.Provider, ProviderPaymentID: r.PPID, Attempts: r.Attempts + 1}, true
		return nil
	})
	return it, found, err
}

// FinishEvent implements ordering.Store.
func (s *Orders) FinishEvent(ctx context.Context, id string, procErr error, now time.Time, maxAttempts int) error {
	return runTx(ctx, "inbox.finish", func(ctx context.Context) error {
		p := P{"id": id, "now": stamp(now), "max": maxAttempts, "err": ""}
		if procErr == nil {
			return exec(ctx, `UPDATE payment_events SET status = 'processed', processed_at = {:now}, error = '', locked_until = 0
				WHERE id = {:id} AND status = 'processing'`, p)
		}
		p["err"] = truncate(procErr.Error(), 500)
		return exec(ctx, `UPDATE payment_events SET status = CASE WHEN attempts >= {:max} THEN 'dead' ELSE 'received' END,
			error = {:err}, locked_until = 0 WHERE id = {:id} AND status = 'processing'`, p)
	})
}

// ClaimOutbox implements ordering.Store.
func (s *Orders) ClaimOutbox(ctx context.Context, now time.Time, lease time.Duration) (ordering.OutboxItem, bool, error) {
	var it ordering.OutboxItem
	found := false
	err := runTx(ctx, "outbox.claim", func(ctx context.Context) error {
		var r struct {
			ID       string `db:"id"`
			Topic    string `db:"topic"`
			Key      string `db:"idempotency_key"`
			Payload  string `db:"payload"`
			Attempts int    `db:"attempts"`
		}
		p := P{"now": ms(now)}
		err := one(ctx, &r, `SELECT id, topic, idempotency_key, payload, attempts FROM outbox
			WHERE (status = 'pending' AND next_attempt_at <= {:now}) OR (status = 'processing' AND locked_until < {:now})
			ORDER BY next_attempt_at LIMIT 1`, p)
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		p["id"], p["until"] = r.ID, ms(now.Add(lease))
		if err := exec(ctx, `UPDATE outbox SET status = 'processing', locked_until = {:until}, attempts = attempts + 1
			WHERE id = {:id} AND ((status = 'pending' AND next_attempt_at <= {:now}) OR (status = 'processing' AND locked_until < {:now}))`, p); err != nil {
			return err
		}
		it, found = ordering.OutboxItem{ID: r.ID, Topic: r.Topic, Key: r.Key, Payload: json.RawMessage(r.Payload), Attempts: r.Attempts + 1}, true
		return nil
	})
	return it, found, err
}

// FinishOutbox implements ordering.Store.
func (s *Orders) FinishOutbox(ctx context.Context, id string, procErr error, now time.Time, maxAttempts int, backoff time.Duration) error {
	return runTx(ctx, "outbox.finish", func(ctx context.Context) error {
		p := P{"id": id, "max": maxAttempts}
		if procErr == nil {
			return exec(ctx, `UPDATE outbox SET status = 'done', last_error = '', locked_until = 0 WHERE id = {:id} AND status = 'processing'`, p)
		}
		p["err"], p["next"] = truncate(procErr.Error(), 500), ms(now.Add(backoff))
		return exec(ctx, `UPDATE outbox SET status = CASE WHEN attempts >= {:max} THEN 'dead' ELSE 'pending' END,
			last_error = {:err}, locked_until = 0, next_attempt_at = {:next} WHERE id = {:id} AND status = 'processing'`, p)
	})
}

// ReconcileCandidates implements ordering.Store (read only).
func (s *Orders) ReconcileCandidates(ctx context.Context, now time.Time, olderThan time.Duration) ([]ordering.Candidate, error) {
	var rows []struct {
		Kind     string `db:"kind"`
		Order    string `db:"order_id"`
		Payment  string `db:"payment_id"`
		Key      string `db:"pkey"`
		Provider string `db:"provider"`
		Method   string `db:"method"`
		PPID     string `db:"ppid"`
		Amount   int64  `db:"amount_minor"`
		Currency string `db:"currency"`
	}
	p := P{"before": stamp(now.Add(-olderThan)), "recent": stamp(now.Add(-7 * 24 * time.Hour))}
	err := all(ctx, &rows, `
		SELECT CASE WHEN p.provider_payment_id = '' THEN 'attach' ELSE 'fetch' END AS kind,
		       p.order_id AS order_id, p.id AS payment_id, p.idempotency_key AS pkey, p.provider, p.method,
		       p.provider_payment_id AS ppid, p.amount_minor, p.currency
		FROM payments p WHERE p.status IN ('created', 'pending') AND p.created_at < {:before}
		UNION ALL
		SELECT 'fetch', p.order_id, p.id, p.idempotency_key, p.provider, p.method, p.provider_payment_id, p.amount_minor, p.currency
		FROM payments p JOIN orders o ON o.id = p.order_id
		WHERE p.status IN ('canceled', 'failed') AND p.provider_payment_id != '' AND o.status = 'cancelled' AND p.updated_at > {:recent}
		UNION ALL
		SELECT 'replay', o.id, p.id, '', p.provider, p.method, p.provider_payment_id, p.amount_minor, p.currency
		FROM orders o JOIN payments p ON p.order_id = o.id AND p.status = 'succeeded'
		WHERE o.status IN ('paid', 'refund_pending') AND (
		  NOT EXISTS (SELECT 1 FROM ledger_entries l WHERE l.txn_id = 'pay:' || p.id || ':succeeded')
		  OR (o.status = 'paid' AND EXISTS (SELECT 1 FROM order_lines i WHERE i.order_id = o.id AND NOT EXISTS (SELECT 1 FROM entitlements e WHERE e.order_line_id = i.id))))
		LIMIT 500`, p)
	if err != nil {
		return nil, err
	}
	out := make([]ordering.Candidate, len(rows))
	for i, r := range rows {
		out[i] = ordering.Candidate{Kind: r.Kind, OrderID: r.Order, PaymentID: r.Payment, PaymentKey: r.Key,
			Provider: r.Provider, Method: r.Method, ProviderPaymentID: r.PPID, Amount: money.Money{Minor: r.Amount, Currency: r.Currency}}
	}
	// refunds still pending at the provider, documents pending at an
	// async register (the first attempts belong to the outbox)
	var extra []struct {
		Kind  string `db:"kind"`
		ID    string `db:"id"`
		Order string `db:"order_id"`
	}
	err = all(ctx, &extra, `
		SELECT 'refund' AS kind, r.id, r.order_id AS order_id FROM refunds r WHERE r.status = 'pending' AND r.updated_at < {:before}
		UNION ALL
		SELECT 'taxdoc', d.id, d.order_id FROM tax_documents d WHERE d.status = 'pending' AND d.external_id != '' AND d.updated_at < {:before}
		LIMIT 500`, p)
	for _, e := range extra {
		c := ordering.Candidate{Kind: e.Kind, OrderID: e.Order}
		if e.Kind == ordering.ReconcileRefund {
			c.RefundID = e.ID
		} else {
			c.DocID = e.ID
		}
		out = append(out, c)
	}
	return out, err
}

// pbProductStatus rebuilds the PocketBase product status of entries p + product_details d (the
// domain packages still speak it): unlisted is published with listed = 0; in_review and rejected
// live in review_state (internal/codexmap).
const pbProductStatus = `CASE WHEN p.status = 'published' AND d.listed = 0 THEN 'unlisted'
	WHEN p.review_state = 'in_review' THEN 'in_review' WHEN p.review_state = 'rejected' THEN 'rejected' ELSE p.status END`
