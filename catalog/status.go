package catalog

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io/fs"
	"path"
	"sort"
	"strings"
)

// MetaFile is the small file in every language folder (except English) that
// says whether a native speaker has read the language, and, per key, a short
// hash of the English text the translation was made from.
const MetaFile = "meta.json"

// LangMeta is the content of MetaFile.
type LangMeta struct {
	Reviewed bool              `json:"reviewed"`
	Hashes   map[string]string `json:"hashes"`
}

// SourceHash is the short hash recorded for an English text.
func SourceHash(en string) string {
	sum := sha256.Sum256([]byte(en))
	return hex.EncodeToString(sum[:4])
}

// pluralOtherOnly are counted texts that exist only as <base>.other in
// English because the singular is never shown ("two or more"). Every other
// base with a .one form is a counted text too; a key that merely ends in
// ".other" (ui.check.install.other, a kind of install) is not.
var pluralOtherOnly = map[string]bool{
	"change.token.replace_many.plan":       true,
	"change.token.shell.replace_many.plan": true,
}

// windowSuffix marks the variant of a text for the program's own window.
const windowSuffix = ".window"

// splitKey splits a key into base, plural category ("" when not a form) and
// the window suffix ("" or ".window").
func splitKey(key string) (base, cat, win string) {
	k := key
	if strings.HasSuffix(k, windowSuffix) {
		win = windowSuffix
		k = strings.TrimSuffix(k, windowSuffix)
	}
	if b, c, ok := pluralSuffix(k); ok {
		return b, c, win
	}
	return k, "", win
}

// pluralBases returns the bases of the counted texts in the English texts.
func pluralBases(en map[string]string) map[string]bool {
	out := map[string]bool{}
	for k := range en {
		b, c, _ := splitKey(k)
		if c == "one" || (c == "other" && pluralOtherOnly[b]) {
			out[b] = true
		}
	}
	return out
}

// formsFrom returns the forms lang's rule produces for the whole numbers min
// and up (up to a few thousand, which covers every residue the rules use),
// plus "other", which is always needed (it is also the text for a fraction).
func formsFrom(lang string, min int) []string {
	seen := map[string]bool{"other": true}
	for n := min; n <= 5000; n++ {
		seen[PluralCategory(lang, n)] = true
	}
	var out []string
	for _, c := range PluralCategories {
		if seen[c] {
			out = append(out, c)
		}
	}
	return out
}

// Expected returns, for lang, every key it should have and the English key
// each is translated from. A counted text needs the forms the language uses.
// A text that only counts "two or more" (pluralOtherOnly) needs every form
// the language's rule produces from 2 up: Ukrainian says 21 and 31 with its
// "one" form, so such a text needs a .one there although English has none.
func Expected(lang string, en map[string]string) map[string]string {
	out := map[string]string{}
	bases := pluralBases(en)
	for k := range en {
		b, c, win := splitKey(k)
		if c == "" || !bases[b] {
			out[k] = k
			continue
		}
		forms := PluralForms(lang)
		if pluralOtherOnly[b] {
			forms = formsFrom(lang, 2)
		}
		for _, f := range forms {
			src := b + ".other" + win
			if f == "one" {
				if _, ok := en[b+".one"+win]; ok {
					src = b + ".one" + win
				} else if !pluralOtherOnly[b] {
					continue // the singular is never shown
				}
			}
			if _, ok := en[src]; ok {
				out[b+"."+f+win] = src
			}
		}
	}
	return out
}

// LangReport is what is wrong or old in one language.
type LangReport struct {
	Code          string
	Missing       []string // keys with no text (counted texts are under PluralMissing)
	PluralMissing []string // forms of counted texts that the language needs and lacks
	OutOfDate     []string // English changed since (or no hash recorded)
	Extra         []string // keys English does not have, or forms the language does not use
	Placeholders  []string // "key: ..." one line each
	Total         int      // keys the language should have
	NoMeta        bool     // the folder has no meta.json: everything counts as out of date
}

// Problems counts the findings that are never acceptable in any state: extra keys and
// placeholder mismatches.
func (r LangReport) Problems() int { return len(r.Extra) + len(r.Placeholders) }

// StrictProblems counts what `i18n check` refuses in a language that ships: everything in
// Problems, and also missing keys, missing plural forms, out-of-date keys and a missing meta file.
func (r LangReport) StrictProblems() int {
	n := r.Problems() + len(r.Missing) + len(r.PluralMissing) + len(r.OutOfDate)
	if r.NoMeta {
		n++
	}
	return n
}

// Placeholders returns the sorted distinct {names} of a text.
func Placeholders(text string) []string {
	seen := map[string]bool{}
	for _, m := range placeholder.FindAllStringSubmatch(text, -1) {
		seen[m[1]] = true
	}
	var out []string
	for k := range seen {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// ReadLangTexts reads every text file of locales/<code> in fsys.
func ReadLangTexts(fsys fs.FS, code string) (map[string]string, error) {
	return loadLang(fsys, code)
}

// ReadMeta reads locales/<code>/meta.json; ok is false when there is none.
func ReadMeta(fsys fs.FS, code string) (m LangMeta, ok bool, err error) {
	b, err := fs.ReadFile(fsys, path.Join("locales", code, MetaFile))
	if err != nil {
		return LangMeta{}, false, nil
	}
	if err := json.Unmarshal(b, &m); err != nil {
		return LangMeta{}, true, fmt.Errorf("catalog: parse %s/%s: %w", code, MetaFile, err)
	}
	if m.Hashes == nil {
		m.Hashes = map[string]string{}
	}
	return m, true, nil
}

// Report compares one language with English.
func Report(code string, en, texts map[string]string, meta LangMeta) LangReport {
	exp := Expected(code, en)
	r := LangReport{Code: code, Total: len(exp)}
	for k, src := range exp {
		tx, ok := texts[k]
		if !ok {
			if b, c, _ := splitKey(k); c != "" && pluralBases(en)[b] {
				r.PluralMissing = append(r.PluralMissing, k)
			} else {
				r.Missing = append(r.Missing, k)
			}
			continue
		}
		a, b := Placeholders(tx), Placeholders(en[src])
		if strings.Join(a, ",") != strings.Join(b, ",") {
			r.Placeholders = append(r.Placeholders, fmt.Sprintf("%s: English has {%s}, %s has {%s}", k, strings.Join(b, "} {"), code, strings.Join(a, "} {")))
		}
	}
	for k := range texts {
		if _, ok := exp[k]; !ok {
			r.Extra = append(r.Extra, k)
		}
	}
	for k := range staleKeys(code, en, texts, meta) {
		r.OutOfDate = append(r.OutOfDate, k)
	}
	for _, s := range [][]string{r.Missing, r.PluralMissing, r.OutOfDate, r.Extra, r.Placeholders} {
		sort.Strings(s)
	}
	return r
}

// Status reports on every language except English declared in fsys.
func Status(fsys fs.FS) ([]LangReport, error) {
	var langs []Language
	if err := readJSON(fsys, "languages.json", &langs); err != nil {
		return nil, err
	}
	en, err := loadLang(fsys, "en")
	if err != nil {
		return nil, err
	}
	var out []LangReport
	for _, l := range langs {
		if l.Code == "en" {
			continue
		}
		tx, err := loadLang(fsys, l.Code)
		if err != nil {
			return nil, err
		}
		meta, ok, err := ReadMeta(fsys, l.Code)
		if err != nil {
			return nil, err
		}
		if !ok {
			meta = LangMeta{Hashes: map[string]string{}} // nothing recorded: everything is out of date
		}
		rep := Report(l.Code, en, tx, meta)
		rep.NoMeta = !ok
		out = append(out, rep)
	}
	return out, nil
}

// staleKeys returns the keys of texts whose English source changed since the hash recorded in
// meta (a key with no hash counts as changed). The forms of a counted text go together: when
// the English of any form changed, every form of that key in the translation is out of date,
// because a plural sentence is one thought in several shapes.
func staleKeys(code string, en, texts map[string]string, meta LangMeta) map[string]bool {
	exp := Expected(code, en)
	changed := map[string]bool{}
	for k := range texts {
		if src, ok := exp[k]; ok && meta.Hashes[k] != SourceHash(en[src]) {
			changed[k] = true
		}
	}
	bases := pluralBases(en)
	group := func(k string) string {
		b, c, win := splitKey(k)
		if c != "" && bases[b] {
			return b + win
		}
		return ""
	}
	badGroup := map[string]bool{}
	for k := range changed {
		if g := group(k); g != "" {
			badGroup[g] = true
		}
	}
	out := map[string]bool{}
	for k := range texts {
		if _, ok := exp[k]; !ok {
			continue
		}
		if changed[k] || (group(k) != "" && badGroup[group(k)]) {
			out[k] = true
		}
	}
	return out
}

// Stamp returns a copy of meta whose hashes are those of the English texts
// the given keys are now translated from (all keys of texts when keys is nil).
func Stamp(code string, en, texts map[string]string, meta LangMeta, keys map[string]bool) LangMeta {
	exp := Expected(code, en)
	out := LangMeta{Reviewed: meta.Reviewed, Hashes: map[string]string{}}
	for k, h := range meta.Hashes {
		if _, ok := texts[k]; ok {
			out.Hashes[k] = h
		}
	}
	for k := range texts {
		if keys != nil && !keys[k] {
			continue
		}
		if src, ok := exp[k]; ok {
			out.Hashes[k] = SourceHash(en[src])
		}
	}
	return out
}
