package catalog

import (
	"os"
	"regexp"
	"strings"
	"testing"
	"testing/fstest"
)

func groupCounts(list []Idea) map[string]int {
	m := map[string]int{}
	for _, i := range list {
		m[i.Group]++
	}
	return m
}

// The page's content, as the brief asks for it: get to know your home (3), a
// dashboard the whole family can use (3), everyday automations (4), car and
// charging (2), and things from where you live (3, Danish or neutral).
func TestIdeasPerLanguage(t *testing.T) {
	c := mustLoad(t)
	for _, lang := range []string{"en", "da", "de", "pl", "xx"} {
		got := groupCounts(c.Ideas(lang))
		want := map[string]int{"know": 3, "dashboard": 3, "automations": 4, "car": 2, "local": 3}
		for g, n := range want {
			if got[g] != n {
				t.Errorf("%s: group %s has %d ideas, want %d", lang, g, got[g], n)
			}
		}
	}
	has := func(lang, id string) bool {
		for _, i := range c.Ideas(lang) {
			if i.ID == id {
				return true
			}
		}
		return false
	}
	if !has("da", "local_da_aula") || !has("da", "local_da_garbage") || !has("da", "local_da_bus") || has("da", "local_garbage") {
		t.Error("Danish gets Aula, the garbage pick-up and the bus stop, and none of the neutral local ideas")
	}
	if has("en", "local_da_aula") || !has("en", "local_garbage") || !has("de", "local_transport") || !has("pl", "local_calendar") {
		t.Error("other languages get the neutral local ideas: garbage pick-up, public transport, the family calendar")
	}
}

// Every idea has its two sentences in every language, and no sentence promises
// anything, names a brand as supported or says "token".
func TestIdeaTextsInEveryLanguage(t *testing.T) {
	c := mustLoad(t)
	en := c.Texts("en")
	all := map[string]Idea{}
	for _, l := range c.Languages() {
		for _, i := range c.Ideas(l.Code) {
			all[i.ID] = i
		}
	}
	for _, i := range c.ideas {
		for _, l := range c.Languages() {
			for _, k := range []string{i.TextKey, i.NeedsKey} {
				if c.texts[l.Code][k] == "" {
					t.Errorf("idea %s: %s is missing in %s", i.ID, k, l.Code)
				}
			}
		}
		for _, k := range []string{i.TextKey, i.NeedsKey} {
			if strings.Contains(strings.ToLower(en[k]), "token") || strings.Contains(en[k], "!") {
				t.Errorf("idea %s: %s says token or has an exclamation mark", i.ID, k)
			}
			if strings.Contains(strings.ToLower(en[k]), "guarantee") || strings.Contains(strings.ToLower(en[k]), "promise") {
				t.Errorf("idea %s: %s sounds like a promise", i.ID, k)
			}
		}
		if _, ok := all[i.ID]; !ok {
			t.Errorf("idea %s is shown in no language", i.ID)
		}
	}
	// the only brand names are the ones the owner gave, and only as examples
	for _, i := range c.ideas {
		txt := en[i.TextKey]
		for _, brand := range []string{"Tesla", "Ford", "Volkswagen", "Zappi", "Easee"} {
			if strings.Contains(txt, brand) && !(brand == "Ford" && strings.Contains(txt, "for example a Ford Explorer")) {
				t.Errorf("idea %s names %s outside an example", i.ID, brand)
			}
		}
	}
}

func TestIdeasLoaderRejectsBrokenData(t *testing.T) {
	good := `[{"id":"a","group":"know","text_key":"ui.guide.idea.a","needs_key":"ui.guide.need.a","needs_full":false}]`
	base := func(ideas string) fstest.MapFS {
		return fstest.MapFS{
			"languages.json":     {Data: []byte(`[{"code":"en","name":"English"}]`)},
			"steps.json":         {Data: []byte(`[]`)},
			"assistants.json":    {Data: []byte(`[]`)},
			"locales/en/ui.json": {Data: []byte(`{"ui.guide.idea.a":"x","ui.guide.need.a":"y"}`)},
			"ideas.json":         {Data: []byte(ideas)},
		}
	}
	if _, err := loadFS(base(good)); err != nil {
		t.Fatalf("good data: %v", err)
	}
	for name, bad := range map[string]string{
		"unknown group": strings.Replace(good, `"know"`, `"fun"`, 1),
		"missing text":  strings.Replace(good, `idea.a"`, `idea.zzz"`, 1),
		"wrong prefix":  strings.Replace(good, `"ui.guide.need.a"`, `"ui.other.a"`, 1),
		"unknown lang":  strings.Replace(good, `"needs_full":false`, `"needs_full":false,"langs":["qq"]`, 1),
		"duplicate id":  `[` + strings.Trim(good, "[]") + `,` + strings.Trim(good, "[]") + `]`,
		"empty id":      strings.Replace(good, `"id":"a"`, `"id":""`, 1),
	} {
		if _, err := loadFS(base(bad)); err == nil {
			t.Errorf("%s: the loader accepted it", name)
		}
	}
}

// The wizard has its own copy of the group list (types.ts); they must agree.
func TestIdeaGroupsMatchTheWizard(t *testing.T) {
	b, err := os.ReadFile("../wizard/src/api/types.ts")
	if err != nil {
		t.Fatal(err)
	}
	m := regexp.MustCompile(`IDEA_GROUPS = \[([^\]]*)\]`).FindSubmatch(b)
	if m == nil {
		t.Fatal("types.ts has no IDEA_GROUPS")
	}
	got := strings.ReplaceAll(strings.ReplaceAll(string(m[1]), "'", ""), " ", "")
	if got != strings.Join(IdeaGroups, ",") {
		t.Errorf("types.ts has %s, ideas.go has %v", got, IdeaGroups)
	}
	// every group has a heading text in English
	en := mustLoad(t).Texts("en")
	for _, g := range IdeaGroups {
		if en["ui.guide.group."+g] == "" {
			t.Errorf("no heading for group %s", g)
		}
	}
}
