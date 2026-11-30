package screens

import (
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/fastygo/market/internal/account"
	"github.com/fastygo/market/internal/catalog"
	"github.com/fastygo/market/internal/platform/money"
)

// SignInView is the sign-in and register page state.
type SignInView struct {
	CSRF, Email, Next string
	ErrorKey, InfoKey string
	// Register shows the account creation form first.
	Register bool
	// Closed hides account creation (MARKET_SIGNUPS=closed).
	Closed bool
}

// CheckoutView is the product page buy form.
type CheckoutView struct {
	Enabled, Signed  bool
	CSRF, Key, Terms string
	Email, ErrorKey  string
	// Frozen is the frozen unit price per license of the signed-in buyer
	// (ADR-0037); FreezeNote tells guests a freeze applies at payment.
	Frozen     map[string]int64
	FreezeNote bool
}

// ReturnView is the provider return page.
type ReturnView struct {
	State     string // paid, pending, failed
	OrderHref string // only for the signed-in owner
	// Number and Downloads are shown to the order owner and to the browser
	// that placed the order (signed order cookie); Downloads are signed
	// /dl links of the paid items.
	Number    string
	Downloads []ReturnDownload
}

// ReturnDownload is one paid item on the return page.
type ReturnDownload struct {
	Title, Href string
}

// FakePayView is the development provider page.
type FakePayView struct {
	ID     string
	Amount money.Money
}

// OrderHref is the cabinet URL of an order.
func OrderHref(number string) string { return "/account/orders/" + number }

func orderStatusKey(st string) string { return "ui.order.status." + st }

func accessKey(ent string) string {
	switch ent {
	case "active", "refunded", "disputed", "revoked":
		return "ui.account.access." + ent
	}
	return "ui.account.access.none"
}

func fmtDate(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.UTC().Format("2006-01-02")
}

func returnKey(state string) string { return "ui.checkout.return_" + state }

func strPtr(s string) *string { return &s }

func licenseTitle(s Shell, l string) string {
	return s.T("ui.account.license") + ": " + strings.ToUpper(l[:min(1, len(l))]) + l[min(1, len(l)):]
}

var _ = account.Order{}

// PriceLabel is the catalog price, or the "Free" label for a 0-amount offer.
func PriceLabel(s Shell, p catalog.Product) string {
	if !p.HasOffer {
		return ""
	}
	if p.Price.Minor == 0 {
		return s.T("ui.checkout.free")
	}
	return formatMinor(p.Price.Minor, p.Price.Currency)
}

// IsFree is true when the product has a 0-amount offer.
func IsFree(p catalog.Product) bool {
	return p.HasOffer && p.Price.Minor == 0
}

// FreeSignInHref is the sign-in page with a return to the product.
func FreeSignInHref(slug string) string {
	return "/account?next=" + url.QueryEscape("/products/"+slug)
}

func ItemEditHref(id string) string { return "/account/items/" + id }

func versionString(n int) string {
	return strconv.Itoa(n)
}
