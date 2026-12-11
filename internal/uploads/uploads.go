// Package uploads serves the uploaded media files (/media/{file}) in every build of the market,
// with or without the admin panel: uploads come from the panel, the seller cabinet or the managed
// API, and imported PocketBase files keep working through the /api/files redirect.
package uploads

import (
	"cmp"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"go.laravel.com/routing"
	"go.laravel.com/web"
)

// Dir is $APP_DATA_DIR/media (storage/app/media when the data folder is unset).
func Dir(dataDir string) string {
	return filepath.Join(cmp.Or(dataDir, filepath.Join("storage", "app")), "media")
}

// Routes registers /media/{file} and the redirect of the old PocketBase file URLs.
func Routes(route *routing.Router, dataDir string) {
	route.Get("/media/{file}", func(r *web.Request) *web.Response {
		file := r.PathValue("file")
		if !ValidName(file) {
			return web.Abort(http.StatusNotFound)
		}
		path, err := filepath.Abs(filepath.Join(Dir(dataDir), file))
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
	// <record id>-<file>, see LegacyName)
	route.Get("/api/files/{collection}/{record}/{file}", func(r *web.Request) *web.Response {
		name := LegacyName(r.PathValue("record"), r.PathValue("file"))
		if !ValidName(name) {
			return web.Abort(http.StatusNotFound)
		}
		res := web.Redirect("/media/" + name)
		res.Status = http.StatusMovedPermanently
		return res
	}).Name("media.legacy")
}

// LegacyName is the media file name pb:import gives a PocketBase file: the record id and the
// file name joined by a dash, any other character replaced by a dash, under 64 characters.
func LegacyName(recordID, file string) string {
	var b strings.Builder
	for _, c := range recordID + "-" + file {
		if nameChar(c) {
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

// ValidName reports a media file name the route serves: letters, digits, dots and dashes, under
// 64 characters, not hidden.
func ValidName(file string) bool {
	if file == "" || len(file) >= 64 || strings.HasPrefix(file, ".") {
		return false
	}
	for _, c := range file {
		if !nameChar(c) {
			return false
		}
	}
	return true
}

func nameChar(c rune) bool {
	return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '.' || c == '-'
}
