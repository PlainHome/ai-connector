package engine

import (
	"strings"
	"testing"
)

// The language goes into the log and the report: only a code the catalogue lists may get there.
func TestSetLangOnlyTakesAKnownLanguageCode(t *testing.T) {
	r := newRig(t)
	for _, bad := range []string{"x\nsome: line", "xx", "en-US", "EN", "", "da ", "../da", "‮de"} {
		if _, err := r.e.SetLang(bad); err == nil && strings.TrimSpace(bad) != "da" {
			t.Errorf("%q was accepted", bad)
		}
	}
	if got := r.e.store.Get().Lang; got == "x\nsome: line" || strings.ContainsAny(got, "\n\r") {
		t.Errorf("stored %q", got)
	}
	if _, err := r.e.SetLang("da"); err != nil {
		t.Fatal(err)
	}
	if r.e.store.Get().Lang != "da" {
		t.Error("da was not stored")
	}
}
