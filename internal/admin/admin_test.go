package admin

import (
	"strings"
	"testing"

	"github.com/fastygo/market/models"
)

func TestMarkdownIsSanitized(t *testing.T) {
	for in, banned := range map[string]string{
		"<script>alert(1)</script>":            "<script",
		"[x](javascript:alert(1))":             "javascript:",
		`<img src=x onerror="alert(1)">`:       "<img",
		"<iframe src=//evil.example></iframe>": "<iframe",
	} {
		if out := string(RenderMarkdown(in)); strings.Contains(strings.ToLower(out), banned) {
			t.Errorf("RenderMarkdown(%q) = %q, still has %q", in, out, banned)
		}
	}
	if out := string(RenderMarkdown("**bold** and `code`")); !strings.Contains(out, "<strong>bold</strong>") || !strings.Contains(out, "<code>code</code>") {
		t.Errorf("markdown lost formatting: %q", out)
	}
}

func TestMoney(t *testing.T) {
	for text, want := range map[string]int64{"12.50": 1250, "0": 0, "3": 300, "1,000.5": 100050} {
		if got, ok := ParseMoney(text); !ok || got != want {
			t.Errorf("ParseMoney(%q) = %d, %v; want %d", text, got, ok, want)
		}
	}
	if _, ok := ParseMoney("abc"); ok {
		t.Error("ParseMoney accepted text")
	}
	if got := Currency(1250, "USD"); got != "$12.50" {
		t.Errorf("Currency = %q", got)
	}
	for cents, want := range map[int64]string{125050: "$1,250.50", -100000000: "-$1,000,000.00", 5: "$0.05"} {
		if got := Currency(cents, "USD"); got != want {
			t.Fatalf("Currency(%d) = %q, want %q", cents, got, want)
		}
	}
	if got := Currency(1250, "CHF"); got != "12.50 CHF" {
		t.Fatalf("Currency CHF = %q", got)
	}
	if got := FormatMoney(5); got != "0.05" {
		t.Errorf("FormatMoney(5) = %q", got)
	}
}

func TestPasswords(t *testing.T) {
	if CheckPassword("short", false) == "" {
		t.Error("a 5-character password passed")
	}
	if CheckPassword("longenough", false) != "" {
		t.Error("an 8+ character password failed outside production")
	}
	if CheckPassword("longenough", true) == "" {
		t.Error("a 10-character password passed in production")
	}
	if CheckPassword(DefaultPassword, true) == "" || !DefaultPasswordRefused(true, DefaultPassword) {
		t.Error("the default password passed in production")
	}
	if DefaultPasswordRefused(false, DefaultPassword) {
		t.Error("the default password is refused outside production")
	}
	if !StrongEnough("correct horse battery staple") {
		t.Error("a long passphrase is not strong enough")
	}
}

func TestPermissions(t *testing.T) {
	admin, editor, other := &models.AdminUser{Role: "admin"}, &models.AdminUser{Role: "editor"}, &models.AdminUser{Role: "viewer"}
	res, ro := Resource{Slug: "posts"}, Resource{Slug: "orders", ReadOnly: true}
	cases := []struct {
		name string
		got  bool
		want bool
	}{
		{"admin deletes", CanDelete(admin, res), true},
		{"editor cannot delete", CanDelete(editor, res), false},
		{"editor creates", CanCreate(editor, res), true},
		{"nobody creates read-only", CanCreate(admin, ro), false},
		{"nobody updates read-only", CanUpdate(admin, ro), false},
		{"unknown role sees nothing", CanViewAny(other, res), false},
		{"editor cannot manage types", CanManageContentTypes(editor), false},
		{"admin manages types", CanManageContentTypes(admin), true},
		{"editor uploads", CanUploadMedia(editor), true},
	}
	for _, c := range cases {
		if c.got != c.want {
			t.Errorf("%s: got %v", c.name, c.got)
		}
	}
}

func TestSlugsAndNext(t *testing.T) {
	if got := Slugify("  Hello, Wörld! 2026 "); got != "hello-world-2026" && got != "hello-w-rld-2026" {
		t.Errorf("Slugify = %q", got)
	}
	if !IsSlug("a-b-1") || IsSlug("A b") || IsSlug("-a") {
		t.Error("IsSlug")
	}
	for next, want := range map[string]string{"/admin/r/posts": "/admin/r/posts", "//evil.example": "/admin", "https://evil.example": "/admin", "": "/admin"} {
		if got := SafeNext(next, "/admin"); got != want {
			t.Errorf("SafeNext(%q) = %q, want %q", next, got, want)
		}
	}
}

func TestBuildFields(t *testing.T) {
	fields, errs := BuildFields([]FieldRow{{Name: "title", Label: "Title", Type: "text", Required: true}, {}, {Name: "slug", Type: "slug"}})
	if len(errs) != 0 || len(fields) != 2 {
		t.Fatalf("BuildFields = %v, %v", fields, errs)
	}
	if fields[1].Source != "title" {
		t.Errorf("slug source = %q, want title", fields[1].Source)
	}
	for _, rows := range [][]FieldRow{
		{{Name: "id", Type: "text"}},
		{{Name: "kind", Type: "select"}},
		{{Name: "owner", Type: "relation"}},
		{{Name: "a", Type: "text"}, {Name: "a", Type: "text"}},
		{},
	} {
		if _, errs := BuildFields(rows); len(errs) == 0 {
			t.Errorf("BuildFields(%v) passed", rows)
		}
	}
}

// pb:import names a PocketBase file <record id>-<file> under /media; the old /api/files URL maps to it.
func TestLegacyMediaName(t *testing.T) {
	for in, want := range map[[2]string]string{
		{"xdojvw2w7odfn5p", "cover_6l7iufad4h.png"}: "xdojvw2w7odfn5p-cover-6l7iufad4h.png",
		{"abc", "My Photo (1).JPG"}:                 "abc-My-Photo--1-.JPG",
	} {
		if got := LegacyMediaName(in[0], in[1]); got != want || !validMediaName(got) {
			t.Errorf("%v -> %q, want %q", in, got, want)
		}
	}
	long := LegacyMediaName("0123456789abcde", strings.Repeat("x", 80)+".png")
	if len(long) != 63 || !strings.HasSuffix(long, ".png") || !validMediaName(long) {
		t.Errorf("long name %q (%d)", long, len(long))
	}
}
