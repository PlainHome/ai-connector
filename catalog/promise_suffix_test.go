package catalog

import (
	"regexp"
	"strings"
	"testing"
)

// The privacy promise must list the names the program writes when a computer
// has more than one Home Assistant (design 5.18, beta.2 task 3). A suffixed form
// is shown either in the file's paths or in its English text; the exact placeholder
// is the implementer's choice ("-cabin", "-<name>", "-2" all match).

func promiseFileText(t *testing.T, id string) string {
	t.Helper()
	p := mustPromise(t)
	c := mustLoad(t)
	for _, f := range p.Files {
		if f.ID != id {
			continue
		}
		var parts []string
		for _, ps := range f.Paths {
			parts = append(parts, ps...)
		}
		txt := c.Texts("en")
		parts = append(parts, txt["ui.promise.file."+id+".name"], txt["ui.promise.file."+id+".what"])
		return strings.Join(parts, "\n")
	}
	t.Fatalf("no promise file %s", id)
	return ""
}

func TestPromiseSuffix_ListsSuffixedNames(t *testing.T) {
	for _, c := range []struct{ id, re string }{
		{"ssh_key", `\bha-(<|cabin|2)`},
		{"workdir", `ha-config-(<|cabin|2)`},
		{"profile", `ha_ssh_(<|cabin|2)`},
	} {
		if !regexp.MustCompile(c.re).MatchString(promiseFileText(t, c.id)) {
			t.Errorf("promise file %s does not list the suffixed form (/%s/)", c.id, c.re)
		}
	}
}
