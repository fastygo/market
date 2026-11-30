package crmhost_test

import (
	"context"
	"errors"
	"testing"

	crm "github.com/fastygo/market-crm"

	"github.com/fastygo/market/internal/crmhost"
	"github.com/fastygo/market/internal/mail"
)

type fakeJournal struct {
	events  []crm.MailEvent
	results []crm.MailResult
}

func (f *fakeJournal) Queued(_ context.Context, e crm.MailEvent) string {
	f.events = append(f.events, e)
	return "ev1"
}

func (f *fakeJournal) Done(_ context.Context, id string, r crm.MailResult) {
	if id == "ev1" {
		f.results = append(f.results, r)
	}
}

type fakeSender struct{ err error }

func (fakeSender) Code() string { return "fake" }
func (f fakeSender) Send(ctx context.Context, _ mail.Message) error {
	if f.err == nil {
		mail.SetReceipt(ctx, "<id@example.com>", "250 ok")
	}
	return f.err
}

func TestSenderJournalsEveryEmail(t *testing.T) {
	j := &fakeJournal{}
	s := crmhost.Sender{Next: fakeSender{}, Journal: j}
	m := mail.Message{To: "ann@example.com", Subject: "Order", Text: "x", Tags: []string{"purchase"}, RefType: "order", RefID: "o1", IdempotencyKey: "k"}
	if err := s.Send(context.Background(), m); err != nil {
		t.Fatal(err)
	}
	if e := j.events[0]; e.Topic != "purchase" || e.Provider != "fake" || e.RefID != "o1" || e.IdempotencyKey != "k" {
		t.Fatalf("event %+v", e)
	}
	if r := j.results[0]; r.MessageID != "<id@example.com>" || r.Err != nil {
		t.Fatalf("result %+v", r)
	}
	boom := errors.New("boom")
	s.Next = fakeSender{err: boom}
	if err := s.Send(context.Background(), m); !errors.Is(err, boom) || !errors.Is(j.results[1].Err, boom) {
		t.Fatal("failure not journaled")
	}
}
