// Command market is the market on Laravel Go (ADR-0040): the storefront, the buyer and seller
// cabinets, the money path, the managed API and MCP, and the admin panel (left out by the headless
// build tag) with SQLite or PostgreSQL in one binary.
//
//	market                       serve (migrates and seeds first; AUTO_MIGRATE=false skips it)
//	market dev                   serve on 127.0.0.1 with APP_ENV=local and APP_DEBUG=true
//	market admin:user EMAIL      create or change a panel account (password from a prompt or stdin)
//	market pb:import PB_DATA     import a PocketBase market (pb:verify PB_DATA checks it)
//	market --version             print the version
//	market <command>             any Laravel command: migrate, db:seed, key:generate, route:list...
package main

import (
	"context"
	"errors"
	"fmt"
	"os"

	laravel "go.laravel.com"
	"go.laravel.com/console"
	"go.laravel.com/web"

	"github.com/fastygo/market/bootstrap"
	"github.com/fastygo/market/internal/boot"
	"github.com/fastygo/market/internal/version"
)

func main() {
	os.Exit(run())
}

func run() int {
	if len(os.Args) == 2 && (os.Args[1] == "--version" || os.Args[1] == "version") {
		fmt.Println("market", version.Version)
		return 0
	}
	prepared, err := boot.Prepare(os.Args)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	os.Args = append([]string{os.Args[0]}, prepared.Args...)

	app, err := laravel.New(bootstrap.Options())
	if err == nil {
		defer func() { _ = app.Close() }()
		if prepared.AutoMigrate {
			err = migrateAndSeed(app)
		}
		if err == nil {
			err = app.Run(context.Background())
		}
	}
	return exitCode(err)
}

// migrateAndSeed brings the database up to date and seeds the first admin and the preset's
// demo data (both seeders check for existing rows, so this is safe on every start).
func migrateAndSeed(app *laravel.App) error {
	ctx := context.Background()
	quiet := console.New(nil, os.Stderr, os.Stderr)
	if err := app.Call(ctx, quiet, "migrate", "--force"); err != nil {
		return fmt.Errorf("migrate: %w", err)
	}
	if err := app.Call(ctx, quiet, "db:seed", "--force"); err != nil {
		return fmt.Errorf("db:seed: %w", err)
	}
	return nil
}

// exitCode reports err the way laravel.Run does and returns the process exit code.
func exitCode(err error) int {
	if err == nil {
		return 0
	}
	code := 1
	if exit, ok := errors.AsType[*console.ExitError](err); ok {
		code, err = exit.Code, exit.Err
	}
	if err != nil {
		console.New(nil, os.Stdout, os.Stderr).Error(err.Error())
	}
	if panicked, ok := errors.AsType[*web.PanicError](err); ok {
		_, _ = os.Stderr.Write(panicked.Stack)
	}
	return code
}
