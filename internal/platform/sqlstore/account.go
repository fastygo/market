package sqlstore

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"strconv"

	"golang.org/x/crypto/bcrypt"

	"context"
	"database/sql"
	"errors"
	"fmt"
	"github.com/fastygo/market/internal/codexmap"
	"strings"
	"time"

	"github.com/fastygo/market/internal/account"
	"github.com/fastygo/market/internal/notify"
	"github.com/fastygo/market/internal/platform/money"
)

// Users implements account.Users over the users table (ADR-0040). Passwords are bcrypt hashes
// (PocketBase's, kept by pb:import); the session cookie is v1.<user>.<expiry>.<mac>, an HMAC over
// the user id, the expiry and the user's token_key, so rotating token_key (a password change, a
// "sign out everywhere") ends every session and every magic link of that user.
type Users struct {
	Key []byte        // MARKET_SESSION_SECRET
	TTL time.Duration // default 7 days (the cookie lifetime)
	Now func() time.Time
}

var _ account.Users = (*Users)(nil)

type userRow struct {
	ID       string         `db:"id"`
	Email    string         `db:"email"`
	TokenKey string         `db:"token_key"`
	Verified bool           `db:"verified"`
	Hash     sql.NullString `db:"password_hash"`
}

func (r userRow) user() account.User {
	return account.User{ID: r.ID, Email: r.Email, TokenKey: r.TokenKey, Verified: r.Verified}
}

const userCols = `SELECT id, email, token_key, verified, password_hash FROM users `

func (u *Users) now() time.Time {
	if u.Now != nil {
		return u.Now()
	}
	return time.Now()
}

func (u *Users) find(ctx context.Context, email string) (userRow, error) {
	e, err := account.NormalizeEmail(email)
	if err != nil {
		return userRow{}, err
	}
	var r userRow
	err = one(ctx, &r, userCols+"WHERE email = {:e}", P{"e": e})
	if errors.Is(err, sql.ErrNoRows) {
		return r, account.ErrNotFound
	}
	return r, err
}

func (u *Users) byID(ctx context.Context, id string) (userRow, error) {
	var r userRow
	if err := one(ctx, &r, userCols+"WHERE id = {:id}", P{"id": id}); err != nil {
		return r, account.ErrNotFound
	}
	return r, nil
}

// ByEmail implements account.Users.
func (u *Users) ByEmail(ctx context.Context, email string) (account.User, error) {
	r, err := u.find(ctx, email)
	if err != nil {
		return account.User{}, err
	}
	return r.user(), nil
}

// ByID implements account.Users.
func (u *Users) ByID(ctx context.Context, id string) (account.User, error) {
	r, err := u.byID(ctx, id)
	if err != nil {
		return account.User{}, err
	}
	return r.user(), nil
}

// NewTokenKey is a random per-user token key (50 characters, as PocketBase made them).
func NewTokenKey() string {
	b := make([]byte, 36)
	_, _ = rand.Read(b)
	return base64.RawURLEncoding.EncodeToString(b)[:48]
}

// HashPassword is the bcrypt hash of a password (cost 10, as PocketBase).
func HashPassword(password string) (string, error) {
	h, err := bcrypt.GenerateFromPassword([]byte(password), 10)
	return string(h), err
}

// CreateUser inserts an account with this email and password ("" = a random one) and returns it.
func CreateUser(ctx context.Context, email, password string, verified bool) (account.User, error) {
	e, err := account.NormalizeEmail(email)
	if err != nil {
		return account.User{}, err
	}
	if password == "" {
		b := make([]byte, 24)
		_, _ = rand.Read(b)
		password = base64.RawURLEncoding.EncodeToString(b)
	}
	hash, err := HashPassword(password)
	if err != nil {
		return account.User{}, err
	}
	key := NewTokenKey()
	id, err := insert(ctx, "users", map[string]any{"email": e, "password_hash": hash, "token_key": key, "verified": verified,
		"name": "", "locale": "", "pd_consent_version": "", "marketing_opt_in": false})
	if err != nil {
		return account.User{}, err
	}
	return account.User{ID: id, Email: e, TokenKey: key, Verified: verified}, nil
}

// Ensure implements account.Users.
func (u *Users) Ensure(ctx context.Context, email string) (account.User, bool, error) {
	r, err := u.find(ctx, email)
	if err == nil {
		return r.user(), false, nil
	}
	if !errors.Is(err, account.ErrNotFound) {
		return account.User{}, false, err
	}
	usr, err := CreateUser(ctx, email, "", false)
	if err != nil {
		// a concurrent request created it first
		if again, ferr := u.find(ctx, email); ferr == nil {
			return again.user(), false, nil
		}
		return account.User{}, false, err
	}
	return usr, true, nil
}

// CheckPassword implements account.Users.
func (u *Users) CheckPassword(ctx context.Context, email, password string) (account.User, error) {
	r, err := u.find(ctx, email)
	if err != nil || password == "" || !r.Hash.Valid || bcrypt.CompareHashAndPassword([]byte(r.Hash.String), []byte(password)) != nil {
		return account.User{}, account.ErrCredentials
	}
	return r.user(), nil
}

// MinPassword is the shortest password the operator CLI accepts.
const MinPassword = 16

// SetPassword sets the password of an existing account (operator CLI). It rotates the token key,
// so existing sessions end; no email is sent.
func (u *Users) SetPassword(ctx context.Context, email, password string) error {
	if len(password) < MinPassword || len(password) > 71 {
		return fmt.Errorf("password must be %d to 71 bytes", MinPassword)
	}
	r, err := u.find(ctx, email)
	if err != nil {
		return err
	}
	hash, err := HashPassword(password)
	if err != nil {
		return err
	}
	_, err = execN(ctx, `UPDATE users SET password_hash = {:h}, token_key = {:k}, updated_at = {:now} WHERE id = {:id}`,
		P{"h": hash, "k": NewTokenKey(), "now": stamp(u.now()), "id": r.ID})
	return err
}

func (u *Users) mac(id, exp, tokenKey string) string {
	h := hmac.New(sha256.New, u.Key)
	h.Write([]byte("session|" + id + "|" + exp + "|" + tokenKey))
	return base64.RawURLEncoding.EncodeToString(h.Sum(nil))
}

// SessionToken implements account.Users.
func (u *Users) SessionToken(ctx context.Context, userID string) (string, error) {
	r, err := u.byID(ctx, userID)
	if err != nil {
		return "", err
	}
	if len(u.Key) == 0 {
		return "", errors.New("sqlstore: no session key")
	}
	ttl := u.TTL
	if ttl <= 0 {
		ttl = 7 * 24 * time.Hour
	}
	exp := strconv.FormatInt(u.now().Add(ttl).Unix(), 10)
	return "v1." + r.ID + "." + exp + "." + u.mac(r.ID, exp, r.TokenKey), nil
}

// FromSession implements account.Users.
func (u *Users) FromSession(ctx context.Context, token string) (account.User, error) {
	parts := strings.Split(token, ".")
	if len(parts) != 4 || parts[0] != "v1" || len(u.Key) == 0 {
		return account.User{}, account.ErrNotFound
	}
	exp, err := strconv.ParseInt(parts[2], 10, 64)
	if err != nil || u.now().Unix() > exp {
		return account.User{}, account.ErrNotFound
	}
	r, err := u.byID(ctx, parts[1])
	if err != nil {
		return account.User{}, account.ErrNotFound
	}
	if !hmac.Equal([]byte(parts[3]), []byte(u.mac(r.ID, parts[2], r.TokenKey))) {
		return account.User{}, account.ErrNotFound
	}
	return r.user(), nil
}

// MarkVerified implements account.Users.
func (u *Users) MarkVerified(ctx context.Context, userID string) error {
	_, err := execN(ctx, `UPDATE users SET verified = 1, updated_at = {:now} WHERE id = {:id} AND verified = 0`,
		P{"now": stamp(u.now()), "id": userID})
	return err
}

// Account reads the buyer cabinet (read only, scoped by buyer).
type Account struct{}

type accOrderRow struct {
	ID       string `db:"id"`
	Number   string `db:"number"`
	Status   string `db:"status"`
	Total    int64  `db:"total_minor"`
	Currency string `db:"currency"`
	Created  string `db:"created_at"`
}

func (r accOrderRow) order() account.Order {
	t := codexmap.ParseTime(r.Created)
	return account.Order{ID: r.ID, Number: r.Number, Status: r.Status, Total: money.Money{Minor: r.Total, Currency: r.Currency}, Created: t}
}

// Orders lists a buyer's orders, newest first.
func (a *Account) Orders(ctx context.Context, buyerID string) ([]account.Order, error) {
	var rows []accOrderRow
	err := all(ctx, &rows, `SELECT id, number, status, total_minor, currency, created_at FROM orders
		WHERE customer_id = {:b} ORDER BY created_at DESC LIMIT 100`, P{"b": buyerID})
	if err != nil {
		return nil, err
	}
	out := make([]account.Order, len(rows))
	for i, r := range rows {
		out[i] = r.order()
		if out[i].Items, err = a.items(ctx, out[i].ID); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// Order returns one of the buyer's orders by its number, with lines.
func (a *Account) Order(ctx context.Context, buyerID, number string) (account.Order, error) {
	return a.load(ctx, "customer_id = {:b} AND number = {:n}", P{"b": buyerID, "n": number})
}

// OrderByID returns an order by id (purchase email; no owner scope).
func (a *Account) OrderByID(ctx context.Context, id string) (account.Order, string, string, error) {
	var owner struct {
		Buyer string `db:"customer_id"`
		Email string `db:"customer_email"`
	}
	if err := one(ctx, &owner, "SELECT COALESCE(customer_id, '') AS customer_id, customer_email FROM orders WHERE id = {:id}", P{"id": id}); err != nil {
		return account.Order{}, "", "", err
	}
	o, err := a.load(ctx, "id = {:id}", P{"id": id})
	return o, owner.Buyer, owner.Email, err
}

func (a *Account) load(ctx context.Context, where string, p P) (account.Order, error) {
	var r accOrderRow
	err := one(ctx, &r, `SELECT id, number, status, total_minor, currency, created_at FROM orders WHERE `+where+` LIMIT 1`, p)
	if errors.Is(err, sql.ErrNoRows) {
		return account.Order{}, account.ErrOrderNotFound
	}
	if err != nil {
		return account.Order{}, err
	}
	o := r.order()
	if o.Status == "awaiting_payment" {
		o.PayURL = a.payURL(ctx, o.ID)
	}
	o.Items, err = a.items(ctx, o.ID)
	return o, err
}

// payURL is the confirmation page of the newest pending payment of an
// order; only https provider URLs are returned.
func (a *Account) payURL(ctx context.Context, orderID string) string {
	var row struct {
		URL string `db:"confirmation_url"`
	}
	err := one(ctx, &row, `SELECT confirmation_url FROM payments WHERE order_id = {:o} AND status = 'pending'
		AND confirmation_url != '' ORDER BY created_at DESC LIMIT 1`, P{"o": orderID})
	if err != nil || !strings.HasPrefix(row.URL, "https://") {
		return ""
	}
	return row.URL
}

// items are the lines of an order with their entitlement status.
func (a *Account) items(ctx context.Context, orderID string) ([]account.Item, error) {
	var items []struct {
		Title   string         `db:"title"`
		Slug    string         `db:"product_slug"`
		License string         `db:"license_type"`
		Ent     sql.NullString `db:"ent"`
		Stack   string         `db:"stack"`
	}
	err := all(ctx, &items, `SELECT i.title, i.product_slug, i.license_type, e.status AS ent,
		COALESCE((SELECT d.attributes FROM entries p JOIN product_details d ON d.entry_id = p.id
		  WHERE p.kind = 'product' AND p.slug = i.product_slug LIMIT 1), '') AS stack
		FROM order_lines i LEFT JOIN entitlements e ON e.order_line_id = i.id
		WHERE i.order_id = {:o} ORDER BY i.id`, P{"o": orderID})
	var out []account.Item
	for _, it := range items {
		// the stack is read from the attributes JSON in Go (portable across SQLite and PostgreSQL)
		var attrs struct {
			Stack any `json:"stack"`
		}
		stack := ""
		if json.Unmarshal([]byte(it.Stack), &attrs) == nil && attrs.Stack != nil {
			if s, ok := attrs.Stack.(string); ok {
				stack = s
			} else {
				stack = fmt.Sprint(attrs.Stack)
			}
		}
		out = append(out, account.Item{Title: it.Title, Slug: it.Slug, License: it.License, Stack: stack, Entitlement: it.Ent.String})
	}
	return out, err
}

// Purchase implements notify.Purchases.
func (a *Account) Purchase(ctx context.Context, orderID string) (notify.Purchase, error) {
	o, buyer, email, err := a.OrderByID(ctx, orderID)
	if err != nil {
		return notify.Purchase{}, err
	}
	p := notify.Purchase{OrderID: o.ID, Number: o.Number, BuyerID: buyer, Email: email, Total: o.Total}
	for _, it := range o.Items {
		p.Items = append(p.Items, notify.Item{Title: it.Title, Slug: it.Slug})
	}
	return p, nil
}
