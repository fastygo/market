// Package marketapp wires the market's commerce (ordering, payments, licensing, receipts, price
// freezes, mail, the buyer cabinet) on the SQL adapters for the Laravel Go binary (ADR-0040). It
// mirrors the wire() of the former PocketBase binary: same env, same services, the outbox and inbox
// workers and the four cron jobs as Laravel ticks.
package marketapp

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/fastygo/market/internal/admin"
	"github.com/fastygo/market/internal/platform/metrics"
	"go.laravel.com/db"

	laravel "go.laravel.com"

	"github.com/fastygo/market/internal/account"
	"github.com/fastygo/market/internal/i18n"
	"github.com/fastygo/market/internal/licensing"
	"github.com/fastygo/market/internal/mail"
	"github.com/fastygo/market/internal/mail/resend"
	"github.com/fastygo/market/internal/mail/smtpmail"
	"github.com/fastygo/market/internal/mail/unisender"
	"github.com/fastygo/market/internal/notify"
	"github.com/fastygo/market/internal/ordering"
	"github.com/fastygo/market/internal/payments"
	"github.com/fastygo/market/internal/payments/fakegw"
	"github.com/fastygo/market/internal/payments/yookassa"
	"github.com/fastygo/market/internal/platform/clientip"
	"github.com/fastygo/market/internal/platform/ratelimit"
	"github.com/fastygo/market/internal/platform/sqlstore"
	"github.com/fastygo/market/internal/region/ru"
	"github.com/fastygo/market/internal/taxdocs"
	"github.com/fastygo/market/internal/taxdocs/fakeissuer"
	"github.com/fastygo/market/internal/web"
)

// Commerce is the wired money path.
type Commerce struct {
	Config  Config
	Web     *web.Commerce
	Orders  *ordering.Service
	Freezes *sqlstore.Freezes
	Notify  *notify.Service
	Users   *sqlstore.Users
	Mailer  mail.Sender
	Log     *slog.Logger
	// Metrics are served on MetricsAddr (loopback only) when it is set.
	Metrics     *metrics.Metrics
	MetricsAddr string
	metricsOnce sync.Once
}

// Options are what the host supplies.
type Options struct {
	DataDir string
	Getenv  func(string) string
	Log     *slog.Logger
	// Brand returns the storefront brand name of emails (read per send).
	Brand func(ctx context.Context) string
}

// Build reads env and wires the commerce services. It touches no database: the store calls run
// later on request and tick contexts.
func Build(o Options) (*Commerce, error) {
	getenv := o.Getenv
	if getenv == nil {
		getenv = os.Getenv
	}
	log := o.Log
	if log == nil {
		log = slog.Default()
	}
	env := func(k, def string) string {
		if v := getenv(k); v != "" {
			return v
		}
		return def
	}
	cfg, err := LoadConfig(getenv, o.DataDir)
	if err != nil {
		return nil, err
	}
	for _, w := range cfg.Warnings {
		log.Warn("market config", "warning", w)
	}
	fake := getenv("MARKET_FAKE_GATEWAY") == "1"
	reg := payments.NewRegistry()
	var fakeGW *fakegw.Gateway
	if fake {
		fakeGW = fakegw.New(secret(getenv, "MARKET_FAKE_WEBHOOK_SECRET", log))
		reg.Add(fakeGW)
		log.Warn("fake payment gateway enabled (development only)")
	}
	orders := &sqlstore.Orders{}
	var issuer taxdocs.Issuer
	if fake {
		fi := fakeissuer.New()
		issuer, orders.TaxDocs, orders.IssuerCode = fi, ru.Receipts{}, fi.Code()
		log.Warn("fake tax document issuer enabled (development only)")
	}
	publicURL, ip := cfg.PublicURL, cfg.ClientIP
	var yk *yookassa.Gateway
	if gw, err := yooKassa(getenv, publicURL, ip, log); err != nil {
		return nil, err
	} else if gw != nil {
		yk = gw
		reg.Add(gw)
	}
	if missing := reg.Filter(cfg.PaymentProviders); len(missing) > 0 {
		log.Warn("payment allow-list names a provider that is not configured", "missing", missing)
	}
	reg.SetRules(cfg.PaymentRules)
	if yk != nil {
		if _, ok := reg.Gateway(yookassa.Code); ok && getenv("MARKET_YOOKASSA_RECEIPTS") != "0" {
			issuer, orders.TaxDocs, orders.IssuerCode = yookassa.Receipts{G: yk}, ru.Receipts{}, string(yookassa.Code)
		}
	}
	svc := &ordering.Service{
		Store: orders, Tax: ru.TaxPolicy{}, Gateways: reg.Map(), Registry: reg, Entity: cfg.PaymentEntity,
		Issuer: issuer, PaymentTimeout: cfg.PaymentTimeout,
		RequiredConsents: []string{"terms"},
		ReturnURL:        func(orderID string) string { return publicURL + "/checkout/return/" + orderID },
	}
	users := &sqlstore.Users{Key: cfg.SessionKey}
	magic := account.Magic{Key: cfg.SessionKey}
	next, err := mailSender(getenv, o.DataDir, cfg.Dev, log)
	if err != nil {
		return nil, err
	}
	// every email goes through the one sender and is journaled in mail_events (ADR-0039)
	mailer := sqlstore.JournalSender{Next: next}
	freezes := &sqlstore.Freezes{}
	svc.Freezes = freezes
	note := &notify.Service{Store: &sqlstore.Account{}, Users: users, Magic: magic, Mailer: mailer,
		PublicURL: publicURL, Brand: o.Brand, Freezes: freezes}
	svc.Outbox = map[string]ordering.OutboxHandler{
		"email.purchase": func(ctx context.Context, key string, payload json.RawMessage) error {
			err := note.PurchaseEmail(ctx, key, payload)
			log.Info("email.purchase", "key", key, "mailer", mailer.Code(), "err", err)
			return err
		},
		"email.freeze_on_sale": func(ctx context.Context, key string, payload json.RawMessage) error {
			err := note.FreezeOnSaleEmail(ctx, key, payload)
			log.Info("email.freeze_on_sale", "key", key, "mailer", mailer.Code(), "err", err)
			return err
		},
	}
	dlKey := cfg.DownloadKey
	var presigner licensing.Presigner
	var files http.Handler
	if cfg.S3 != nil {
		presigner = *cfg.S3
	} else {
		presigner = licensing.LocalPresigner{BaseURL: publicURL + "/files", Key: dlKey}
		files = licensing.LocalFiles{Dir: cfg.FilesDir, Key: dlKey}
	}
	lic := &licensing.Service{Store: &sqlstore.Downloads{}, Signer: licensing.Signer{Key: dlKey}, Presigner: presigner, URLTTL: cfg.URLTTL}
	rels := &sqlstore.Releases{}
	items := &sqlstore.Authoring{MediaDir: admin.MediaDir(o.DataDir)}
	cab := &web.Cabinet{Users: users, Magic: magic, Orders: &sqlstore.Account{}, Mailer: note, CSRFKey: cfg.SessionKey,
		Items: items, Roles: &sqlstore.Cabinet{}, Releases: rels, Moderation: rels, SaleMode: items,
		Secure: strings.HasPrefix(publicURL, "https://"), AllowedOrigin: origin(publicURL),
		TermsVersion: env("MARKET_TERMS_VERSION", "1"), Method: env("MARKET_CHECKOUT_METHOD", "card"),
		SignupsOpen: env("MARKET_SIGNUPS", "closed") == "open",
		// price freeze (ADR-0037): 3 requests per 10 minutes per IP and per email
		Freezes: freezes, FreezeMailer: note, FreezeLimit: &ratelimit.Limiter{Max: 3, Window: 10 * time.Minute}}
	if cfg.S3 != nil {
		cab.ReleaseFiles = web.S3ReleaseStore{S3: *cfg.S3}
		cab.UploadDir = filepath.Join(o.DataDir, "uploads")
	} else {
		cab.ReleaseFiles = web.LocalReleaseStore{Dir: cfg.FilesDir}
		cab.UploadDir = filepath.Join(cfg.FilesDir, ".uploads")
	}
	cleanUploads(cab.UploadDir, log)
	wc := &web.Commerce{Auth: bearer(users), Operator: operator(getenv("MARKET_OPERATOR_TOKEN")), Orders: svc, Licenses: lic,
		FakePay: fakeGW, HashSalt: string(dlKey), Cabinet: cab, Files: files, ClientIP: ip.IP, AuthLimit: ratelimit.NewAuth()}
	// metrics (slo.md): write transaction stats; the endpoint is opt-in on a loopback listener
	met := metrics.New()
	sqlstore.TxStats = met.Tx
	return &Commerce{Config: cfg, Web: wc, Orders: svc, Freezes: freezes, Notify: note, Users: users, Mailer: mailer, Log: log,
		Metrics: met, MetricsAddr: getenv("MARKET_METRICS_ADDR")}, nil
}

// SetDict sets the email dictionary (the instance locale with the ui_messages overlay, read
// from the database when the storefront starts).
func (c *Commerce) SetDict(d *i18n.Dict) { c.Notify.Dict = d }

// Ticks are the workers and cron jobs of the market as Laravel ticks of the server process:
// one inbox and one outbox drain every 2 s, payment timeouts every minute, price freezes and
// reconciliation every 5 minutes.
func (c *Commerce) Ticks() []laravel.Tick {
	server := func(h laravel.Host) bool { return h.IsServer() }
	drain := func(name string, step func(context.Context) (bool, error)) func(context.Context) error {
		return func(ctx context.Context) error {
			for i := 0; i < 200 && ctx.Err() == nil; i++ {
				more, err := step(ctx)
				if err != nil {
					c.Log.Warn("worker", "worker", name, "err", err)
					return nil
				}
				if !more {
					return nil
				}
			}
			return nil
		}
	}
	return []laravel.Tick{
		{Name: "market:inbox", Every: 2 * time.Second, When: server, Run: drain("inbox", c.Orders.ProcessInboxOnce)},
		{Name: "market:outbox", Every: 2 * time.Second, When: server, Run: drain("outbox", c.Orders.ProcessOutboxOnce)},
		{Name: "market:payment-timeouts", Every: time.Minute, When: server, Run: func(ctx context.Context) error {
			if n, err := c.Orders.RequestTimeouts(ctx); err != nil || n > 0 {
				c.Log.Info("payment timeouts", "requested", n, "err", err)
			}
			return nil
		}},
		{Name: "market:freezes", Every: 5 * time.Minute, Immediately: true, When: server, Run: func(ctx context.Context) error {
			if n, err := c.Freezes.Cleanup(ctx); err != nil || n > 0 {
				c.Log.Info("freeze cleanup", "deleted", n, "err", err)
			}
			if n, err := c.Freezes.PromoteRegularPrices(ctx); err != nil || n > 0 {
				c.Log.Info("regular prices", "offers", n, "err", err)
			}
			return nil
		}},
		// hourly planner statistics on SQLite (PocketBase's market_db_optimize); PostgreSQL has
		// autovacuum/autoanalyze
		{Name: "market:db-optimize", Every: time.Hour, When: server, Run: func(ctx context.Context) error {
			if db.From(ctx).Dialect() == db.SQLite {
				if _, err := db.Exec(ctx, "PRAGMA optimize"); err != nil {
					c.Log.Warn("db optimize", "err", err)
				}
			}
			return nil
		}},
		{Name: "market:reconcile", Every: 5 * time.Minute, When: server, Run: func(ctx context.Context) error {
			if n, err := c.Orders.Reconcile(ctx); err != nil || n > 0 {
				c.Log.Info("reconcile", "items", n, "err", err)
			}
			return nil
		}},
	}
}

// bearer reads a buyer session token (the cabinet cookie value) from the Authorization header.
func bearer(users *sqlstore.Users) func(r *http.Request) (web.Buyer, bool) {
	return func(r *http.Request) (web.Buyer, bool) {
		tok := strings.TrimSpace(strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer "))
		if tok == "" {
			return web.Buyer{}, false
		}
		u, err := users.FromSession(r.Context(), tok)
		if err != nil {
			return web.Buyer{}, false
		}
		return web.Buyer{ID: u.ID, Email: u.Email}, true
	}
}

// operator authenticates operator commands (refunds) with MARKET_OPERATOR_TOKEN as a bearer
// token; unset disables them (PocketBase superuser tokens are gone, ADR-0040).
func operator(token string) func(r *http.Request) (string, bool) {
	if len(token) < 32 {
		return nil
	}
	want := sha256.Sum256([]byte(token))
	return func(r *http.Request) (string, bool) {
		tok := strings.TrimSpace(strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer "))
		got := sha256.Sum256([]byte(tok))
		if tok == "" || subtle.ConstantTimeCompare(got[:], want[:]) != 1 {
			return "", false
		}
		return "operator", true
	}
}

func yooKassa(getenv func(string) string, publicURL string, ip clientip.Resolver, log *slog.Logger) (*yookassa.Gateway, error) {
	shop := getenv("MARKET_YOOKASSA_SHOP_ID")
	if shop == "" {
		return nil, nil
	}
	if publicURL == "" {
		return nil, fmt.Errorf("MARKET_PUBLIC_URL is required with YooKassa (absolute return URL)")
	}
	gw, err := yookassa.New(yookassa.Config{
		ShopID: shop, SecretKey: getenv("MARKET_YOOKASSA_SECRET_KEY"), BaseURL: getenv("MARKET_YOOKASSA_API_URL"),
		Receipts: getenv("MARKET_YOOKASSA_RECEIPTS") != "0", RefundReceipts: getenv("MARKET_YOOKASSA_REFUND_RECEIPTS") == "1",
		VATCode: ru.YooKassaVATCode, CheckIP: getenv("MARKET_YOOKASSA_CHECK_IP") != "0",
		ClientIP: ip.IP,
	})
	if err != nil {
		return nil, err
	}
	log.Info("payment provider enabled", "provider", "yookassa")
	return gw, nil
}

// mailSender builds the transport (ADR-0026): smtp (MARKET_SMTP_*), unisender, resend or file.
// The default is smtp when MARKET_SMTP_HOST is set, else file in development. In production an
// unset provider or the PocketBase one ("pocketbase", the SMTP account of the PocketBase admin
// UI, gone with it) needs MARKET_SMTP_HOST: mail is never written to files silently.
func mailSender(getenv func(string) string, dataDir string, dev bool, log *slog.Logger) (mail.Sender, error) {
	from, name := getenv("MARKET_MAIL_FROM"), getenv("MARKET_MAIL_FROM_NAME")
	fileSender := func() mail.Sender {
		dir := getenv("MARKET_MAIL_DIR")
		if dir == "" {
			dir = filepath.Join(dataDir, "mail")
		}
		return mail.FileSender{Dir: dir, From: from}
	}
	p := getenv("MARKET_MAIL_PROVIDER")
	if p == "" || p == "pocketbase" {
		switch {
		case getenv("MARKET_SMTP_HOST") != "":
			p = "smtp"
		case dev:
			p = "file"
		default:
			return nil, fmt.Errorf("MARKET_MAIL_PROVIDER=%q needs MARKET_SMTP_HOST (with MARKET_SMTP_PORT, MARKET_SMTP_USERNAME, MARKET_SMTP_PASSWORD) in production: the PocketBase mail settings are gone; or set MARKET_MAIL_PROVIDER=unisender|resend|file", p)
		}
	}
	switch p {
	case "smtp":
		if getenv("MARKET_SMTP_HOST") == "" {
			return nil, fmt.Errorf("MARKET_MAIL_PROVIDER=smtp needs MARKET_SMTP_HOST")
		}
		return &smtpmail.Sender{Host: getenv("MARKET_SMTP_HOST"), Port: getenv("MARKET_SMTP_PORT"),
			Username: getenv("MARKET_SMTP_USERNAME"), Password: getenv("MARKET_SMTP_PASSWORD"), TLS: getenv("MARKET_SMTP_TLS"),
			From: from, FromName: name}, nil
	case "unisender":
		return unisender.New(unisender.Sender{APIKey: getenv("MARKET_MAIL_API_KEY"), BaseURL: getenv("MARKET_MAIL_API_URL"), From: from, FromName: name})
	case "resend":
		if name != "" {
			from = name + " <" + from + ">"
		}
		return resend.New(resend.Sender{APIKey: getenv("MARKET_MAIL_API_KEY"), BaseURL: getenv("MARKET_MAIL_API_URL"), From: from})
	case "file":
		log.Warn("mail is written to files (MARKET_MAIL_PROVIDER=file or no MARKET_SMTP_HOST; development only)")
		return fileSender(), nil
	default:
		return nil, fmt.Errorf("unknown MARKET_MAIL_PROVIDER %q", p)
	}
}

func origin(u string) string {
	scheme, rest, ok := strings.Cut(u, "://")
	if !ok {
		return ""
	}
	host, _, _ := strings.Cut(rest, "/")
	return scheme + "://" + host
}

func secret(getenv func(string) string, k string, log *slog.Logger) []byte {
	if v := getenv(k); v != "" {
		return []byte(v)
	}
	b := make([]byte, 32)
	_, _ = rand.Read(b)
	log.Warn("secret not set, using a random per-process key", "env", k)
	return b
}

func cleanUploads(dir string, log *slog.Logger) {
	old, _ := filepath.Glob(filepath.Join(dir, ".release-*"))
	for _, f := range old {
		if err := os.Remove(f); err == nil {
			log.Info("removed stale release upload", "file", filepath.Base(f))
		}
	}
}

// ServeMetrics starts the loopback metrics and pprof listener once when MARKET_METRICS_ADDR is
// set (the server process only; commands never call it).
func (c *Commerce) ServeMetrics() {
	if c.MetricsAddr == "" {
		return
	}
	c.metricsOnce.Do(func() {
		if _, err := c.Metrics.Listen(c.MetricsAddr); err != nil {
			c.Log.Error("metrics listener", "addr", c.MetricsAddr, "err", err)
			return
		}
		c.Log.Info("metrics and pprof on loopback", "addr", c.MetricsAddr)
	})
}
