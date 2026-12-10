package crm

import (
	"context"
	"encoding/csv"
	"io"
	"strconv"
	"strings"
	"time"
)

// The host implements Reader over its own tables (orders, order lines, entitlements, downloads,
// consents, price freezes, products and mail_events): the SQL stores of the Laravel Go market
// (internal/platform/sqlstore) and the PocketBase adapter of cmd/market (internal/crmhost).

// Item is a product with its sales counters.
type Item struct {
	ID, Slug, Title       string
	Orders, Paid, Freezes int
}

// Mail is one journal row.
type Mail struct {
	ID, To, Topic, Subject, Channel, Provider, Status, MessageID, Response string
	RefType, RefID                                                         string
	At                                                                     time.Time
}

// Sale is one order line of an item (or of a customer).
type Sale struct {
	OrderID, Number, Email, Status, Product, Title, License string
	Total                                                   int64
	Currency                                                string
	Created, PaidAt                                         time.Time
	Licensed                                                bool
	Downloads                                               int
	LastDownload                                            time.Time
	Marketing                                               bool
	Mails                                                   []Mail
}

// Paid reports whether the order is paid.
func (s Sale) Paid() bool { return s.Status == "paid" || s.Status == "fulfilled" }

// Freeze is a price freeze of an email.
type Freeze struct {
	ID, Email, Status, Product, Title string
	Price                             int64
	Currency                          string
	Marketing                         bool
	Created, Confirmed, Used          time.Time
}

// Event is one timeline entry of a customer.
type Event struct {
	At         time.Time
	Kind, Text string // kind: order, paid, download, freeze, freeze_confirmed, mail
	Status     string // mail: queued, sent, failed
}

// Customer is the card of one email.
type Customer struct {
	Email     string
	Marketing bool
	Sales     []Sale
	Freezes   []Freeze
	Mails     []Mail
	Timeline  []Event
}

// Filter narrows the sales list.
type Filter struct {
	Product string // product id; "" all
	State   string // "", "paid", "unpaid", "not_downloaded"
	Consent bool   // only buyers with marketing consent
	Limit   int
}

// Filter states.
const (
	StatePaid          = "paid"
	StateUnpaid        = "unpaid"
	StateNotDownloaded = "not_downloaded"
)

// Reader reads the CRM data.
type Reader interface {
	// Items lists products with orders or freezes, most orders first.
	Items(ctx context.Context) ([]Item, error)
	// Sales lists order lines by the filter, newest first, with their mails.
	Sales(ctx context.Context, f Filter) ([]Sale, error)
	// Freezes lists the freezes of a product ("" all) or of an email.
	Freezes(ctx context.Context, product, email string) ([]Freeze, error)
	// Customer builds the card of one email.
	Customer(ctx context.Context, email string) (Customer, error)
}

// CSVHeader is the first CSV row.
var CSVHeader = []string{"order", "email", "status", "item", "license", "total_minor", "currency", "created_utc", "paid_utc",
	"licensed", "downloads", "marketing"}

// WriteCSV writes sales as UTF-8 CSV with a BOM (spreadsheet apps).
func WriteCSV(w io.Writer, sales []Sale) error {
	if _, err := io.WriteString(w, "\ufeff"); err != nil {
		return err
	}
	cw := csv.NewWriter(w)
	if err := cw.Write(CSVHeader); err != nil {
		return err
	}
	ts := func(t time.Time) string {
		if t.IsZero() {
			return ""
		}
		return t.UTC().Format(time.RFC3339)
	}
	for _, s := range sales {
		if err := cw.Write([]string{s.Number, safeCell(s.Email), s.Status, safeCell(s.Title), s.License, strconv.FormatInt(s.Total, 10),
			s.Currency, ts(s.Created), ts(s.PaidAt), strconv.FormatBool(s.Licensed), strconv.Itoa(s.Downloads),
			strconv.FormatBool(s.Marketing)}); err != nil {
			return err
		}
	}
	cw.Flush()
	return cw.Error()
}

// safeCell stops spreadsheet formula injection.
func safeCell(s string) string {
	if s != "" && strings.ContainsRune("=+-@\t\r", rune(s[0])) {
		return "'" + s
	}
	return s
}

// MailStatuses of mail_events.
var MailStatuses = []string{StatusQueued, StatusSent, StatusFailed}

// Mail event statuses.
const (
	StatusQueued = "queued"
	StatusSent   = "sent"
	StatusFailed = "failed"
)
