//go:build headless

package resources

import "embed"

// views are the views without the panel's admin/ folder (the headless build tag): the market's
// public pages are templ (internal/web), so only the document shell, errors and forms stay.
//
//go:embed views/*.html views/errors views/form
var views embed.FS
