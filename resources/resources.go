// Package resources embeds the views, the ui dictionary and the public assets (CSS and JS) into
// the binary.
package resources

import (
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"io/fs"
	"strings"
)

//go:embed assets
var assets embed.FS

//go:embed public
var public embed.FS

// Lang holds the ui dictionaries (resources/lang/<locale>.json, DictionaryV04 of @ui8kit/contract).
//
//go:embed lang
var Lang embed.FS

// Views are the html/template views (resources/views; views.go or, without the panel's admin/
// folder, views_headless.go).
var Views, _ = fs.Sub(views, "views")

// Assets is the built UI8Kit stylesheet, served at /vendor/ui8kit/ (resources/assets).
var Assets, _ = fs.Sub(assets, "assets")

// Public are the scripts (ui.js, theme.js), served at /vendor/ui/ (resources/public).
var Public, _ = fs.Sub(public, "public")

// versions holds a content hash per "namespace/file" for cache busting.
var versions = map[string]string{}

func init() {
	for namespace, files := range map[string]fs.FS{"ui8kit": Assets, "ui": Public} {
		_ = fs.WalkDir(files, ".", func(path string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return err
			}
			b, err := fs.ReadFile(files, path)
			if err != nil {
				return err
			}
			sum := sha256.Sum256(b)
			versions[namespace+"/"+path] = hex.EncodeToString(sum[:])[:16]
			return nil
		})
	}
}

// AssetPath returns the root-relative URL of an embedded asset with a content hash for caching,
// such as /vendor/ui8kit/ui8kit.css?id=0123abcd4567ef89. When the site is served under a path
// prefix, prefix (ASSET_URL, for example /p/abc) is prepended without a trailing slash:
// /p/abc/vendor/ui8kit/ui8kit.css?id=…. The application still serves the un-prefixed path; the
// proxy strips the prefix. Never an absolute URL with the request host, which breaks behind a
// preview proxy.
func AssetPath(prefix, namespace, file string) string {
	url := "/vendor/" + namespace + "/" + file
	if v, ok := versions[namespace+"/"+file]; ok {
		url += "?id=" + v
	}
	return strings.TrimRight(strings.TrimSpace(prefix), "/") + url
}

// UIAsset is AssetPath(prefix, "ui", file): the UI scripts.
func UIAsset(prefix, file string) string { return AssetPath(prefix, "ui", file) }
