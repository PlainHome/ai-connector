package engine

// Tests for the Full level per Home Assistant (design 5.18, beta.2 task 3).
// Written from the requirement: what the program did not make is never changed;
// for a second Home Assistant the helper, the profile block, the key and the
// working folder get a suffix from the location name.

import (
	"context"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/plainhome/ai-connector/internal/api"
	"github.com/plainhome/ai-connector/internal/assistants"
	"github.com/plainhome/ai-connector/internal/full"
	"github.com/plainhome/ai-connector/internal/state"
)

const (
	suffixOldProfile = "# my own settings\n" +
		"export EDITOR=vi\n" +
		"# Home Assistant access (Raspberry Pi)\n" +
		"export HA_HOST=\"192.0.2.10\"\n" +
		"export HA_URL=\"http://192.0.2.10:8123\"\n" +
		"export HA_TOKEN=\"test-token-not-real\"\n" +
		"ha_ssh() { ssh -i \"$HOME/.ssh/ha\" -p 22 -o IdentitiesOnly=yes \"root@$HA_HOST\" \"$@\"; }\n"
	foreignKeyBody = "not a real key, a stand-in the program never made\n"
	cabinBase      = "http://192.0.2.21:8123"
	cabinAddr      = "192.0.2.21"
)

// echoParams makes the house rules and the global note print every parameter
// the engine hands them, on one line, so a test finds the entry name, the
// location and the address whatever the parameters are called.
func echoParams(fr *fullRig) {
	line := func(p map[string]string) string {
		var ks []string
		for k := range p {
			ks = append(ks, k)
		}
		sort.Strings(ks)
		var b strings.Builder
		for _, k := range ks {
			b.WriteString(k + "=[" + p[k] + "] ")
		}
		return b.String()
	}
	fr.e.opts.Rules = func(lang string, p map[string]string) string { return "# House rules\n" + line(p) + "\n" }
	fr.e.opts.GlobalNote = func(lang string, p map[string]string) string { return "Note: " + line(p) }
	fr.e.opts.GlobalNoteTemplates = nil
}

// cabinHA connects the rig to a second Home Assistant called "Cabin".
func cabinHA(fr *fullRig) {
	b := newFakeHAOS()
	b.base = cabinBase
	b.facts.LocationName = "Cabin"
	fr.toConnectAt(cabinAddr, b)
}

func mustApplyOK(t *testing.T, fr *fullRig, req api.ConnectRequest) {
	t.Helper()
	res := must(fr.apply(req))
	for _, c := range res.Changes {
		if !c.OK {
			t.Fatalf("%s %s: %s", c.Kind, c.Target, c.Error)
		}
	}
}

// testAddr is the rig's own Home Assistant address (testBase without scheme and port).
var testAddr = strings.TrimSuffix(strings.TrimPrefix(testBase, "http://"), ":8123")

func countIn(s, sub string) int { return strings.Count(s, sub) }

// The real case (Mac, 2026-12-04): ~/.profile, the key, and ~/ha-config come from
// an older program version for another Home Assistant, with no journal here.
func TestFull_SecondHAOwnFolderAndKey(t *testing.T) {
	fr := newFullRig(t)
	echoParams(fr)
	ctx := context.Background()
	must(struct{}{}, os.MkdirAll(fr.sshDir(), 0o700))
	foreignKey := filepath.Join(fr.sshDir(), "ha")
	must(struct{}{}, os.WriteFile(foreignKey, []byte(foreignKeyBody), 0o600))
	must(struct{}{}, os.MkdirAll(fr.workdir(), 0o755))
	foreignFile := filepath.Join(fr.workdir(), "configuration.yaml")
	must(struct{}{}, os.WriteFile(foreignFile, []byte("homeassistant:\n  name: Pi\n"), 0o644))
	must(struct{}{}, os.WriteFile(fr.profilePath(), []byte(suffixOldProfile), 0o600))
	cabinHA(fr)

	// the plan names the new places before anything is written
	rows := fullRows(must(fr.e.ConnectPlan(ctx, fullReq(api.AssistantCodex))).Changes)
	var targets []string
	for _, r := range rows {
		targets = append(targets, r.Target)
	}
	joined := strings.Join(targets, "\n")
	for _, want := range []string{"ha-cabin", "ha-config-cabin"} {
		if !strings.Contains(joined, want) {
			t.Errorf("no plan row names %s: %v", want, targets)
		}
	}

	mustApplyOK(t, fr, fullReq(api.AssistantCodex))

	// the originals: byte for byte
	if b, _ := os.ReadFile(foreignKey); string(b) != foreignKeyBody {
		t.Error("the foreign key file was changed")
	}
	if _, err := os.Stat(foreignKey + ".pub"); err == nil {
		t.Error("a public key appeared beside the foreign key")
	}
	if b, _ := os.ReadFile(foreignFile); string(b) != "homeassistant:\n  name: Pi\n" {
		t.Error("the foreign configuration file was changed")
	}
	ents, _ := os.ReadDir(fr.workdir())
	if len(ents) != 1 {
		t.Errorf("the foreign folder got %d entries, want 1", len(ents))
	}
	// the new ones
	if _, _, err := full.LoadKey(filepath.Join(fr.sshDir(), "ha-cabin")); err != nil {
		t.Errorf("no key ha-cabin: %v", err)
	}
	if _, err := os.Stat(filepath.Join(fr.sshDir(), "ha-cabin.pub")); err != nil {
		t.Errorf("no ha-cabin.pub: %v", err)
	}
	cabinDir := filepath.Join(fr.home, "ha-config-cabin")
	if b, err := os.ReadFile(filepath.Join(cabinDir, "configuration.yaml")); err != nil || !strings.Contains(string(b), "name: Home") {
		t.Errorf("ha-config-cabin not filled from the new Home Assistant: %v %q", err, b)
	}
	// the profile
	prof := string(fr.readFile(fr.profilePath()))
	if !strings.HasPrefix(prof, suffixOldProfile) {
		t.Fatal("the old profile lines changed")
	}
	for _, want := range []string{"ha_ssh_cabin()", "export HA_URL_CABIN=\"" + cabinBase + "\"", "export HA_HOST_CABIN=", "export HA_TOKEN_CABIN=", "$HOME/.ssh/ha-cabin"} {
		if !strings.Contains(prof, want) {
			t.Errorf("profile lacks %q", want)
		}
	}
	for _, pre := range []string{"export HA_HOST=", "export HA_URL=", "export HA_TOKEN=", "ha_ssh()"} {
		if n := countIn(prof, pre); n != 1 {
			t.Errorf("%q appears %d times in the profile, want 1", pre, n)
		}
	}
	// the house rules in the new folder name the entry, the location and the address
	rules := string(fr.readFile(filepath.Join(cabinDir, "AGENTS.md")))
	for _, want := range []string{"homeassistant-cabin", "Cabin", cabinAddr} {
		if !strings.Contains(rules, want) {
			t.Errorf("the house rules in ha-config-cabin do not name %q:\n%s", want, rules)
		}
	}
	// and so does the note in the assistant's own file
	note := string(fr.readFile(filepath.Join(fr.home, ".codex", "AGENTS.md")))
	for _, want := range []string{"homeassistant-cabin", "Cabin", cabinAddr} {
		if !strings.Contains(note, want) {
			t.Errorf("the global note does not name %q:\n%s", want, note)
		}
	}
}

// A second Home Assistant after a first run of this same program: the first one's
// items are the program's own, and stay exactly as they are.
func TestFull_SecondHAAfterFirstLeavesFirstByteForByte(t *testing.T) {
	fr := newFullRig(t)
	mustApplyOK(t, fr, fullReq())
	first := snapshot(t, fr.home)
	cabinHA(fr)
	mustApplyOK(t, fr, fullReq())
	after := snapshot(t, fr.home)
	for _, rel := range []string{".ssh/ha", ".ssh/ha.pub", ".ssh/ha_known_hosts", "ha-config/configuration.yaml"} {
		k := filepath.Join(fr.home, rel)
		if first[k] != after[k] {
			t.Errorf("%s changed", rel)
		}
	}
	prof := string(fr.readFile(fr.profilePath()))
	if countIn(prof, "ha_ssh()") != 1 || countIn(prof, "export HA_URL=") != 1 || !strings.Contains(prof, "ha_ssh_cabin()") {
		t.Errorf("profile:\n%s", strings.ReplaceAll(prof, "HA_TOKEN", "T"))
	}
	if _, err := os.Stat(filepath.Join(fr.home, "ha-config-cabin", "configuration.yaml")); err != nil {
		t.Errorf("no ha-config-cabin: %v", err)
	}
}

// A re-run for the same Home Assistant (beta.1 wrote the plain names and has no
// stored suffix) keeps the plain names, even if the location was renamed since.
func TestFull_SameHAKeepsPlainNames(t *testing.T) {
	fr := newFullRig(t)
	mustApplyOK(t, fr, fullReq())
	// as beta.1 left it: no stored suffix
	must(struct{}{}, fr.e.store.Update(func(d *state.Data) { d.Suffixes = nil }))
	fr.f.facts.LocationName = "Cabin"
	fr.toConnectAt(testAddr, fr.f)
	rows := fullRows(must(fr.e.ConnectPlan(context.Background(), fullReq())).Changes)
	for _, r := range rows {
		if strings.Contains(r.Target, "cabin") || strings.Contains(r.Text, "add_beside") {
			t.Errorf("plan row uses a new name: %+v", r)
		}
	}
	mustApplyOK(t, fr, fullReq())
	prof := string(fr.readFile(fr.profilePath()))
	if strings.Contains(prof, "_CABIN") || strings.Contains(prof, "ha_ssh_cabin") || countIn(prof, "# >>> plainhome-ai-connector") != 1 || !strings.Contains(prof, "ha_ssh()") {
		t.Errorf("profile:\n%s", strings.ReplaceAll(prof, "HA_TOKEN", "T"))
	}
	for _, p := range []string{filepath.Join(fr.home, "ha-config-cabin"), filepath.Join(fr.sshDir(), "ha-cabin"), filepath.Join(fr.sshDir(), "ha-cabin.pub")} {
		if _, err := os.Stat(p); err == nil {
			t.Errorf("%s exists", p)
		}
	}
	if _, err := os.Stat(filepath.Join(fr.sshDir(), "ha")); err != nil {
		t.Error("the plain key is gone")
	}
}

// itemTaken: a suffix is taken when something the program did not make for this
// Home Assistant already holds the Full level's names.
func TestItemTaken_FullLevelNames(t *testing.T) {
	seeds := []struct {
		name   string
		suffix string
		seed   func(t *testing.T, r *fullRig)
	}{
		{"profile function", "", func(t *testing.T, r *fullRig) {
			must(struct{}{}, os.WriteFile(r.profilePath(), []byte("ha_ssh() { echo hi; }\n"), 0o600))
		}},
		{"profile token", "", func(t *testing.T, r *fullRig) {
			must(struct{}{}, os.WriteFile(r.profilePath(), []byte("export HA_TOKEN=\"test-token-not-real\"\n"), 0o600))
		}},
		{"profile function suffixed", "-cabin", func(t *testing.T, r *fullRig) {
			must(struct{}{}, os.WriteFile(r.profilePath(), []byte("ha_ssh_cabin() { echo hi; }\n"), 0o600))
		}},
		{"profile token suffixed", "-cabin", func(t *testing.T, r *fullRig) {
			must(struct{}{}, os.WriteFile(r.profilePath(), []byte("export HA_TOKEN_CABIN=\"test-token-not-real\"\n"), 0o600))
		}},
		{"key", "", func(t *testing.T, r *fullRig) {
			must(struct{}{}, os.MkdirAll(r.sshDir(), 0o700))
			must(struct{}{}, os.WriteFile(filepath.Join(r.sshDir(), "ha"), []byte(foreignKeyBody), 0o600))
		}},
		{"key suffixed", "-cabin", func(t *testing.T, r *fullRig) {
			must(struct{}{}, os.MkdirAll(r.sshDir(), 0o700))
			must(struct{}{}, os.WriteFile(filepath.Join(r.sshDir(), "ha-cabin"), []byte(foreignKeyBody), 0o600))
		}},
		{"folder", "", func(t *testing.T, r *fullRig) {
			must(struct{}{}, os.MkdirAll(r.workdir(), 0o755))
			must(struct{}{}, os.WriteFile(filepath.Join(r.workdir(), "x.yaml"), []byte("a: 1\n"), 0o644))
		}},
		{"folder suffixed", "-cabin", func(t *testing.T, r *fullRig) {
			d := filepath.Join(r.home, "ha-config-cabin")
			must(struct{}{}, os.MkdirAll(d, 0o755))
			must(struct{}{}, os.WriteFile(filepath.Join(d, "x.yaml"), []byte("a: 1\n"), 0o644))
		}},
	}
	for _, s := range seeds {
		t.Run(s.name, func(t *testing.T) {
			fr := newFullRig(t)
			taken := fr.e.itemTaken(testBase)
			if taken(s.suffix) {
				t.Fatalf("suffix %q taken on a clean computer", s.suffix)
			}
			s.seed(t, fr)
			if !taken(s.suffix) {
				t.Errorf("suffix %q not reported taken", s.suffix)
			}
			// the other suffix is not affected
			other := "-cabin"
			if s.suffix != "" {
				other = ""
			}
			if fr.e.itemTaken(testBase)(other) {
				t.Errorf("suffix %q reported taken by a seed for %q", other, s.suffix)
			}
		})
	}
	t.Run("empty folder is not taken", func(t *testing.T) {
		fr := newFullRig(t)
		must(struct{}{}, os.MkdirAll(fr.workdir(), 0o755))
		if fr.e.itemTaken(testBase)("") {
			t.Error("an empty ~/ha-config counts as taken")
		}
	})
	t.Run("the program's own items for this Home Assistant are not taken", func(t *testing.T) {
		fr := newFullRig(t)
		mustApplyOK(t, fr, fullReq())
		if fr.e.itemTaken(testBase)("") {
			t.Error("the program's own profile block, key and folder count as foreign for the same Home Assistant")
		}
		if !fr.e.itemTaken(cabinBase)("") {
			t.Error("the first Home Assistant's items are not reported taken for another Home Assistant")
		}
	})
}

// What used to be a refusal is now a suffix: foreign items under the plain
// names make the run continue under its own names, and the foreign items stay.
func TestFull_ForeignItemsGetASuffixInsteadOfRefusing(t *testing.T) {
	t.Run("both key names taken", func(t *testing.T) {
		fr := newFullRig(t)
		must(struct{}{}, os.MkdirAll(fr.sshDir(), 0o700))
		ha, pc := filepath.Join(fr.sshDir(), "ha"), filepath.Join(fr.sshDir(), "plainhome-ai-connector.pub")
		must(struct{}{}, os.WriteFile(ha, []byte("someone's\n"), 0o600))
		must(struct{}{}, os.WriteFile(pc, []byte("other\n"), 0o644))
		mustApplyOK(t, fr, fullReq())
		if b, _ := os.ReadFile(ha); string(b) != "someone's\n" {
			t.Error("foreign key changed")
		}
		if b, _ := os.ReadFile(pc); string(b) != "other\n" {
			t.Error("foreign file changed")
		}
		if _, _, err := full.LoadKey(filepath.Join(fr.sshDir(), "ha-2")); err != nil {
			t.Errorf("no key ha-2: %v", err)
		}
	})
	t.Run("profile block nobody journalled and not of the program's shape", func(t *testing.T) {
		fr := newFullRig(t)
		b, err := full.ProfileBlock(full.ProfileVars{Host: "h", URL: "http://h:8123", Token: "abc", KeyPath: "$HOME/.ssh/ha", KnownHostsPath: "$HOME/.ssh/ha_known_hosts", User: "root", Port: 22})
		must(struct{}{}, err)
		foreign := strings.Replace(b, "export HA_URL", "touch /tmp/x\nexport HA_URL", 1)
		must(struct{}{}, os.WriteFile(fr.profilePath(), []byte(foreign), 0o600))
		mustApplyOK(t, fr, fullReq())
		got := string(fr.readFile(fr.profilePath()))
		if !strings.HasPrefix(got, foreign) || !strings.Contains(got, "ha_ssh_2()") {
			t.Errorf("profile:\n%s", strings.ReplaceAll(got, "HA_TOKEN", "T"))
		}
	})
}

// The note in each assistant's own instructions file follows the same rule: a
// second Home Assistant's note is its own block (markers carry the suffix) and
// the first one's block stays byte for byte.
func TestFull_SecondHANoteIsOwnBlock(t *testing.T) {
	fr := newFullRig(t)
	echoParams(fr)
	files := map[string]string{
		"claude": filepath.Join(fr.home, ".claude", "CLAUDE.md"),
		"codex":  filepath.Join(fr.home, ".codex", "AGENTS.md"),
		"gemini": filepath.Join(fr.home, ".gemini", "GEMINI.md"),
	}
	mustApplyOK(t, fr, fullReq())
	first := map[string]string{}
	for k, p := range files {
		first[k] = string(fr.readFile(p))
		if countIn(first[k], "<!-- >>> plainhome-ai-connector (managed") != 1 {
			t.Fatalf("%s: first run wrote no plain block:\n%s", k, first[k])
		}
	}
	cabinHA(fr)
	mustApplyOK(t, fr, fullReq())
	for k, p := range files {
		got := string(fr.readFile(p))
		if !strings.HasPrefix(got, first[k]) {
			t.Errorf("%s: the first Home Assistant's block (or what came before it) changed", k)
			continue
		}
		added := got[len(first[k]):]
		if countIn(added, "<!-- >>> plainhome-ai-connector-cabin (managed") != 1 || countIn(added, "<!-- <<< plainhome-ai-connector-cabin -->") != 1 {
			t.Errorf("%s: no own block with suffixed markers:\n%s", k, added)
		}
		for _, want := range []string{"homeassistant-cabin", "Cabin", cabinAddr, "ha-config-cabin"} {
			if !strings.Contains(added, want) {
				t.Errorf("%s: the new block does not name %q", k, want)
			}
		}
		if countIn(got, "<!-- >>> plainhome-ai-connector (managed") != 1 {
			t.Errorf("%s: the plain block was duplicated or lost", k)
		}
	}
}

// Everything that acts on the working folder uses the folder of the Home
// Assistant the person is on: open, delete, and the "still in use" check.
func TestFull_FolderActionsUseSuffixedFolder(t *testing.T) {
	fr := newFullRig(t)
	var opened []string
	fr.e.openFolder = func(env assistants.Env, dir string) error { opened = append(opened, dir); return nil }
	mustApplyOK(t, fr, fullReq())
	cabinHA(fr)
	mustApplyOK(t, fr, fullReq())
	plainDir, cabinDir := fr.workdir(), filepath.Join(fr.home, "ha-config-cabin")

	// open: the folder of the Home Assistant now connected
	if _, err := fr.e.FolderOpen(); err != nil || len(opened) != 1 || opened[0] != cabinDir {
		t.Fatalf("open (cabin): %v %v", err, opened)
	}
	// delete: refused while the cabin's login key or profile block is live, nothing touched
	if _, err := fr.e.FolderDelete(); keyOf(err) != keyFolderLive {
		t.Fatalf("delete while the cabin is live: %v", err)
	}
	if fileGone(filepath.Join(cabinDir, "configuration.yaml")) || fileGone(filepath.Join(plainDir, "configuration.yaml")) {
		t.Fatal("a folder was touched")
	}
	// the live check is per Home Assistant: the first one's Full access ending changes nothing here
	endFull := func(base string) {
		must(struct{}{}, fr.e.store.Update(func(d *state.Data) {
			for i := range d.Journal {
				if j := &d.Journal[i]; (j.Kind == kindProfile || j.Kind == kindSSHKey) && j.Undo["base_url"] == base {
					j.Undone = true
				}
			}
		}))
	}
	endFull(testBase)
	if _, err := fr.e.FolderDelete(); keyOf(err) != keyFolderLive {
		t.Fatalf("the first Home Assistant's end let the cabin's folder go: %v", err)
	}
	// the cabin's ends: now its folder, and only its folder, can be deleted
	endFull(cabinBase)
	if v, err := fr.e.FolderDelete(); err != nil || !v.OK {
		t.Fatalf("delete (cabin): %v %v", err, v)
	}
	if _, err := os.Lstat(cabinDir); err == nil {
		t.Error("ha-config-cabin is still there")
	}
	if fileGone(filepath.Join(plainDir, "configuration.yaml")) {
		t.Error("the first Home Assistant's folder was deleted")
	}
	// back on the first Home Assistant: open shows the plain folder
	fr.toConnectAt(testAddr, newFakeHAOS())
	opened = nil
	if _, err := fr.e.FolderOpen(); err != nil || len(opened) != 1 || opened[0] != plainDir {
		t.Fatalf("open (first): %v %v", err, opened)
	}
}
