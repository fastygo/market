package pbimport

import (
	"context"
	"flag"
	"fmt"

	laravel "go.laravel.com"
	"go.laravel.com/console"
)

// Command is `market pb:import <pb_data>`: the one-time move from PocketBase.
type Command struct {
	// DataDir returns $APP_DATA_DIR of the running application.
	DataDir func(ctx context.Context) string
	locale  string
}

// Name is the command name.
func (*Command) Name() string { return "pb:import" }

// Description is the one-line summary.
func (*Command) Description() string {
	return "Import a PocketBase market (pb_data) into an empty database (ADR-0040)"
}

// Flags declares --locale.
func (c *Command) Flags(flags *flag.FlagSet) {
	flags.StringVar(&c.locale, "locale", "und", "The Codex `locale` of the imported content")
}

// Arguments declares the pb_data folder.
func (*Command) Arguments() []laravel.Argument {
	return []laravel.Argument{{Name: "PB_DATA", Description: "The PocketBase data folder (data.db, storage/)", Required: true}}
}

// Run imports.
func (c *Command) Run(ctx context.Context, con *console.Console) error {
	rep, err := Run(ctx, Options{PBDir: con.Args[0], DataDir: c.DataDir(ctx), Locale: c.locale, Log: con.Stdout()})
	if err != nil {
		con.Error(err.Error())
		return console.Exit(1)
	}
	total, skipped := 0, 0
	for _, n := range rep.Rows {
		total += n
	}
	for _, n := range rep.Skipped {
		skipped += n
	}
	con.Info(fmt.Sprintf("Imported %d rows and %d files (%d rows skipped).", total, rep.Files, skipped))
	return nil
}
