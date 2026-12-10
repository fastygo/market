package admin

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"github.com/fastygo/market/internal/text"
	"os"
	"strings"

	laravel "go.laravel.com"
	"go.laravel.com/config"
	"go.laravel.com/console"
	"go.laravel.com/db"
	"go.laravel.com/hash"
	"golang.org/x/term"
)

// UpsertLocalUser creates or updates the local account with email and returns its id.
func UpsertLocalUser(ctx context.Context, email, name, password, role string) (string, error) {
	hashed, err := hash.Make(ctx, password)
	if err != nil {
		return "", err
	}
	email = strings.ToLower(strings.TrimSpace(email))
	now := Now()
	// One portable upsert on the unique email (INSERT … ON CONFLICT DO UPDATE on SQLite and
	// PostgreSQL), so two concurrent runs cannot both insert; the id and created_at of an existing
	// account are kept because they are not in the update list.
	_, err = db.Table("admin_users").Upsert(ctx, []db.Values{{
		"id": NewID(), "email": email, "name": name, "password_hash": hashed, "role": role,
		"provider": "local", "created_at": now, "updated_at": now,
	}}, []string{"email"}, []string{"name", "password_hash", "role", "updated_at"})
	if err != nil {
		return "", err
	}
	row, err := First(ctx, db.Table("admin_users").WhereEq("email", email))
	if err != nil || row == nil {
		return "", err
	}
	return Display(row["id"]), nil
}

// CheckPassword returns why password is not acceptable, or "".
func CheckPassword(password string, production bool) string {
	switch {
	case password == "":
		return "No password given. Run in a terminal, or pipe it: printf '%s\\n' \"$PW\" | site admin:user <email>"
	case len([]rune(password)) < 8:
		return text.T("admin.password_min")
	case production && !StrongEnough(password):
		return text.T("admin.password_production", MinProductionPassword)
	}
	return ""
}

// UserCommand is admin:user: create or update a panel account. The password comes from a
// terminal prompt or the first line of stdin, never from the command line.
type UserCommand struct {
	name string
	role string
}

// Name is the command name.
func (*UserCommand) Name() string { return "admin:user" }

// Description is the one-line summary.
func (*UserCommand) Description() string {
	return "Create or update an admin panel user (password from a prompt or stdin)"
}

// Flags declares --name and --role.
func (c *UserCommand) Flags(flags *flag.FlagSet) {
	flags.StringVar(&c.name, "name", "Admin", "The display `name`")
	flags.StringVar(&c.role, "role", "admin", "The `role`: admin or editor")
}

// Arguments declares the email.
func (*UserCommand) Arguments() []laravel.Argument {
	return []laravel.Argument{{Name: "EMAIL", Description: "The account's email address", Required: true}}
}

func readPassword(ctx context.Context, c *console.Console) (string, error) {
	if f, ok := c.Input.(*os.File); ok && term.IsTerminal(int(f.Fd())) {
		first, err := c.Secret(ctx, "Password")
		if err != nil {
			return "", err
		}
		again, err := c.Secret(ctx, "Repeat the password")
		if err != nil {
			return "", err
		}
		if first != again {
			return "", errors.New("the passwords do not match")
		}
		return first, nil
	}
	in := c.Input
	if in == nil {
		in = os.Stdin
	}
	line, err := bufio.NewReader(in).ReadString('\n')
	if err != nil && line == "" {
		return "", nil
	}
	return strings.TrimRight(line, "\r\n"), nil
}

// Run saves the user.
func (c *UserCommand) Run(ctx context.Context, con *console.Console) error {
	if c.role != "admin" && c.role != "editor" {
		con.Error("The role must be admin or editor.")
		return console.Exit(1)
	}
	email := con.Args[0]
	if !strings.Contains(email, "@") {
		con.Error("The email must be an email address.")
		return console.Exit(1)
	}
	password, err := readPassword(ctx, con)
	if err != nil {
		con.Error(err.Error())
		return console.Exit(1)
	}
	if msg := CheckPassword(password, config.From(ctx).App.Env == config.Production); msg != "" {
		con.Error(msg)
		return console.Exit(1)
	}
	id, err := UpsertLocalUser(ctx, email, c.name, password, c.role)
	if err != nil {
		return err
	}
	con.Successf("Admin user %s (%s) saved: %s", strings.ToLower(email), c.role, id)
	return nil
}
