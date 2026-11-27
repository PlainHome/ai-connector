package catalog

import (
	"fmt"
	"io/fs"
	"strings"
)

// IdeaGroups are the headings of the page "Getting started with your
// assistant", in page order. The heading texts are ui.guide.group.<group>.
var IdeaGroups = []string{"know", "dashboard", "automations", "car", "local"}

// Idea is one sentence a person can give their assistant, with a quiet line on
// what the assistant will probably need from the person. TextKey and NeedsKey
// are text keys. NeedsFull marks an idea that only works with the Full helper
// level (the assistant has to change files or add things to Home Assistant).
// Langs, when it is not empty, limits the idea to those languages.
type Idea struct {
	ID        string   `json:"id"`
	Group     string   `json:"group"`
	TextKey   string   `json:"text_key"`
	NeedsKey  string   `json:"needs_key"`
	NeedsFull bool     `json:"needs_full"`
	Langs     []string `json:"langs,omitempty"`
}

func loadIdeas(fsys fs.FS, c *Catalog) error {
	if _, err := fs.Stat(fsys, "ideas.json"); err != nil {
		return nil // a test catalogue without the ideas; the embedded one always has them
	}
	var list []Idea
	if err := readJSON(fsys, "ideas.json", &list); err != nil {
		return err
	}
	langs := map[string]bool{}
	for _, l := range c.langs {
		langs[l.Code] = true
	}
	groups := map[string]bool{}
	for _, g := range IdeaGroups {
		groups[g] = true
	}
	seen := map[string]bool{}
	for _, i := range list {
		if i.ID == "" || seen[i.ID] {
			return fmt.Errorf("catalog: idea %q: the id is empty or listed twice", i.ID)
		}
		seen[i.ID] = true
		if !groups[i.Group] {
			return fmt.Errorf("catalog: idea %s: unknown group %q", i.ID, i.Group)
		}
		for _, k := range []string{i.TextKey, i.NeedsKey} {
			if !strings.HasPrefix(k, "ui.guide.") {
				return fmt.Errorf("catalog: idea %s: text key %q must start with ui.guide.", i.ID, k)
			}
			if _, ok := c.texts["en"][k]; !ok {
				return fmt.Errorf("catalog: idea %s: text key %q is missing in English", i.ID, k)
			}
		}
		for _, l := range i.Langs {
			if !langs[l] {
				return fmt.Errorf("catalog: idea %s: language %q is not in languages.json", i.ID, l)
			}
		}
	}
	c.ideas = list
	return nil
}

// Ideas returns the ideas for lang in page order (the order of the file).
// An idea without Langs is for every language, except in the group "local":
// when the language has ideas of its own there (Danish: Aula, the garbage
// pick-up, the bus stop), those replace the neutral ones, which are for every
// language that has none.
func (c *Catalog) Ideas(lang string) []Idea {
	own := false
	for _, i := range c.ideas {
		if i.Group == "local" && contains(i.Langs, lang) {
			own = true
		}
	}
	var out []Idea
	for _, i := range c.ideas {
		switch {
		case len(i.Langs) > 0:
			if !contains(i.Langs, lang) {
				continue
			}
		case i.Group == "local" && own:
			continue
		}
		out = append(out, i)
	}
	return out
}
