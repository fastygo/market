package pb_test

import (
	"context"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"

	"github.com/pocketbase/pocketbase/core"

	"github.com/fastygo/market/internal/crm"
	"github.com/fastygo/market/internal/crmhost"

	"github.com/fastygo/market/internal/account"
	"github.com/fastygo/market/internal/freeze"
	"github.com/fastygo/market/internal/i18n"
	"github.com/fastygo/market/internal/ordering"
	"github.com/fastygo/market/internal/payments"
	"github.com/fastygo/market/internal/payments/fakegw"
	"github.com/fastygo/market/internal/platform/pb"
	"github.com/fastygo/market/internal/platform/pb/pbtest"
	"github.com/fastygo/market/internal/platform/ratelimit"
	"github.com/fastygo/market/internal/region/ru"
	"github.com/fastygo/market/internal/web"
	"github.com/fastygo/market/ui/dict"
)

type freezeMails struct {
	mu   sync.Mutex
	outs []freeze.Outcome
}

func (m *freezeMails) FreezeEmail(_ context.Context, out freeze.Outcome) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.outs = append(m.outs, out)
	return nil
}

func (m *freezeMails) last() freeze.Outcome {
	m.mu.Lock()
	defer m.mu.Unlock()
	if len(m.outs) == 0 {
		return freeze.Outcome{}
	}
	return m.outs[len(m.outs)-1]
}

// TestFreezeFlowRoutes drives the price freeze through the real routes:
// the product page form, the honeypot, the confirmation link, the editor
// list and the sale switch (ADR-0037).
func TestFreezeFlowRoutes(t *testing.T) {
	app := pbtest.New(t)
	prod, _ := app.FindFirstRecordByData("products", "slug", "aurora-theme")
	prod.Set("sale_mode", "freeze_only")
	if err := app.Save(prod); err != nil {
		t.Fatal(err)
	}
	users, _ := app.FindCollectionByNameOrId("users")
	ed := core.NewRecord(users)
	ed.SetEmail("editor@example.com")
	ed.SetPassword("test-password-123")
	ed.SetVerified(true)
	if err := app.Save(ed); err != nil {
		t.Fatal(err)
	}
	roles, _ := app.FindCollectionByNameOrId("user_roles")
	er := core.NewRecord(roles)
	er.Set("user", ed.Id)
	er.Set("role", "editor")
	er.Set("status", "active")
	if err := app.Save(er); err != nil {
		t.Fatal(err)
	}

	en, _ := i18n.Parse(dict.EN)
	mails := &freezeMails{}
	fz := &pb.Freezes{App: app}
	cab := &web.Cabinet{
		Users: &pb.Users{App: app}, Magic: account.Magic{Key: []byte("session-key")},
		Orders: &pb.Account{App: app}, CSRFKey: []byte("csrf-key"),
		Items: &pb.Authoring{App: app}, Roles: &pb.Cabinet{App: app}, TermsVersion: "1", Method: "card",
		Freezes: fz, FreezeMailer: mails, FreezeLimit: &ratelimit.Limiter{Max: 3, Window: 600e9}, SaleMode: &pb.Authoring{App: app},
	}
	repo := &pb.Catalog{App: app}
	h := web.New(web.Handler{Catalog: repo, Storefronts: repo, StorefrontCode: "default", Dict: en,
		Commerce: &web.Commerce{Cabinet: cab, Orders: &ordering.Service{Store: &pb.Orders{App: app}, Tax: ru.TaxPolicy{},
			Gateways: map[string]payments.Gateway{"fake": fakegw.New([]byte("test-secret"))}, RequiredConsents: []string{"terms"}, Freezes: fz}}, Editorial: &pb.Editorial{App: app}})
	sales := h.SalesConfig()
	h.Extend(func(m *http.ServeMux) { crm.Mount(m, crmhost.Reader{App: app}, sales) })
	outer := http.NewServeMux()
	for _, p := range append(web.AllPatterns(), sales.Patterns()...) {
		outer.Handle(p, h)
	}
	srv := httptest.NewServer(outer)
	t.Cleanup(srv.Close)
	cab.AllowedOrigin = srv.URL

	jar, _ := cookiejar.New(nil)
	c := &http.Client{Jar: jar, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	token := ""
	get := func(path string) (int, string, http.Header) {
		t.Helper()
		res, err := c.Get(srv.URL + path)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		b, _ := io.ReadAll(res.Body)
		if tok := field(reCSRF, string(b)); tok != "" {
			token = tok
		}
		return res.StatusCode, string(b), res.Header
	}
	post := func(path string, v url.Values) (int, string, string) {
		t.Helper()
		v.Set("csrf", token)
		res, err := c.PostForm(srv.URL+path, v)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		b, _ := io.ReadAll(res.Body)
		return res.StatusCode, res.Header.Get("Location"), string(b)
	}

	code, body, _ := get("/products/aurora-theme")
	if code != 200 || !strings.Contains(body, `data-freeze="aurora-theme"`) || strings.Contains(body, `/checkout/aurora-theme`) ||
		!strings.Contains(body, `name="website"`) || strings.Contains(body, `name="marketing" value="1" checked`) {
		t.Fatalf("product page in freeze mode: %d", code)
	}
	if code, loc, _ := post("/checkout/form", url.Values{"product": {"aurora-theme"}, "email": {"a@example.com"}, "terms": {"1"}}); code != http.StatusSeeOther || !strings.HasSuffix(loc, "#freeze") {
		t.Fatalf("checkout of a freeze_only item: %d %s", code, loc)
	}
	if code, _, _ := get("/checkout/aurora-theme"); code != http.StatusSeeOther {
		t.Fatalf("checkout page: %d", code)
	}
	// the honeypot answers like a success and stores nothing
	if code, _, _ := post("/freeze", url.Values{"product": {"aurora-theme"}, "email": {"bot@example.com"}, "website": {"x"}}); code != 200 || len(mails.outs) != 0 {
		t.Fatalf("honeypot: %d %d", code, len(mails.outs))
	}
	if code, _, _ := post("/freeze", url.Values{"product": {"aurora-theme"}, "email": {"fan@example.com"}, "marketing": {"1"}}); code != 200 {
		t.Fatalf("freeze request: %d", code)
	}
	out := mails.last()
	if out.Kind != freeze.OutcomeConfirm || out.Token == "" || out.Email != "fan@example.com" {
		t.Fatalf("mail outcome %+v", out)
	}
	// opening the link confirms nothing; the button does
	code, body, hdr := get("/freeze/confirm?t=" + url.QueryEscape(out.Token))
	if code != 200 || !strings.Contains(body, `action="/freeze/confirm"`) || hdr.Get("Referrer-Policy") != "no-referrer" {
		t.Fatalf("confirm page %d", code)
	}
	if lines, _ := fz.ActiveLines(context.Background(), "fan@example.com"); len(lines) != 0 {
		t.Fatal("GET must not confirm")
	}
	if code, _, body := post("/freeze/confirm", url.Values{"t": {out.Token}}); code != 200 || !strings.Contains(body, "ui.freeze.done_title") {
		t.Fatalf("confirm: %d", code)
	}
	if lines, _ := fz.ActiveLines(context.Background(), "fan@example.com"); len(lines) != 1 {
		t.Fatal("not active after confirm")
	}
	if code, _, _ := post("/freeze/confirm", url.Values{"t": {out.Token}}); code != http.StatusUnprocessableEntity {
		t.Fatalf("token reuse: %d", code)
	}
	// rate limit: 3 per 10 minutes per email
	for i := 0; i < 3; i++ {
		post("/freeze", url.Values{"product": {"aurora-theme"}, "email": {"many@example.com"}})
	}
	if code, _, _ := post("/freeze", url.Values{"product": {"aurora-theme"}, "email": {"many@example.com"}}); code != http.StatusTooManyRequests {
		t.Fatalf("rate limit: %d", code)
	}

	// a guest does not see the editor list
	if code, _, _ := get("/editor/freezes"); code != http.StatusSeeOther {
		t.Fatalf("guest editor list: %d", code)
	}
	_, _, _ = get("/account")
	if code, _, _ := post("/account/login", url.Values{"email": {"editor@example.com"}, "password": {"test-password-123"}}); code != http.StatusSeeOther {
		t.Fatalf("login %d", code)
	}
	code, body, _ = get("/editor/freezes?status=active")
	if code != 200 || !strings.Contains(body, "fan@example.com") {
		t.Fatalf("editor list %d", code)
	}
	if code, loc, _ := post("/editor/freezes", url.Values{"product": {prod.Id}, "mode": {"on_sale"}}); code != http.StatusSeeOther || !strings.Contains(loc, "ok=ui.freeze.notified") {
		t.Fatalf("open sales: %d %s", code, loc)
	}
	n := 0
	_ = app.DB().NewQuery("SELECT COUNT(*) FROM outbox WHERE topic = 'email.freeze_on_sale'").Row(&n)
	if n != 1 {
		t.Fatalf("on sale emails queued: %d", n)
	}
	code, body, _ = get("/products/aurora-theme")
	if code != 200 || strings.Contains(body, `data-freeze=`) || !strings.Contains(body, `/checkout/aurora-theme`) {
		t.Fatal("product page on sale")
	}

	// sales CRM (ADR-0039): editors without chief_editor get 403
	if code, body, _ := get("/editor/sales"); code != http.StatusForbidden || !strings.Contains(body, `data-page="crm-denied"`) {
		t.Fatalf("crm for an editor: %d", code)
	}
	if err := (&pb.Cabinet{App: app}).Grant(context.Background(), "editor@example.com", "chief_editor", "test"); err != nil {
		t.Fatal(err)
	}
	code, body, hdr = get("/editor/sales")
	if code != 200 || !strings.Contains(body, `data-page="crm"`) || !strings.Contains(body, `href="/editor/sales"`) ||
		!strings.Contains(body, "Aurora") || hdr.Get("Cache-Control") != "no-store" {
		t.Fatalf("crm sales %d", code)
	}
	code, body, _ = get("/editor/sales?item=" + prod.Id)
	if code != 200 || !strings.Contains(body, "fan@example.com") {
		t.Fatalf("crm item %d", code)
	}
	code, body, _ = get("/editor/sales/customer?email=fan@example.com")
	if code != 200 || !strings.Contains(body, "mailto:fan@example.com") || !strings.Contains(body, "Freeze confirmed") || strings.Contains(body, ">sent<") {
		t.Fatalf("crm customer %d", code)
	}
	if code, body, hdr := get("/editor/sales/export.csv"); code != 200 || !strings.HasPrefix(hdr.Get("Content-Type"), "text/csv") || !strings.HasPrefix(body, "\ufeff") {
		t.Fatalf("crm csv %d", code)
	}

	// price flags from the editor: "from" on with an empty note stores the default note
	_, _, _ = get("/editor/freezes")
	if code, _, _ := post("/editor/freezes", url.Values{"product": {prod.Id}, "pricing": {"1"}, "price_from": {"1"}, "price_note": {""}}); code != http.StatusSeeOther {
		t.Fatalf("pricing: %d", code)
	}
	rec, _ := app.FindRecordById("products", prod.Id)
	if !rec.GetBool("price_from") || rec.GetBool("affiliate_enabled") || !strings.HasPrefix(rec.GetString("price_note"), "Implementation price") {
		t.Fatalf("pricing stored: %v %v %q", rec.GetBool("price_from"), rec.GetBool("affiliate_enabled"), rec.GetString("price_note"))
	}
	code, body, _ = get("/products/aurora-theme")
	if code != 200 || !strings.Contains(body, "data-price-note") || !strings.Contains(body, "from ") {
		t.Fatalf("product page with a from price: %d", code)
	}
}
