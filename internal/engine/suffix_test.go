package engine

// Tests for the name suffix chooser (design 5.18, beta.2 task 1).

import (
	"testing"

	"github.com/plainhome/ai-connector/internal/state"
)

func takenSet(suffixes ...string) func(string) bool {
	m := map[string]bool{}
	for _, s := range suffixes {
		m[s] = true
	}
	return func(s string) bool { return m[s] }
}

func TestSuffix_ChooseSuffixTable(t *testing.T) {
	cases := []struct {
		name     string
		location string
		taken    []string
		want     string
	}{
		{"nothing taken", "Cabin", nil, ""},
		{"nothing taken, no location", "", nil, ""},
		{"plain taken uses location", "Cabin", []string{""}, "-cabin"},
		{"plain and location taken uses number", "Cabin", []string{"", "-cabin"}, "-2"},
		{"default Home uses number", "Home", []string{""}, "-2"},
		{"default Home lowercase", "home", []string{""}, "-2"},
		{"empty location uses number", "", []string{""}, "-2"},
		{"number taken goes on", "Home", []string{"", "-2"}, "-3"},
		{"numbers keep counting", "Home", []string{"", "-2", "-3"}, "-4"},
		{"location taken and numbers taken", "Cabin", []string{"", "-cabin", "-2"}, "-3"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := chooseSuffix(c.location, takenSet(c.taken...)); got != c.want {
				t.Errorf("chooseSuffix(%q, taken %q) = %q, want %q", c.location, c.taken, got, c.want)
			}
		})
	}
}

func TestSuffix_DefaultHomeUsesNumber(t *testing.T) {
	got := chooseSuffix("Home", takenSet(""))
	if got == "-home" || got != "-2" {
		t.Errorf("default location name gave %q, want -2", got)
	}
}

func TestSlugLocation(t *testing.T) {
	cases := []struct{ in, want string }{
		{"Sommerhus Ærø", "sommerhus-aeroe"},
		{"HOME", ""},
		{"Home", ""},
		{"home", ""},
		{"  ", ""},
		{"", ""},
		{"Cabin", "cabin"},
		{"Blåbærvej 12", "blaabaervej-12"},
		{"Ø", "oe"},
		{"  My   Flat!! ", "my-flat"},
		{"a/b\\c", "a-b-c"},
		{"---x---", "x"},
		{"Zażółć", "za"},
		{"abcdefghijklmnopqrstuvwxyz", "abcdefghijklmnopqrst"},
	}
	for _, c := range cases {
		if got := slugLocation(c.in); got != c.want {
			t.Errorf("slugLocation(%q) = %q, want %q", c.in, got, c.want)
		}
	}
	if got := slugLocation("abcdefghijklmnopqrstuvwxyz"); len([]rune(got)) > 20 {
		t.Errorf("slug longer than 20 runes: %q", got)
	}
}

const (
	baseA = "http://192.0.2.10:8123"
	baseB = "http://192.0.2.20:8123"
)

func nothingTaken(string) bool { return false }

func TestSuffix_StoredValueWins(t *testing.T) {
	r := newRig(t)
	if err := r.e.store.Update(func(d *state.Data) {
		d.Suffixes = map[string]string{baseA: "-cabin"}
	}); err != nil {
		t.Fatal(err)
	}
	// even with a location and a taken-check that would say otherwise
	got, err := r.e.suffixFor(baseA, "Other", takenSet("", "-cabin", "-other"))
	if err != nil || got != "-cabin" {
		t.Errorf("suffixFor = %q, %v; want -cabin", got, err)
	}
}

func TestSuffix_StoredEmptyValueWins(t *testing.T) {
	r := newRig(t)
	if err := r.e.store.Update(func(d *state.Data) {
		d.Suffixes = map[string]string{baseA: ""}
	}); err != nil {
		t.Fatal(err)
	}
	got, err := r.e.suffixFor(baseA, "Cabin", takenSet(""))
	if err != nil || got != "" {
		t.Errorf("suffixFor = %q, %v; want the stored empty suffix", got, err)
	}
}

func TestSuffix_FirstHomeAssistantGetsPlainName(t *testing.T) {
	r := newRig(t)
	got, err := r.e.suffixFor(baseA, "Cabin", nothingTaken)
	if err != nil || got != "" {
		t.Fatalf("suffixFor = %q, %v; want empty", got, err)
	}
	if s, ok := r.e.store.Get().Suffixes[baseA]; !ok || s != "" {
		t.Errorf("stored %q (present %v), want present and empty", s, ok)
	}
}

func TestSuffix_SecondBaseOnMachineGetsLocationSuffix(t *testing.T) {
	r := newRig(t)
	if _, err := r.e.suffixFor(baseA, "Cabin", nothingTaken); err != nil {
		t.Fatal(err)
	}
	// the plain name is now in use by the first Home Assistant
	taken := func(s string) bool { return s == "" }
	got, err := r.e.suffixFor(baseB, "Cabin", taken)
	if err != nil || got != "-cabin" {
		t.Errorf("second base: %q, %v; want -cabin", got, err)
	}
	if again, _ := r.e.suffixFor(baseA, "Whatever", takenSet("", "-cabin")); again != "" {
		t.Errorf("first base changed to %q", again)
	}
}

func TestSuffix_SecondBaseCalledHomeGetsNumber(t *testing.T) {
	r := newRig(t)
	got, err := r.e.suffixFor(baseB, "Home", takenSet(""))
	if err != nil || got != "-2" {
		t.Errorf("suffixFor = %q, %v; want -2", got, err)
	}
}

func TestSuffix_ChoiceIsMadeOnce(t *testing.T) {
	r := newRig(t)
	first, err := r.e.suffixFor(baseB, "Cabin", takenSet(""))
	if err != nil || first != "-cabin" {
		t.Fatalf("first: %q, %v", first, err)
	}
	// the plain name is free again later; the stored choice must not move
	second, err := r.e.suffixFor(baseB, "Cabin", nothingTaken)
	if err != nil || second != first {
		t.Errorf("second call %q, %v; want %q", second, err, first)
	}
}

func TestSuffix_TakenCheckSeesTheSuffixOnly(t *testing.T) {
	r := newRig(t)
	var asked []string
	_, err := r.e.suffixFor(baseA, "Cabin", func(s string) bool {
		asked = append(asked, s)
		return false
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range asked {
		if s != "" && s[0] != '-' {
			t.Errorf("taken asked about %q, want a suffix like \"\" or \"-x\"", s)
		}
	}
}

// configEntry is what an older program leaves for an assistant's settings file.
func configEntry(base, entryName string) state.Entry {
	undo := map[string]string{"base_url": base, "path": "/example/settings.json"}
	if entryName != "" {
		undo["entry_name"] = entryName
	}
	return state.Entry{Kind: kindConfigFile, Target: "settings.json", Text: "older entry",
		Params: map[string]string{"base_url": base}, Undo: undo}
}

func TestSuffix_OldJournalForSameBaseGivesEmpty(t *testing.T) {
	for _, name := range []string{"", "homeassistant"} { // absent (older program) or the plain name
		r := newRig(t)
		if _, err := r.e.store.Append(configEntry(baseA, name)); err != nil {
			t.Fatal(err)
		}
		// the plain name is in use, by this very Home Assistant's own items
		got, err := r.e.suffixFor(baseA, "Cabin", takenSet(""))
		if err != nil || got != "" {
			t.Errorf("entry_name %q: %q, %v; want empty", name, got, err)
		}
		if s, ok := r.e.store.Get().Suffixes[baseA]; !ok || s != "" {
			t.Errorf("entry_name %q: stored %q (present %v), want present and empty", name, s, ok)
		}
	}
}

func TestSuffix_OldJournalForOtherBaseDoesNotCount(t *testing.T) {
	r := newRig(t)
	if _, err := r.e.store.Append(configEntry(baseA, "")); err != nil {
		t.Fatal(err)
	}
	got, err := r.e.suffixFor(baseB, "Cabin", takenSet(""))
	if err != nil || got != "-cabin" {
		t.Errorf("other base: %q, %v; want -cabin", got, err)
	}
}

func TestSuffix_BackupOnlyJournalDoesNotCount(t *testing.T) {
	r := newRig(t)
	if _, err := r.e.store.Append(state.Entry{
		Kind: "backups", Target: "ha", Text: "safety backup",
		Params: map[string]string{"base_url": baseA},
		Undo:   map[string]string{"base_url": baseA},
	}); err != nil {
		t.Fatal(err)
	}
	got, err := r.e.suffixFor(baseA, "Cabin", takenSet(""))
	if err != nil || got != "-cabin" {
		t.Errorf("backup-only journal: %q, %v; want -cabin", got, err)
	}
}

func TestSuffix_SuffixedConfigEntryDoesNotGiveEmpty(t *testing.T) {
	r := newRig(t)
	if _, err := r.e.store.Append(configEntry(baseA, "homeassistant-cabin")); err != nil {
		t.Fatal(err)
	}
	got, err := r.e.suffixFor(baseA, "Cabin", takenSet(""))
	if err != nil || got == "" {
		t.Errorf("suffixed entry: %q, %v; want a non-empty suffix", got, err)
	}
}

func TestSuffix_UndoneJournalDoesNotCount(t *testing.T) {
	r := newRig(t)
	id, err := r.e.store.Append(configEntry(baseA, "homeassistant"))
	if err != nil {
		t.Fatal(err)
	}
	if err := r.e.store.Update(func(d *state.Data) {
		for i := range d.Journal {
			if d.Journal[i].ID == id {
				d.Journal[i].Undone = true
			}
		}
	}); err != nil {
		t.Fatal(err)
	}
	got, err := r.e.suffixFor(baseA, "Cabin", takenSet(""))
	if err != nil || got != "-cabin" {
		t.Errorf("undone entry: %q, %v; want -cabin", got, err)
	}
}

func TestSuffix_PersistsAcrossReload(t *testing.T) {
	r := newRig(t)
	got, err := r.e.suffixFor(baseB, "Cabin", takenSet(""))
	if err != nil || got != "-cabin" {
		t.Fatalf("first: %q, %v", got, err)
	}
	e2 := r.open() // a new engine on the same state folder
	if s := e2.store.Get().Suffixes[baseB]; s != "-cabin" {
		t.Errorf("after reload the state holds %q, want -cabin", s)
	}
	again, err := e2.suffixFor(baseB, "Other", nothingTaken)
	if err != nil || again != "-cabin" {
		t.Errorf("after reload suffixFor = %q, %v; want -cabin", again, err)
	}
}
