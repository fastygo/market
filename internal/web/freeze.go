package web

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"github.com/fastygo/market/internal/authoring"
	"github.com/fastygo/market/internal/cabinet"
	"github.com/fastygo/market/internal/freeze"
	"github.com/fastygo/market/internal/web/screens"
)

// FreezeStore is the price freeze store (ADR-0037, platform/pb.Freezes).
type FreezeStore interface {
	Request(ctx context.Context, req freeze.Request) (freeze.Outcome, error)
	ByToken(ctx context.Context, token string) (freeze.Freeze, error)
	Confirm(ctx context.Context, token string) (freeze.Freeze, error)
	List(ctx context.Context, status string, limit int) ([]freeze.Freeze, error)
	Decide(ctx context.Context, id, action, by, note string) error
	SetSaleMode(ctx context.Context, productID, mode string) (int, error)
	SaleItems(ctx context.Context) ([]freeze.SaleItem, error)
	SetPricing(ctx context.Context, productID string, p authoring.Pricing) error
	ActiveLines(ctx context.Context, email string) ([]freeze.Line, error)
}

// FreezeMailer sends the answer to a freeze request (notify.Service).
type FreezeMailer interface {
	FreezeEmail(ctx context.Context, out freeze.Outcome) error
}

// SaleModeSetter is the seller switch of an item (platform/pb.Authoring).
type SaleModeSetter interface {
	SetSaleMode(ctx context.Context, userID, itemID, mode string) (int, error)
}

func (h *Handler) freezesOn() bool {
	c := h.Commerce
	return c != nil && c.Cabinet != nil && c.Cabinet.Freezes != nil
}

func (h *Handler) mountFreeze(m *http.ServeMux) {
	if !h.freezesOn() {
		return
	}
	m.HandleFunc("POST /freeze", h.freezeRequest)
	m.HandleFunc("GET /freeze/confirm", h.freezeConfirmPage)
	m.HandleFunc("POST /freeze/confirm", h.freezeConfirm)
	if h.Commerce.Cabinet.Roles != nil {
		m.HandleFunc("GET /editor/freezes", h.editorFreezes)
		m.HandleFunc("POST /editor/freezes", h.editorFreezeDecide)
	}
	if h.Commerce.Cabinet.SaleMode != nil && h.Commerce.Cabinet.Roles != nil {
		m.HandleFunc("POST /seller/items/{id}/sale", h.sellerItemSale)
	}
}

// freezeView is the product page freeze form state.
func (h *Handler) freezeView(w http.ResponseWriter, r *http.Request) screens.FreezeView {
	if !h.freezesOn() {
		return screens.FreezeView{}
	}
	v := screens.FreezeView{Enabled: true, CSRF: h.Commerce.Cabinet.csrf(w, r)}
	if b, ok := h.Commerce.buyer(r); ok {
		v.Email = b.Email
	}
	return v
}

// checkoutFreeze shows the frozen price to a signed-in buyer and a note
// to guests (the price is checked again at checkout by email).
func (h *Handler) checkoutFreeze(r *http.Request, cv *screens.CheckoutView, productID, currency string) {
	if !h.freezesOn() {
		return
	}
	if !cv.Signed {
		cv.FreezeNote = true
		return
	}
	lines, err := h.Commerce.Cabinet.Freezes.ActiveLines(r.Context(), cv.Email)
	if err != nil {
		h.Log.Warn("checkout: freezes", "err", err)
		return
	}
	for _, l := range lines {
		if l.ProductID == productID && l.Currency == currency {
			if cv.Frozen == nil {
				cv.Frozen = map[string]int64{}
			}
			cv.Frozen[l.License] = l.Price
		}
	}
}

func (h *Handler) freezeNotice(w http.ResponseWriter, r *http.Request, status int, v screens.FreezeNoticeView) {
	s, _, err := h.shell(r.Context(), h.Dict.T(v.TitleKey), "")
	if err != nil {
		h.fail(w, r, err)
		return
	}
	s.NoIndex = true
	w.Header().Set("X-Robots-Tag", "noindex")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Referrer-Policy", "no-referrer") // the link carries a token
	h.render(w, r, status, screens.FreezeNoticePage(s, v))
}

// freezeRequest is POST /freeze: always "check your mail" for a valid
// email, so the form tells nothing about other people's freezes.
func (h *Handler) freezeRequest(w http.ResponseWriter, r *http.Request) {
	if !h.parseForm(w, r) {
		return
	}
	c := h.Commerce
	slug := r.PostFormValue("product")
	back := screens.ProductHref(slug)
	email := strings.TrimSpace(r.PostFormValue("email"))
	sent := screens.FreezeNoticeView{TitleKey: "ui.freeze.sent_title", TextKey: "ui.freeze.sent_text", Email: email, Href: back}
	if r.PostFormValue("website") != "" { // honeypot: bots fill every field
		h.freezeNotice(w, r, http.StatusOK, sent)
		return
	}
	if lim := c.Cabinet.FreezeLimit; lim != nil {
		ipOK, _ := lim.Allow("freeze-ip:" + c.hash(c.clientIP(r)))
		mailOK, _ := lim.Allow("freeze-email:" + strings.ToLower(email))
		if !ipOK || !mailOK {
			h.freezeNotice(w, r, http.StatusTooManyRequests, screens.FreezeNoticeView{TitleKey: "ui.freeze.limited_title", TextKey: "ui.freeze.limited_text", Href: back})
			return
		}
	}
	req := freeze.Request{Email: email, ProductSlug: slug, IPHash: c.hash(c.clientIP(r)), Marketing: r.PostFormValue("marketing") == "1"}
	if b, ok := c.buyer(r); ok && strings.EqualFold(b.Email, email) {
		req.UserID = b.ID
	}
	out, err := c.Cabinet.Freezes.Request(r.Context(), req)
	switch {
	case errors.Is(err, freeze.ErrBadRequest):
		http.Redirect(w, r, back+"?err=ui.account.bad_email#freeze", http.StatusSeeOther)
		return
	case errors.Is(err, freeze.ErrOnSale):
		http.Redirect(w, r, back, http.StatusSeeOther)
		return
	case errors.Is(err, freeze.ErrNotFrozen):
		h.notice(w, r, http.StatusNotFound, "ui.error.not_found")
		return
	case err != nil:
		h.fail(w, r, err)
		return
	}
	if c.Cabinet.FreezeMailer != nil {
		if err := c.Cabinet.FreezeMailer.FreezeEmail(r.Context(), out); err != nil {
			h.Log.Warn("freeze: email", "err", err)
		}
	}
	sent.Email = out.Email
	h.freezeNotice(w, r, http.StatusOK, sent)
}

func freezeErrView(err error) screens.FreezeNoticeView {
	switch {
	case errors.Is(err, freeze.ErrExpired):
		return screens.FreezeNoticeView{TitleKey: "ui.freeze.expired_title", TextKey: "ui.freeze.expired_text", Href: "/catalog"}
	case errors.Is(err, freeze.ErrHasActive):
		return screens.FreezeNoticeView{TitleKey: "ui.freeze.has_active_title", TextKey: "ui.freeze.has_active_text", Href: "/catalog"}
	}
	return screens.FreezeNoticeView{TitleKey: "ui.freeze.invalid_title", TextKey: "ui.freeze.invalid_text", Href: "/catalog"}
}

// freezeConfirmPage is GET /freeze/confirm?t=: a button, so that mail
// scanners opening the link do not confirm it.
func (h *Handler) freezeConfirmPage(w http.ResponseWriter, r *http.Request) {
	tok := r.URL.Query().Get("t")
	f, err := h.Commerce.Cabinet.Freezes.ByToken(r.Context(), tok)
	if err != nil {
		h.freezeNotice(w, r, http.StatusNotFound, freezeErrView(err))
		return
	}
	v := screens.FreezeNoticeView{TitleKey: "ui.freeze.confirm_title", TextKey: "ui.freeze.confirm_text", Email: f.Email,
		Items: f.Items, Token: tok, CSRF: h.Commerce.Cabinet.csrf(w, r)}
	h.freezeNotice(w, r, http.StatusOK, v)
}

func (h *Handler) freezeConfirm(w http.ResponseWriter, r *http.Request) {
	if !h.parseForm(w, r) {
		return
	}
	f, err := h.Commerce.Cabinet.Freezes.Confirm(r.Context(), r.PostFormValue("t"))
	if err != nil {
		h.freezeNotice(w, r, http.StatusUnprocessableEntity, freezeErrView(err))
		return
	}
	v := screens.FreezeNoticeView{TitleKey: "ui.freeze.done_title", TextKey: "ui.freeze.done_text", Email: f.Email, Items: f.Items, Done: true}
	if len(f.Items) > 0 {
		v.Href = screens.ProductHref(f.Items[0].ProductSlug)
	}
	h.freezeNotice(w, r, http.StatusOK, v)
}

// editorFreezes lists freezes and the sale mode of published items.
func (h *Handler) editorFreezes(w http.ResponseWriter, r *http.Request) {
	if _, ok := h.requireRole(w, r, cabinet.Editor); !ok {
		return
	}
	st := r.URL.Query().Get("status")
	switch st {
	case freeze.Pending, freeze.Active, freeze.Used, freeze.Canceled:
	default:
		st = ""
	}
	store := h.Commerce.Cabinet.Freezes
	list, err := store.List(r.Context(), st, 200)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	items, err := store.SaleItems(r.Context())
	if err != nil {
		h.fail(w, r, err)
		return
	}
	s, ok := h.editorShell(w, r, "ui.editor.freezes")
	if ok {
		h.render(w, r, http.StatusOK, screens.EditorFreezesPage(s, screens.FreezeQueueView{Status: st, Freezes: list, Items: items, CSRF: s.Viewer.CSRF}))
	}
}

func (h *Handler) editorFreezeDecide(w http.ResponseWriter, r *http.Request) {
	p, ok := h.requireRole(w, r, cabinet.Editor)
	if !ok || !h.parseForm(w, r) {
		return
	}
	back := "/editor/freezes"
	if st := r.PostFormValue("back_status"); st != "" && len(st) < 20 {
		back += "?status=" + st
	}
	store := h.Commerce.Cabinet.Freezes
	var err error
	key := "ui.editor.done"
	if pr, sent := h.pricingOf(r); sent {
		err = store.SetPricing(r.Context(), r.PostFormValue("product"), pr)
	} else if mode := r.PostFormValue("mode"); mode != "" {
		var n int
		n, err = store.SetSaleMode(r.Context(), r.PostFormValue("product"), mode)
		if err == nil && n > 0 {
			key = "ui.freeze.notified"
		}
	} else {
		err = store.Decide(r.Context(), r.PostFormValue("id"), r.PostFormValue("action"), p.Email, r.PostFormValue("note"))
	}
	switch {
	case errors.Is(err, freeze.ErrHasActive):
		failed(w, r, back, "ui.freeze.restore_blocked")
	case err != nil:
		if !errors.Is(err, freeze.ErrBadAction) && !errors.Is(err, freeze.ErrNotFound) && !errors.Is(err, freeze.ErrBadRequest) {
			h.Log.Warn("editor freeze", "err", err)
		}
		failed(w, r, back, "ui.editor.failed")
	default:
		done(w, r, back, key)
	}
}

// sellerItemSale is the seller switch between freeze_only and on_sale.
func (h *Handler) sellerItemSale(w http.ResponseWriter, r *http.Request) {
	p, _, ok := h.vendor(w, r)
	if !ok || !h.parseForm(w, r) {
		return
	}
	back := screens.SellerItemHref(r.PathValue("id"))
	n, err := h.Commerce.Cabinet.SaleMode.SetSaleMode(r.Context(), p.UserID, r.PathValue("id"), r.PostFormValue("mode"))
	switch {
	case errors.Is(err, authoring.ErrDenied), errors.Is(err, authoring.ErrNotFound), errors.Is(err, freeze.ErrNotFound):
		h.notice(w, r, http.StatusNotFound, "ui.error.not_found")
	case err != nil:
		if !errors.Is(err, freeze.ErrBadRequest) {
			h.Log.Warn("seller sale mode", "err", err)
		}
		failed(w, r, back, "ui.form.failed")
	case n > 0:
		done(w, r, back, "ui.freeze.notified")
	default:
		done(w, r, back, "ui.seller.sale_changed")
	}
}

// pricingOf reads the price flags of an item form (ADR-0037, ADR-0038);
// false when the form has none.
// Switching price_from on with an empty note stores the default note
// (owner-approved text in the instance locale), which stays editable.
func (h *Handler) pricingOf(r *http.Request) (authoring.Pricing, bool) {
	if r.PostFormValue("pricing") != "1" {
		return authoring.Pricing{}, false
	}
	p := authoring.Pricing{Affiliate: r.PostFormValue("affiliate") == "1", From: r.PostFormValue("price_from") == "1",
		Note: strings.TrimSpace(r.PostFormValue("price_note"))}
	if p.From && p.Note == "" && h.Dict != nil {
		p.Note = h.Dict.T("ui.pricing.default_note")
	}
	return p, true
}
