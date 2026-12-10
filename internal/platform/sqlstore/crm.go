package sqlstore

import (
	"context"
	"sort"
	"strconv"
	"strings"

	"github.com/fastygo/market/internal/crm"
)

// CRM implements crm.Reader (ADR-0039) over the Codex tables: the SQL of market-crm's store with
// orders.customer_email, order_lines, entries and portable SQL (quoted "to", aliased subqueries,
// 0/1 flags) for SQLite and PostgreSQL.
type CRM struct{}

var _ crm.Reader = CRM{}

// Items implements crm.Reader.
func (CRM) Items(ctx context.Context) ([]crm.Item, error) {
	var rows []struct {
		ID      string `db:"id"`
		Slug    string `db:"slug"`
		Title   string `db:"title"`
		Orders  int    `db:"orders"`
		Paid    int    `db:"paid"`
		Freezes int    `db:"freezes"`
	}
	err := all(ctx, &rows, `SELECT * FROM (SELECT p.id AS id, p.slug AS slug, p.title AS title,
		(SELECT COUNT(DISTINCT i.order_id) FROM order_lines i WHERE i.product_id = p.id) AS orders,
		(SELECT COUNT(DISTINCT i.order_id) FROM order_lines i JOIN orders o ON o.id = i.order_id
			WHERE i.product_id = p.id AND o.status IN ('paid', 'fulfilled')) AS paid,
		(SELECT COUNT(*) FROM price_freeze_items fi JOIN price_freezes f ON f.id = fi.freeze_id
			WHERE fi.product_id = p.id AND f.status IN ('active', 'used')) AS freezes
		FROM entries p WHERE p.kind = 'product') AS x WHERE orders > 0 OR freezes > 0
		ORDER BY orders DESC, freezes DESC, title LIMIT 500`, P{})
	out := make([]crm.Item, 0, len(rows))
	for _, r := range rows {
		out = append(out, crm.Item{ID: r.ID, Slug: r.Slug, Title: r.Title, Orders: r.Orders, Paid: r.Paid, Freezes: r.Freezes})
	}
	return out, err
}

type crmSaleRow struct {
	OrderID   string `db:"order_id"`
	Number    string `db:"number"`
	Email     string `db:"email"`
	Status    string `db:"status"`
	Product   string `db:"product"`
	Title     string `db:"title"`
	License   string `db:"license"`
	Total     int64  `db:"total"`
	Currency  string `db:"currency"`
	Created   string `db:"created"`
	PaidAt    string `db:"paid_at"`
	Licensed  int    `db:"licensed"`
	Downloads int    `db:"downloads"`
	LastDl    string `db:"last_dl"`
	Marketing int    `db:"marketing"`
}

const crmSaleSelect = `SELECT o.id AS order_id, o.number AS number, LOWER(COALESCE(o.customer_email, '')) AS email, o.status AS status,
	COALESCE(i.product_id, '') AS product, i.title AS title, i.license_type AS license, i.total_minor AS total, i.currency AS currency,
	COALESCE(o.created_at, '') AS created, COALESCE(o.paid_at, '') AS paid_at,
	(SELECT COUNT(*) FROM entitlements e WHERE e.order_line_id = i.id AND e.status = 'active') AS licensed,
	(SELECT COUNT(*) FROM downloads d JOIN entitlements e ON e.id = d.entitlement_id WHERE e.order_line_id = i.id) AS downloads,
	COALESCE((SELECT MAX(d.at) FROM downloads d JOIN entitlements e ON e.id = d.entitlement_id WHERE e.order_line_id = i.id), '') AS last_dl,
	CASE WHEN EXISTS (SELECT 1 FROM consents c WHERE c.document = 'marketing' AND LOWER(c.email) = LOWER(o.customer_email))
	 OR EXISTS (SELECT 1 FROM price_freezes f WHERE f.marketing_consent = 1 AND f.email = LOWER(o.customer_email)) THEN 1 ELSE 0 END AS marketing
	FROM order_lines i JOIN orders o ON o.id = i.order_id`

func (r crmSaleRow) sale() crm.Sale {
	return crm.Sale{OrderID: r.OrderID, Number: r.Number, Email: r.Email, Status: r.Status, Product: r.Product, Title: r.Title,
		License: r.License, Total: r.Total, Currency: r.Currency, Created: pbTime(r.Created), PaidAt: pbTime(r.PaidAt),
		Licensed: r.Licensed > 0, Downloads: r.Downloads, LastDownload: pbTime(r.LastDl), Marketing: r.Marketing > 0}
}

// Sales implements crm.Reader.
func (c CRM) Sales(ctx context.Context, f crm.Filter) ([]crm.Sale, error) {
	where, p := []string{"1 = 1"}, P{}
	if f.Product != "" {
		where, p["p"] = append(where, "i.product_id = {:p}"), f.Product
	}
	switch f.State {
	case crm.StatePaid:
		where = append(where, "o.status IN ('paid', 'fulfilled')")
	case crm.StateUnpaid:
		where = append(where, "o.status NOT IN ('paid', 'fulfilled')")
	case crm.StateNotDownloaded:
		where = append(where, "o.status IN ('paid', 'fulfilled')",
			"NOT EXISTS (SELECT 1 FROM downloads d JOIN entitlements e ON e.id = d.entitlement_id WHERE e.order_line_id = i.id)")
	}
	limit := f.Limit
	if limit <= 0 || limit > 5000 {
		limit = 1000
	}
	q := `SELECT * FROM (` + crmSaleSelect + ` WHERE ` + strings.Join(where, " AND ") + `) AS x WHERE 1 = 1`
	if f.Consent {
		q += ` AND marketing = 1`
	}
	q += ` ORDER BY created DESC LIMIT ` + strconv.Itoa(limit)
	var rows []crmSaleRow
	if err := all(ctx, &rows, q, p); err != nil {
		return nil, err
	}
	out := make([]crm.Sale, 0, len(rows))
	ids := []string{}
	for _, r := range rows {
		out = append(out, r.sale())
		ids = append(ids, r.OrderID)
	}
	mails, err := crmMailsFor(ctx, "order", ids)
	for i := range out {
		out[i].Mails = mails[out[i].OrderID]
	}
	return out, err
}

type crmMailRow struct {
	ID        string `db:"id"`
	To        string `db:"to"`
	Topic     string `db:"topic"`
	Subject   string `db:"subject"`
	Channel   string `db:"channel"`
	Provider  string `db:"provider"`
	Status    string `db:"status"`
	MessageID string `db:"message_id"`
	Response  string `db:"response"`
	RefType   string `db:"ref_type"`
	RefID     string `db:"ref_id"`
	Created   string `db:"created"`
}

func (r crmMailRow) mail() crm.Mail {
	return crm.Mail{ID: r.ID, To: r.To, Topic: r.Topic, Subject: r.Subject, Channel: r.Channel, Provider: r.Provider, Status: r.Status,
		MessageID: r.MessageID, Response: r.Response, RefType: r.RefType, RefID: r.RefID, At: pbTime(r.Created)}
}

const crmMailSelect = `SELECT id, "to", COALESCE(topic, '') AS topic, COALESCE(subject, '') AS subject, COALESCE(channel, '') AS channel,
	COALESCE(provider, '') AS provider, status, COALESCE(message_id, '') AS message_id, COALESCE(response, '') AS response,
	COALESCE(ref_type, '') AS ref_type, COALESCE(ref_id, '') AS ref_id, COALESCE(created_at, '') AS created FROM mail_events`

func crmMailsFor(ctx context.Context, refType string, ids []string) (map[string][]crm.Mail, error) {
	out := map[string][]crm.Mail{}
	if len(ids) == 0 {
		return out, nil
	}
	p := P{"t": refType}
	var rows []crmMailRow
	err := all(ctx, &rows, crmMailSelect+` WHERE ref_type = {:t} AND ref_id IN (`+placeholders(p, "r", ids)+`) ORDER BY created_at`, p)
	for _, r := range rows {
		out[r.RefID] = append(out[r.RefID], r.mail())
	}
	return out, err
}

// Freezes implements crm.Reader.
func (CRM) Freezes(ctx context.Context, product, email string) ([]crm.Freeze, error) {
	where, p := []string{"f.status != 'pending'"}, P{}
	if product != "" {
		where, p["p"] = append(where, "fi.product_id = {:p}"), product
	}
	if email != "" {
		where, p["e"] = append(where, "f.email = {:e}"), strings.ToLower(email)
	}
	var rows []struct {
		ID        string `db:"id"`
		Email     string `db:"email"`
		Status    string `db:"status"`
		Product   string `db:"product"`
		Title     string `db:"title"`
		Price     int64  `db:"price_minor"`
		Currency  string `db:"currency"`
		Marketing bool   `db:"marketing_consent"`
		Created   string `db:"created"`
		Confirmed string `db:"confirmed_at"`
		Used      string `db:"used_at"`
	}
	err := all(ctx, &rows, `SELECT f.id, f.email, f.status, COALESCE(fi.product_id, '') AS product, COALESCE(pr.title, '') AS title,
		fi.price_minor, fi.currency, COALESCE(f.marketing_consent, 0) AS marketing_consent, COALESCE(f.created_at, '') AS created,
		COALESCE(f.confirmed_at, '') AS confirmed_at, COALESCE(f.used_at, '') AS used_at
		FROM price_freezes f JOIN price_freeze_items fi ON fi.freeze_id = f.id LEFT JOIN entries pr ON pr.id = fi.product_id
		WHERE `+strings.Join(where, " AND ")+` ORDER BY f.created_at DESC LIMIT 1000`, p)
	out := make([]crm.Freeze, 0, len(rows))
	for _, r := range rows {
		out = append(out, crm.Freeze{ID: r.ID, Email: r.Email, Status: r.Status, Product: r.Product, Title: r.Title, Price: r.Price,
			Currency: r.Currency, Marketing: r.Marketing, Created: pbTime(r.Created), Confirmed: pbTime(r.Confirmed), Used: pbTime(r.Used)})
	}
	return out, err
}

// Customer implements crm.Reader.
func (c CRM) Customer(ctx context.Context, email string) (crm.Customer, error) {
	email = strings.ToLower(strings.TrimSpace(email))
	cu := crm.Customer{Email: email}
	var rows []crmSaleRow
	if err := all(ctx, &rows, `SELECT * FROM (`+crmSaleSelect+`) AS x WHERE email = {:e} ORDER BY created DESC LIMIT 500`, P{"e": email}); err != nil {
		return cu, err
	}
	for _, r := range rows {
		sl := r.sale()
		cu.Sales = append(cu.Sales, sl)
		cu.Marketing = cu.Marketing || sl.Marketing
		cu.Timeline = append(cu.Timeline, crm.Event{At: sl.Created, Kind: "order", Text: sl.Number + " " + sl.Title})
		if !sl.PaidAt.IsZero() {
			cu.Timeline = append(cu.Timeline, crm.Event{At: sl.PaidAt, Kind: "paid", Text: sl.Number})
		}
	}
	var dls []struct {
		At    string `db:"at"`
		Title string `db:"title"`
	}
	_ = all(ctx, &dls, `SELECT COALESCE(d.at, '') AS at, i.title AS title FROM downloads d JOIN entitlements e ON e.id = d.entitlement_id
		JOIN order_lines i ON i.id = e.order_line_id JOIN orders o ON o.id = i.order_id
		WHERE LOWER(o.customer_email) = {:e} ORDER BY d.at DESC LIMIT 200`, P{"e": email})
	for _, d := range dls {
		cu.Timeline = append(cu.Timeline, crm.Event{At: pbTime(d.At), Kind: "download", Text: d.Title})
	}
	fs, err := c.Freezes(ctx, "", email)
	if err != nil {
		return cu, err
	}
	cu.Freezes = fs
	for _, f := range fs {
		cu.Marketing = cu.Marketing || f.Marketing
		cu.Timeline = append(cu.Timeline, crm.Event{At: f.Created, Kind: "freeze", Text: f.Title})
		if !f.Confirmed.IsZero() {
			cu.Timeline = append(cu.Timeline, crm.Event{At: f.Confirmed, Kind: "freeze_confirmed", Text: f.Title})
		}
	}
	var mrows []crmMailRow
	if err := all(ctx, &mrows, crmMailSelect+` WHERE "to" = {:e} ORDER BY created_at DESC LIMIT 500`, P{"e": email}); err != nil {
		return cu, err
	}
	for _, r := range mrows {
		m := r.mail()
		cu.Mails = append(cu.Mails, m)
		text := m.Subject
		if text == "" {
			text = m.Topic
		}
		cu.Timeline = append(cu.Timeline, crm.Event{At: m.At, Kind: "mail", Text: text, Status: m.Status})
	}
	n, _ := count(ctx, `SELECT COUNT(*) FROM consents WHERE document = 'marketing' AND LOWER(email) = {:e}`, P{"e": email})
	cu.Marketing = cu.Marketing || n > 0
	sort.SliceStable(cu.Timeline, func(i, j int) bool { return cu.Timeline[i].At.After(cu.Timeline[j].At) })
	return cu, nil
}
