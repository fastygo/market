// Package smtpmail sends transactional email over SMTP (the Laravel Go market's replacement of
// the PocketBase mailer, ADR-0040): implicit TLS on port 465, STARTTLS elsewhere when the server
// offers it, PLAIN auth when a username is set. SMTP has no idempotency key, so a Message-ID
// derived from the outbox key lets mailbox providers collapse a duplicate after a lost reply.
package smtpmail

import (
	"context"
	"crypto/sha256"
	"crypto/tls"
	"encoding/hex"
	"errors"
	"fmt"
	"mime"
	"mime/multipart"
	"net"
	"net/mail"
	"net/smtp"
	"net/textproto"
	"strings"
	"time"

	mkmail "github.com/fastygo/market/internal/mail"
	"github.com/fastygo/market/internal/platform/tx"
)

// Sender is an SMTP mail.Sender.
type Sender struct {
	Host, Port         string
	Username, Password string
	From, FromName     string
	// TLS is "starttls" (default: upgrade when offered), "tls" (implicit, the default on 465),
	// "required" (STARTTLS must succeed) or "off".
	TLS     string
	Timeout time.Duration
	Now     func() time.Time
}

// Code implements mail.Sender.
func (*Sender) Code() string { return "smtp" }

// Send implements mail.Sender.
func (s *Sender) Send(ctx context.Context, m mkmail.Message) error {
	if err := tx.AssertNoTx(ctx); err != nil {
		return err
	}
	if err := m.Validate(); err != nil {
		return err
	}
	if s.From == "" {
		return errors.New("smtpmail: no sender address (MARKET_MAIL_FROM)")
	}
	msgID := ""
	if m.IdempotencyKey != "" {
		sum := sha256.Sum256([]byte(m.IdempotencyKey))
		msgID = "<" + hex.EncodeToString(sum[:16]) + "@" + domain(s.From) + ">"
	}
	body, err := s.build(m, msgID)
	if err != nil {
		return err
	}
	d := s.Timeout
	if d <= 0 {
		d = 60 * time.Second
	}
	ctx, cancel := context.WithTimeout(ctx, d)
	defer cancel()
	errc := make(chan error, 1)
	go func() { errc <- s.deliver(ctx, m.To, body, d) }()
	select {
	case err := <-errc:
		if err != nil {
			return classify(err)
		}
	case <-ctx.Done():
		return fmt.Errorf("smtpmail: send: %w", ctx.Err())
	}
	mkmail.SetReceipt(ctx, msgID, "smtp")
	return nil
}

func (s *Sender) build(m mkmail.Message, msgID string) ([]byte, error) {
	now := time.Now
	if s.Now != nil {
		now = s.Now
	}
	var b strings.Builder
	w := multipart.NewWriter(&b)
	from := (&mail.Address{Name: s.FromName, Address: s.From}).String()
	fmt.Fprintf(&b, "From: %s\r\nTo: %s\r\nSubject: %s\r\nDate: %s\r\n", from, m.To, mime.QEncoding.Encode("utf-8", m.Subject), now().UTC().Format(time.RFC1123Z))
	if msgID != "" {
		fmt.Fprintf(&b, "Message-ID: %s\r\n", msgID)
	}
	fmt.Fprintf(&b, "MIME-Version: 1.0\r\nContent-Type: multipart/alternative; boundary=%s\r\n\r\n", w.Boundary())
	for _, part := range []struct{ ct, body string }{{"text/plain; charset=utf-8", m.Text}, {"text/html; charset=utf-8", m.HTML}} {
		if part.body == "" {
			continue
		}
		pw, err := w.CreatePart(textproto.MIMEHeader{"Content-Type": {part.ct}, "Content-Transfer-Encoding": {"8bit"}})
		if err != nil {
			return nil, err
		}
		if _, err := pw.Write([]byte(strings.ReplaceAll(strings.ReplaceAll(part.body, "\r\n", "\n"), "\n", "\r\n"))); err != nil {
			return nil, err
		}
	}
	if err := w.Close(); err != nil {
		return nil, err
	}
	return []byte(b.String()), nil
}

func (s *Sender) deliver(ctx context.Context, to string, body []byte, timeout time.Duration) error {
	port := s.Port
	if port == "" {
		port = "587"
	}
	mode := strings.ToLower(s.TLS)
	if mode == "" && port == "465" {
		mode = "tls"
	}
	addr := net.JoinHostPort(s.Host, port)
	dialer := &net.Dialer{Timeout: timeout}
	var conn net.Conn
	var err error
	cfg := &tls.Config{ServerName: s.Host, MinVersion: tls.VersionTLS12}
	if mode == "tls" {
		conn, err = (&tls.Dialer{NetDialer: dialer, Config: cfg}).DialContext(ctx, "tcp", addr)
	} else {
		conn, err = dialer.DialContext(ctx, "tcp", addr)
	}
	if err != nil {
		return err
	}
	_ = conn.SetDeadline(time.Now().Add(timeout))
	c, err := smtp.NewClient(conn, s.Host)
	if err != nil {
		_ = conn.Close()
		return err
	}
	defer c.Close()
	if mode != "tls" && mode != "off" {
		if ok, _ := c.Extension("STARTTLS"); ok {
			if err := c.StartTLS(cfg); err != nil {
				return err
			}
		} else if mode == "required" {
			return errors.New("smtpmail: the server does not offer STARTTLS")
		}
	}
	if s.Username != "" {
		if err := c.Auth(smtp.PlainAuth("", s.Username, s.Password, s.Host)); err != nil {
			return err
		}
	}
	if err := c.Mail(s.From); err != nil {
		return err
	}
	if err := c.Rcpt(to); err != nil {
		return err
	}
	wc, err := c.Data()
	if err != nil {
		return err
	}
	if _, err := wc.Write(body); err != nil {
		return err
	}
	if err := wc.Close(); err != nil {
		return err
	}
	return c.Quit()
}

// classify marks answers a retry cannot fix (mailbox unavailable, rejected recipient) as
// permanent; connection errors, 4xx and authentication failures stay retryable.
func classify(err error) error {
	var te *textproto.Error
	if errors.As(err, &te) && te.Code >= 550 && te.Code <= 554 {
		return fmt.Errorf("%w: %v", mkmail.ErrPermanent, err)
	}
	return err
}

func domain(addr string) string {
	if i := strings.LastIndex(addr, "@"); i >= 0 {
		return addr[i+1:]
	}
	return "localhost"
}
