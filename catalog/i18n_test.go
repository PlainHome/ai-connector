package catalog

import (
	"encoding/json"
	"io/fs"
	"reflect"
	"sort"
	"strings"
	"testing"
	"testing/fstest"
)

// Known counts for every language of the program (CLDR). The wizard's table
// test (wizard/src/i18n.test.ts) checks Intl.PluralRules against the same rows.
var pluralCases = []struct {
	lang string
	n    int
	want string
}{
	{"en", 1, "one"}, {"en", 2, "other"}, {"en", 0, "other"},
	{"da", 1, "one"}, {"da", 2, "other"},
	{"de", 1, "one"}, {"de", 2, "other"}, {"de", 0, "other"},
	{"nl", 1, "one"}, {"nl", 2, "other"},
	{"sv", 1, "one"}, {"sv", 5, "other"},
	{"nb", 1, "one"}, {"nb", 5, "other"},
	{"el", 1, "one"}, {"el", 2, "other"},
	{"it", 1, "one"}, {"it", 2, "other"},
	{"es", 1, "one"}, {"es", 2, "other"},
	{"fr", 0, "one"}, {"fr", 1, "one"}, {"fr", 2, "other"},
	{"pt", 0, "one"}, {"pt", 1, "one"}, {"pt", 2, "other"},
	{"pl", 1, "one"}, {"pl", 2, "few"}, {"pl", 5, "many"}, {"pl", 12, "many"}, {"pl", 22, "few"}, {"pl", 25, "many"}, {"pl", 0, "many"}, {"pl", 112, "many"},
	{"uk", 1, "one"}, {"uk", 2, "few"}, {"uk", 5, "many"}, {"uk", 11, "many"}, {"uk", 21, "one"}, {"uk", 22, "few"}, {"uk", 25, "many"},
	{"zh", 1, "other"}, {"zh", 2, "other"}, {"zh", 0, "other"},
	{"pl-PL", 2, "few"}, // a regional code uses the language's rules
}

func TestPluralCategory(t *testing.T) {
	for _, c := range pluralCases {
		if got := PluralCategory(c.lang, c.n); got != c.want {
			t.Errorf("PluralCategory(%s, %d) = %s, want %s", c.lang, c.n, got, c.want)
		}
	}
}

func TestPluralFormsPerLanguage(t *testing.T) {
	want := map[string][]string{
		"en": {"one", "other"}, "da": {"one", "other"}, "de": {"one", "other"}, "nl": {"one", "other"},
		"fr": {"one", "other"}, "es": {"one", "other"}, "it": {"one", "other"}, "pt": {"one", "other"},
		"pl": {"one", "few", "many", "other"}, "uk": {"one", "few", "many", "other"},
		"sv": {"one", "other"}, "nb": {"one", "other"}, "el": {"one", "other"}, "zh": {"other"},
	}
	for lang, w := range want {
		if got := PluralForms(lang); !reflect.DeepEqual(got, w) {
			t.Errorf("PluralForms(%s) = %v, want %v", lang, got, w)
		}
	}
	// Every category a language can return for a count that is shown is a form the language provides.
	for lang, forms := range want {
		have := map[string]bool{}
		for _, f := range forms {
			have[f] = true
		}
		for n := 0; n <= 1000; n++ {
			if cat := PluralCategory(lang, n); !have[cat] {
				t.Errorf("%s: count %d is %q, which the language's forms %v do not include", lang, n, cat, forms)
				break
			}
		}
	}
}

func TestFormatSizeFollowsTheLanguage(t *testing.T) {
	cases := []struct {
		n    int64
		lang string
		want string
	}{
		{994_500_000, "en", "994.5 MB"},
		{994_500_000, "da", "994,5 MB"},
		{994_500_000, "de", "994,5 MB"},
		{994_500_000, "pl", "994,5 MB"},
		{994_500_000, "zh", "994.5 MB"},
		{994_500_000, "zh-Hans", "994.5 MB"},
		{994_500_000, "fr", "994,5\u202fMo"},
		{994_500_000, "uk", "994,5 МБ"},
		{123_400_000, "xx", "123.4 MB"},
		{999, "de", "999 Byte"},
		{999, "en", "999 byte"},
		{999, "da", "999 B"},
		{999, "fr", "999\u202fo"},
		{1, "pt", "1 bytes"}, // as Intl writes it
		{999, "pt", "999 bytes"},
		{1_500, "pl", "1,5 kB"},
		{1_500, "fr", "1,5\u202fko"},
	}
	for _, c := range cases {
		if got := FormatSize(c.n, c.lang); got != c.want {
			t.Errorf("FormatSize(%d, %s) = %q, want %q", c.n, c.lang, got, c.want)
		}
	}
}

func i18nFS(en, xx, meta string) fstest.MapFS {
	m := testFS(nil)
	m["languages.json"] = &fstest.MapFile{Data: []byte(`[{"code":"en","name":"English"},{"code":"xx","name":"Xish","english_name":"Xish"}]`)}
	delete(m, "locales/da/a.json")
	m["locales/en/a.json"] = &fstest.MapFile{Data: []byte(en)}
	m["locales/xx/a.json"] = &fstest.MapFile{Data: []byte(xx)}
	if meta != "" {
		m["locales/xx/meta.json"] = &fstest.MapFile{Data: []byte(meta)}
	}
	return m
}

// A sentence whose English changed after it was translated is shown in English, not wrongly.
func TestChangedEnglishIsServedInEnglish(t *testing.T) {
	meta := LangMeta{Reviewed: true, Hashes: map[string]string{"a": SourceHash("A"), "b": SourceHash("old B")}}
	b, _ := json.Marshal(meta)
	c, err := loadFS(i18nFS(`{"a":"A","b":"new B","c":"C"}`, `{"a":"Ax","b":"Bx"}`, string(b)))
	if err != nil {
		t.Fatal(err)
	}
	got := c.Texts("xx")
	if got["a"] != "Ax" {
		t.Errorf("an unchanged sentence must be served translated, got %q", got["a"])
	}
	if got["b"] != "new B" {
		t.Errorf("a sentence whose English changed must be served in English, got %q", got["b"])
	}
	if got["c"] != "C" {
		t.Errorf("a missing sentence must be served in English, got %q", got["c"])
	}
	if !c.Languages()[1].Reviewed {
		t.Error("the reviewed mark comes from the meta file")
	}
	reps, err := Status(i18nFS(`{"a":"A","b":"new B","c":"C"}`, `{"a":"Ax","b":"Bx"}`, string(b)))
	if err != nil {
		t.Fatal(err)
	}
	r := reps[0]
	if !reflect.DeepEqual(r.OutOfDate, []string{"b"}) || !reflect.DeepEqual(r.Missing, []string{"c"}) || r.Problems() != 0 {
		t.Errorf("report = %+v", r)
	}
}

func TestKeyWithoutRecordedHashIsServedInEnglish(t *testing.T) {
	c, err := loadFS(i18nFS(`{"a":"A"}`, `{"a":"Ax"}`, `{"reviewed":false,"hashes":{}}`))
	if err != nil {
		t.Fatal(err)
	}
	if c.Texts("xx")["a"] != "A" {
		t.Error("a translation with no recorded source is not trusted")
	}
	if c.Languages()[1].Reviewed {
		t.Error("reviewed must be false")
	}
}

func TestReportFindsExtraKeysAndPlaceholderMismatches(t *testing.T) {
	meta := LangMeta{Hashes: map[string]string{}}
	en := map[string]string{"a": "A {n}", "k.one": "{n} thing", "k.other": "{n} things"}
	xx := map[string]string{"a": "A", "k.one": "{n}", "k.other": "{n}", "k.few": "{n}", "zzz": "extra"}
	r := Report("de", en, xx, meta)
	if len(r.Placeholders) != 1 || !strings.HasPrefix(r.Placeholders[0], "a:") {
		t.Errorf("placeholders = %v", r.Placeholders)
	}
	if !reflect.DeepEqual(r.Extra, []string{"k.few", "zzz"}) {
		t.Errorf("extra = %v (German has no few form)", r.Extra)
	}
	pl := Report("pl", en, map[string]string{"a": "A {n}", "k.one": "{n}", "k.other": "{n}"}, meta)
	if !reflect.DeepEqual(pl.PluralMissing, []string{"k.few", "k.many"}) {
		t.Errorf("Polish plural forms missing = %v", pl.PluralMissing)
	}
}

// ui.check.install.other is a kind of install, not a counted text; the two
// "other"-only counted texts are the ones that are used for two or more.
func TestOtherOnlyKeysAreNotMistakenForCountedTexts(t *testing.T) {
	en := mustLoad(t).Texts("en")
	exp := Expected("pl", en)
	if _, ok := exp["ui.check.install.few"]; ok {
		t.Error("ui.check.install.other is not a counted text")
	}
	for b := range pluralOtherOnly {
		if _, ok := en[b+".other"]; !ok {
			t.Errorf("%s.other no longer exists: remove it from pluralOtherOnly", b)
		}
		for _, f := range []string{"few", "many", "other"} {
			if _, ok := exp[b+"."+f]; !ok {
				t.Errorf("Polish needs %s.%s", b, f)
			}
		}
		if _, ok := exp[b+".one"]; ok {
			t.Errorf("%s.one is never shown and must not be required", b)
		}
	}
}

// Ukrainian says 21 and 31 with its "one" form, so a text that counts "two or
// more" needs a .one there although English has none; Polish "one" is only 1.
func TestOtherOnlyKeysNeedEveryFormTheRuleCanProduce(t *testing.T) {
	en := mustLoad(t).Texts("en")
	for b := range pluralOtherOnly {
		if got := Expected("uk", en)[b+".one"]; got != b+".other" {
			t.Errorf("Ukrainian needs %s.one (translated from %s.other), got %q", b, b, got)
		}
		for _, lang := range []string{"fr", "pt", "en", "zh", "pl"} {
			if _, ok := Expected(lang, en)[b+".one"]; ok {
				t.Errorf("%s does not need %s.one", lang, b)
			}
		}
	}
}

// PluralForms lists every category the language's rule produces for a whole
// number, so that no counted text can lack a form the rule picks. (French,
// Italian, Spanish and Portuguese "many" is whole millions only: no text counts
// that high.)
func TestPluralFormsCoverTheRule(t *testing.T) {
	for lang := range pluralForms {
		have := map[string]bool{}
		for _, f := range PluralForms(lang) {
			have[f] = true
		}
		for n := 0; n <= 5000; n++ {
			if c := PluralCategory(lang, n); c != "many" || lang == "pl" || lang == "uk" {
				if !have[c] {
					t.Errorf("%s: %d is %q but PluralForms lacks it", lang, n, c)
					break
				}
			}
		}
	}
}

// Every embedded language is complete (nothing missing, no plural form missing,
// no extra key, every placeholder as in English), has its meta file, and is
// current: `make i18n-check` runs the same checks.
func TestEveryLanguageIsCompleteAndChecked(t *testing.T) {
	reps, err := Status(files)
	if err != nil {
		t.Fatal(err)
	}
	if len(reps) < 3 {
		t.Fatalf("only %d languages besides English", len(reps))
	}
	for _, r := range reps {
		if r.Problems() != 0 {
			t.Errorf("%s: extra %v placeholders %v", r.Code, r.Extra, r.Placeholders)
		}
		if len(r.Missing)+len(r.PluralMissing) != 0 {
			t.Errorf("%s: missing %v plural forms missing %v", r.Code, r.Missing, r.PluralMissing)
		}
		if len(r.OutOfDate) != 0 {
			t.Errorf("%s: out of date (run the language's update, then make i18n-stamp): %v", r.Code, r.OutOfDate)
		}
		if _, ok, err := ReadMeta(files, r.Code); err != nil || !ok {
			t.Errorf("%s has no %s", r.Code, MetaFile)
		}
	}
}

// The wizard lists every language that has a folder, each under its own name.
func TestLanguagesAreListedUnderTheirOwnNames(t *testing.T) {
	c := mustLoad(t)
	own := map[string]string{"en": "English", "da": "Dansk", "de": "Deutsch", "pl": "Polski"}
	var folders []string
	ents, err := fs.ReadDir(files, "locales")
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range ents {
		if e.IsDir() {
			folders = append(folders, e.Name())
		}
	}
	var listed []string
	for _, l := range c.Languages() {
		listed = append(listed, l.Code)
		if want, ok := own[l.Code]; ok && l.Name != want {
			t.Errorf("%s is listed as %q, want %q", l.Code, l.Name, want)
		}
		if l.EnglishName == "" {
			t.Errorf("%s has no english_name", l.Code)
		}
		if l.Code == "en" && !l.Reviewed {
			t.Error("English is the source and is reviewed")
		}
		// The languages a native speaker has read, each confirmed by the maintainer on the
		// date given. Any other language marked as read fails here, so a translator cannot
		// switch the notice off by editing meta.json alone.
		readByNative := map[string]string{"da": "2026-11-26"}
		if _, ok := readByNative[l.Code]; l.Code != "en" && l.Reviewed != ok {
			t.Errorf("%s: reviewed is %v in meta.json but the maintainer's list says %v; only a maintainer may change it", l.Code, l.Reviewed, ok)
		}
	}
	sort.Strings(folders)
	sort.Strings(listed)
	if !reflect.DeepEqual(folders, listed) {
		t.Errorf("folders %v, listed %v", folders, listed)
	}
}

// The note under the language picker says the same in English in every language.
func TestUnreviewedNoteIsAlsoInEnglish(t *testing.T) {
	c := mustLoad(t)
	en := c.Texts("en")
	for _, l := range c.Languages() {
		tx := c.Texts(l.Code)
		if tx["ui.common.unreviewed_english"] != en["ui.common.unreviewed"] {
			t.Errorf("%s: ui.common.unreviewed_english must be the English sentence", l.Code)
		}
		if l.Code != "en" && tx["ui.common.unreviewed"] == en["ui.common.unreviewed"] {
			t.Errorf("%s: ui.common.unreviewed is not translated", l.Code)
		}
	}
}

// Home Assistant's own names that the texts quote, as Home Assistant shows them
// (read from the frontend's translation files of the Home Assistant stable image).
func TestHomeAssistantNamesAreAsHomeAssistantShowsThem(t *testing.T) {
	c := mustLoad(t)
	names := map[string][]string{
		"de": {"Einstellungen", "Geräte & Dienste", "Sprachassistenten", "Langlebige Zugriffstoken", "Sicherheit", "Notfallset", "Verschlüsselungscode"},
		"pl": {"Ustawienia", "Urządzenia oraz usługi", "Asystenci głosowi", "Długotrwałe tokeny dostępu", "Bezpieczeństwo", "zestaw awaryjny", "klucz szyfrowania"},
	}
	for lang, ns := range names {
		var all strings.Builder
		for _, v := range c.Texts(lang) {
			all.WriteString(v)
			all.WriteString("\n")
		}
		for _, n := range ns {
			if !strings.Contains(all.String(), n) {
				t.Errorf("%s: the texts never use Home Assistant's name %q", lang, n)
			}
		}
	}
}

// The engine sends a counted text as <base>.one or <base>.other with a "count";
// the wizard picks the form again by the page's language, so every counted text
// of the engine must show its count.
func TestEngineCountedTextsCarryTheirCount(t *testing.T) {
	en := mustLoad(t).Texts("en")
	n := 0
	for k, v := range en {
		if !strings.HasPrefix(k, "change.") || !strings.HasSuffix(k, ".other") {
			continue
		}
		n++
		if !strings.Contains(v, "{count}") {
			t.Errorf("%s has no {count}: the wizard cannot choose its form for Polish", k)
		}
	}
	if n < 8 {
		t.Errorf("only %d counted engine texts found", n)
	}
}

// A language folder without a meta file is never served unchecked.
func TestFolderWithoutMetaIsServedInEnglish(t *testing.T) {
	m := i18nFS(`{"a":"A"}`, `{"a":"Ax"}`, "")
	c, err := loadFS(m)
	if err != nil {
		t.Fatal(err)
	}
	if c.Texts("xx")["a"] != "A" {
		t.Error("with no meta file everything counts as out of date: English must be shown")
	}
	reps, err := Status(m)
	if err != nil {
		t.Fatal(err)
	}
	if !reps[0].NoMeta || reps[0].StrictProblems() == 0 {
		t.Errorf("the strict check must refuse a folder without meta.json: %+v", reps[0])
	}
}

// When the English of any form of a counted text changes, every form is out of date together,
// whichever form it was, and the wizard then shows the English forms.
func TestPluralSiblingsGoStaleTogether(t *testing.T) {
	enOld := map[string]string{"k.one": "one thing", "k.other": "{count} things"}
	pl := map[string]string{"k.one": "jedna", "k.few": "{count} few", "k.many": "{count} many", "k.other": "{count} other", "z": "Z"}
	en := map[string]string{"k.one": "one thing", "k.other": "{count} things", "z": "Z"}
	meta := Stamp("pl", enOld, pl, LangMeta{}, nil)
	meta = Stamp("pl", en, pl, meta, map[string]bool{"z": true})
	if got := staleKeys("pl", en, pl, meta); len(got) != 0 {
		t.Fatalf("nothing changed, stale = %v", got)
	}
	for _, change := range []string{"k.one", "k.other"} {
		en2 := map[string]string{"k.one": en["k.one"], "k.other": en["k.other"], "z": "Z"}
		en2[change] += " changed"
		got := staleKeys("pl", en2, pl, meta)
		for _, k := range []string{"k.one", "k.few", "k.many", "k.other"} {
			if !got[k] {
				t.Errorf("English %s changed: %s must be out of date too (stale = %v)", change, k, got)
			}
		}
		if got["z"] {
			t.Error("an unrelated key must stay current")
		}
	}
}
