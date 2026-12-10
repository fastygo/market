package text

import (
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/fastygo/market/resources"
)

func TestDictionaryIsDictionaryV04(t *testing.T) {
	d, err := Load(Locale)
	if err != nil {
		t.Fatal(err)
	}
	if d.Locale != "en" || d.SourceLocale != "en" {
		t.Errorf("locale %q, source_locale %q", d.Locale, d.SourceLocale)
	}
	cyrillic := regexp.MustCompile(`\p{Cyrillic}`)
	for k, v := range d.Messages {
		if !regexp.MustCompile(`^[a-z0-9_]+(\.[a-z0-9_]+)+$`).MatchString(k) {
			t.Errorf("key %q is not area.name", k)
		}
		if strings.TrimSpace(v) == "" || cyrillic.MatchString(v) {
			t.Errorf("message %q is empty or not English: %q", k, v)
		}
	}
	if T("shop.total_of", "$1.00") != "Total: $1.00" || T("missing.key") != "missing.key" {
		t.Error("T does not format or fall back")
	}
}

var (
	comment  = regexp.MustCompile(`(?s)\{\{-?\s*/\*.*?\*/\s*-?\}\}`)
	viewKey  = regexp.MustCompile(`\bt "([^"]+)"`)
	goKey    = regexp.MustCompile(`\b(?:text|dict)\.T\("([^"]+)"`)
	uiProp   = regexp.MustCompile(`"(Children|Label|aria-label|BackLabel|Placeholder|Title|Lead|Help|data-confirm|AriaLabel|Alt)"\s+"([^"]*[A-Za-z][^"]*)"`)
	printfs  = regexp.MustCompile(`printf "([^"]*)"`)
	verbs    = regexp.MustCompile(`%[sdvq]`)
	wordy    = regexp.MustCompile(`[A-Z]|[A-Za-z]\s|\s[A-Za-z]`)
	literal  = regexp.MustCompile(`"([A-Z][a-z][^"]*)"`)
	dictKeys = map[string]bool{}
)

func init() {
	for _, k := range strings.Fields(`Children Class Tag Attrs Name Href Type Value Label ID Title Required Method Action Lead For
		Autocomplete AriaInvalid AriaDescribedBy BackLabel Back Placeholder Icon Src Alt Keys Cmd Kind URL Selected NoValidate
		Key Dir Active Types Slug Rows Row Preview Help AriaCurrent Mono First Checked Blank AriaLabel Step Multiple Loading Inv
		Err Enctype Edit Desc Cur Bulk Fields Description Add C Body NoIndex Control Control+B Control+I Control+K Heading Variant Sort Current Base Page Pages`) {
		dictKeys[k] = true
	}
	// Every prop of the kit primitives is a dict key too (AriaControls, External, Rel, ...).
	files, _ := filepath.Glob(filepath.Join("..", "ui8kit", "ui", "*.go"))
	field := regexp.MustCompile(`(?m)^\t([A-Z][A-Za-z]+)\s+[\w.\[\]*]+`)
	for _, f := range files {
		b, _ := os.ReadFile(f)
		for _, m := range field.FindAllStringSubmatch(string(b), -1) {
			dictKeys[m[1]] = true
		}
	}
}

// TestViewsHaveNoLiteralText is the starter's literal-text check (contract rule 04): interface
// words in views come from the dictionary through t, never from string literals.
func TestViewsHaveNoLiteralText(t *testing.T) {
	_ = fs.WalkDir(resources.Views, ".", func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		b, _ := fs.ReadFile(resources.Views, path)
		src := comment.ReplaceAllString(string(b), "")
		for _, m := range uiProp.FindAllStringSubmatch(src, -1) {
			t.Errorf("%s: literal %s %q: use (t \"key\")", path, m[1], m[2])
		}
		for _, m := range printfs.FindAllStringSubmatch(src, -1) {
			if f := verbs.ReplaceAllString(m[1], ""); wordy.MatchString(f) && !strings.HasPrefix(m[1], "/") {
				t.Errorf("%s: printf %q holds words: use (t \"key\" args...)", path, m[1])
			}
		}
		for _, action := range regexp.MustCompile(`\{\{.*?\}\}`).FindAllString(src, -1) {
			for _, m := range literal.FindAllStringSubmatch(action, -1) {
				if !dictKeys[m[1]] {
					t.Errorf("%s: literal %q: use (t \"key\")", path, m[1])
				}
			}
		}
		for _, m := range viewKey.FindAllStringSubmatch(src, -1) {
			if !Has(m[1]) {
				t.Errorf("%s: unknown dictionary key %q", path, m[1])
			}
		}
		return nil
	})
}

func TestGoUsesKnownKeys(t *testing.T) {
	root := filepath.Join("..", "..")
	_ = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() && (d.Name() == "ui8kit" || strings.HasPrefix(d.Name(), ".")) && path != root {
			return filepath.SkipDir
		}
		if d.IsDir() || !strings.HasSuffix(path, ".go") {
			return nil
		}
		b, _ := os.ReadFile(path)
		for _, m := range goKey.FindAllStringSubmatch(string(b), -1) {
			if !Has(m[1]) {
				t.Errorf("%s: unknown dictionary key %q", path, m[1])
			}
		}
		return nil
	})
}
