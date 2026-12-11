//go:build !headless

package commands

import (
	laravel "go.laravel.com"

	"github.com/fastygo/market/internal/admin"
)

// panelCommands are the admin panel's commands: admin:user creates or changes a panel account.
func panelCommands() []laravel.Command { return []laravel.Command{&admin.UserCommand{}} }
