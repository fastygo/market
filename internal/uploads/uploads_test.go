package uploads

import (
	"strings"
	"testing"
)

// pb:import names a PocketBase file <record id>-<file> under /media; the old /api/files URL maps to it.
func TestLegacyName(t *testing.T) {
	for in, want := range map[[2]string]string{
		{"xdojvw2w7odfn5p", "cover_6l7iufad4h.png"}: "xdojvw2w7odfn5p-cover-6l7iufad4h.png",
		{"abc", "My Photo (1).JPG"}:                 "abc-My-Photo--1-.JPG",
	} {
		if got := LegacyName(in[0], in[1]); got != want || !ValidName(got) {
			t.Errorf("%v -> %q, want %q", in, got, want)
		}
	}
	long := LegacyName("0123456789abcde", strings.Repeat("x", 80)+".png")
	if len(long) != 63 || !strings.HasSuffix(long, ".png") || !ValidName(long) {
		t.Errorf("long name %q (%d)", long, len(long))
	}
	for _, bad := range []string{"", ".hidden", "a/b", strings.Repeat("a", 64)} {
		if ValidName(bad) {
			t.Errorf("ValidName(%q)", bad)
		}
	}
}
