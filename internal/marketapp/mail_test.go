package marketapp

import (
	"io"
	"log/slog"
	"strings"
	"testing"

	"github.com/fastygo/market/internal/mail"
	"github.com/fastygo/market/internal/mail/smtpmail"
)

// The PocketBase binary sent mail with the SMTP account of its admin UI (MARKET_MAIL_PROVIDER
// unset or "pocketbase"). Those settings are gone: production must name an SMTP host or a provider
// instead of writing mail to files without notice.
func TestMailSenderAfterPocketBase(t *testing.T) {
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	env := func(kv ...string) func(string) string {
		m := map[string]string{}
		for i := 0; i+1 < len(kv); i += 2 {
			m[kv[i]] = kv[i+1]
		}
		return func(k string) string { return m[k] }
	}
	for _, p := range []string{"", "pocketbase"} {
		if _, err := mailSender(env("MARKET_MAIL_PROVIDER", p), t.TempDir(), false, log); err == nil || !strings.Contains(err.Error(), "MARKET_SMTP_HOST") {
			t.Errorf("production, provider %q, no SMTP: err %v", p, err)
		}
		s, err := mailSender(env("MARKET_MAIL_PROVIDER", p, "MARKET_SMTP_HOST", "smtp.example.com"), t.TempDir(), false, log)
		if _, ok := s.(*smtpmail.Sender); err != nil || !ok {
			t.Errorf("provider %q with SMTP host: %T %v", p, s, err)
		}
		s, err = mailSender(env("MARKET_MAIL_PROVIDER", p), t.TempDir(), true, log)
		if _, ok := s.(mail.FileSender); err != nil || !ok {
			t.Errorf("development, provider %q: %T %v", p, s, err)
		}
	}
	if s, err := mailSender(env("MARKET_MAIL_PROVIDER", "file"), t.TempDir(), false, log); err != nil || s == nil {
		t.Errorf("an explicit file provider is allowed: %v", err)
	}
}
