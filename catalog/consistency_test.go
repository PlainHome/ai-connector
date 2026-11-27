package catalog

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// The data file holds ids, hosts, paths and facts. A sentence belongs in the
// locale files, keyed by the data item's id; a sentence in the data would be
// English that no translation could replace.
func TestPromiseDataHoldsNoSentences(t *testing.T) {
	raw, err := os.ReadFile("promise.json")
	if err != nil {
		t.Fatal(err)
	}
	var doc any
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	banned := map[string]bool{"what": true, "result": true, "who": true, "when": true, "text": true, "name": true, "title": true, "desc": true, "description": true, "label": true}
	var walk func(path string, v any)
	walk = func(path string, v any) {
		switch x := v.(type) {
		case map[string]any:
			for k, vv := range x {
				if banned[k] {
					t.Errorf("%s/%s: a field for user-facing text; those live in the locale files", path, k)
				}
				walk(path+"/"+k, vv)
			}
		case []any:
			for i, vv := range x {
				walk(path+"["+string(rune('0'+i%10))+"]", vv)
			}
		case string:
			// "code/*/note" is a note for developers, never shown to a person.
			if strings.HasPrefix(path, "/code/") && strings.HasSuffix(path, "/note") {
				return
			}
			if len(strings.Fields(x)) > 3 {
				t.Errorf("%s: %q looks like a sentence; user-facing text lives in the locale files", path, x)
			}
		}
	}
	walk("", doc)
}

// Every web view item of the data has its two sentences in every language.
func TestWebViewItemTextsAreLocaleKeys(t *testing.T) {
	c := mustLoad(t)
	p := c.Promise()
	n := 0
	for _, sys := range PromiseSystems {
		for _, it := range p.WebView[sys].Items {
			n++
			for _, part := range []string{"what", "result"} {
				k := WebViewItemKey(it.ID, part)
				for _, l := range c.Languages() {
					if strings.TrimSpace(c.texts[l.Code][k]) == "" {
						t.Errorf("%s has no text %s", l.Code, k)
					}
				}
			}
		}
	}
	if n < 6 {
		t.Errorf("only %d web view items", n)
	}
}

// Buttons that sit on one page and are found by their text must not contain one
// another: "It worked" is inside "It worked, thanks" and a lookup by text would
// find two. For each pair, neither text is a prefix of, or inside, the other.
func TestButtonsAreToldApartByTheirText(t *testing.T) {
	pairs := [][2]string{
		{"ui.try.worked", "ui.try.failed"},
		{"ui.done.undo_button", "ui.common.cancel"},
		{"ui.done.undo_yes", "ui.common.cancel"},
		{"welcome.start", "ui.guide.prompts_title"},
		{"welcome.start", "ui.guide.done_button"},
		{"ui.common.next", "ui.common.back"},
		{"ui.done.finish", "ui.done.undo_button"},
		{"ui.backups.skip", "ui.backups.turn_on"},
		{"ui.connect.apply", "ui.connect.earlier_button"},
		{"ui.common.cancel", "ui.connect.earlier_button"},
		{"ui.common.cancel", "ui.connect.takeback_button"},
		{"ui.common.retry", "ui.connect.try_again"},
		{"ui.common.retry", "ui.try.again"},
		{"ui.common.retry", "ui.signin.retry"},
	}
	norm := func(s string) string {
		s = strings.ToLower(strings.TrimSpace(s))
		return strings.Trim(s, " .…")
	}
	c := mustLoad(t)
	for _, l := range c.Languages() {
		tx := c.texts[l.Code]
		for _, p := range pairs {
			a, b := norm(tx[p[0]]), norm(tx[p[1]])
			if a == "" || b == "" {
				t.Errorf("%s: %s or %s is missing", l.Code, p[0], p[1])
				continue
			}
			if strings.Contains(a, b) || strings.Contains(b, a) {
				t.Errorf("%s: %s (%q) and %s (%q) contain one another", l.Code, p[0], tx[p[0]], p[1], tx[p[1]])
			}
		}
	}
}

// Product names stay as their makers write them, in every language.
func TestProductNamesStayAsTheirMakersWriteThem(t *testing.T) {
	names := []string{"PlainHome AI Connector", "Home Assistant Cloud", "Home Assistant", "ChatGPT", "Codex", "Claude", "Antigravity", "Raspberry Pi Imager", "OneDrive", "Google Drive"}
	c := mustLoad(t)
	en := c.texts["en"]
	for _, l := range c.Languages() {
		if l.Code == "en" {
			continue
		}
		exp := Expected(l.Code, en)
		for k, text := range c.texts[l.Code] {
			src, ok := exp[k]
			if !ok {
				continue
			}
			for _, n := range names {
				if strings.Contains(en[src], n) && !strings.Contains(text, n) {
					t.Errorf("%s: %s should hold the name %q unchanged", l.Code, k, n)
				}
			}
		}
	}
}

// Only Danish gets the Danish local ideas (Aula, the bus stop, the garbage pick-up
// of a Danish municipality); every other language gets the neutral set.
func TestLocalIdeasAreDanishOnlyForDanish(t *testing.T) {
	c := mustLoad(t)
	neutral := []string{"local_garbage", "local_transport", "local_calendar"}
	danish := []string{"local_da_aula", "local_da_garbage", "local_da_bus"}
	for _, l := range c.Languages() {
		got := map[string]bool{}
		for _, i := range c.Ideas(l.Code) {
			got[i.ID] = true
		}
		for _, id := range danish {
			if got[id] != (l.Code == "da") {
				t.Errorf("%s: idea %s shown=%v", l.Code, id, got[id])
			}
		}
		for _, id := range neutral {
			if got[id] != (l.Code != "da") {
				t.Errorf("%s: idea %s shown=%v", l.Code, id, got[id])
			}
		}
		// The neutral ideas are translated, and do not name Danish services.
		if l.Code != "da" {
			for _, id := range neutral {
				for _, i := range c.ideas {
					if i.ID != id {
						continue
					}
					for _, k := range []string{i.TextKey, i.NeedsKey} {
						txt := c.texts[l.Code][k]
						if strings.Contains(txt, "Aula") || strings.Contains(txt, "Rejseplanen") {
							t.Errorf("%s: %s names a Danish service", l.Code, k)
						}
					}
				}
			}
		}
	}
}

// What the note in an assistant's own instructions file holds, said one way
// everywhere: the note is two lines (catalog/rules/*/GLOBAL.md), so every text
// that counts them says "two".
func TestTheNoteInTheInstructionsFileIsTwoLines(t *testing.T) {
	files, _ := filepath.Glob("rules/*/GLOBAL.md")
	if len(files) == 0 {
		t.Fatal("no GLOBAL.md found")
	}
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		if n := strings.Count(strings.TrimRight(string(b), "\n"), "\n") + 1; n != 2 {
			t.Errorf("%s has %d lines; the texts say two", f, n)
		}
	}
	en := mustLoad(t).texts["en"]
	for k, v := range en {
		if (strings.HasPrefix(k, "change.instructions.") || strings.Contains(k, "instructions")) && strings.Contains(v, "four lines") {
			t.Errorf("%s says four lines", k)
		}
	}
	for _, k := range []string{"ui.connect.notes_intro", "change.instructions.create.done", "change.instructions.add.done", "ui.access.full.stop", "ui.done.undo_does"} {
		if !strings.Contains(en[k], "two lines") {
			t.Errorf("%s does not say two lines", k)
		}
	}
}

// Rule 6 of TRANSLATING.md: the texts speak of "the program", never "we", "us" or "our";
// what the authors measured is written impersonally ("as far as could be measured").
func TestEnglishHasNoWe(t *testing.T) {
	re := regexp.MustCompile(`(?i)\b(we|us|our|ours|we'd|we're|we've)\b`)
	for k, v := range mustLoad(t).texts["en"] {
		if re.MatchString(v) {
			t.Errorf("%s speaks as \"we\": %q", k, v)
		}
	}
}

// Rule 19: every .plan text is the future. A present-tense verb of doing is the sign of one that is not.
func TestEnglishPlansAreFuture(t *testing.T) {
	re := regexp.MustCompile(`\b(is|are) (saved|kept|made|added|touched|copied|left|noted|restarted|started|removed)\b|\b(app|It) gets\b|\bleaves this folder\b|\bfolder gets\b`)
	for k, v := range mustLoad(t).texts["en"] {
		if strings.Contains(k, ".plan") && re.MatchString(v) {
			t.Errorf("%s is not in the future tense: %q", k, v)
		}
	}
}

// One word for one idea: the English says "user folder", never "home folder", and
// "an address that only works inside a home network (a so-called private address)", never "home address" (that reads as a postal address).
func TestEnglishTermsAreOneWord(t *testing.T) {
	for k, v := range mustLoad(t).texts["en"] {
		low := strings.ToLower(v)
		for _, bad := range []string{"home folder", "home address", "home directory"} {
			if strings.Contains(low, bad) {
				t.Errorf("%s says %q", k, bad)
			}
		}
	}
}

// A singular form must be true for every count the language's "one" covers (0 in
// French and Portuguese, 21 and 31 in Ukrainian): it must carry the count.
func TestEveryOneFormCarriesItsCount(t *testing.T) {
	for k, v := range mustLoad(t).texts["en"] {
		if strings.HasSuffix(k, ".one") || strings.HasSuffix(k, ".one.window") {
			if len(Placeholders(v)) == 0 {
				t.Errorf("%s has no {count}-style placeholder: it would be untrue for a count like 21 or 0", k)
			}
		}
	}
}
