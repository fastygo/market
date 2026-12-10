package sqlstore

import "go.laravel.com/str"

// NewID is the id of a new row: a ULID (imported PocketBase rows keep their 15-character ids).
func NewID() string { return str.ULID() }
