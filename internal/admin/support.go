package admin

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/fastygo/market/internal/uploads"
)

// Shared panel helpers: the media folder (served by internal/uploads), the money format and the
// form views. The headless binary does not link the admin package at all.

// MediaDir is $APP_DATA_DIR/media (internal/uploads serves it in every build).
func MediaDir(dataDir string) string { return uploads.Dir(dataDir) }

func validMediaName(file string) bool { return uploads.ValidName(file) }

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
