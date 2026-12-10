// Package commands lists the starter's console commands (besides Laravel's own).
package commands

import (
	laravel "go.laravel.com"

	"github.com/fastygo/market/internal/admin"
)

// All are the application's commands.
var All = append([]laravel.Command{
	&admin.UserCommand{},
}, Market()...)
