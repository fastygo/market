// Package commands lists the market's console commands (besides Laravel's own).
package commands

// All are the application's commands: the market's operator commands and, in the default build,
// admin:user (panel.go).
var All = append(panelCommands(), Market()...)
