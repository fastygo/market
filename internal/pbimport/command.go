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
	// FilesDir returns the folder of the release files (MARKET_FILES_DIR; "" with S3 storage).
	FilesDir func(ctx context.Context) string
	locale   string
	files    string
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
	flags.StringVar(&c.files, "files", "", "The `folder` of the release files of the PocketBase market (its MARKET_FILES_DIR; default PB_DATA/files)")
}

// Arguments declares the pb_data folder.
func (*Command) Arguments() []laravel.Argument {
	return []laravel.Argument{{Name: "PB_DATA", Description: "The PocketBase data folder (data.db, storage/)", Required: true}}
}

// Run imports.
func (c *Command) Run(ctx context.Context, con *console.Console) error {
	opt := Options{PBDir: con.Args[0], DataDir: c.DataDir(ctx), Locale: c.locale, Log: con.Stdout(), FilesFrom: c.files}
	if c.FilesDir != nil {
		opt.FilesDir = c.FilesDir(ctx)
	}
	rep, err := Run(ctx, opt)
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
	con.Info(fmt.Sprintf("Imported %d rows, %d media files and %d release files (%d rows skipped).", total, rep.Files, rep.Releases, skipped))
	return nil
}

// VerifyCommand is `market pb:verify <pb_data>`: after pb:import it compares the PocketBase data
// with the imported database (counts, every mapped column, money sums in minor units) and exits
// 1 on any difference. It writes nothing.
type VerifyCommand struct {
	// FilesDir returns the folder of the release files (MARKET_FILES_DIR; "" with S3 storage).
	FilesDir func(ctx context.Context) string
	files    string
}

// Flags declares --files.
func (c *VerifyCommand) Flags(flags *flag.FlagSet) {
	flags.StringVar(&c.files, "files", "", "The `folder` of the release files of the PocketBase market (default PB_DATA/files)")
}

// Name is the command name.
func (*VerifyCommand) Name() string { return "pb:verify" }

// Description is the one-line summary.
func (*VerifyCommand) Description() string {
	return "Compare a PocketBase market (pb_data) with the imported database: counts, rows, money in minor units"
}

// Arguments declares the pb_data folder.
func (*VerifyCommand) Arguments() []laravel.Argument {
	return []laravel.Argument{{Name: "PB_DATA", Description: "The PocketBase data folder the import came from", Required: true}}
}

// Run compares.
func (c *VerifyCommand) Run(ctx context.Context, con *console.Console) error {
	opt := Options{PBDir: con.Args[0], FilesFrom: c.files}
	if c.FilesDir != nil {
		opt.FilesDir = c.FilesDir(ctx)
	}
	checks, err := Verify(ctx, opt)
	if err != nil {
		con.Error(err.Error())
		return console.Exit(1)
	}
	bad := 0
	for _, c := range checks {
		if c.OK() {
			fmt.Fprintf(con.Stdout(), "ok   %-58s %s\n", c.Name, c.Want)
			continue
		}
		bad++
		fmt.Fprintf(con.Stdout(), "FAIL %-58s pocketbase: %s | imported: %s\n", c.Name, c.Want, c.Got)
	}
	if bad > 0 {
		con.Error(fmt.Sprintf("%d of %d checks differ", bad, len(checks)))
		return console.Exit(1)
	}
	con.Info(fmt.Sprintf("%d checks, all equal", len(checks)))
	return nil
}
