package admin

import (
	"encoding/json"
	"fmt"
	dict "github.com/fastygo/market/internal/text"
	"math"
	"strconv"
	"strings"
	"unicode/utf8"
)

// Record is one row or one form submission: column name to value. Values are nil, string,
// int64, float64 or bool (the portable storage format: text, integers, money in minor units,
// booleans as 0/1, ISO-8601 UTC text dates, JSON as text).
type Record = map[string]any

// Errors maps a field name to its message.
type Errors map[string]string

func textOf(v any) (string, bool) {
	switch x := v.(type) {
	case nil:
		return "", false
	case string:
		t := strings.TrimSpace(x)
		return t, t != ""
	case bool:
		if x {
			return "1", true
		}
		return "0", true
	case int64:
		return strconv.FormatInt(x, 10), true
	case int:
		return strconv.Itoa(x), true
	case float64:
		return strconv.FormatFloat(x, 'f', -1, 64), true
	case []any:
		if len(x) == 0 {
			return "", false
		}
		return textOf(x[len(x)-1])
	case []string:
		if len(x) == 0 {
			return "", false
		}
		return textOf(x[len(x)-1])
	default:
		s := fmt.Sprint(x)
		return s, s != ""
	}
}

// ListOf reads a list of ids: a slice, a map of index to value, a JSON array text, or comma-separated text.
func ListOf(v any) []string {
	var out []string
	add := func(item any) {
		if t, ok := textOf(item); ok {
			out = append(out, t)
		}
	}
	switch x := v.(type) {
	case []any:
		for _, item := range x {
			add(item)
		}
	case []string:
		for _, item := range x {
			add(item)
		}
	case map[string]any:
		for i := 0; i < len(x); i++ {
			if item, ok := x[strconv.Itoa(i)]; ok {
				add(item)
			}
		}
	case string:
		s := strings.TrimSpace(x)
		if strings.HasPrefix(s, "[") {
			var items []any
			if json.Unmarshal([]byte(s), &items) == nil {
				for _, item := range items {
					add(item)
				}
			}
			return out
		}
		for part := range strings.SplitSeq(s, ",") {
			add(part)
		}
	}
	return out
}

// ParseMoney reads an amount like 12.50, 1,250.50 or 1 250,50 as integer cents.
func ParseMoney(text string) (int64, bool) {
	var b strings.Builder
	for _, r := range text {
		if r >= '0' && r <= '9' || r == '.' || r == ',' || r == '-' {
			b.WriteRune(r)
		}
	}
	cleaned := b.String()
	negative := strings.HasPrefix(cleaned, "-")
	cleaned = strings.TrimLeft(cleaned, "-")
	if cleaned == "" || strings.Contains(cleaned, "-") {
		return 0, false
	}
	units, frac := cleaned, ""
	if i := strings.LastIndexAny(cleaned, ".,"); i >= 0 && len(cleaned)-i-1 <= 2 {
		units, frac = cleaned[:i], cleaned[i+1:]
	}
	groups := strings.FieldsFunc(units, func(r rune) bool { return r == '.' || r == ',' })
	if strings.ContainsAny(units, ".,") {
		parts := strings.Split(strings.NewReplacer(",", ".").Replace(units), ".")
		for _, g := range parts[1:] {
			if len(g) != 3 {
				return 0, false
			}
		}
		groups = parts
	}
	digits := strings.Join(groups, "")
	if digits == "" && frac == "" {
		return 0, false
	}
	var whole int64
	if digits != "" {
		n, err := strconv.ParseInt(digits, 10, 64)
		if err != nil {
			return 0, false
		}
		whole = n
	}
	for len(frac) < 2 {
		frac += "0"
	}
	cents, err := strconv.ParseInt(frac, 10, 64)
	if err != nil || whole > (math.MaxInt64-cents)/100 {
		return 0, false
	}
	total := whole*100 + cents
	if negative {
		total = -total
	}
	return total, true
}

// FormatMoney shows cents as "12.50".
func FormatMoney(cents int64) string {
	sign := ""
	if cents < 0 {
		sign, cents = "-", -cents
	}
	return fmt.Sprintf("%s%d.%02d", sign, cents/100, cents%100)
}

func validDate(text string) bool {
	if len(text) != 10 || text[4] != '-' || text[7] != '-' {
		return false
	}
	_, e1 := strconv.ParseUint(text[:4], 10, 16)
	m, e2 := strconv.Atoi(text[5:7])
	d, e3 := strconv.Atoi(text[8:10])
	return e1 == nil && e2 == nil && e3 == nil && m >= 1 && m <= 12 && d >= 1 && d <= 31
}

// NormalizeDatetime turns "2026-12-04T10:30", "2026-12-04 10:30:15Z" into "2026-12-04T10:30:00Z".
func NormalizeDatetime(text string) (string, bool) {
	text = strings.ReplaceAll(strings.TrimSuffix(text, "Z"), " ", "T")
	date, clock, ok := strings.Cut(text, "T")
	if !ok || !validDate(date) {
		return "", false
	}
	parts := strings.Split(clock, ":")
	var h, m, s int
	var err error
	switch len(parts) {
	case 2, 3:
		if h, err = strconv.Atoi(parts[0]); err != nil {
			return "", false
		}
		if m, err = strconv.Atoi(parts[1]); err != nil {
			return "", false
		}
		if len(parts) == 3 {
			sec := parts[2]
			if len(sec) > 2 {
				sec = sec[:2]
			}
			if s, err = strconv.Atoi(sec); err != nil {
				return "", false
			}
		}
	default:
		return "", false
	}
	if h > 23 || m > 59 || s > 59 || h < 0 || m < 0 || s < 0 {
		return "", false
	}
	return fmt.Sprintf("%sT%02d:%02d:%02dZ", date, h, m, s), true
}

func isTextKind(k FieldType) bool {
	switch k {
	case Text, Email, URL, Textarea, Markdown, Color:
		return true
	}
	return false
}

// Coerce checks input against fields and returns the storage values; unknown keys are dropped.
func Coerce(fields []Field, input Record) (Record, Errors) {
	errs := Errors{}
	out := Record{}
	for _, f := range fields {
		raw := input[f.Name]
		label := strings.ToLower(f.Label)
		switch f.Kind {
		case Boolean:
			t, _ := textOf(raw)
			on := t == "1" || t == "on" || t == "true" || t == "yes"
			out[f.Name] = int64(0)
			if on {
				out[f.Name] = int64(1)
			}
		case RelationMany:
			ids := ListOf(raw)
			if f.Required && len(ids) == 0 {
				errs[f.Name] = dict.T("validation.choose_one", label)
			}
			if ids == nil {
				ids = []string{}
			}
			b, _ := json.Marshal(ids)
			out[f.Name] = string(b)
		default:
			text, ok := textOf(raw)
			if !ok && f.Kind == Slug && f.Source != "" {
				if src, has := textOf(input[f.Source]); has {
					text, ok = Slugify(src), true
				}
			}
			if !ok && f.Default != "" {
				text, ok = f.Default, true
			}
			if !ok {
				if f.Required {
					errs[f.Name] = dict.T("validation.required", label)
				}
				if isTextKind(f.Kind) {
					out[f.Name] = ""
				} else {
					out[f.Name] = nil
				}
				continue
			}
			v, msg := check(f, text)
			if msg != "" {
				errs[f.Name] = msg
				out[f.Name] = nil
				continue
			}
			out[f.Name] = v
		}
	}
	if len(errs) > 0 {
		return out, errs
	}
	return out, nil
}

func check(f Field, text string) (any, string) {
	label := strings.ToLower(f.Label)
	if f.MaxLength > 0 && utf8.RuneCountInString(text) > f.MaxLength {
		return nil, dict.T("validation.max_length", label, f.MaxLength)
	}
	bounds := func(n float64) string {
		if f.Min != nil && n < *f.Min {
			return dict.T("validation.min", label, strconv.FormatFloat(*f.Min, 'f', -1, 64))
		}
		if f.Max != nil && n > *f.Max {
			return dict.T("validation.max", label, strconv.FormatFloat(*f.Max, 'f', -1, 64))
		}
		return ""
	}
	switch f.Kind {
	case Email:
		local, domain, ok := strings.Cut(text, "@")
		if !ok || local == "" || !strings.Contains(domain, ".") || strings.Contains(text, " ") {
			return nil, dict.T("validation.email", label)
		}
		return strings.ToLower(text), ""
	case URL:
		if !(strings.HasPrefix(text, "https://") || strings.HasPrefix(text, "http://") || strings.HasPrefix(text, "/")) || strings.HasPrefix(text, "//") {
			return nil, dict.T("validation.url", label)
		}
		return text, ""
	case Image, File:
		if !(strings.HasPrefix(text, "/media/") || strings.HasPrefix(text, "https://") || strings.HasPrefix(text, "http://")) {
			return nil, dict.T("validation.media", label)
		}
		return text, ""
	case Number:
		n, err := strconv.ParseFloat(text, 64)
		if err != nil || math.IsNaN(n) || math.IsInf(n, 0) {
			return nil, dict.T("validation.number", label)
		}
		if msg := bounds(n); msg != "" {
			return nil, msg
		}
		if n == math.Trunc(n) && math.Abs(n) < 9e15 {
			return int64(n), ""
		}
		return n, ""
	case Money:
		cents, ok := ParseMoney(text)
		if !ok {
			return nil, dict.T("validation.money", label)
		}
		if msg := bounds(float64(cents) / 100); msg != "" {
			return nil, msg
		}
		return cents, ""
	case Select:
		if len(f.Options) > 0 {
			found := false
			for _, o := range f.Options {
				if o.Value == text {
					found = true
					break
				}
			}
			if !found {
				return nil, dict.T("validation.choice", label)
			}
		}
		return text, ""
	case Date:
		d := text
		if len(d) > 10 {
			d = d[:10]
		}
		if !validDate(d) {
			return nil, dict.T("validation.date", label)
		}
		return d, ""
	case Datetime:
		v, ok := NormalizeDatetime(text)
		if !ok {
			return nil, dict.T("validation.datetime", label)
		}
		return v, ""
	case Slug:
		s := strings.ToLower(text)
		if !IsSlug(s) {
			return nil, dict.T("validation.slug", label)
		}
		return s, ""
	case JSON:
		if !json.Valid([]byte(text)) {
			return nil, dict.T("validation.json", label)
		}
		return text, ""
	case Color:
		ok := len(text) == 7 && text[0] == '#'
		for _, c := range strings.ToLower(text[min(1, len(text)):]) {
			if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f') {
				ok = false
			}
		}
		if !ok {
			return nil, dict.T("validation.color", label)
		}
		return strings.ToLower(text), ""
	}
	return text, ""
}

// ToInt reads an integer value (int64, float64, numeric text).
func ToInt(v any) (int64, bool) {
	switch x := v.(type) {
	case int64:
		return x, true
	case int:
		return int64(x), true
	case float64:
		return int64(x), true
	case bool:
		if x {
			return 1, true
		}
		return 0, true
	case string:
		n, err := strconv.ParseInt(strings.TrimSpace(x), 10, 64)
		return n, err == nil
	case []byte:
		n, err := strconv.ParseInt(string(x), 10, 64)
		return n, err == nil
	}
	return 0, false
}

// Display is the text of a stored value.
func Display(v any) string {
	switch x := v.(type) {
	case nil:
		return ""
	case string:
		return x
	case []byte:
		return string(x)
	case float64:
		return strconv.FormatFloat(x, 'f', -1, 64)
	case int64:
		return strconv.FormatInt(x, 10)
	}
	return fmt.Sprint(v)
}

// FormValue is what an input shows for a stored value.
func FormValue(f Field, stored any) any {
	switch f.Kind {
	case Money:
		if cents, ok := ToInt(stored); ok && stored != nil {
			return FormatMoney(cents)
		}
		return ""
	case Boolean:
		n, _ := ToInt(stored)
		return n == 1
	case RelationMany:
		ids := ListOf(stored)
		if ids == nil {
			ids = []string{}
		}
		return ids
	case Datetime:
		s := strings.TrimSuffix(Display(stored), "Z")
		if len(s) > 16 {
			s = s[:16]
		}
		return s
	}
	if stored == nil {
		return f.Default
	}
	return Display(stored)
}
