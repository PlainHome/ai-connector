package engine

// Windows proof step 3: "Undo everything" acts only on the Home Assistant the
// program is connected to. Per-machine items journalled for another Home
// Assistant are left byte for byte and reported as other-host. Entries without a
// base_url (older versions) keep being undone. Fixtures: 192.0.2.x only.

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"github.com/plainhome/ai-connector/internal/api"
	"github.com/plainhome/ai-connector/internal/state"
)

func ucFiles(fr *fullRig, withFull bool) []string {
	fs := []string{kindAnti.path(fr.rig), kindCodex.path(fr.rig)}
	if withFull {
		fs = append(fs, fr.profilePath(), filepath.Join(fr.sshDir(), "ha"), filepath.Join(fr.sshDir(), "ha.pub"),
			filepath.Join(fr.home, ".codex", "AGENTS.md"), filepath.Join(fr.home, ".gemini", "GEMINI.md"))
	}
	return fs
}

func undoEverythingKeepsOtherHA(t *testing.T, withFull bool) {
	fr := newFullRig(t)
	ctx := context.Background()
	xf := fr.f // A: testBase
	req := fwReq(withFull)
	before := fwRead(t, ucFiles(fr, withFull))
	mustApplyOK(t, fr, req)
	afterA := fwRead(t, ucFiles(fr, withFull))

	b := newFakeHAOS()
	b.base = fwYBase
	b.facts.LocationName = "Lake"
	fr.toConnectAt(fwYAddr, b)
	mustApplyOK(t, fr, req)

	// every per-machine entry of A that is still live
	var aIDs []string
	for _, j := range fr.e.store.Get().Journal {
		if j.Undone || j.Undo["base_url"] != testBase {
			continue
		}
		switch j.Kind {
		case kindConfigFile, kindProfile, kindSSHKey, kindInstructions:
			aIDs = append(aIDs, j.ID)
		}
	}
	if len(aIDs) == 0 {
		t.Fatal("no per-machine journal entries for A")
	}

	res, err := fr.e.Undo(ctx, nil) // "Undo everything", connected to B
	if err != nil {
		t.Fatal(err)
	}
	got := fwRead(t, ucFiles(fr, withFull))
	for p, want := range afterA {
		if got[p] != want {
			t.Errorf("undo everything as B changed A's %s:\n%s", filepath.Base(p), strings.ReplaceAll(got[p], "HA_TOKEN", "T"))
		}
	}
	for _, id := range aIDs {
		var found bool
		for _, r := range res.Results {
			if r.ID == id {
				found = true
				if r.Error != keyUndoOtherHost {
					t.Errorf("A's entry %s: result %+v, want error %q", id, r, keyUndoOtherHost)
				}
			}
		}
		if !found {
			t.Errorf("A's entry %s is not in the results", id)
		}
	}

	// back on A: undo everything restores the files to before A
	fr.toConnectAt(testAddr, xf)
	if _, err := fr.e.Undo(ctx, nil); err != nil {
		t.Fatal(err)
	}
	got = fwRead(t, ucFiles(fr, withFull))
	for _, k := range []suffixKind{kindAnti, kindCodex} {
		p := k.path(fr.rig)
		if got[p] != before[p] {
			t.Errorf("after undo as A, %s is not what it was before A", k.rel)
		}
	}
	if withFull {
		for _, p := range []string{filepath.Join(fr.sshDir(), "ha"), filepath.Join(fr.sshDir(), "ha.pub")} {
			if got[p] != "<missing>" {
				t.Errorf("A's key %s is still there", filepath.Base(p))
			}
		}
		if strings.Contains(got[fr.profilePath()], testBase) {
			t.Errorf("A's profile block is still there")
		}
	}
}

func TestUndoEverything_StaysWithConnectedHA_Basic(t *testing.T) {
	undoEverythingKeepsOtherHA(t, false)
}

func TestUndoEverything_StaysWithConnectedHA_Full(t *testing.T) { undoEverythingKeepsOtherHA(t, true) }

// Entries without a base_url (written by older versions) are still undone.
func TestUndoEverything_LegacyEntryWithoutBaseURLIsUndone(t *testing.T) {
	fr := newFullRig(t)
	xf := fr.f
	req := fwReq(false)
	before := fwRead(t, ucFiles(fr, false))
	mustApplyOK(t, fr, req)
	if err := fr.e.store.Update(func(d *state.Data) {
		for i := range d.Journal {
			if d.Journal[i].Kind == kindConfigFile {
				delete(d.Journal[i].Undo, "base_url")
			}
		}
	}); err != nil {
		t.Fatal(err)
	}
	b := newFakeHAOS()
	b.base = fwYBase
	fr.toConnectAt(fwYAddr, b)
	if _, err := fr.e.Undo(context.Background(), nil); err != nil {
		t.Fatal(err)
	}
	got := fwRead(t, ucFiles(fr, false))
	for p, want := range before {
		if got[p] != want {
			t.Errorf("a legacy entry was not undone: %s", filepath.Base(p))
		}
	}
	_ = xf
	_ = api.AssistantCodex
}

// Legacy entries of every per-machine kind (no base_url, as older versions wrote them) are
// still undone by "Undo everything" while connected to another Home Assistant.
func TestUndoEverything_LegacyPerMachineKindsWithoutBaseURLAreUndone(t *testing.T) {
	fr := newFullRig(t)
	echoParams(fr) // makes the global note and house rules real, so instructions entries exist
	req := fwReq(true)
	before := fwRead(t, ucFiles(fr, true))
	mustApplyOK(t, fr, req)
	kinds := map[string]int{}
	legacy := map[string]bool{}
	if err := fr.e.store.Update(func(d *state.Data) {
		for i := range d.Journal {
			switch d.Journal[i].Kind {
			case kindConfigFile, kindProfile, kindSSHKey, kindInstructions:
				kinds[d.Journal[i].Kind]++
				legacy[d.Journal[i].ID] = true
				delete(d.Journal[i].Undo, "base_url")
			}
		}
	}); err != nil {
		t.Fatal(err)
	}
	for _, k := range []string{kindConfigFile, kindProfile, kindSSHKey, kindInstructions} {
		if kinds[k] == 0 {
			t.Fatalf("the rig produced no %s entry", k)
		}
	}
	b := newFakeHAOS()
	b.base = fwYBase
	fr.toConnectAt(fwYAddr, b)
	res, err := fr.e.Undo(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range res.Results {
		if legacy[r.ID] && r.Error == keyUndoOtherHost {
			t.Errorf("a legacy entry was reported as other-host: %+v", r)
		}
	}
	got := fwRead(t, ucFiles(fr, true))
	for _, p := range []string{kindAnti.path(fr.rig), kindCodex.path(fr.rig)} {
		if got[p] != before[p] {
			t.Errorf("legacy config entry not undone: %s", filepath.Base(p))
		}
	}
	for _, p := range []string{filepath.Join(fr.sshDir(), "ha"), filepath.Join(fr.sshDir(), "ha.pub")} {
		if got[p] != "<missing>" {
			t.Errorf("legacy key %s not undone", filepath.Base(p))
		}
	}
	if strings.Contains(got[fr.profilePath()], "plainhome-ai-connector") {
		t.Error("legacy profile block not undone")
	}
	for _, p := range []string{filepath.Join(fr.home, ".codex", "AGENTS.md"), filepath.Join(fr.home, ".gemini", "GEMINI.md")} {
		if strings.Contains(got[p], "plainhome-ai-connector") {
			t.Errorf("legacy instructions note not undone in %s", filepath.Base(p))
		}
	}
}
