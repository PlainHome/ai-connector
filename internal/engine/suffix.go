package engine

import (
	"net/http"
	"strconv"
	"strings"

	"github.com/plainhome/ai-connector/internal/assistants"
	"github.com/plainhome/ai-connector/internal/state"
)

// slugLocation turns a Home Assistant location name into a short name part:
// lowercase ASCII letters and digits, other runs become "-", at most 20 runes.
// The default name "home" (any case) and an empty name give "".
func slugLocation(name string) string {
	name = strings.ToLower(strings.TrimSpace(name))
	var b strings.Builder
	dash := false
	for _, r := range name {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
			b.WriteRune(r)
			dash = false
			continue
		case r == 'æ':
			b.WriteString("ae")
			dash = false
			continue
		case r == 'ø':
			b.WriteString("oe")
			dash = false
			continue
		case r == 'å':
			b.WriteString("aa")
			dash = false
			continue
		}
		if !dash {
			b.WriteByte('-')
			dash = true
		}
	}
	s := strings.Trim(b.String(), "-")
	if rs := []rune(s); len(rs) > 20 {
		s = strings.Trim(string(rs[:20]), "-")
	}
	if s == "home" {
		return ""
	}
	return s
}

// chooseSuffix picks the first free suffix: "", then "-<location>", then "-2",
// "-3", and so on. Pure.
func chooseSuffix(location string, taken func(suffix string) bool) string {
	if !taken("") {
		return ""
	}
	if slug := slugLocation(location); slug != "" && !taken("-"+slug) {
		return "-" + slug
	}
	for n := 2; ; n++ {
		if s := "-" + strconv.Itoa(n); !taken(s) {
			return s
		}
	}
}

// planSuffix is the suffix a plan for base uses. It stores nothing: viewing a
// plan never fixes a choice (the apply stores it, see applySuffix). A stored
// suffix stands while the program has items for base that carry it; one with
// no such items is checked again and chosen anew when something else took it
// since. Otherwise it is what suffixFor would choose.
func planSuffix(d state.Data, base, location string, taken func(suffix string) bool) string {
	if s, ok := d.Suffixes[base]; ok {
		if hasItemJournal(d, base) || !taken(s) {
			return s
		}
		return chooseSuffix(location, taken)
	}
	if hasOwnJournal(d, base) {
		return ""
	}
	return chooseSuffix(location, taken)
}

// suffixFor returns the stored suffix for base. If none is stored it is chosen
// once and saved. An older journal with entries for base and no stored suffix
// means the plain name is already this Home Assistant's own: "". Only an apply
// calls it (through applySuffix); a plan uses planSuffix.
func (e *Engine) suffixFor(base, location string, taken func(suffix string) bool) (string, error) {
	d := e.store.Get()
	if s, ok := d.Suffixes[base]; ok {
		return s, nil
	}
	var s string
	if hasOwnJournal(d, base) {
		s = ""
	} else {
		s = chooseSuffix(location, taken)
	}
	result := s
	err := e.store.Update(func(d *state.Data) {
		if cur, ok := d.Suffixes[base]; ok { // lost a race: the first choice stands
			result = cur
			return
		}
		if d.Suffixes == nil {
			d.Suffixes = map[string]string{}
		}
		d.Suffixes[base] = s
	})
	if err != nil {
		return "", err
	}
	return result, nil
}

// applySuffix stores the suffix of the plan being applied, before any item is
// written with it, after checking that it is still free. A stored suffix the plan chose anew (planSuffix) is replaced;
// otherwise the choice is made once with suffixFor, and it must be the plan's.
func (e *Engine) applySuffix(base, location, want string, taken func(suffix string) bool) error {
	// checked again right before the first write: something may have taken the
	// name since the plan was checked (taken never counts the program's own
	// items for base)
	if taken(want) {
		return &Error{Key: keyPlanChanged, Status: http.StatusConflict}
	}
	if cur, ok := e.store.Get().Suffixes[base]; ok && cur != want {
		if err := e.store.Update(func(d *state.Data) { d.Suffixes[base] = want }); err != nil {
			return err
		}
	}
	got, err := e.suffixFor(base, location, taken)
	if err != nil {
		return err
	}
	if got != want {
		return &Error{Key: keyPlanChanged, Status: http.StatusConflict}
	}
	return nil
}

// hasItemJournal: a not-undone entry for base of a per-machine item that carries
// the suffix (the same kinds clearSuffixes counts).
func hasItemJournal(d state.Data, base string) bool {
	for _, j := range d.Journal {
		if perMachine(j.Kind) && !j.Undone && j.Undo["base_url"] == base {
			return true
		}
	}
	return false
}

// hasOwnJournal: a not-undone config_file entry written for base under the
// plain name ("entry_name" absent or "homeassistant"). That is what an older
// program version leaves; other entries (a safety backup) or suffixed entries say
// nothing about the plain name.
func hasOwnJournal(d state.Data, base string) bool {
	for _, j := range d.Journal {
		if j.Kind == kindConfigFile && !j.Undone && j.Undo["base_url"] == base && entryNameOf(j.Undo) == assistants.ServerName {
			return true
		}
	}
	return false
}
