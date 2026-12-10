// Package boot prepares the process before Laravel Go reads its configuration: starter flags
// (--preset, --port, --host, --data-dir, dev) become environment variables, the data directory
// and app key are created, and sensible single-binary defaults (SQLite in the data directory,
// database sessions, memory cache) are filled in when neither the environment nor .env sets them.
package boot

import (
	"crypto/rand"
	"encoding/base64"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

// DefaultSlug names the per-user data directory of an installed binary.
const DefaultSlug = "fastygo-site"

// Result is what Prepare decided.
type Result struct {
	// Args are the remaining command-line arguments for Laravel Go (os.Args[1:] without starter flags).
	Args []string
	// DataDir is the absolute data directory (database, media, app key).
	DataDir string
	// AutoMigrate reports whether migrate and db:seed should run before serving.
	AutoMigrate bool
}

// dotenv reads KEY=value pairs from .env in the working directory (no expansion).
func dotenv() map[string]string {
	out := map[string]string{}
	data, err := os.ReadFile(".env")
	if err != nil {
		return out
	}
	for line := range strings.Lines(string(data)) {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		k, v, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		v = strings.Trim(strings.TrimSpace(v), `"'`)
		if v != "" {
			out[strings.TrimSpace(k)] = v
		}
	}
	return out
}

type env struct{ file map[string]string }

// get returns the process value, else the .env value.
func (e env) get(key string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return e.file[key]
}

// setDefault sets key unless the process environment or .env already has a value.
func (e env) setDefault(key, value string) {
	if e.get(key) == "" {
		_ = os.Setenv(key, value)
	}
}

// DataDir resolves the data directory: APP_DATA_DIR, else storage/app inside a checkout
// (go.mod in the working directory), else the per-user application data directory.
func DataDir() string { return env{dotenv()}.dataDir() }

func (e env) dataDir() string {
	if dir := e.get("APP_DATA_DIR"); dir != "" {
		return dir
	}
	if _, err := os.Stat("go.mod"); err == nil {
		return filepath.Join("storage", "app")
	}
	slug := e.get("APP_SLUG")
	if slug == "" {
		slug = DefaultSlug
	}
	home, _ := os.UserHomeDir()
	switch runtime.GOOS {
	case "windows":
		if appData := os.Getenv("APPDATA"); appData != "" {
			return filepath.Join(appData, slug)
		}
		return filepath.Join(home, slug)
	case "darwin":
		return filepath.Join(home, "Library", "Application Support", slug)
	default:
		if xdg := os.Getenv("XDG_DATA_HOME"); xdg != "" {
			return filepath.Join(xdg, slug)
		}
		return filepath.Join(home, ".local", "share", slug)
	}
}

// WritePrivate writes contents to path readable only by the owner (0600 on Unix).
func WritePrivate(path, contents string) error {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	if err := f.Chmod(0o600); err != nil && runtime.GOOS != "windows" {
		_ = f.Close()
		return err
	}
	if _, err := f.WriteString(contents); err != nil {
		_ = f.Close()
		return err
	}
	if err := f.Sync(); err != nil {
		_ = f.Close()
		return err
	}
	return f.Close()
}

// ensureAppKey keeps APP_KEY in $APP_DATA_DIR/app.key (0600) unless the environment sets one.
func (e env) ensureAppKey(dir string) error {
	if e.get("APP_KEY") != "" {
		return nil
	}
	path := filepath.Join(dir, "app.key")
	key := ""
	if data, err := os.ReadFile(path); err == nil {
		key = strings.TrimSpace(string(data))
	}
	if key == "" {
		raw := make([]byte, 32)
		if _, err := rand.Read(raw); err != nil {
			return fmt.Errorf("could not generate an app key: %w", err)
		}
		key = "base64:" + base64.StdEncoding.EncodeToString(raw)
		if err := WritePrivate(path, key); err != nil {
			return fmt.Errorf("could not write %s: %w", path, err)
		}
	}
	return os.Setenv("APP_KEY", key)
}

var flagEnv = map[string]string{
	"--preset":   "APP_PRESET",
	"--port":     "SERVER_PORT",
	"--host":     "SERVER_HOST",
	"--data-dir": "APP_DATA_DIR",
}

// Prepare turns starter flags into environment variables and fills single-binary defaults.
// args is os.Args. It must run in main before laravel.New.
func Prepare(args []string) (Result, error) {
	var rest []string
	dev := false
	for i := 1; i < len(args); i++ {
		arg := args[i]
		flag, inline, hasInline := arg, "", false
		if strings.HasPrefix(arg, "--") {
			if f, v, ok := strings.Cut(arg, "="); ok {
				flag, inline, hasInline = f, v, true
			}
		}
		key, starter := flagEnv[flag]
		switch {
		case starter:
			value := inline
			if !hasInline {
				if i+1 >= len(args) {
					return Result{}, fmt.Errorf("%s needs a value", flag)
				}
				i++
				value = args[i]
			}
			if err := os.Setenv(key, value); err != nil {
				return Result{}, err
			}
		case arg == "dev" && len(rest) == 0:
			dev = true
		default:
			rest = append(rest, arg)
		}
	}

	e := env{dotenv()}
	if port := os.Getenv("PORT"); port != "" {
		e.setDefault("SERVER_PORT", port)
	}
	if dev {
		e.setDefault("APP_ENV", "local")
		e.setDefault("APP_DEBUG", "true")
		_ = os.Setenv("SERVER_HOST", "127.0.0.1")
	}

	dir := e.dataDir()
	if err := os.MkdirAll(filepath.Join(dir, "media"), 0o755); err != nil {
		return Result{}, fmt.Errorf("could not create %s: %w", dir, err)
	}
	if abs, err := filepath.Abs(dir); err == nil {
		dir = abs
	}
	_ = os.Setenv("APP_DATA_DIR", dir)
	url, err := e.databaseURL(dir)
	if err != nil {
		return Result{}, err
	}
	_ = os.Setenv("DATABASE_URL", url)
	if err := e.ensureAppKey(dir); err != nil {
		return Result{}, err
	}
	// Production answers only the APP_URL host; default it to the local address.
	if e.get("APP_URL") == "" {
		port := e.get("SERVER_PORT")
		if port == "" {
			port = "8000"
		}
		_ = os.Setenv("APP_URL", "http://localhost:"+port)
	}
	for _, kv := range [][2]string{
		{"APP_NAME", "FastyGo"},
		{"SERVER_HOST", "127.0.0.1"},
		{"SESSION_DRIVER", "database"},
		{"CACHE_STORE", "memory"},
		{"QUEUE_CONNECTION", "sync"},
		{"MAIL_MAILER", "log"},
		{"LOG_CHANNEL", "stderr"},
	} {
		e.setDefault(kv[0], kv[1])
	}

	serving := len(rest) == 0 || rest[0] == "serve"
	for _, a := range rest {
		if a == "-h" || a == "--help" {
			serving = false // `serve --help` prints help; it must not migrate or seed
		}
	}
	auto := e.get("AUTO_MIGRATE")
	return Result{
		Args:        rest,
		DataDir:     dir,
		AutoMigrate: serving && auto != "false" && auto != "0",
	}, nil
}

// sqliteURL turns an absolute file path into the sqlite: URL the framework's driver opens. The
// driver strips "//" after the scheme, so a Unix path keeps its leading slash
// (sqlite:///var/lib/site/database.sqlite) and a Windows path starts with its volume
// (sqlite://D:/data/database.sqlite); "sqlite:///D:/…" would not open on Windows.
func sqliteURL(path string) string {
	return "sqlite://" + filepath.ToSlash(path)
}

// Database drivers the starter accepts for DB_CONNECTION.
const (
	// SQLite is the default: a file in the data directory.
	SQLite = "sqlite"
	// Postgres is selected by DB_CONNECTION=postgres with DATABASE_URL=postgres://…
	Postgres = "postgres"
)

// Driver names the database driver a DATABASE_URL uses ("" when the scheme is unknown).
func Driver(url string) string {
	scheme, _, _ := strings.Cut(url, ":")
	switch strings.ToLower(scheme) {
	case "sqlite":
		return SQLite
	case "postgres", "postgresql":
		return Postgres
	}
	return ""
}

// databaseURL resolves DB_CONNECTION and DATABASE_URL. SQLite in the data directory is the
// default; DB_CONNECTION=postgres needs a postgres:// DATABASE_URL. A URL alone also selects its
// driver (the framework reads the scheme), and a DB_CONNECTION that contradicts the URL stops the
// start instead of opening the wrong database.
func (e env) databaseURL(dir string) (string, error) {
	url := e.get("DATABASE_URL")
	want := strings.ToLower(e.get("DB_CONNECTION"))
	switch want {
	case "pgsql", "postgresql":
		want = Postgres
	case "", SQLite, Postgres:
	default:
		return "", fmt.Errorf("DB_CONNECTION=%q is not supported: use sqlite or postgres", want)
	}
	if url == "" {
		if want == Postgres {
			return "", fmt.Errorf("DB_CONNECTION=postgres needs DATABASE_URL=postgres://user:pass@host/dbname")
		}
		return sqliteURL(filepath.Join(dir, "database.sqlite")), nil
	}
	got := Driver(url)
	if got == "" {
		return "", fmt.Errorf("DATABASE_URL must start with sqlite: or postgres:// (got scheme %q)", strings.SplitN(url, ":", 2)[0])
	}
	if want != "" && want != got {
		return "", fmt.Errorf("DB_CONNECTION=%s does not match DATABASE_URL (a %s URL)", want, got)
	}
	return url, nil
}
