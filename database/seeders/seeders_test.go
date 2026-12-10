package seeders

import (
	"strings"
	"testing"
)

func TestRandomPassword(t *testing.T) {
	a, err := RandomPassword(24)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := RandomPassword(24)
	if len(a) != 24 || a == b {
		t.Errorf("RandomPassword gave %q and %q", a, b)
	}
	for _, c := range a {
		if !strings.ContainsRune(alphabet, c) {
			t.Errorf("%q is outside the alphabet", c)
		}
	}
	if strings.ContainsAny(alphabet, "0O1lI") {
		t.Error("the alphabet has ambiguous characters")
	}
}
