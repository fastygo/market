package boot

import (
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
)

func clean(t *testing.T) {
	t.Chdir(t.TempDir())
	for _, k := range []string{"APP_PRESET", "SERVER_PORT", "SERVER_HOST", "APP_DATA_DIR", "APP_KEY", "DATABASE_URL", "DB_CONNECTION", "APP_URL", "AUTO_MIGRATE", "PORT", "APP_ENV", "APP_DEBUG", "SESSION_DRIVER"} {
		t.Setenv(k, "")
		os.Unsetenv(k)
	}
}

func TestPrepareTurnsFlagsIntoEnv(t *testing.T) {
	clean(t)
	dir := filepath.Join(t.TempDir(), "data")
	res, err := Prepare([]string{"site", "--preset", "shop", "--port=9001", "--data-dir", dir, "serve"})
	if err != nil {
		t.Fatal(err)
	}
	if os.Getenv("APP_PRESET") != "shop" || os.Getenv("SERVER_PORT") != "9001" {
		t.Errorf("flags not exported: preset %q port %q", os.Getenv("APP_PRESET"), os.Getenv("SERVER_PORT"))
	}
	if !slices.Equal(res.Args, []string{"serve"}) || !res.AutoMigrate {
		t.Errorf("Result = %+v", res)
	}
	if os.Getenv("APP_URL") != "http://localhost:9001" || os.Getenv("SESSION_DRIVER") != "database" {
		t.Errorf("defaults: APP_URL %q SESSION_DRIVER %q", os.Getenv("APP_URL"), os.Getenv("SESSION_DRIVER"))
	}
	key, err := os.ReadFile(filepath.Join(dir, "app.key"))
	if err != nil || os.Getenv("APP_KEY") != string(key) {
		t.Fatalf("app key: %v", err)
	}
	if runtime.GOOS != "windows" {
		if info, _ := os.Stat(filepath.Join(dir, "app.key")); info.Mode().Perm() != 0o600 {
			t.Errorf("app.key mode = %v", info.Mode().Perm())
		}
	}
	if _, err := os.Stat(filepath.Join(dir, "media")); err != nil {
		t.Error("media dir missing")
	}
}

func TestPrepareKeepsTheKeyAndSkipsMigrateForCommands(t *testing.T) {
	clean(t)
	dir := t.TempDir()
	if _, err := Prepare([]string{"site", "--data-dir", dir}); err != nil {
		t.Fatal(err)
	}
	first := os.Getenv("APP_KEY")
	os.Unsetenv("APP_KEY")
	res, err := Prepare([]string{"site", "--data-dir", dir, "admin:user", "a@example.com"})
	if err != nil {
		t.Fatal(err)
	}
	if os.Getenv("APP_KEY") != first {
		t.Error("the app key changed between runs")
	}
	if res.AutoMigrate {
		t.Error("a console command auto-migrates")
	}
	if res, _ := Prepare([]string{"site", "--data-dir", dir, "serve", "--help"}); res.AutoMigrate {
		t.Error("serve --help auto-migrates")
	}
	if _, err := Prepare([]string{"site", "--port"}); err == nil {
		t.Error("--port without a value passed")
	}
}

func TestDevBindsLocally(t *testing.T) {
	clean(t)
	t.Setenv("SERVER_HOST", "0.0.0.0")
	if _, err := Prepare([]string{"site", "dev", "--data-dir", t.TempDir()}); err != nil {
		t.Fatal(err)
	}
	if os.Getenv("SERVER_HOST") != "127.0.0.1" || os.Getenv("APP_ENV") != "local" {
		t.Errorf("dev: host %q env %q", os.Getenv("SERVER_HOST"), os.Getenv("APP_ENV"))
	}
}

func TestSQLiteURL(t *testing.T) {
	for in, want := range map[string]string{
		"/var/lib/site/database.sqlite": "sqlite:///var/lib/site/database.sqlite",
		"D:/a/_temp/database.sqlite":    "sqlite://D:/a/_temp/database.sqlite",
	} {
		if got := sqliteURL(in); got != want {
			t.Errorf("sqliteURL(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestPrepareResolvesTheDatabase(t *testing.T) {
	cases := []struct {
		name, conn, url, want, fail string
	}{
		{name: "default is SQLite in the data dir", want: "sqlite://"},
		{name: "sqlite named", conn: "sqlite", want: "sqlite://"},
		{name: "postgres by URL alone", url: "postgres://u:p@h/db", want: "postgres://u:p@h/db"},
		{name: "postgres named", conn: "postgres", url: "postgres://u:p@h/db", want: "postgres://u:p@h/db"},
		{name: "pgsql alias and postgresql scheme", conn: "pgsql", url: "postgresql://h/db", want: "postgresql://h/db"},
		{name: "postgres without a URL", conn: "postgres", fail: "needs DATABASE_URL"},
		{name: "contradicting driver", conn: "sqlite", url: "postgres://h/db", fail: "does not match"},
		{name: "unknown driver", conn: "mysql", fail: "not supported"},
		{name: "unknown scheme", url: "mysql://h/db", fail: "must start with"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			clean(t)
			t.Setenv("DB_CONNECTION", c.conn)
			t.Setenv("DATABASE_URL", c.url)
			_, err := Prepare([]string{"site", "--data-dir", t.TempDir()})
			if c.fail != "" {
				if err == nil || !strings.Contains(err.Error(), c.fail) {
					t.Fatalf("error = %v, want it to contain %q", err, c.fail)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if got := os.Getenv("DATABASE_URL"); !strings.HasPrefix(got, c.want) {
				t.Errorf("DATABASE_URL = %q, want prefix %q", got, c.want)
			}
		})
	}
	if Driver("SQLITE:x") != SQLite || Driver("postgres://x") != Postgres || Driver("mysql://x") != "" {
		t.Error("Driver does not read the URL scheme")
	}
}
