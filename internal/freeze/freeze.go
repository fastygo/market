// Package freeze is the price freeze domain (ADR-0037): a buyer keeps the
// intro price of an item that is not on sale yet by confirming an email
// address. The store (internal/platform/sqlstore) does the writes; this package holds the
// types, the token helpers and the errors shared with web and notify.
package freeze

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"time"

	"github.com/fastygo/market/internal/platform/money"
)

// Statuses of a freeze.
const (
	Pending  = "pending"
	Active   = "active"
	Used     = "used"
	Canceled = "canceled"
)

// Sale modes of a product.
const (
	ModeFreezeOnly = "freeze_only"
	ModeOnSale     = "on_sale"
)

// ValidMode reports whether m is a sale mode.
func ValidMode(m string) bool { return m == ModeFreezeOnly || m == ModeOnSale }

// TokenTTL is how long a confirmation link works.
const TokenTTL = 24 * time.Hour

// IntroUntilDefault ends the intro price of an item without its own
// date: 2027-01-01 00:00 Europe/Moscow (ADR-0037).
var IntroUntilDefault = time.Date(2026, 12, 31, 21, 0, 0, 0, time.UTC)

// Errors.
var (
	ErrNotFound   = errors.New("freeze: not found")
	ErrExpired    = errors.New("freeze: confirmation link expired")
	ErrHasActive  = errors.New("freeze: the email already has an active freeze")
	ErrOnSale     = errors.New("freeze: the item is already on sale")
	ErrNotFrozen  = errors.New("freeze: the item cannot be frozen")
	ErrBadAction  = errors.New("freeze: action not allowed in this status")
	ErrBadRequest = errors.New("freeze: invalid request")
)

// Request is a freeze form post.
type Request struct {
	Email, ProductSlug, UserID, IPHash string
	Marketing                          bool
}

// Outcome of a request. Kind "confirm": Token is the new one-time token to
// mail; kind "has_active": Item is the item already frozen for the email.
type Outcome struct {
	Kind   string
	Email  string
	Token  string
	Item   Item
	Expiry time.Time
}

// Outcome kinds.
const (
	OutcomeConfirm   = "confirm"
	OutcomeHasActive = "has_active"
)

// Item is a frozen line.
type Item struct {
	ProductID, ProductSlug, Title, License string
	Price                                  money.Money
	From                                   bool // the price is a "from" price (price_from)
}

// Freeze is one freeze with its lines.
type Freeze struct {
	ID, Email, Status, Note, DecidedBy, UsedOrder string
	Marketing                                     bool
	Items                                         []Item
	Created, Confirmed, Expires, Used, Canceled   time.Time
}

// Line is an active frozen price the checkout may use.
type Line struct {
	FreezeID, ProductID, License string
	Price                        int64
	Currency                     string
}

// Editor actions.
const (
	ActCancel  = "cancel"
	ActExtend  = "extend"
	ActRestore = "restore"
)

// NewToken returns a random URL-safe token and its hash for storage.
func NewToken() (token, hash string, err error) {
	var b [32]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", "", err
	}
	token = base64.RawURLEncoding.EncodeToString(b[:])
	return token, HashToken(token), nil
}

// HashToken is the stored form of a token (hex SHA-256).
func HashToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

// SaleItem is a published item with its sale mode and the number of
// active freezes (editor list).
type SaleItem struct {
	ProductID, Slug, Title, Seller, Mode string
	Price                                money.Money
	Freezes                              int
	// price flags of the item (ADR-0037, ADR-0038)
	Affiliate, PriceFrom bool
	PriceNote            string
}
