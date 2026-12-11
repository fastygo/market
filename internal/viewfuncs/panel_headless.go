//go:build headless

package viewfuncs

import "html/template"

// panelFuncs is empty in the headless build: no panel views.
func panelFuncs(template.FuncMap) {}
