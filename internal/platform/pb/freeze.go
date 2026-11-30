package pb

import (
	"context"
	"database/sql"
	"errors"
	"github.com/fastygo/market/internal/authoring"
	"strings"
	"time"

	"github.com/pocketbase/dbx"
	"github.com/pocketbase/pocketbase/core"

	"github.com/fastygo/market/internal/account"
	"github.com/fastygo/market/internal/freeze"
	"github.com/fastygo/market/internal/ordering"
	"github.com/fastygo/market/internal/platform/money"
)

// Freezes is the price freeze store (ADR-0037).
type Freezes struct {
	App core.App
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
	p, err := f.App.FindFirstRecordByData("products", "slug", req.ProductSlug)
	if err != nil || p.GetString("status") != "published" {
		return freeze.Outcome{}, freeze.ErrNotFrozen
	}
	if p.GetString("sale_mode") == freeze.ModeOnSale {
		return freeze.Outcome{}, freeze.ErrOnSale
	}
	offer, err := f.App.FindFirstRecordByFilter("offers", "product = {:p} && license_type = 'regular' && active = true", dbx.Params{"p": p.Id})
	if err != nil || offer.GetInt("price_minor") <= 0 {
		return freeze.Outcome{}, freeze.ErrNotFrozen // free items have no price to freeze
	}
	now := f.now()
	out := freeze.Outcome{Email: email}
	err = f.App.RunInTransaction(func(tx core.App) error {
		if act, err := tx.FindFirstRecordByFilter("price_freezes", "email = {:e} && status = 'active'", dbx.Params{"e": email}); err == nil {
			out.Kind = freeze.OutcomeHasActive
			if items := freezeItems(tx, act.Id); len(items) > 0 {
				out.Item = items[0]
			}
			return nil
		}
		if _, err := tx.DB().NewQuery(`UPDATE price_freezes SET status = 'canceled', canceled_at = {:t}, note = 'replaced by a new request', token_hash = ''
			WHERE email = {:e} AND status = 'pending'`).Bind(dbx.Params{"e": email, "t": pbDate(now)}).Execute(); err != nil {
			return err
		}
		token, hash, err := freeze.NewToken()
		if err != nil {
			return err
		}
		data := map[string]any{"email": email, "status": freeze.Pending, "token_hash": hash,
			"token_expires": pbDate(now.Add(freeze.TokenTTL)), "marketing_consent": req.Marketing, "ip_hash": req.IPHash}
		if req.Marketing {
			data["consent_at"] = pbDate(now)
		}
		if req.UserID != "" {
			data["user"] = req.UserID
		}
		fr, err := newRecord(tx, "price_freezes", data)
		if err != nil {
			return err
		}
		if _, err := newRecord(tx, "price_freeze_items", map[string]any{"freeze": fr.Id, "product": p.Id, "offer": offer.Id,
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

func freezeItems(app core.App, freezeID string) []freeze.Item {
	var rows []struct {
		Product  string `db:"product"`
		Slug     string `db:"slug"`
		Title    string `db:"title"`
		License  string `db:"license_type"`
		Price    int64  `db:"price_minor"`
		Currency string `db:"currency"`
		From     bool   `db:"price_from"`
	}
	_ = app.DB().NewQuery(`SELECT i.product, COALESCE(p.slug, '') AS slug, COALESCE(p.title, '') AS title, i.license_type, i.price_minor, i.currency,
		COALESCE(p.price_from, FALSE) AS price_from
		FROM price_freeze_items i LEFT JOIN products p ON p.id = i.product WHERE i.freeze = {:f} ORDER BY i.created`).
		Bind(dbx.Params{"f": freezeID}).All(&rows)
	out := make([]freeze.Item, 0, len(rows))
	for _, r := range rows {
		out = append(out, freeze.Item{ProductID: r.Product, ProductSlug: r.Slug, Title: r.Title, License: r.License,
			Price: money.Money{Minor: r.Price, Currency: r.Currency}, From: r.From})
	}
	return out
}

func freezeOf(app core.App, r *core.Record) freeze.Freeze {
	return freeze.Freeze{ID: r.Id, Email: r.GetString("email"), Status: r.GetString("status"), Note: r.GetString("note"),
		DecidedBy: r.GetString("decided_by"), UsedOrder: r.GetString("used_order"), Marketing: r.GetBool("marketing_consent"),
		Items: freezeItems(app, r.Id), Created: r.GetDateTime("created").Time(), Confirmed: r.GetDateTime("confirmed_at").Time(),
		Expires: r.GetDateTime("token_expires").Time(), Used: r.GetDateTime("used_at").Time(), Canceled: r.GetDateTime("canceled_at").Time()}
}

func (f *Freezes) pendingByToken(app core.App, token string) (*core.Record, error) {
	if token == "" || len(token) > 100 {
		return nil, freeze.ErrNotFound
	}
	r, err := app.FindFirstRecordByFilter("price_freezes", "token_hash = {:h} && status = 'pending'", dbx.Params{"h": freeze.HashToken(token)})
	if err != nil {
		return nil, freeze.ErrNotFound
	}
	if !f.now().Before(r.GetDateTime("token_expires").Time()) {
		return nil, freeze.ErrExpired
	}
	return r, nil
}

// ByToken returns the pending freeze of a confirmation link.
func (f *Freezes) ByToken(ctx context.Context, token string) (freeze.Freeze, error) {
	r, err := f.pendingByToken(f.App, token)
	if err != nil {
		return freeze.Freeze{}, err
	}
	return freezeOf(f.App, r), nil
}

// Confirm activates the freeze of a confirmation link (one active freeze
// per email; the token works once).
func (f *Freezes) Confirm(ctx context.Context, token string) (freeze.Freeze, error) {
	var out freeze.Freeze
	err := f.App.RunInTransaction(func(tx core.App) error {
		r, err := f.pendingByToken(tx, token)
		if err != nil {
			return err
		}
		n, err := count(tx, "SELECT COUNT(*) FROM price_freezes WHERE email = {:e} AND status = 'active'", dbx.Params{"e": r.GetString("email")})
		if err != nil {
			return err
		}
		if n > 0 {
			return freeze.ErrHasActive
		}
		r.Set("status", freeze.Active)
		r.Set("confirmed_at", pbDate(f.now()))
		r.Set("token_hash", "")
		if err := tx.Save(r); err != nil {
			return err
		}
		out = freezeOf(tx, r)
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
	err = f.App.DB().NewQuery(`SELECT i.freeze, i.product, i.license_type, i.price_minor, i.currency
		FROM price_freeze_items i JOIN price_freezes f ON f.id = i.freeze
		WHERE f.email = {:e} AND f.status = 'active'`).WithContext(ctx).Bind(dbx.Params{"e": e}).All(&rows)
	out := make([]freeze.Line, 0, len(rows))
	for _, r := range rows {
		out = append(out, freeze.Line{FreezeID: r.Freeze, ProductID: r.Product, License: r.License, Price: r.Price, Currency: r.Currency})
	}
	return out, err
}

// Cleanup deletes pending freezes whose link expired (and their lines).
func (f *Freezes) Cleanup(ctx context.Context) (int, error) {
	recs, err := f.App.FindRecordsByFilter("price_freezes", "status = 'pending' && token_expires < {:t}", "", 500, 0,
		dbx.Params{"t": pbDate(f.now())})
	if err != nil {
		return 0, err
	}
	n := 0
	for _, r := range recs {
		if err := f.App.Delete(r); err != nil {
			return n, err
		}
		n++
	}
	return n, nil
}

// List returns freezes for the editor ("" lists all), newest first.
func (f *Freezes) List(ctx context.Context, status string, limit int) ([]freeze.Freeze, error) {
	filter, params := "id != ''", dbx.Params{}
	if status != "" {
		filter, params = "status = {:s}", dbx.Params{"s": status}
	}
	recs, err := f.App.FindRecordsByFilter("price_freezes", filter, "-created", limit, 0, params)
	if err != nil {
		return nil, err
	}
	out := make([]freeze.Freeze, 0, len(recs))
	for _, r := range recs {
		out = append(out, freezeOf(f.App, r))
	}
	return out, nil
}

// Decide applies an editor action: cancel (pending or active), extend (a
// pending link by 24 h) or restore (canceled to active when the email has
// no other active freeze).
func (f *Freezes) Decide(ctx context.Context, id, action, by, note string) error {
	return f.App.RunInTransaction(func(tx core.App) error {
		r, err := tx.FindRecordById("price_freezes", id)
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
			r.Set("canceled_at", pbDate(now))
			r.Set("token_hash", "")
		case freeze.ActExtend:
			if st != freeze.Pending {
				return freeze.ErrBadAction
			}
			base := r.GetDateTime("token_expires").Time()
			if base.Before(now) {
				base = now
			}
			r.Set("token_expires", pbDate(base.Add(freeze.TokenTTL)))
		case freeze.ActRestore:
			if st != freeze.Canceled {
				return freeze.ErrBadAction
			}
			n, err := count(tx, "SELECT COUNT(*) FROM price_freezes WHERE email = {:e} AND status = 'active'", dbx.Params{"e": r.GetString("email")})
			if err != nil {
				return err
			}
			if n > 0 {
				return freeze.ErrHasActive
			}
			r.Set("status", freeze.Active)
			if r.GetDateTime("confirmed_at").IsZero() {
				r.Set("confirmed_at", pbDate(now))
			}
		default:
			return freeze.ErrBadAction
		}
		r.Set("decided_by", by)
		if note = strings.TrimSpace(note); note != "" {
			r.Set("note", truncate(note, 1000))
		}
		return tx.Save(r)
	})
}

// SetSaleMode switches an item (editor and CLI). Opening sales queues the
// "on sale" email of every active freeze of the item.
func (f *Freezes) SetSaleMode(ctx context.Context, productID, mode string) (int, error) {
	var queued int
	err := f.App.RunInTransaction(func(tx core.App) error {
		n, err := setSaleMode(tx, productID, mode, f.now())
		queued = n
		return err
	})
	return queued, err
}

func setSaleMode(tx core.App, productID, mode string, now time.Time) (int, error) {
	if !freeze.ValidMode(mode) {
		return 0, freeze.ErrBadRequest
	}
	p, err := tx.FindRecordById("products", productID)
	if err != nil {
		return 0, freeze.ErrNotFound
	}
	was := p.GetString("sale_mode")
	if was == mode {
		return 0, nil
	}
	p.Set("sale_mode", mode)
	if err := tx.Save(p); err != nil {
		return 0, err
	}
	if mode != freeze.ModeOnSale {
		return 0, nil
	}
	var ids []struct {
		Freeze string `db:"freeze"`
	}
	if err := tx.DB().NewQuery(`SELECT DISTINCT i.freeze FROM price_freeze_items i JOIN price_freezes f ON f.id = i.freeze
		WHERE i.product = {:p} AND f.status = 'active'`).Bind(dbx.Params{"p": productID}).All(&ids); err != nil {
		return 0, err
	}
	for _, x := range ids {
		if err := outbox(tx, "email.freeze_on_sale", "freeze:onsale:"+x.Freeze+":"+productID,
			map[string]any{"freeze_id": x.Freeze, "product_id": productID}, now); err != nil {
			return 0, err
		}
	}
	return len(ids), nil
}

// OnSaleMail reads what the "on sale" email of a freeze needs; done is
// true when the freeze is no longer active (nothing to send).
func (f *Freezes) OnSaleMail(ctx context.Context, freezeID, productID string) (email string, item freeze.Item, done bool, err error) {
	r, err := f.App.FindRecordById("price_freezes", freezeID)
	if errors.Is(err, sql.ErrNoRows) {
		return "", item, true, nil
	}
	if err != nil {
		return "", item, false, err
	}
	if r.GetString("status") != freeze.Active {
		return "", item, true, nil
	}
	for _, it := range freezeItems(f.App, freezeID) {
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
	res, err := f.App.DB().NewQuery(`UPDATE offers SET price_minor = regular_price_minor, regular_price_minor = 0, updated = {:t}
		WHERE regular_price_minor > 0 AND product IN (SELECT id FROM products WHERE COALESCE(NULLIF(intro_until, ''), {:def}) <= {:t})`).
		WithContext(ctx).Bind(dbx.Params{"t": pbDate(f.now()), "def": pbDate(freeze.IntroUntilDefault)}).Execute()
	if err != nil {
		return 0, err
	}
	n, _ := res.RowsAffected()
	return int(n), nil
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

// SetSaleMode implements the seller switch of an item (members only).
func (a *Authoring) SetSaleMode(ctx context.Context, userID, itemID, mode string) (int, error) {
	if err := ensureMember(ctx, a.App, userID, itemID); err != nil {
		return 0, err
	}
	var queued int
	err := a.App.RunInTransaction(func(tx core.App) error {
		n, err := setSaleMode(tx, itemID, mode, time.Now())
		queued = n
		return err
	})
	return queued, err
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
	err := f.App.DB().NewQuery(`SELECT p.id, p.slug, p.title, COALESCE(s.display_name, '') AS seller,
		COALESCE(p.affiliate_enabled, FALSE) AS affiliate_enabled, COALESCE(p.price_from, FALSE) AS price_from, COALESCE(p.price_note, '') AS price_note,
		CASE WHEN p.sale_mode = 'on_sale' THEN 'on_sale' ELSE 'freeze_only' END AS mode,
		COALESCE((SELECT o.price_minor FROM offers o WHERE o.product = p.id AND o.license_type = 'regular' AND o.active = TRUE LIMIT 1), 0) AS price,
		COALESCE((SELECT o.currency FROM offers o WHERE o.product = p.id AND o.license_type = 'regular' AND o.active = TRUE LIMIT 1), 'RUB') AS currency,
		(SELECT COUNT(*) FROM price_freeze_items i JOIN price_freezes f ON f.id = i.freeze WHERE i.product = p.id AND f.status = 'active') AS freezes
		FROM products p LEFT JOIN sellers s ON s.id = p.seller WHERE p.status = 'published'
		ORDER BY mode, p.title LIMIT 200`).WithContext(ctx).All(&rows)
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
	rec, err := f.App.FindRecordById("products", productID)
	if err != nil {
		return freeze.ErrNotFound
	}
	applyPricing(rec, p)
	return f.App.SaveWithContext(ctx, rec)
}
