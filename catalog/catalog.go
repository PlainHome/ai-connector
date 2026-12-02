// Package catalog holds the step list, the languages and the user-facing texts.
// Texts are flat JSON objects {"key": "text"}, several files per language,
// merged at load. English is the source and the fallback.
package catalog

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"path"
	"regexp"
	"sort"
	"strings"
)

// Language is one entry of languages.json.
type Language struct {
	Code string `json:"code"`
	// Name is the language's own name ("Deutsch"), shown in the picker.
	Name string `json:"name"`
	// EnglishName is used in a sentence to the assistant ("Answer the person in German.").
	EnglishName string `json:"english_name,omitempty"`
	// Reviewed is read from the language's meta file (English is always reviewed).
	Reviewed bool `json:"-"`
}

// Step is one wizard step. Title is a text key.
type Step struct {
	ID    string `json:"id"`
	Title string `json:"title"`
}

// Catalog is the loaded, merged catalogue.
type Catalog struct {
	langs      []Language
	steps      []Step
	assistants []AssistantInfo
	ideas      []Idea
	promise    Promise
	// the install ways (installways.json)
	installWays  []InstallWay
	installShots []InstallShot
	installLinks InstallLinks
	texts        map[string]map[string]string
	stale        map[string]map[string]bool // per language: keys whose English text changed since they were translated
}

// Load reads the embedded files.
func Load() (*Catalog, error) { return loadFS(files) }

func readJSON(fsys fs.FS, name string, v any) error {
	b, err := fs.ReadFile(fsys, name)
	if err != nil {
		return fmt.Errorf("catalog: read %s: %w", name, err)
	}
	if err := json.Unmarshal(b, v); err != nil {
		return fmt.Errorf("catalog: parse %s: %w", name, err)
	}
	return nil
}

func loadFS(fsys fs.FS) (*Catalog, error) {
	c := &Catalog{texts: map[string]map[string]string{}, stale: map[string]map[string]bool{}}
	if err := readJSON(fsys, "languages.json", &c.langs); err != nil {
		return nil, err
	}
	if err := readJSON(fsys, "steps.json", &c.steps); err != nil {
		return nil, err
	}
	hasEn := false
	for _, l := range c.langs {
		if l.Code == "" || strings.ContainsAny(l.Code, "/\\.") {
			return nil, fmt.Errorf("catalog: bad language code %q", l.Code)
		}
		if l.Code == "en" {
			hasEn = true
		}
		m, err := loadLang(fsys, l.Code)
		if err != nil {
			return nil, err
		}
		c.texts[l.Code] = m
	}
	if !hasEn {
		return nil, fmt.Errorf("catalog: English must be declared in languages.json")
	}
	for i, l := range c.langs {
		if l.Code == "en" {
			c.langs[i].Reviewed = true
			continue
		}
		meta, ok, err := ReadMeta(fsys, l.Code)
		if err != nil {
			return nil, err
		}
		c.langs[i].Reviewed = ok && meta.Reviewed
		// A language folder without a meta file is never served unchecked: nothing is recorded,
		// so everything counts as out of date and English is shown.
		c.stale[l.Code] = staleKeys(l.Code, c.texts["en"], c.texts[l.Code], meta)
	}
	if err := loadAssistants(fsys, c); err != nil {
		return nil, err
	}
	if err := loadIdeas(fsys, c); err != nil {
		return nil, err
	}
	if err := loadPromise(fsys, c); err != nil {
		return nil, err
	}
	if err := loadInstallWays(fsys, c); err != nil {
		return nil, err
	}
	return c, nil
}

func loadLang(fsys fs.FS, code string) (map[string]string, error) {
	out := map[string]string{}
	dir := path.Join("locales", code)
	entries, err := fs.ReadDir(fsys, dir)
	if err != nil {
		return out, nil // no files yet for this language
	}
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".json") || e.Name() == MetaFile {
			continue
		}
		name := path.Join(dir, e.Name())
		b, err := fs.ReadFile(fsys, name)
		if err != nil {
			return nil, fmt.Errorf("catalog: read %s: %w", name, err)
		}
		pairs, err := decodeFlat(b)
		if err != nil {
			return nil, fmt.Errorf("catalog: parse %s: %w", name, err)
		}
		seen := map[string]bool{}
		for _, p := range pairs {
			if seen[p[0]] {
				return nil, fmt.Errorf("catalog: key %q defined twice in %s", p[0], name)
			}
			seen[p[0]] = true
			if _, dup := out[p[0]]; dup {
				return nil, fmt.Errorf("catalog: key %q defined twice in language %s (again in %s)", p[0], code, name)
			}
			out[p[0]] = p[1]
		}
	}
	return out, nil
}

// decodeFlat reads a flat JSON object of string values, keeping every pair so
// duplicate keys can be detected (json.Unmarshal into a map would hide them).
func decodeFlat(b []byte) ([][2]string, error) {
	dec := json.NewDecoder(bytes.NewReader(b))
	if t, err := dec.Token(); err != nil || t != json.Delim('{') {
		return nil, fmt.Errorf("not a JSON object")
	}
	var pairs [][2]string
	for dec.More() {
		kt, err := dec.Token()
		if err != nil {
			return nil, err
		}
		key, ok := kt.(string)
		if !ok {
			return nil, fmt.Errorf("bad key")
		}
		vt, err := dec.Token()
		if err != nil {
			return nil, err
		}
		val, ok := vt.(string)
		if !ok {
			return nil, fmt.Errorf("value of %q is not a string", key)
		}
		pairs = append(pairs, [2]string{key, val})
	}
	if t, err := dec.Token(); err != nil || t != json.Delim('}') {
		return nil, fmt.Errorf("unterminated object")
	}
	if _, err := dec.Token(); err != io.EOF {
		return nil, fmt.Errorf("trailing data")
	}
	return pairs, nil
}

// Languages returns the declared languages.
func (c *Catalog) Languages() []Language { return append([]Language(nil), c.langs...) }

// Steps returns the steps in wizard order. Titles are text keys.
func (c *Catalog) Steps() []Step { return append([]Step(nil), c.steps...) }

// Texts returns all texts for lang; missing keys (or an unknown language)
// fall back to English, and so does a key whose English text has changed since
// it was translated (a sentence that is out of date is shown in English, not
// wrongly). The result is a fresh map.
func (c *Catalog) Texts(lang string) map[string]string {
	out := make(map[string]string, len(c.texts["en"]))
	for k, v := range c.texts["en"] {
		out[k] = v
	}
	if lang != "en" {
		for k, v := range c.texts[lang] {
			if c.stale[lang][k] {
				continue
			}
			out[k] = v
		}
	}
	return out
}

// Keys returns the sorted keys defined for lang itself (no fallback).
func (c *Catalog) Keys(lang string) []string {
	var ks []string
	for k := range c.texts[lang] {
		ks = append(ks, k)
	}
	sort.Strings(ks)
	return ks
}

var placeholder = regexp.MustCompile(`\{([A-Za-z0-9_]+)\}`)

// Format fills {name} placeholders from params. An unknown placeholder is left as is.
func Format(text string, params map[string]string) string {
	return placeholder.ReplaceAllStringFunc(text, func(m string) string {
		if v, ok := params[m[1:len(m)-1]]; ok {
			return v
		}
		return m
	})
}
