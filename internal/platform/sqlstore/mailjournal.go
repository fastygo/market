package sqlstore

import (
	"context"
	"log/slog"
	"strings"
	"time"

	"github.com/fastygo/market/internal/mail"
)

// Mail journal statuses (market-crm's mail_events, ADR-0039).
const (
	MailQueued = "queued"
	MailSent   = "sent"
	MailFailed = "failed"
)

// JournalSender sends through Next and records every email in mail_events for the sales CRM
// (the SQL twin of crmhost.Sender + crm.Journal). The journal never blocks a send.
type JournalSender struct {
	Next mail.Sender
	Now  func() time.Time
}

// Code implements mail.Sender.
func (s JournalSender) Code() string { return s.Next.Code() }

// Send implements mail.Sender.
func (s JournalSender) Send(ctx context.Context, m mail.Message) error {
	topic := m.Topic
	if topic == "" && len(m.Tags) > 0 {
		topic = m.Tags[0]
	}
	id, err := insert(ctx, "mail_events", map[string]any{"to": cut(strings.ToLower(m.To), 320), "topic": cut(topic, 60),
		"subject": cut(m.Subject, 300), "ref_type": cut(m.RefType, 40), "ref_id": cut(m.RefID, 40), "channel": "email",
		"provider": cut(s.Next.Code(), 40), "status": MailQueued, "idempotency_key": cut(m.IdempotencyKey, 200)})
	if err != nil {
		slog.Warn("mail journal", "err", err)
	}
	rctx, rec := mail.WithReceipt(ctx)
	sendErr := s.Next.Send(rctx, m)
	if id != "" {
		now := time.Now
		if s.Now != nil {
			now = s.Now
		}
		p := P{"id": id, "mid": cut(rec.MessageID, 300), "t": stamp(now()), "st": MailSent, "resp": cut(rec.Response, 1000)}
		q := "UPDATE mail_events SET message_id = {:mid}, status = {:st}, response = {:resp}, sent_at = {:t}, updated_at = {:t} WHERE id = {:id}"
		if sendErr != nil {
			p["st"], p["resp"] = MailFailed, cut(sendErr.Error(), 1000)
			q = "UPDATE mail_events SET message_id = {:mid}, status = {:st}, response = {:resp}, updated_at = {:t} WHERE id = {:id}"
		}
		if _, err := execN(ctx, q, p); err != nil {
			slog.Warn("mail journal", "err", err)
		}
	}
	return sendErr
}

func cut(s string, n int) string {
	s = strings.TrimSpace(s)
	if len(s) > n {
		return s[:n]
	}
	return s
}
