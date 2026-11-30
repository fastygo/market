// Package crmhost connects the market to github.com/fastygo/market-crm
// (ADR-0039): the mail journal around the one mail sender and the CRM
// screens rendered with the market components.
package crmhost

import (
	"context"

	crm "github.com/fastygo/market-crm"

	"github.com/fastygo/market/internal/mail"
)

// Journal is the part of crm.Journal the sender uses.
type Journal interface {
	Queued(ctx context.Context, e crm.MailEvent) string
	Done(ctx context.Context, id string, res crm.MailResult)
}

// Sender writes every email to mail_events: queued before the provider
// call, sent or failed after it. It wraps the single mail.Sender of the
// process, so every email of the market is journaled in one place.
type Sender struct {
	Next    mail.Sender
	Journal Journal
}

// Code implements mail.Sender.
func (s Sender) Code() string { return s.Next.Code() }

// Send implements mail.Sender.
func (s Sender) Send(ctx context.Context, m mail.Message) error {
	topic := m.Topic
	if topic == "" && len(m.Tags) > 0 {
		topic = m.Tags[0]
	}
	id := s.Journal.Queued(ctx, crm.MailEvent{To: m.To, Topic: topic, Subject: m.Subject, RefType: m.RefType, RefID: m.RefID,
		Provider: s.Next.Code(), IdempotencyKey: m.IdempotencyKey})
	rctx, rec := mail.WithReceipt(ctx)
	err := s.Next.Send(rctx, m)
	s.Journal.Done(ctx, id, crm.MailResult{MessageID: rec.MessageID, Response: rec.Response, Err: err})
	return err
}
