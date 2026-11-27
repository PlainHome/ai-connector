package catalog

import (
	"os"
	"reflect"
	"sort"
	"strings"
	"testing"
	"testing/fstest"
)

func mustLoad(t *testing.T) *Catalog {
	t.Helper()
	c, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	return c
}

var stepOrder = []string{"welcome", "install", "find", "signin", "check", "backup", "assistants", "access", "connect", "backups", "done"}

func TestStepsOrder(t *testing.T) {
	var got []string
	for _, s := range mustLoad(t).Steps() {
		got = append(got, s.ID)
	}
	if !reflect.DeepEqual(got, stepOrder) {
		t.Fatalf("steps = %v", got)
	}
}

func TestCatalogKeysExist(t *testing.T) {
	c := mustLoad(t)
	en := c.Texts("en")
	for _, s := range c.Steps() {
		if en[s.Title] == "" {
			t.Errorf("step %s: title key %q missing in English", s.ID, s.Title)
		}
	}
	for _, k := range []string{"welcome.intro", "welcome.does.heading", "welcome.changes.heading", "welcome.never.heading", "welcome.early_build"} {
		if en[k] == "" {
			t.Errorf("missing %s", k)
		}
	}
}

// Every language has exactly the keys English has, except that a counted text has
// the plural forms the language needs (Polish: one, few, many, other).
func TestLocalesHaveSameKeys(t *testing.T) {
	c := mustLoad(t)
	en := c.Texts("en")
	if len(c.Keys("en")) == 0 {
		t.Fatal("English has no keys")
	}
	for _, l := range c.Languages() {
		var want []string
		for k := range Expected(l.Code, en) {
			want = append(want, k)
		}
		sort.Strings(want)
		if got := c.Keys(l.Code); !reflect.DeepEqual(got, want) {
			t.Errorf("language %s: key set differs from what English and the language's plural forms need", l.Code)
		}
	}
}

func TestWelcomeTextsAreCalm(t *testing.T) {
	for k, v := range mustLoad(t).Texts("en") {
		if !strings.HasPrefix(k, "welcome.") {
			continue
		}
		if strings.Contains(v, "!") {
			t.Errorf("%s has an exclamation mark", k)
		}
	}
}

func testFS(extra map[string]string) fstest.MapFS {
	m := fstest.MapFS{
		"languages.json":       {Data: []byte(`[{"code":"en","name":"English"},{"code":"da","name":"Dansk"}]`)},
		"steps.json":           {Data: []byte(`[{"id":"welcome","title":"step.welcome.title"}]`)},
		"assistants.json":      {Data: []byte(`[]`)},
		"locales/en/a.json":    {Data: []byte(`{"a":"A","b":"B {x}"}`)},
		"locales/da/a.json":    {Data: []byte(`{"a":"Aa"}`)},
		"locales/da/meta.json": {Data: []byte(`{"reviewed":false,"hashes":{"a":"` + SourceHash("A") + `"}}`)},
	}
	for k, v := range extra {
		m[k] = &fstest.MapFile{Data: []byte(v)}
	}
	return m
}

func TestFallbackToEnglish(t *testing.T) {
	c, err := loadFS(testFS(nil))
	if err != nil {
		t.Fatal(err)
	}
	da := c.Texts("da")
	if da["a"] != "Aa" || da["b"] != "B {x}" {
		t.Fatalf("da = %v", da)
	}
	if c.Texts("xx")["a"] != "A" {
		t.Fatal("unknown language should be English")
	}
	da["a"] = "mutated"
	if c.Texts("da")["a"] != "Aa" {
		t.Fatal("Texts must return a copy")
	}
}

func TestMergesFilesAndRejectsDuplicates(t *testing.T) {
	c, err := loadFS(testFS(map[string]string{"locales/en/b.json": `{"c":"C"}`}))
	if err != nil {
		t.Fatal(err)
	}
	if c.Texts("en")["c"] != "C" {
		t.Fatal("second file not merged")
	}
	_, err = loadFS(testFS(map[string]string{"locales/en/b.json": `{"a":"again"}`}))
	if err == nil || !strings.Contains(err.Error(), `"a"`) {
		t.Fatalf("want duplicate-key error, got %v", err)
	}
}

func TestMissingOptionalFiles(t *testing.T) {
	fs := testFS(nil)
	delete(fs, "locales/da/a.json")
	if _, err := loadFS(fs); err != nil {
		t.Fatal(err)
	}
}

func TestFormat(t *testing.T) {
	cases := []struct {
		in     string
		params map[string]string
		want   string
	}{
		{"Hello {name}", map[string]string{"name": "Anne"}, "Hello Anne"},
		{"{a}{b}", map[string]string{"a": "1", "b": "2"}, "12"},
		{"Unknown {nope} stays", map[string]string{"name": "x"}, "Unknown {nope} stays"},
		{"{x} twice {x}", map[string]string{"x": "y"}, "y twice y"},
		{"no params {x}", nil, "no params {x}"},
		{"braces { not } one", nil, "braces { not } one"},
	}
	for _, c := range cases {
		if got := Format(c.in, c.params); got != c.want {
			t.Errorf("Format(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}

func TestDuplicateKeyInsideOneFile(t *testing.T) {
	_, err := loadFS(testFS(map[string]string{"locales/en/a.json": `{"a":"1","a":"2"}`}))
	if err == nil || !strings.Contains(err.Error(), `"a"`) || !strings.Contains(err.Error(), "locales/en/a.json") {
		t.Fatalf("want error naming file and key, got %v", err)
	}
}

func TestRejectsNonFlatStringFiles(t *testing.T) {
	for _, body := range []string{`{"a":1}`, `{"a":{"b":"c"}}`, `["a"]`, `{"a":"x"} trailing`, `{"a":"x"`} {
		if _, err := loadFS(testFS(map[string]string{"locales/en/a.json": body})); err == nil {
			t.Errorf("accepted %s", body)
		}
	}
}

func TestEveryLocaleDirIsDeclared(t *testing.T) {
	c := mustLoad(t)
	declared := map[string]bool{}
	for _, l := range c.Languages() {
		declared[l.Code] = true
	}
	ents, err := os.ReadDir("locales")
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range ents {
		if e.IsDir() && !declared[e.Name()] {
			t.Errorf("locales/%s is not declared in languages.json", e.Name())
		}
	}
}

func TestWelcomeTextsPromiseNoMore(t *testing.T) {
	en := mustLoad(t).Texts("en")
	if strings.Contains(en["welcome.changes.2"], "limited to the devices") {
		t.Error("changes.2 overpromises")
	}
	if en["welcome.changes.token_scope"] == "" {
		t.Error("token scope statement missing")
	}
}
