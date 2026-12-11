package commands

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"

	laravel "go.laravel.com"
	"go.laravel.com/console"
	"go.laravel.com/db"

	"github.com/fastygo/market/internal/cabinet"
	"github.com/fastygo/market/internal/i18n"
	"github.com/fastygo/market/internal/platform/sqlstore"
	"github.com/fastygo/market/ui/dict"
)

// The operator commands (ADR-0035) as Laravel commands (the PocketBase binary had `market role grant ...`)
// became `market role:grant ...` and so on; arguments and behaviour are the same.

// command is a small laravel.Command with positional arguments and optional flags.
type command struct {
	name, desc string
	args       []laravel.Argument
	flags      func(*flag.FlagSet)
	run        func(ctx context.Context, c *console.Console) error
}

func (c *command) Name() string                                        { return c.name }
func (c *command) Description() string                                 { return c.desc }
func (c *command) Arguments() []laravel.Argument                       { return c.args }
func (c *command) Run(ctx context.Context, con *console.Console) error { return c.run(ctx, con) }
func (c *command) Flags(fs *flag.FlagSet) {
	if c.flags != nil {
		c.flags(fs)
	}
}

func arg(name, desc string) laravel.Argument {
	return laravel.Argument{Name: name, Description: desc, Required: true}
}

func optional(name, desc string) laravel.Argument {
	return laravel.Argument{Name: name, Description: desc}
}

func fail(con *console.Console, format string, a ...any) error {
	con.Errorf(format, a...)
	return console.Exit(1)
}

// Market are the operator commands.
func Market() []laravel.Command {
	var force bool
	return []laravel.Command{
		&command{name: "role:grant", desc: "Grant a cabinet role: editor, chief_editor, author, vendor or partner",
			args: []laravel.Argument{arg("EMAIL", "The account's email"), arg("ROLE", "editor|chief_editor|author|vendor|partner")},
			run: func(ctx context.Context, con *console.Console) error {
				if err := (&sqlstore.Cabinet{}).Grant(ctx, con.Args[0], cabinet.Role(con.Args[1]), ""); err != nil {
					return fail(con, "grant: %v", err)
				}
				con.Successf("granted %s", con.Args[1])
				return nil
			}},
		&command{name: "seller:vat", desc: "Record whether a store pays VAT (the RU tax policy refuses offers of stores that do not say)",
			args: []laravel.Argument{arg("SLUG", "The store slug"), arg("PAYER", "yes|no")},
			run: func(ctx context.Context, con *console.Console) error {
				var payer bool
				switch con.Args[1] {
				case "yes":
					payer = true
				case "no":
				default:
					return fail(con, "seller vat: answer yes or no")
				}
				if err := (&sqlstore.Cabinet{}).SetSellerVAT(ctx, con.Args[0], payer); err != nil {
					return fail(con, "seller vat: %v", err)
				}
				con.Successf("vat_payer %s for %s", con.Args[1], con.Args[0])
				return nil
			}},
		&command{name: "seller:add-member", desc: "Make an existing user a vendor of an existing store (default role owner)",
			args: []laravel.Argument{arg("SLUG", "The store slug"), arg("EMAIL", "The account's email"), optional("ROLE", "owner|staff")},
			run: func(ctx context.Context, con *console.Console) error {
				role := "owner"
				if len(con.Args) > 2 {
					role = con.Args[2]
				}
				if err := (&sqlstore.Cabinet{}).AddSellerMember(ctx, con.Args[0], con.Args[1], role); err != nil {
					return fail(con, "seller add-member: %v", err)
				}
				con.Successf("%s of %s", role, con.Args[0])
				return nil
			}},
		&command{name: "item:sale", desc: "Switch an item between freeze_only and on_sale (on_sale queues the emails of its active freezes)",
			args: []laravel.Argument{arg("SLUG", "The item slug"), arg("MODE", "freeze_only|on_sale")},
			run: func(ctx context.Context, con *console.Console) error {
				var id string
				if err := db.SelectOneInto(ctx, &id, `SELECT id FROM entries WHERE kind = 'product' AND slug = ?`, con.Args[0]); err != nil {
					return fail(con, "item sale: no item %q", con.Args[0])
				}
				n, err := (&sqlstore.Freezes{}).SetSaleMode(ctx, id, con.Args[1])
				if err != nil {
					return fail(con, "item sale: %v", err)
				}
				con.Successf("%s %s emails queued: %d", con.Args[0], con.Args[1], n)
				return nil
			}},
		&command{name: "user:add", desc: "Create a buyer account by hand (no email is sent; the user signs in with a link)",
			args: []laravel.Argument{arg("EMAIL", "The account's email")},
			run: func(ctx context.Context, con *console.Console) error {
				u, created, err := (&sqlstore.Users{}).Ensure(ctx, con.Args[0])
				if err != nil {
					return fail(con, "user add: %v", err)
				}
				if created {
					con.Successf("created %s", u.Email)
				} else {
					con.Infof("exists %s", u.Email)
				}
				return nil
			}},
		&command{name: "user:password", desc: "Set an account password read from stdin (no email is sent; operator and test accounts)",
			args: []laravel.Argument{arg("EMAIL", "The account's email")},
			run: func(ctx context.Context, con *console.Console) error {
				in := con.Input
				if in == nil {
					in = os.Stdin
				}
				line, err := bufio.NewReader(in).ReadString('\n')
				if err != nil && !errors.Is(err, io.EOF) {
					return fail(con, "user password: %v", err)
				}
				if err := (&sqlstore.Users{}).SetPassword(ctx, con.Args[0], strings.TrimRight(line, "\r\n")); err != nil {
					return fail(con, "user password: %v", err)
				}
				con.Success("password set")
				return nil
			}},
		&command{name: "i18n:check", desc: "Report keys a DictionaryV04 file misses against the built-in English source",
			args: []laravel.Argument{arg("FILE", "The dictionary JSON file")},
			run: func(ctx context.Context, con *console.Console) error {
				d, err := readDict(con.Args[0])
				if err != nil {
					return fail(con, "%v", err)
				}
				if err := reportCoverage(con.Stdout(), d); err != nil {
					return fail(con, "%v", err)
				}
				return nil
			}},
		&command{name: "i18n:import", desc: "Import a DictionaryV04 file into ui_messages (MARKET_LOCALE selects it at start)",
			args:  []laravel.Argument{arg("LOCALE", "The locale code"), arg("FILE", "The dictionary JSON file")},
			flags: func(fs *flag.FlagSet) { fs.BoolVar(&force, "force", false, "import even when keys are missing") },
			run: func(ctx context.Context, con *console.Console) error {
				d, err := readDict(con.Args[1])
				if err != nil {
					return fail(con, "%v", err)
				}
				if err := reportCoverage(con.Stdout(), d); err != nil && !force {
					return fail(con, "%v (use --force to import anyway)", err)
				}
				n, err := (&sqlstore.Editorial{}).ImportMessages(ctx, con.Args[0], d.Messages)
				if err != nil {
					return err
				}
				con.Successf("imported %d messages for %s", n, con.Args[0])
				return nil
			}},
		&command{name: "demo:seed", desc: "Seed demo users for every role (local only: MARKET_DEMO=1, no public https URL)",
			run: func(ctx context.Context, con *console.Console) error {
				if err := demoAllowed(os.Getenv); err != nil {
					return fail(con, "%v", err)
				}
				return seedDemo(ctx, con, os.Getenv("MARKET_DEMO_PASSWORD"))
			}},
	}
}

func readDict(path string) (*i18n.Dict, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	return i18n.Parse(b)
}

// reportCoverage prints the gaps of d against the English source and fails when any key is
// missing, unknown or has different placeholders.
func reportCoverage(w io.Writer, d *i18n.Dict) error {
	src, err := i18n.Parse(dict.EN)
	if err != nil {
		return err
	}
	r := src.Check(d.Messages)
	for _, k := range r.Missing {
		fmt.Fprintln(w, "missing", k)
	}
	for _, k := range r.Extra {
		fmt.Fprintln(w, "unknown", k)
	}
	for _, k := range r.Placeholders {
		fmt.Fprintln(w, "placeholders differ", k)
	}
	fmt.Fprintf(w, "%s: %d of %d keys translated\n", d.Locale, len(src.Messages)-len(r.Missing), len(src.Messages))
	if !r.OK() {
		return errors.New("i18n: dictionary does not match the source")
	}
	return nil
}
