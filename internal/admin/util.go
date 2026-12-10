package admin

import (
	"strings"
	"time"

	"go.laravel.com/str"
)

// NewID returns a new ULID (text primary keys keep the data portable between databases).
func NewID() string { return str.ULID() }

// Now is the current UTC time as ISO-8601 text (YYYY-MM-DDTHH:MM:SSZ).
func Now() string { return time.Now().UTC().Format("2006-01-02T15:04:05Z") }

// Slugify turns text into lowercase ASCII words joined by dashes.
func Slugify(text string) string {
	var b strings.Builder
	dash := false
	for _, r := range strings.ToLower(text) {
		switch {
		case r >= 'a' && r <= 'z' || r >= '0' && r <= '9':
			b.WriteRune(r)
			dash = false
		case !dash && b.Len() > 0:
			b.WriteByte('-')
			dash = true
		}
	}
	return strings.TrimRight(b.String(), "-")
}

// IsSlug reports whether text is lowercase letters, digits and inner dashes.
func IsSlug(text string) bool {
	if text == "" || strings.HasPrefix(text, "-") || strings.HasSuffix(text, "-") {
		return false
	}
	for _, r := range text {
		if !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '-') {
			return false
		}
	}
	return true
}

// IsIdentifier reports whether text is a plain lowercase SQL identifier (safe to put in SQL).
func IsIdentifier(text string) bool {
	if text == "" || len(text) > 63 || text[0] >= '0' && text[0] <= '9' {
		return false
	}
	for _, r := range text {
		if !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '_') {
			return false
		}
	}
	return true
}

// SafeNext returns next when it is a local path, else fallback (no open redirects).
func SafeNext(next, fallback string) string {
	if strings.HasPrefix(next, "/") && !strings.HasPrefix(next, "//") && !strings.Contains(next, `\`) {
		return next
	}
	return fallback
}
