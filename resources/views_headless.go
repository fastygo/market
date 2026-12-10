//go:build headless

package resources

import "embed"

// views are the public views without the panel's admin/ folder (the headless build tag). The
// folders are listed one by one: crm and kanban (views/app) are never headless, and a headless
// export (scripts/export-preset.sh, HEADLESS=1) deletes admin/ and keeps views.go instead.
//
//go:embed views/*.html views/blog views/content views/corporate views/errors views/form views/shop
var views embed.FS
