// Package codexmap maps the market's domain states onto the Codex v0.4 shapes the database stores
// (ADR-0040): entry lifecycle (draft, pending, scheduled, published, archived, trashed) plus the
// market's review_state column, and comment statuses (approved, hold, spam, trash). The PocketBase
// import and the SQL adapters use the same functions, so a value never drifts between them.
package codexmap

import (
	"strings"
	"time"
)

// Codex entry statuses.
const (
	Draft     = "draft"
	Pending   = "pending"
	Published = "published"
	Archived  = "archived"
	Trashed   = "trashed"
)

// Review states kept next to the Codex status (the market's moderation).
const (
	InReview = "in_review"
	Rejected = "rejected"
)

// Entry kinds of the market.
const (
	KindProduct    = "product"
	KindPage       = "page"
	KindCollection = "collection"
)

// ArticleKinds are the blog kinds (PocketBase articles.kind).
var ArticleKinds = []string{"article", "news", "guide"}

// ToEntry maps a domain status (articles: draft, in_review, published, rejected, archived;
// products: draft, in_review, published, unlisted, archived; pages and collections: draft,
// published) to the Codex status, the review state and whether the entry is listed.
func ToEntry(status string) (codex, review string, listed bool) {
	switch status {
	case "in_review":
		return Pending, InReview, true
	case "rejected":
		return Draft, Rejected, true
	case "unlisted":
		return Published, "", false
	case Published, Archived, Draft:
		return status, "", true
	}
	return Draft, "", true
}

// FromEntry is the inverse of ToEntry.
func FromEntry(codex, review string, listed bool) string {
	switch {
	case codex == Pending || review == InReview:
		return "in_review"
	case review == Rejected:
		return "rejected"
	case codex == Published && !listed:
		return "unlisted"
	case codex == Published, codex == Archived:
		return codex
	}
	return Draft
}

// Codex comment statuses.
const (
	Approved = "approved"
	Hold     = "hold"
	Spam     = "spam"
	Trash    = "trash"
)

// ToComment maps a review status (pending, published, rejected) to a Codex comment status.
func ToComment(status string) string {
	switch status {
	case "published":
		return Approved
	case "rejected":
		return Trash
	}
	return Hold
}

// FromComment is the inverse of ToComment.
func FromComment(status string) string {
	switch status {
	case Approved:
		return "published"
	case Trash, Spam:
		return "rejected"
	}
	return "pending"
}

// Stamp is the timestamp format of every market table: ISO-8601 UTC with milliseconds.
const Stamp = "2006-01-02T15:04:05.000Z"

// Now is the current time as a stamp.
func Now() string { return time.Now().UTC().Format(Stamp) }

// FormatTime returns t as a stamp, or "" for the zero time.
func FormatTime(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.UTC().Format(Stamp)
}

// ParseTime reads a stamp, an RFC 3339 time or a PocketBase datetime ("2006-01-02 15:04:05.000Z");
// the zero time when empty or invalid.
func ParseTime(s string) time.Time {
	s = strings.TrimSpace(s)
	if s == "" {
		return time.Time{}
	}
	s = strings.Replace(s, " ", "T", 1)
	for _, layout := range []string{Stamp, time.RFC3339Nano, "2006-01-02T15:04:05Z07:00", "2006-01-02"} {
		if t, err := time.Parse(layout, s); err == nil {
			return t.UTC()
		}
	}
	return time.Time{}
}
