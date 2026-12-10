// Package text is the ui dictionary: every interface string of the starter (views, Go helpers,
// ui.js through data attributes) comes from resources/lang/<locale>.json, a DictionaryV04 of
// @ui8kit/contract: { "locale", "source_locale", "messages" }. Records (posts, products,
// settings) are content, not dictionary entries.
//
// A message may hold fmt verbs (%s, %d) filled by the arguments of T. English is the source
// locale; another language is another file with the same keys.
package text

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"

	"github.com/fastygo/market/resources"
)

// Dictionary is the DictionaryV04 shape.
type Dictionary struct {
	Locale       string            `json:"locale"`
	SourceLocale string            `json:"source_locale,omitempty"`
	Messages     map[string]string `json:"messages"`
}

// Locale is the dictionary the starter renders (the source locale).
const Locale = "en"

var dict = mustLoad(Locale)

func mustLoad(locale string) Dictionary {
	d, err := Load(locale)
	if err != nil {
		panic(err)
	}
	return d
}

// Load reads and checks resources/lang/<locale>.json.
func Load(locale string) (Dictionary, error) {
	var d Dictionary
	b, err := resources.Lang.ReadFile("lang/" + locale + ".json")
	if err != nil {
		return d, err
	}
	if err := json.Unmarshal(b, &d); err != nil {
		return d, fmt.Errorf("lang/%s.json: %w", locale, err)
	}
	if d.Locale != locale || len(d.Messages) == 0 {
		return d, fmt.Errorf("lang/%s.json: locale %q with %d messages", locale, d.Locale, len(d.Messages))
	}
	return d, nil
}

// T returns the message for key, formatted with args when given. A missing key returns the key
// itself (tests fail on it: see TestViewsUseKnownKeys).
func T(key string, args ...any) string {
	msg, ok := dict.Messages[key]
	if !ok {
		return key
	}
	if len(args) > 0 {
		return fmt.Sprintf(msg, args...)
	}
	return msg
}

// Has reports whether key is in the dictionary.
func Has(key string) bool {
	_, ok := dict.Messages[key]
	return ok
}

// Keys returns the sorted keys with the prefix ("" for all).
func Keys(prefix string) []string {
	var out []string
	for k := range dict.Messages {
		if strings.HasPrefix(k, prefix) {
			out = append(out, k)
		}
	}
	sort.Strings(out)
	return out
}
