package engine

// Fix wave for the final review of beta.2 (C1, I1, minors 1, 3, 8). Written from the
// requirement (design 5.18): the program never overwrites another Home Assistant's
// connection or per-machine item; each Home Assistant gets its own suffix; undo
// restores exactly what was there. Fixtures use 192.0.2.x only.

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/plainhome/ai-connector/internal/api"
	"github.com/plainhome/ai-connector/internal/full"
	"github.com/plainhome/ai-connector/internal/ha"
	"github.com/plainhome/ai-connector/internal/state"
)

const (
	fwYAddr = "192.0.2.30"
	fwYBase = "http://192.0.2.30:8123"
)

func fwReq(withFull bool) api.ConnectRequest {
	if withFull {
		return fullReq(api.AssistantAntigravity, api.AssistantCodex)
	}
	r := fullRequest()
	r.Assistants = []api.AssistantID{api.AssistantAntigravity, api.AssistantCodex}
	return r
}

// fwYFiles are the files Home Assistant Y's items live in.
func fwYFiles(fr *fullRig, withFull bool) []string {
	fs := []string{kindAnti.path(fr.rig), kindCodex.path(fr.rig)}
	if withFull {
		fs = append(fs, fr.profilePath(), filepath.Join(fr.sshDir(), "ha"), filepath.Join(fr.sshDir(), "ha.pub"))
	}
	return fs
}

func fwRead(t *testing.T, ps []string) map[string]string {
	t.Helper()
	out := map[string]string{}
	for _, p := range ps {
		b, err := os.ReadFile(p)
		if err != nil {
			out[p] = "<missing>"
			continue
		}
		out[p] = string(b)
	}
	return out
}

// C1: plan for X without apply, apply for Y, then plan and apply for X.
func c1OtherHA(t *testing.T, withFull bool) {
	fr := newFullRig(t)
	ctx := context.Background()
	xf := fr.f // Home Assistant X: testBase, location "Home"
	req := fwReq(withFull)

	// 1. Review for X, no apply
	must(fr.e.ConnectPlan(ctx, req))

	// 2. Y: nothing there yet, apply
	y := newFakeHAOS()
	y.base = fwYBase
	y.facts.LocationName = "Lake"
	fr.toConnectAt(fwYAddr, y)
	mustApplyOK(t, fr, req)
	yFiles := fwYFiles(fr, withFull)
	afterY := fwRead(t, yFiles)
	for _, k := range []suffixKind{kindAnti, kindCodex} {
		if got := k.entryURL(t, fr.rig, "homeassistant"); got != fwYBase+"/api/mcp" {
			t.Fatalf("setup: Y's entry in %s is %q", k.rel, got)
		}
	}
	if withFull && !strings.Contains(afterY[fr.profilePath()], `export HA_URL="`+fwYBase+`"`) {
		t.Fatal("setup: Y's profile block is missing")
	}

	// 3. X again: plan and apply
	fr.toConnectAt(testAddr, xf)
	mustApplyOK(t, fr, req)

	// Y's items: untouched and still pointing at Y
	for _, k := range []suffixKind{kindAnti, kindCodex} {
		if got := k.entryURL(t, fr.rig, "homeassistant"); got != fwYBase+"/api/mcp" {
			t.Errorf("Y's entry %q in %s now points at %q (another Home Assistant's connection was overwritten)", "homeassistant", k.rel, got)
		}
	}
	if withFull {
		prof := string(fr.readFile(fr.profilePath()))
		if !strings.Contains(prof, `export HA_URL="`+fwYBase+`"`) {
			t.Errorf("Y's profile block no longer points at Y:\n%s", strings.ReplaceAll(prof, "HA_TOKEN", "T"))
		}
		if strings.Contains(prof, `export HA_URL="`+testBase+`"`) {
			t.Errorf("the plain profile block was repointed at X")
		}
		if got := fwRead(t, []string{filepath.Join(fr.sshDir(), "ha"), filepath.Join(fr.sshDir(), "ha.pub")}); got[filepath.Join(fr.sshDir(), "ha")] != afterY[filepath.Join(fr.sshDir(), "ha")] ||
			got[filepath.Join(fr.sshDir(), "ha.pub")] != afterY[filepath.Join(fr.sshDir(), "ha.pub")] {
			t.Error("Y's key ~/.ssh/ha was replaced")
		}
	}
	// X got its own suffixed names
	var named bool
	for n := range kindAnti.servers(t, fr.rig) {
		if strings.HasPrefix(n, "homeassistant-") && kindAnti.entryURL(t, fr.rig, n) == testBase+"/api/mcp" {
			named = true
		}
	}
	if !named {
		t.Errorf("no suffixed entry for X in the JSON file: %v", kindAnti.servers(t, fr.rig))
	}
	if txt := string(fr.readFile(kindCodex.path(fr.rig))); !strings.Contains(txt, "[mcp_servers.homeassistant-") {
		t.Errorf("no suffixed entry for X in the TOML file:\n%s", txt)
	}
	if withFull {
		if prof := string(fr.readFile(fr.profilePath())); !strings.Contains(prof, "HA_URL_") || !strings.Contains(prof, testBase) {
			t.Errorf("X has no own suffixed profile block")
		}
	}

	// (b) undo X's local changes: Y's items are exactly what they were after Y's apply
	var ids []string
	for _, j := range fr.e.store.Get().Journal {
		if j.Undone || j.Undo["base_url"] != testBase {
			continue
		}
		if j.Kind == kindConfigFile || j.Kind == kindProfile || j.Kind == kindSSHKey {
			ids = append(ids, j.ID)
		}
	}
	if len(ids) == 0 {
		t.Fatal("no journal entries for X")
	}
	if _, err := fr.e.Undo(ctx, ids); err != nil {
		t.Fatal(err)
	}
	got := fwRead(t, yFiles)
	for p, want := range afterY {
		if got[p] != want {
			t.Errorf("after undoing X, %s is not what Y left:\n%s", filepath.Base(p), strings.ReplaceAll(got[p], "HA_TOKEN", "T"))
		}
	}
}

func TestC1_OtherHAItemsSurviveLaterRun_Connect(t *testing.T) { c1OtherHA(t, false) }

func TestC1_OtherHAItemsSurviveLaterRun_Full(t *testing.T) { c1OtherHA(t, true) }

// C1 (c): building a plan alone must not change what is stored.
func TestC1_PlanAloneChangesNoState(t *testing.T) {
	for _, withFull := range []bool{false, true} {
		fr := newFullRig(t)
		before := fr.e.store.Get()
		must(fr.e.ConnectPlan(context.Background(), fwReq(withFull)))
		after := fr.e.store.Get()
		if len(after.Suffixes) != len(before.Suffixes) {
			t.Errorf("full=%v: a plan stored suffixes %v", withFull, after.Suffixes)
		}
		if len(after.Journal) != len(before.Journal) {
			t.Errorf("full=%v: a plan wrote journal entries", withFull)
		}
	}
}

// I1: leaving a way and entering it again must not make the Home Assistant that
// appeared in between "old".
func TestInstallReentryKeepsFirstSnapshot(t *testing.T) {
	for _, watchFirst := range []bool{false, true} {
		r := newInstallRig(t, "darwin")
		r.found = []api.Instance{{Name: "Home", BaseURL: nwHouse, Version: "2026.11.2"}}
		r.state[nwHouse] = ha.OnboardingDone
		nwStart(t, r)

		r.found = []api.Instance{
			{Name: "Home", BaseURL: nwHouse, Version: "2026.11.2"},
			{Name: "Home-2", BaseURL: nwMini, Version: "2026.12.0"},
		}
		r.state[nwMini] = ha.OnboardingOpen
		if watchFirst {
			nwWant(t, nwWatch(t, r), "Home-2/new", "Home/old")
		}
		ctx := context.Background()
		if _, err := r.e.InstallPlace(ctx, "", 0); err != nil { // "Choose another way"
			t.Fatal(err)
		}
		nwStart(t, r) // the way again, page 0
		nwWant(t, nwWatch(t, r), "Home-2/new", "Home/old")
	}
}

// Minor 1: "add beside" says an existing connection stays. It must not be used for an
// assistant file that has no `homeassistant` entry, even when the suffix is not empty
// because of another item (here: a foreign ha_ssh function in ~/.profile).
func TestMinor1_NoAddBesideWhereNoEntryExists(t *testing.T) {
	r := newRig(t)
	r.toConnect()
	if err := os.WriteFile(filepath.Join(r.home, ".profile"), []byte("ha_ssh() { echo hi; }\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	req := api.ConnectRequest{Assistants: []api.AssistantID{api.AssistantAntigravity, api.AssistantCodex}}
	p := must(r.e.ConnectPlan(context.Background(), req))
	for _, k := range []suffixKind{kindAnti, kindCodex} {
		row := configRow(t, p.Changes, k.path(r))
		if strings.HasPrefix(row.Text, "change.config_file.add_beside") {
			t.Errorf("%s has no homeassistant entry, but the row says one stays: %s", k.rel, row.Text)
		}
	}
	// mixed: a foreign entry in the Codex file only; the JSON file still has none
	kindCodex.seedForeign(t, r)
	r2 := must(r.e.ConnectPlan(context.Background(), req))
	if row := configRow(t, r2.Changes, kindAnti.path(r)); strings.HasPrefix(row.Text, "change.config_file.add_beside") {
		t.Errorf("JSON file without an entry got %s", row.Text)
	}
}

// Minor 3: an own-shape plain block nobody journaled, written for another address,
// counts as taken, so the plain names are not chosen for this Home Assistant.
func TestMinor3_UnjournaledOwnBlockOfOtherAddressIsTaken(t *testing.T) {
	fr := newFullRig(t)
	b, err := full.ProfileBlock(full.ProfileVars{Host: "192.0.2.77", URL: "http://192.0.2.77:8123", Token: "abc", KeyPath: "$HOME/.ssh/ha", KnownHostsPath: "$HOME/.ssh/ha_known_hosts", User: "root", Port: 22})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(fr.profilePath(), []byte(b), 0o600); err != nil {
		t.Fatal(err)
	}
	if !fr.e.itemTaken(testBase)("") {
		t.Error("a plain profile block for http://192.0.2.77:8123 does not count as taken for another Home Assistant")
	}
	// the same block for this very address is not a collision
	b2, _ := full.ProfileBlock(full.ProfileVars{Host: testAddr, URL: testBase, Token: "abc", KeyPath: "$HOME/.ssh/ha", KnownHostsPath: "$HOME/.ssh/ha_known_hosts", User: "root", Port: 22})
	if err := os.WriteFile(fr.profilePath(), []byte(b2), 0o600); err != nil {
		t.Fatal(err)
	}
	if fr.e.itemTaken(testBase)("") {
		t.Error("a plain block for this same address counts as taken")
	}
}

// Minor 8: a stored suffix whose entry name became foreign later is chosen again; the
// plan does not refuse and the foreign entry is not touched.
func TestMinor8_StoredSuffixThatBecameForeignIsRechosen(t *testing.T) {
	r := newRig(t)
	r.toConnect()
	if err := r.e.store.Update(func(d *state.Data) { d.Suffixes = map[string]string{testBase: "-cabin"} }); err != nil {
		t.Fatal(err)
	}
	p := kindAnti.path(r)
	s := strings.Replace(geminiJSON, `"context7": {`, `"homeassistant-cabin": {"serverUrl": "`+foreignURL+`"},
		"context7": {`, 1)
	if err := os.WriteFile(p, []byte(s), 0o600); err != nil {
		t.Fatal(err)
	}
	req := api.ConnectRequest{Assistants: []api.AssistantID{api.AssistantAntigravity}}
	if _, err := r.e.ConnectPlan(context.Background(), req); err != nil {
		t.Fatalf("the plan refuses (%v) instead of choosing another suffix", err)
	}
	must(r.apply(req))
	if got := kindAnti.entryURL(t, r, "homeassistant-cabin"); got != foreignURL {
		t.Errorf("the foreign entry now points at %q", got)
	}
	var found bool
	for n := range kindAnti.servers(t, r) {
		if kindAnti.entryURL(t, r, n) == testBase+"/api/mcp" {
			found = true
		}
	}
	if !found {
		t.Errorf("no entry for this Home Assistant: %v", kindAnti.servers(t, r))
	}
}
