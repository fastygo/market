//go:build !headless

package resources

import "embed"

// views are every view, the panel's admin/ folder too.
//
//go:embed views
var views embed.FS
