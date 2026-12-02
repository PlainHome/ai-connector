package catalog

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// The floor is 2026.10 (was 2026.2): every language must say so in the too-old text.

func TestVersionTooOldTextNamesNewFloorInEveryLanguage(t *testing.T) {
	dirs, err := os.ReadDir("locales")
	if err != nil {
		t.Fatal(err)
	}
	old := regexp.MustCompile(`2026\.2([^0-9]|$)`)
	n := 0
	for _, d := range dirs {
		if !d.IsDir() {
			continue
		}
		b, err := os.ReadFile(filepath.Join("locales", d.Name(), "engine.json"))
		if err != nil {
			continue
		}
		n++
		var m map[string]string
		if err := json.Unmarshal(b, &m); err != nil {
			t.Errorf("%s: %v", d.Name(), err)
			continue
		}
		s, ok := m["problem.version_too_old"]
		if !ok {
			t.Errorf("%s: problem.version_too_old missing", d.Name())
			continue
		}
		if !strings.Contains(s, "2026.10") {
			t.Errorf("%s: text does not name 2026.10: %q", d.Name(), s)
		}
		if old.MatchString(s) {
			t.Errorf("%s: text still names the old floor 2026.2: %q", d.Name(), s)
		}
	}
	if n < 14 {
		t.Errorf("found only %d language folders with engine.json, want at least 14", n)
	}
}
