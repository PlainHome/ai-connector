package engine

// Tests for "add a connection beside, never replace" (design 5.18, beta.2 task 2).
// Written from the requirement: a connection entry the program did not make is
// never changed; the program adds one with a suffixed name.

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/plainhome/ai-connector/internal/api"
	"github.com/plainhome/ai-connector/internal/state"
)

const (
	foreignURL  = "http://198.51.100.9:8123/api/mcp"
	otherBase   = "http://192.168.1.21:8123"
	cabinName   = "homeassistant-cabin"
	foreignTOML = "[mcp_servers.homeassistant]\nurl = \"" + foreignURL + "\"\n"
)

type suffixKind struct {
	id   api.AssistantID
	rel  string
	json bool
}

var (
	kindAnti  = suffixKind{api.AssistantAntigravity, ".gemini/config/mcp_config.json", true}
	kindCodex = suffixKind{api.AssistantCodex, ".codex/config.toml", false}
)

func (k suffixKind) path(r *rig) string { return filepath.Join(r.home, k.rel) }

// seedForeign puts a foreign "homeassistant" entry into the assistant's file.
func (k suffixKind) seedForeign(t *testing.T, r *rig) {
	t.Helper()
	p := k.path(r)
	var s string
	if k.json {
		s = strings.Replace(geminiJSON, `"context7": {`, `"homeassistant": {"serverUrl": "`+foreignURL+`", "x": [1, 2]},
		"context7": {`, 1)
	} else {
		s = codexTOML + "\n" + foreignTOML
	}
	if err := os.WriteFile(p, []byte(s), 0o600); err != nil {
		t.Fatal(err)
	}
}

// servers returns mcpServers of a JSON file as parsed values.
func (k suffixKind) servers(t *testing.T, r *rig) map[string]any {
	t.Helper()
	var v struct {
		M map[string]any `json:"mcpServers"`
	}
	if err := json.Unmarshal(r.readFile(k.path(r)), &v); err != nil {
		t.Fatal(err)
	}
	return v.M
}

// entryURL is the URL of the entry named name, "" if there is none.
func (k suffixKind) entryURL(t *testing.T, r *rig, name string) string {
	t.Helper()
	if k.json {
		m, _ := k.servers(t, r)[name].(map[string]any)
		u, _ := m["serverUrl"].(string)
		return u
	}
	txt := string(r.readFile(k.path(r)))
	i := strings.Index(txt, "[mcp_servers."+name+"]")
	if i < 0 {
		return ""
	}
	rest := txt[i:]
	if j := strings.Index(rest[1:], "\n["); j >= 0 {
		rest = rest[:j+1]
	}
	for _, ln := range strings.Split(rest, "\n") {
		if strings.HasPrefix(strings.TrimSpace(ln), "url") {
			return strings.Trim(strings.TrimSpace(ln[strings.Index(ln, "=")+1:]), `"`)
		}
	}
	return ""
}

// foreignIntact fails unless the foreign entry is exactly as seeded.
func (k suffixKind) foreignIntact(t *testing.T, r *rig) {
	t.Helper()
	if k.json {
		want := map[string]any{"serverUrl": foreignURL, "x": []any{float64(1), float64(2)}}
		if got := k.servers(t, r)["homeassistant"]; !reflect.DeepEqual(got, want) {
			t.Fatalf("foreign entry changed: %v", got)
		}
		return
	}
	if !strings.Contains(string(r.readFile(k.path(r))), foreignTOML) {
		t.Fatalf("foreign TOML entry changed:\n%s", r.readFile(k.path(r)))
	}
}

func configRow(t *testing.T, cs []api.Change, target string) api.Change {
	t.Helper()
	for _, c := range cs {
		if c.Kind == api.ChangeConfigFile && c.Target == target {
			return c
		}
	}
	t.Fatalf("no config file row for %s in %v", target, cs)
	return api.Change{}
}

func noPreviousCopy(t *testing.T, r *rig, k suffixKind) {
	t.Helper()
	ents, _ := os.ReadDir(filepath.Dir(k.path(r)))
	for _, e := range ents {
		if strings.Contains(e.Name(), "previous") {
			t.Errorf("a previous copy was made: %s", e.Name())
		}
	}
	for _, j := range r.e.store.Get().Journal {
		if j.Kind == kindConfigFile && (j.Params["previous_file"] != "" || j.Undo["previous_path"] != "") {
			t.Errorf("journal names a previous copy: %v %v", j.Params, j.Undo)
		}
	}
}

func configEntries(r *rig, k suffixKind) []state.Entry {
	var out []state.Entry
	for _, j := range r.e.store.Get().Journal {
		if j.Kind == kindConfigFile && j.Undo["path"] == k.path(r) {
			out = append(out, j)
		}
	}
	return out
}

func foreignGetsSuffix(t *testing.T, k suffixKind) {
	r := newRig(t)
	r.f.facts.LocationName = "Cabin"
	r.toConnect()
	k.seedForeign(t, r)
	req := api.ConnectRequest{Assistants: []api.AssistantID{k.id}} // no replace asked
	ctx := context.Background()
	p := must(r.e.ConnectPlan(ctx, req))
	row := configRow(t, p.Changes, k.path(r))
	if row.Text != "change.config_file.add_beside.plan" {
		t.Fatalf("plan text %q", row.Text)
	}
	if row.Params["name"] != cabinName || row.Params["location"] != "Cabin" || !strings.Contains(row.Params["address"], "192.168.1.20") {
		t.Fatalf("plan params %v", row.Params)
	}
	res := must(r.apply(req))
	if !res.Verify[string(k.id)].OK {
		t.Fatalf("verify %+v / %+v", res.Verify, res.Changes)
	}
	k.foreignIntact(t, r)
	if got := k.entryURL(t, r, cabinName); got != testBase+"/api/mcp" {
		t.Fatalf("%s points at %q, want %q", cabinName, got, testBase+"/api/mcp")
	}
	noPreviousCopy(t, r, k)
	es := configEntries(r, k)
	if len(es) != 1 || es[0].Undo["entry_name"] != cabinName {
		t.Fatalf("journal config entries %+v", es)
	}
	if es[0].Text != "change.config_file.add_beside.done" {
		t.Errorf("journal text %q", es[0].Text)
	}
}

func TestConnect_ForeignEntryGetsSuffix(t *testing.T) { foreignGetsSuffix(t, kindAnti) }

func TestConnect_ForeignEntryGetsSuffix_Codex(t *testing.T) { foreignGetsSuffix(t, kindCodex) }

func TestConnect_ForeignEntryNeedsNoReplaceAnswer(t *testing.T) {
	// an old wizard still sends ReplaceForeign: it is accepted and ignored
	r := newRig(t)
	r.f.facts.LocationName = "Cabin"
	r.toConnect()
	kindAnti.seedForeign(t, r)
	req := api.ConnectRequest{Assistants: []api.AssistantID{api.AssistantAntigravity}, ReplaceForeign: []api.AssistantID{api.AssistantAntigravity}}
	must(r.apply(req))
	kindAnti.foreignIntact(t, r)
	if kindAnti.entryURL(t, r, cabinName) == "" {
		t.Fatal("no entry added beside the foreign one")
	}
}

func oldJournalSameHAUpdates(t *testing.T, k suffixKind) {
	r := newRig(t)
	r.f.facts.LocationName = "Cabin"
	r.toConnect()
	req := api.ConnectRequest{Assistants: []api.AssistantID{k.id}}
	must(r.apply(req))
	if k.entryURL(t, r, "homeassistant") != testBase+"/api/mcp" {
		t.Fatal("first run did not write homeassistant")
	}
	// make the state look like beta.1 wrote it: no entry_name, no stored suffix
	if err := r.e.store.Update(func(d *state.Data) {
		for i := range d.Journal {
			delete(d.Journal[i].Undo, "entry_name")
		}
		d.Suffixes = nil
	}); err != nil {
		t.Fatal(err)
	}
	must(r.apply(req))
	if got := k.entryURL(t, r, "homeassistant"); got != testBase+"/api/mcp" {
		t.Fatalf("homeassistant = %q", got)
	}
	for _, n := range []string{cabinName, "homeassistant-2"} {
		if k.entryURL(t, r, n) != "" {
			t.Fatalf("a second entry %s was added for the same Home Assistant", n)
		}
	}
	if s := r.e.store.Get().Suffixes[testBase]; s != "" {
		t.Fatalf("stored suffix %q, want empty", s)
	}
	for _, j := range configEntries(r, k) {
		if n := j.Undo["entry_name"]; n != "" && n != "homeassistant" {
			t.Fatalf("journal entry_name %q", n)
		}
	}
}

func TestConnect_OldJournalSameHAUpdates(t *testing.T) { oldJournalSameHAUpdates(t, kindAnti) }

func TestConnect_OldJournalSameHAUpdates_Codex(t *testing.T) { oldJournalSameHAUpdates(t, kindCodex) }

func oursForOtherHAKept(t *testing.T, k suffixKind) {
	r := newRig(t)
	r.toConnect() // Home Assistant X, location "Home"
	req := api.ConnectRequest{Assistants: []api.AssistantID{k.id}}
	must(r.apply(req))
	if k.entryURL(t, r, "homeassistant") != testBase+"/api/mcp" {
		t.Fatal("first run did not write homeassistant")
	}
	b := newFakeHAOS()
	b.base = otherBase
	b.facts.LocationName = "Cabin"
	r.toConnectAt("192.168.1.21", b)
	p := must(r.e.ConnectPlan(context.Background(), req))
	if row := configRow(t, p.Changes, k.path(r)); row.Text != "change.config_file.add_beside.plan" || row.Params["name"] != cabinName {
		t.Fatalf("plan row %+v", row)
	}
	must(r.apply(req))
	if got := k.entryURL(t, r, "homeassistant"); got != testBase+"/api/mcp" {
		t.Fatalf("the program's entry for the first Home Assistant changed to %q", got)
	}
	if got := k.entryURL(t, r, cabinName); got != otherBase+"/api/mcp" {
		t.Fatalf("%s = %q, want %q", cabinName, got, otherBase+"/api/mcp")
	}
	noPreviousCopy(t, r, k)
}

func TestConnect_OursForOtherHAKept(t *testing.T) { oursForOtherHAKept(t, kindAnti) }

func TestConnect_OursForOtherHAKept_Codex(t *testing.T) { oursForOtherHAKept(t, kindCodex) }

// A default location name ("Home") gets a number, not "-home".
func TestConnect_ForeignEntryDefaultLocationGetsNumber(t *testing.T) {
	r := newRig(t)
	r.toConnect() // location "Home"
	kindAnti.seedForeign(t, r)
	req := api.ConnectRequest{Assistants: []api.AssistantID{api.AssistantAntigravity}}
	must(r.apply(req))
	kindAnti.foreignIntact(t, r)
	if kindAnti.entryURL(t, r, "homeassistant-2") != testBase+"/api/mcp" {
		t.Fatalf("servers: %v", kindAnti.servers(t, r))
	}
}
