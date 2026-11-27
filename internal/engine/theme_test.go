package engine

import (
	"testing"
)

func TestThemeStoredAndServed(t *testing.T) {
	r := newRig(t)
	if got := r.e.State().Theme; got != "system" {
		t.Fatalf("default theme %q", got)
	}
	for _, th := range []string{"dark", "light", "system"} {
		s, err := r.e.SetTheme(th)
		if err != nil || s.Theme != th || r.e.State().Theme != th {
			t.Fatalf("%s: %v %q", th, err, s.Theme)
		}
	}
}

func TestThemeRefusesOtherValues(t *testing.T) {
	r := newRig(t)
	for _, th := range []string{"", "Dark", "blue", "dark ", "../x"} {
		if _, err := r.e.SetTheme(th); err == nil {
			t.Errorf("%q accepted", th)
		}
	}
	if r.e.State().Theme != "system" {
		t.Error("theme changed by a refused value")
	}
}
