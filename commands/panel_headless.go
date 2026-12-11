//go:build headless

package commands

import laravel "go.laravel.com"

// panelCommands is empty in the headless build: no panel accounts.
func panelCommands() []laravel.Command { return nil }
