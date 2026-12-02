package catalog

import (
	"os"
	"strings"
	"testing"
)

// 0.6.3: the Access line names zsh (the Mac's own shell) as well as bash, and the
// 0.6.2 text stays recognised as the program's own earlier version.

func TestZshAccessLineNamesBashAndZsh(t *testing.T) {
	c := mustLoad(t)
	for _, lang := range []string{"en", "da"} {
		for _, helper := range []string{"ha_ssh.ps1", ""} {
			text := c.Rules(lang, map[string]string{"folder": "/f", "ha_url": "http://ha:8123", "helper": helper, "ws": "ws.py"})
			found := false
			for _, line := range strings.Split(text, "\n") {
				if !strings.Contains(line, "~/.profile") || !strings.Contains(line, "source ~/.profile") {
					continue
				}
				if !strings.Contains(line, "bash") || !strings.Contains(line, "zsh") {
					continue
				}
				found = true
			}
			if !found {
				t.Errorf("%s (helper %q): no line with `source ~/.profile` names both bash and zsh", lang, helper)
			}
		}
	}
}

// The 0.6.2 templates are kept as testdata (copies made before the change); filled
// the way LegacyRules fills a legacy text, every variant must be among its results.
func TestZshRules062StillRecognisedAsEarlierText(t *testing.T) {
	c := mustLoad(t)
	p := map[string]string{"folder": `/h/ha-config`, "ha_url": "http://ha:8123"}
	got := map[string]bool{}
	for _, g := range c.LegacyRules(p) {
		got[g] = true
	}
	for _, lang := range []string{"en", "da"} {
		b, err := os.ReadFile("testdata/rules-0.6.2-" + lang + ".md")
		if err != nil {
			t.Fatal(err)
		}
		text := string(b)
		if !reCondition.MatchString(text) {
			t.Fatalf("%s: fixture has no conditional parts", lang)
		}
		for _, ps := range []bool{true, false} {
			q := withDefault(p, "ws", "ws.py")
			if ps {
				q = withDefault(q, "helper", "ha_ssh.ps1")
			} else {
				q = withDefault(q, "helper", "")
			}
			want := Format(conditional(text, ps), q)
			if !got[want] {
				t.Errorf("%s (ps=%v): the 0.6.2 text is not among the legacy texts", lang, ps)
			}
		}
	}
}
