package codexmap

import "testing"

func TestEntryRoundTrip(t *testing.T) {
	for _, s := range []string{"draft", "in_review", "published", "unlisted", "archived", "rejected"} {
		c, r, l := ToEntry(s)
		if got := FromEntry(c, r, l); got != s {
			t.Errorf("%s -> (%s,%s,%v) -> %s", s, c, r, l, got)
		}
	}
}

func TestCommentRoundTrip(t *testing.T) {
	for _, s := range []string{"pending", "published", "rejected"} {
		if got := FromComment(ToComment(s)); got != s {
			t.Errorf("%s -> %s", s, got)
		}
	}
}

func TestParseTime(t *testing.T) {
	for _, s := range []string{"2026-11-25 10:00:00.123Z", "2026-11-25T10:00:00.123Z", "2026-11-25T10:00:00Z"} {
		if ParseTime(s).IsZero() {
			t.Errorf("ParseTime(%q) is zero", s)
		}
	}
	if FormatTime(ParseTime("2026-11-25 10:00:00.123Z")) != "2026-11-25T10:00:00.123Z" {
		t.Error("PocketBase datetime does not convert to a stamp")
	}
}
