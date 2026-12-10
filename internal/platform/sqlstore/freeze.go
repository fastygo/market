package sqlstore

import (
	"context"
	"database/sql"
	"errors"
	"github.com/fastygo/market/internal/authoring"
	"strings"
	"time"

	"github.com/fastygo/market/internal/account"
	"github.com/fastygo/market/internal/freeze"
	"github.com/fastygo/market/internal/ordering"
	"github.com/fastygo/market/internal/platform/money"
)

// Freezes is the price freeze store (ADR-0037).
type Freezes struct {
	Now func() time.Time
}

func (f *Freezes) now() time.Time {
	if f.Now != nil {
		return f.Now()
	}
	return time.Now()
}

// Request implements the freeze form: one pending freeze per email (an
// older pending one is canceled), none while the email has an active one.
func (f *Freezes) Request(ctx context.Context, req freeze.Request) (freeze.Outcome, error) {
	email, err := account.NormalizeEmail(req.Email)
	if err != nil {
		return freeze.Outcome{}, freeze.ErrBadRequest
	}
	p, err := findFirstByData(ctx, "products", "slug", req.ProductSlug)
	if err != nil || p.GetString("status") != "published" {
		return freeze.Outcome{}, freeze.ErrNotFrozen
	}
	if p.GetString("sale_mode") == freeze.ModeOnSale {
		return freeze.Outcome{}, freeze.ErrOnSale
	}
	offer, err := findFirst(ctx, "offers", "product = {:p} && license_type = 'regular' && active = true", P{"p": p.Id})
	if err != nil || offer.GetInt("price_minor") <= 0 {
		return freeze.Outcome{}, freeze.ErrNotFrozen // free items have no price to freeze
	}
	now := f.now()
	out := freeze.Outcome{Email: email}
	err = runTx(ctx, "tx", func(ctx context.Context) error {
		if act, err := findFirst(ctx, "price_freezes", "email = {:e} && status = 'active'", P{"e": email}); err == nil {
			out.Kind = freeze.OutcomeHasActive
			if items := freezeItems(ctx, act.Id); len(items) > 0 {
				out.Item = items[0]
			}
			return nil
		}
		if _, err := execN(ctx, `UPDATE price_freezes SET status = 'canceled', canceled_at = {:t}, note = 'replaced by a new request', token_hash = ''
			WHERE email = {:e} AND status = 'pending'`, P{"e": email, "t": stamp(now)}); err != nil {
			return err
		}
		token, hash, err := freeze.NewToken()
		if err != nil {
			return err
		}
		data := map[string]any{"email": email, "status": freeze.Pending, "token_hash": hash,
			"token_expires": stamp(now.Add(freeze.TokenTTL)), "marketing_consent": req.Marketing, "ip_hash": req.IPHash}
		if req.Marketing {
			data["consent_at"] = stamp(now)
		}
		if req.UserID != "" {
			data["user"] = req.UserID
		}
		fr, err := newRecord(ctx, "price_freezes", data)
		if err != nil {
			return err
		}
		if _, err := newRecord(ctx, "price_freeze_items", map[string]any{"freeze": fr.Id, "product": p.Id, "offer": offer.Id,
			"license_type": "regular", "price_minor": offer.GetInt("price_minor"), "currency": offer.GetString("currency")}); err != nil {
			return err
		}
		out.Kind, out.Token, out.Expiry = freeze.OutcomeConfirm, token, now.Add(freeze.TokenTTL)
		out.Item = freeze.Item{ProductID: p.Id, ProductSlug: p.GetString("slug"), Title: p.GetString("title"), License: "regular",
			Price: money.Money{Minor: int64(offer.GetInt("price_minor")), Currency: offer.GetString("currency")}, From: p.GetBool("price_from")}
		return nil
	})
	return out, err
}

func freezeItems(ctx context.Context, freezeID string) []freeze.Item {
	var rows []struct {
		Product  string `db:"product"`
		Slug     string `db:"slug"`
		Title    string `db:"title"`
		License  string `db:"license_type"`
		Price    int64  `db:"price_minor"`
		Currency string `db:"currency"`
		From     bool   `db:"price_from"`
	}
	_ = all(ctx, &rows, `SELECT i.product_id AS product, COALESCE(p.slug, '') AS slug, COALESCE(p.title, '') AS title, i.license_type, i.price_minor, i.currency,
		COALESCE(d.price_from, 0) AS price_from
		FROM price_freeze_items i LEFT JOIN entries p ON p.id = i.product_id LEFT JOIN product_details d ON d.entry_id = p.id
		WHERE i.freeze_id = {:f} ORDER BY i.created_at`, P{"f": freezeID})
	out := make([]freeze.Item, 0, len(rows))
	for _, r := range rows {
		out = append(out, freeze.Item{ProductID: r.Product, ProductSlug: r.Slug, Title: r.Title, License: r.License,
			Price: money.Money{Minor: r.Price, Currency: r.Currency}, From: r.From})
	}
	return out
}

func freezeOf(ctx context.Context, r *rec) freeze.Freeze {
	return freeze.Freeze{ID: r.Id, Email: r.GetString("email"), Status: r.GetString("status"), Note: r.GetString("note"),
		DecidedBy: r.GetString("decided_by"), UsedOrder: r.GetString("used_order"), Marketing: r.GetBool("marketing_consent"),
		Items: freezeItems(ctx, r.Id), Created: r.GetDateTime("created"), Confirmed: r.GetDateTime("confirmed_at"),
		Expires: r.GetDateTime("token_expires"), Used: r.GetDateTime("used_at"), Canceled: r.GetDateTime("canceled_at")}
}

func (f *Freezes) pendingByToken(ctx context.Context, token string) (*rec, error) {
	if token == "" || len(token) > 100 {
		return nil, freeze.ErrNotFound
	}
	r, err := findFirst(ctx, "price_freezes", "token_hash = {:h} && status = 'pending'", P{"h": freeze.HashToken(token)})
	if err != nil {
		return nil, freeze.ErrNotFound
	}
	if !f.now().Before(r.GetDateTime("token_expires")) {
		return nil, freeze.ErrExpired
	}
	return r, nil
}

// ByToken returns the pending freeze of a confirmation link.
func (f *Freezes) ByToken(ctx context.Context, token string) (freeze.Freeze, error) {
	r, err := f.pendingByToken(ctx, token)
	if err != nil {
		return freeze.Freeze{}, err
	}
	return freezeOf(ctx, r), nil
}

// Confirm activates the freeze of a confirmation link (one active freeze
// per email; the token works once).
func (f *Freezes) Confirm(ctx context.Context, token string) (freeze.Freeze, error) {
	var out freeze.Freeze
	err := runTx(ctx, "tx", func(ctx context.Context) error {
		r, err := f.pendingByToken(ctx, token)
		if err != nil {
			return err
		}
		n, err := count(ctx, "SELECT COUNT(*) FROM price_freezes WHERE email = {:e} AND status = 'active'", P{"e": r.GetString("email")})
		if err != nil {
			return err
		}
		if n > 0 {
			return freeze.ErrHasActive
		}
		r.Set("status", freeze.Active)
		r.Set("confirmed_at", stamp(f.now()))
		r.Set("token_hash", "")
		if err := save(ctx, r); err != nil {
			return err
		}
		out = freezeOf(ctx, r)
		return nil
	})
	return out, err
}

// ActiveLines returns the frozen prices of an email (checkout).
func (f *Freezes) ActiveLines(ctx context.Context, email string) ([]freeze.Line, error) {
	e, err := account.NormalizeEmail(email)
	if err != nil {
		return nil, nil
	}
	var rows []struct {
		Freeze   string `db:"freeze"`
		Product  string `db:"product"`
		License  string `db:"license_type"`
		Price    int64  `db:"price_minor"`
		Currency string `db:"currency"`
	}
	err = all(ctx, &rows, `SELECT i.freeze_id AS freeze, i.product_id AS product, i.license_type, i.price_minor, i.currency
		FROM price_freeze_items i JOIN price_freezes f ON f.id = i.freeze_id
		WHERE f.email = {:e} AND f.status = 'active'`, P{"e": e})
	out := make([]freeze.Line, 0, len(rows))
	for _, r := range rows {
		out = append(out, freeze.Line{FreezeID: r.Freeze, ProductID: r.Product, License: r.License, Price: r.Price, Currency: r.Currency})
	}
	return out, err
}

// Cleanup deletes pending freezes whose link expired (and their lines).
func (f *Freezes) Cleanup(ctx context.Context) (int, error) {
	recs, err := findRecords(ctx, "price_freezes", "status = 'pending' && token_expires < {:t}", "", 500, 0,
		P{"t": stamp(f.now())})
	if err != nil {
		return 0, err
	}
	n := 0
	for _, r := range recs {
		if err := deleteRec(ctx, r); err != nil {
			return n, err
		}
		n++
	}
	return n, nil
}

// List returns freezes for the editor ("" lists all), newest first.
func (f *Freezes) List(ctx context.Context, status string, limit int) ([]freeze.Freeze, error) {
	filter, params := "id != ''", P{}
	if status != "" {
		filter, params = "status = {:s}", P{"s": status}
	}
	recs, err := findRecords(ctx, "price_freezes", filter, "-created", limit, 0, params)
	if err != nil {
		return nil, err
	}
	out := make([]freeze.Freeze, 0, len(recs))
	for _, r := range recs {
		out = append(out, freezeOf(ctx, r))
	}
	return out, nil
}

// Decide applies an editor action: cancel (pending or active), extend (a
// pending link by 24 h) or restore (canceled to active when the email has
// no other active freeze).
func (f *Freezes) Decide(ctx context.Context, id, action, by, note string) error {
	return runTx(ctx, "tx", func(ctx context.Context) error {
		r, err := findByID(ctx, "price_freezes", id)
		if err != nil {
			return freeze.ErrNotFound
		}
		now := f.now()
		st := r.GetString("status")
		switch action {
		case freeze.ActCancel:
			if st != freeze.Pending && st != freeze.Active {
				return freeze.ErrBadAction
			}
			r.Set("status", freeze.Canceled)
			r.Set("canceled_at", stamp(now))
			r.Set("token_hash", "")
		case freeze.ActExtend:
			if st != freeze.Pending {
				return freeze.ErrBadAction
			}
			base := r.GetDateTime("token_expires")
			if base.Before(now) {
				base = now
			}
			r.Set("token_expires", stamp(base.Add(freeze.TokenTTL)))
		case freeze.ActRestore:
			if st != freeze.Canceled {
				return freeze.ErrBadAction
			}
			n, err := count(ctx, "SELECT COUNT(*) FROM price_freezes WHERE email = {:e} AND status = 'active'", P{"e": r.GetString("email")})
			if err != nil {
				return err
			}
			if n > 0 {
				return freeze.ErrHasActive
			}
			r.Set("status", freeze.Active)
			if r.GetDateTime("confirmed_at").IsZero() {
				r.Set("confirmed_at", stamp(now))
			}
		default:
			return freeze.ErrBadAction
		}
		r.Set("decided_by", by)
		if note = strings.TrimSpace(note); note != "" {
			r.Set("note", truncate(note, 1000))
		}
		return save(ctx, r)
	})
}

// SetSaleMode switches an item (editor and CLI). Opening sales queues the
// "on sale" email of every active freeze of the item.
func (f *Freezes) SetSaleMode(ctx context.Context, productID, mode string) (int, error) {
	var queued int
	err := runTx(ctx, "tx", func(ctx context.Context) error {
		n, err := setSaleMode(ctx, productID, mode, f.now())
		queued = n
		return err
	})
	return queued, err
}

func setSaleMode(ctx context.Context, productID, mode string, now time.Time) (int, error) {
	if !freeze.ValidMode(mode) {
		return 0, freeze.ErrBadRequest
	}
	p, err := findByID(ctx, "products", productID)
	if err != nil {
		return 0, freeze.ErrNotFound
	}
	was := p.GetString("sale_mode")
	if was == mode {
		return 0, nil
	}
	p.Set("sale_mode", mode)
	if err := save(ctx, p); err != nil {
		return 0, err
	}
	if mode != freeze.ModeOnSale {
		return 0, nil
	}
	var ids []struct {
		Freeze string `db:"freeze"`
	}
	if err := all(ctx, &ids, `SELECT DISTINCT i.freeze_id AS freeze FROM price_freeze_items i JOIN price_freezes f ON f.id = i.freeze_id
		WHERE i.product_id = {:p} AND f.status = 'active'`, P{"p": productID}); err != nil {
		return 0, err
	}
	for _, x := range ids {
		if err := outbox(ctx, "email.freeze_on_sale", "freeze:onsale:"+x.Freeze+":"+productID,
			map[string]any{"freeze_id": x.Freeze, "product_id": productID}, now); err != nil {
			return 0, err
		}
	}
	return len(ids), nil
}

// OnSaleMail reads what the "on sale" email of a freeze needs; done is
// true when the freeze is no longer active (nothing to send).
func (f *Freezes) OnSaleMail(ctx context.Context, freezeID, productID string) (email string, item freeze.Item, done bool, err error) {
	r, err := findByID(ctx, "price_freezes", freezeID)
	if errors.Is(err, sql.ErrNoRows) {
		return "", item, true, nil
	}
	if err != nil {
		return "", item, false, err
	}
	if r.GetString("status") != freeze.Active {
		return "", item, true, nil
	}
	for _, it := range freezeItems(ctx, freezeID) {
		if it.ProductID == productID {
			return r.GetString("email"), it, false, nil
		}
	}
	return "", item, true, nil
}

// PromoteRegularPrices switches items whose intro period ended to the
// regular price (ADR-0037): price_minor takes regular_price_minor, which
// becomes 0. Idempotent.
func (f *Freezes) PromoteRegularPrices(ctx context.Context) (int, error) {
	n, err := execN(ctx, `UPDATE offers SET price = regular_price, regular_price = 0, updated_at = {:t}
		WHERE regular_price > 0 AND product_id IN (SELECT e.id FROM entries e LEFT JOIN product_details d ON d.entry_id = e.id
		WHERE e.kind = 'product' AND COALESCE(d.intro_until, {:def}) <= {:t})`, P{"t": stamp(f.now()), "def": stamp(freeze.IntroUntilDefault)})
	return int(n), err
}

// FrozenPrices implements ordering.FrozenPrices.
func (f *Freezes) FrozenPrices(ctx context.Context, email string) ([]ordering.FrozenPrice, error) {
	ls, err := f.ActiveLines(ctx, email)
	out := make([]ordering.FrozenPrice, 0, len(ls))
	for _, l := range ls {
		out = append(out, ordering.FrozenPrice{FreezeID: l.FreezeID, ProductID: l.ProductID, License: l.License, Currency: l.Currency, Price: l.Price})
	}
	return out, err
}

// SaleItems lists published items with their sale mode and the number of
// active freezes, freeze_only first.
func (f *Freezes) SaleItems(ctx context.Context) ([]freeze.SaleItem, error) {
	var rows []struct {
		ID       string `db:"id"`
		Slug     string `db:"slug"`
		Title    string `db:"title"`
		Seller   string `db:"seller"`
		Mode     string `db:"mode"`
		Price    int64  `db:"price"`
		Currency string `db:"currency"`
		Freezes  int    `db:"freezes"`
		Aff      bool   `db:"affiliate_enabled"`
		From     bool   `db:"price_from"`
		Note     string `db:"price_note"`
	}
	err := all(ctx, &rows, `SELECT p.id, p.slug, p.title, COALESCE(s.display_name, '') AS seller,
		COALESCE(d.affiliate_enabled, 0) AS affiliate_enabled, COALESCE(d.price_from, 0) AS price_from, COALESCE(d.price_note, '') AS price_note,
		CASE WHEN d.sale_mode = 'on_sale' THEN 'on_sale' ELSE 'freeze_only' END AS mode,
		COALESCE((SELECT o.price FROM offers o WHERE o.product_id = p.id AND o.license_type = 'regular' AND o.active = 1 LIMIT 1), 0) AS price,
		COALESCE((SELECT o.currency FROM offers o WHERE o.product_id = p.id AND o.license_type = 'regular' AND o.active = 1 LIMIT 1), 'RUB') AS currency,
		(SELECT COUNT(*) FROM price_freeze_items i JOIN price_freezes f ON f.id = i.freeze_id WHERE i.product_id = p.id AND f.status = 'active') AS freezes
		FROM entries p LEFT JOIN product_details d ON d.entry_id = p.id LEFT JOIN sellers s ON s.id = p.seller_id
		WHERE p.kind = 'product' AND `+pbProductStatus+` = 'published'
		ORDER BY mode, p.title LIMIT 200`, nil)
	out := make([]freeze.SaleItem, 0, len(rows))
	for _, r := range rows {
		out = append(out, freeze.SaleItem{ProductID: r.ID, Slug: r.Slug, Title: r.Title, Seller: r.Seller, Mode: r.Mode,
			Price: money.Money{Minor: r.Price, Currency: r.Currency}, Freezes: r.Freezes, Affiliate: r.Aff, PriceFrom: r.From, PriceNote: r.Note})
	}
	return out, err
}

// SetPricing sets the price flags of an item (editor, ADR-0037/0038).
func (f *Freezes) SetPricing(ctx context.Context, productID string, p authoring.Pricing) error {
	if err := validPricing(&p); err != nil {
		return freeze.ErrBadRequest
	}
	rec, err := findByID(ctx, "products", productID)
	if err != nil {
		return freeze.ErrNotFound
	}
	applyPricing(rec, p)
	return save(ctx, rec)
}
