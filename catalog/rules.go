package catalog

import (
	"io/fs"
	"regexp"
	"strings"
)

var (
	reSSHName = regexp.MustCompile(`\bha_ssh\b(\.ps1)?`)
	reURLName = regexp.MustCompile(`\bHA_(URL|TOKEN)\b`)
)

// forSuffix gives the text the names of one Home Assistant of several: the
// helper and the variables carry the name suffix ("-cabin" gives ha_ssh_cabin,
// HA_URL_CABIN), the file name ha_ssh.ps1 stays. The marker <!--multi--> becomes
// the line about the other helpers when the computer has more than one (others
// is not empty), and nothing otherwise.
func (c *Catalog) forSuffix(text, lang string, params map[string]string) string {
	line := ""
	if params["others"] != "" {
		line = c.multiLine(lang)
	}
	text = strings.ReplaceAll(text, "<!--multi-->", line)
	sfx := params["suffix"]
	if sfx == "" {
		return text
	}
	f := strings.ReplaceAll(sfx, "-", "_")
	text = reSSHName.ReplaceAllStringFunc(text, func(m string) string {
		if strings.HasSuffix(m, ".ps1") {
			return m
		}
		return m + f
	})
	return reURLName.ReplaceAllStringFunc(text, func(m string) string { return m + strings.ToUpper(f) })
}

// multiLine is the line of the house rules for a computer with more than one Home Assistant.
func (c *Catalog) multiLine(lang string) string {
	b, err := fs.ReadFile(files, "rules/"+lang+"/MULTI.md")
	if err != nil {
		b, err = fs.ReadFile(files, "rules/en/MULTI.md")
		if err != nil {
			return ""
		}
	}
	return string(b)
}

var reCondition = regexp.MustCompile(`(?s)<!--(ps|nops)-->(.*?)<!--/(?:ps|nops)-->`)

// conditional keeps the parts of the rules text that fit: what stands between
// <!--ps--> and <!--/ps--> only when the program wrote its PowerShell helper,
// what stands between <!--nops--> and <!--/nops--> only when it did not.
func conditional(text string, psHelper bool) string {
	return reCondition.ReplaceAllStringFunc(text, func(m string) string {
		sub := reCondition.FindStringSubmatch(m)
		if (sub[1] == "ps") == psHelper {
			return sub[2]
		}
		return ""
	})
}

// Rules returns the house rules (AGENTS.md) for lang, falling back to English,
// with the placeholders filled from params: {folder}, {ha_url}, {helper} (the
// name the PowerShell helper was really written under, "" when none was; the text
// then has no PowerShell way) and {ws} (the name ws.py was really written under).
func (c *Catalog) Rules(lang string, params map[string]string) string {
	if _, ok := c.texts[lang]; !ok {
		lang = "en"
	}
	prefix := ""
	b, err := fs.ReadFile(files, "rules/"+lang+"/AGENTS.md")
	if err != nil {
		// No rules of its own for this language: the English rules (assistants
		// follow English rules best), with one line saying which language to answer in.
		b, err = fs.ReadFile(files, "rules/en/AGENTS.md")
		if err != nil {
			return ""
		}
		prefix = c.answerLine(lang)
	}
	return prefix + Format(c.forSuffix(conditional(string(b), params["helper"] != ""), lang, params), params)
}

// answerLine is the first line of the English rules for a language that has
// none of its own. English itself needs none.
func (c *Catalog) answerLine(lang string) string {
	if lang == "en" {
		return ""
	}
	for _, l := range c.langs {
		if l.Code == lang {
			name := l.EnglishName
			if name == "" {
				name = l.Name
			}
			return "Answer the person in " + name + ".\n\n"
		}
	}
	return ""
}

// LegacyRules returns every earlier shipped text of the house rules (every
// language) filled with params, so that an AGENTS.md written by an earlier
// build can be recognised as the program's own and unchanged.
func (c *Catalog) LegacyRules(params map[string]string) []string {
	entries, err := fs.ReadDir(files, "rules_legacy")
	if err != nil {
		return nil
	}
	var out []string
	for _, e := range entries {
		b, err := fs.ReadFile(files, "rules_legacy/"+e.Name())
		if err != nil {
			continue
		}
		text := string(b)
		if !reCondition.MatchString(text) {
			out = append(out, Format(text, withDefault(params, "ws", "ws.py")))
			continue
		}
		// A text with the PowerShell parts was written in one of two shapes: with the
		// helper (under its usual name) or without it. Both are the program's own.
		for _, ps := range []bool{true, false} {
			p := withDefault(params, "ws", "ws.py")
			if ps {
				p = withDefault(p, "helper", "ha_ssh.ps1")
			} else {
				p = withDefault(p, "helper", "")
			}
			out = append(out, Format(conditional(text, ps), p))
		}
	}
	return out
}

// withDefault copies params and sets key to def when it has no value.
func withDefault(params map[string]string, key, def string) map[string]string {
	p := make(map[string]string, len(params)+1)
	for k, v := range params {
		p[k] = v
	}
	if p[key] == "" {
		p[key] = def
	}
	return p
}

// GlobalNote returns the short note the program adds to an assistant's own
// global instructions file (so that any chat knows where the house rules are),
// in lang, falling back to English, with {folder} filled from params.
func (c *Catalog) GlobalNote(lang string, params map[string]string) string {
	if _, ok := c.texts[lang]; !ok {
		lang = "en"
	}
	b, err := fs.ReadFile(files, "rules/"+lang+"/GLOBAL.md")
	if err != nil {
		b, err = fs.ReadFile(files, "rules/en/GLOBAL.md")
		if err != nil {
			return ""
		}
	}
	text := string(b)
	if params["suffix"] != "" {
		text = c.namedNote(lang)
	}
	return Format(text, params)
}

// namedNote is the note for a Home Assistant that has a name of its own on this
// computer: the same two lines, with the location, the address and the name of the
// assistant's entry ({location}, {address}, {entry}) in the first. Languages without
// their own use the English one.
func (c *Catalog) namedNote(lang string) string {
	b, err := fs.ReadFile(files, "rules/"+lang+"/GLOBAL_NAMED.md")
	if err != nil {
		b, err = fs.ReadFile(files, "rules/en/GLOBAL_NAMED.md")
		if err != nil {
			return ""
		}
	}
	return string(b)
}

// NoteAlternatives separates, in a template of GlobalNoteTemplates, the plain note
// from the note of a named Home Assistant: both are the program's own.
const NoteAlternatives = "\n<!--or-->\n"

// GlobalNoteTemplates returns the note in every language with {folder} left in
// place: a block in an instructions file that has one of these shapes is the
// program's own, whatever the folder.
func (c *Catalog) GlobalNoteTemplates() []string {
	var out []string
	for _, l := range c.Languages() {
		if b, err := fs.ReadFile(files, "rules/"+l.Code+"/GLOBAL.md"); err == nil {
			out = append(out, strings.TrimRight(string(b), "\n")+NoteAlternatives+strings.TrimRight(c.namedNote(l.Code), "\n"))
		}
	}
	return out
}
