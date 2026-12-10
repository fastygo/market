package sqlstore_test

import (
	"testing"

	"github.com/fastygo/market/internal/platform/sqlstore"
)

func TestSetPassword(t *testing.T) {
	ctx := newCtx(t)
	u := &sqlstore.Users{Key: []byte("session-key")}
	if _, _, err := u.Ensure(ctx, "smoke@example.com"); err != nil {
		t.Fatal(err)
	}
	if err := u.SetPassword(ctx, "smoke@example.com", "short"); err == nil {
		t.Fatal("short password accepted")
	}
	if err := u.SetPassword(ctx, "nobody@example.com", "a-long-enough-password-1"); err == nil {
		t.Fatal("unknown account accepted")
	}
	if err := u.SetPassword(ctx, "Smoke@example.com", "a-long-enough-password-1"); err != nil {
		t.Fatal(err)
	}
	if _, err := u.CheckPassword(ctx, "smoke@example.com", "a-long-enough-password-1"); err != nil {
		t.Fatal("password sign-in failed:", err)
	}
	if _, err := u.CheckPassword(ctx, "smoke@example.com", "wrong-password-xxxxxxx"); err == nil {
		t.Fatal("wrong password accepted")
	}
}
