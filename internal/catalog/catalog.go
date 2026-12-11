// Package catalog is the read side of products for the storefront (phase 0).
// It knows one generic product; the product type is a code (ADR-0019) and no
// code here branches on it.
package catalog

import (
	"context"
	"errors"
	"time"

	"github.com/fastygo/market/internal/platform/money"
)

// ErrNotFound is returned when a published product or category is missing.
var ErrNotFound = errors.New("catalog: not found")

// DefaultProductType is the plain product page with Download and Preview.
const DefaultProductType = "plain"

// Category is a catalog category.
type Category struct {
	Slug  string
	Title string
}

// Product is the storefront view of a published product with its lowest
// active offer in the storefront currency.
type Product struct {
	ID          string
	Slug        string
	Title       string
	Excerpt     string
	Description string
	// DescriptionHTML is sanitized HTML derived from Description (ADR-0031).
	// Empty: the storefront falls back to splitting Description on blank lines.
	DescriptionHTML string
	ProductType     string
	DemoURL         string
	CoverURL        string
	CoverSrcset     string // WebP srcset from internal/media; empty if none
	Category        Category
	SellerName      string
	SellerSlug      string
	Price           money.Money
	HasOffer        bool
	// Stack and Tags come from attributes (ADR-0035 product card).
	Stack       string
	Tags        []string
	Rating      float64
	RatingCount int
	PublishedAt time.Time
	// UpdatedAt is the entry's last change (sitemap lastmod).
	UpdatedAt time.Time
	// OnSale is false while the item only accepts price freezes
	// (ADR-0037); IntroUntil is when the intro price ends.
	OnSale     bool
	IntroUntil time.Time
	// Affiliate is false for items without the partner program (flagship
	// items, ADR-0038). PriceFrom shows every price of the item as "from";
	// PriceNote is plain text under the price (ADR-0037).
	Affiliate bool
	PriceFrom bool
	PriceNote string
	// Product page only (Product): gallery, licenses and releases.
	Images   []string
	Offers   []Offer
	Releases []Release
}

// Offer is one active license of a product in the storefront currency.
type Offer struct {
	License       string
	Price         money.Money
	SupportMonths int
	// Regular is the price after the intro period; zero: unchanged.
	Regular money.Money
}

// Release is a published product version.
type Release struct {
	Version, Changelog string
	Size               int64
	At                 time.Time
}

// Seller is the public author profile (ADR-0020): only `display_name`
// and public profile fields, never legal data. Only `active` sellers are
// public.
type Seller struct {
	ID          string
	Slug        string
	DisplayName string
	Headline    string
	Bio         string // plain text, paragraphs on blank lines
	AvatarURL   string
	Website     string
	JoinedAt    time.Time
	ItemsCount  int // published products
}

// Filter narrows a product list.
type Filter struct {
	Category string
	Seller   string // seller slug
	Query    string // search in title, excerpt, category and author name
	Exclude  string // product slug left out (more from this author)
	Limit    int
	Offset   int // numbered storefront pages; capped by MaxPage
	// Sort: "" newest, "price", "-price", "popular", "rating".
	Sort     string
	MinPrice int64 // minor units, 0 none
	MaxPrice int64
	Free     bool
	IDs      []string // only these products (collections)
}

// PageSize and MaxPage bound the numbered catalog pages: OFFSET is cheap
// at this size (the list reads in index order), and the cap keeps a
// crawler from walking arbitrarily deep pages. Keyset pagination on
// (created, id) is for an API or an endless feed, which do not exist yet.
const (
	PageSize = 100
	MaxPage  = 100
)

// Reader is declared here (consumer side) and implemented by internal/platform/sqlstore.
type Reader interface {
	Categories(ctx context.Context) ([]Category, error)
	Category(ctx context.Context, slug string) (Category, error)
	Products(ctx context.Context, currency string, f Filter) ([]Product, error)
	Product(ctx context.Context, currency, slug string) (Product, error)
	// Seller loads an active seller's public profile by slug.
	Seller(ctx context.Context, slug string) (Seller, error)
}

// FreezeOnly reports whether the product page shows the price freeze card
// instead of Buy: the item is not on sale yet and is not free (a free item
// has no price to freeze; it shows "not available yet" until sales open).
func (p Product) FreezeOnly() bool { return p.HasOffer && !p.OnSale && p.Price.Minor > 0 }
