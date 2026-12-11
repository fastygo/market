package admin

import (
	"cmp"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"go.laravel.com/routing"
	"go.laravel.com/web"
)

// The part of the admin package every build keeps, with or without the panel (the headless build
// tag): the uploaded files' route, the media folder and the money format of the public pages.

// SupportRoutes registers /media/{file}: the uploads (from the panel or the managed API) are served
// in every build.
func SupportRoutes(route *routing.Router, dataDir string) {
	route.Get("/media/{file}", func(r *web.Request) *web.Response {
		file := r.PathValue("file")
		if !validMediaName(file) {
			return web.Abort(http.StatusNotFound)
		}
		path, err := filepath.Abs(filepath.Join(MediaDir(dataDir), file))
		if err != nil {
			return web.Abort(http.StatusNotFound)
		}
		if _, err := os.Stat(path); err != nil {
			return web.Abort(http.StatusNotFound)
		}
		return web.File(path).WithHeader("X-Content-Type-Options", "nosniff")
	}).Name("media.show")
	// the PocketBase market served its files at /api/files/<collection id>/<record id>/<file>; pages,
	// emails and search indexes still point there after the import (pb:import names the media file
	// <record id>-<file>, see LegacyMediaName)
	route.Get("/api/files/{collection}/{record}/{file}", func(r *web.Request) *web.Response {
		name := LegacyMediaName(r.PathValue("record"), r.PathValue("file"))
		if !validMediaName(name) {
			return web.Abort(http.StatusNotFound)
		}
		res := web.Redirect("/media/" + name)
		res.Status = http.StatusMovedPermanently
		return res
	}).Name("media.legacy")
}

// LegacyMediaName is the media file name pb:import gives a PocketBase file: the record id and the
// file name joined by a dash, any other character replaced by a dash, under 64 characters.
func LegacyMediaName(recordID, file string) string {
	var b strings.Builder
	for _, c := range recordID + "-" + file {
		if c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '.' || c == '-' {
			b.WriteRune(c)
		} else {
			b.WriteByte('-')
		}
	}
	s := b.String()
	if len(s) > 63 {
		ext := filepath.Ext(s)
		if len(ext) > 10 {
			ext = ""
		}
		s = s[:63-len(ext)] + ext
	}
	return s
}

// MediaDir is $APP_DATA_DIR/media (storage/app/media when the data folder is unset).
func MediaDir(dataDir string) string {
	return filepath.Join(cmp.Or(dataDir, filepath.Join("storage", "app")), "media")
}

func validMediaName(file string) bool {
	if file == "" || len(file) >= 64 || strings.HasPrefix(file, ".") {
		return false
	}
	for _, c := range file {
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '.' || c == '-') {
			return false
		}
	}
	return true
}

// Currency formats minor units with thousands separators, like "$1,250.50" or "12.50 CHF"
// (the same as ui::money in the Rust starter).
func Currency(cents int64, currency string) string {
	sign := ""
	abs := uint64(cents)
	if cents < 0 {
		sign, abs = "-", uint64(-cents)
	}
	units := strconv.FormatUint(abs/100, 10)
	var grouped strings.Builder
	for i, ch := range units {
		if i > 0 && (len(units)-i)%3 == 0 {
			grouped.WriteByte(',')
		}
		grouped.WriteRune(ch)
	}
	symbol := map[string]string{"USD": "$", "EUR": "€", "GBP": "£", "RUB": "₽"}[currency]
	if symbol == "" {
		return fmt.Sprintf("%s%s.%02d %s", sign, grouped.String(), abs%100, currency)
	}
	return fmt.Sprintf("%s%s%s.%02d", sign, symbol, grouped.String(), abs%100)
}

// FieldView is one form input.
type FieldView struct {
	Name        string
	ID          string
	Label       string
	Kind        string
	Required    bool
	Help        string
	Placeholder string
	Options     []OptionView
	Value       string
	Checked     bool
	Wide        bool
	Source      string
}

// OptionView is one select option.
type OptionView struct {
	Value    string
	Label    string
	Selected bool
}
