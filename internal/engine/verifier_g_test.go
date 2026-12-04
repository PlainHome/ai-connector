package engine

// Verifier findings G4 and G5 (progress.md "Gemini verify"). Fixtures: 192.0.2.x only.

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/plainhome/ai-connector/internal/api"
	"github.com/plainhome/ai-connector/internal/assistants"
	"github.com/plainhome/ai-connector/internal/state"
)

// G4: the plan chose "-2" because "" is taken; before the apply something foreign takes
// "-2". The apply refuses with the plan-changed error and writes nothing. "stored-empty"
// is a stored "" (left by an earlier plan or run) that the plan replaced; "none" is a first choice.
func TestG4_SuffixTakenBetweenPlanAndApplyRefuses(t *testing.T) {
	foreignKey := func(t *testing.T, fr *fullRig) {
		_ = os.MkdirAll(fr.sshDir(), 0o700)
		_ = os.WriteFile(filepath.Join(fr.sshDir(), "ha"), []byte(foreignKeyBody), 0o600)
	}
	cases := []struct {
		name     string
		withFull bool
		seedPlan func(t *testing.T, fr *fullRig)
		takeTwo  func(t *testing.T, fr *fullRig)
	}{
		{"assistant entry", false,
			func(t *testing.T, fr *fullRig) { kindAnti.seedForeign(t, fr.rig) },
			func(t *testing.T, fr *fullRig) {
				p := kindAnti.path(fr.rig)
				b := strings.Replace(string(fr.readFile(p)), `"homeassistant": {`, `"homeassistant-2": {"serverUrl": "`+foreignURL+`"},
		"homeassistant": {`, 1)
				if err := os.WriteFile(p, []byte(b), 0o600); err != nil {
					t.Fatal(err)
				}
			}},
		{"profile function", true, foreignKey,
			func(t *testing.T, fr *fullRig) {
				if err := os.WriteFile(fr.profilePath(), []byte("ha_ssh_2() { echo hi; }\n"), 0o600); err != nil {
					t.Fatal(err)
				}
			}},
		{"folder", true, foreignKey,
			func(t *testing.T, fr *fullRig) {
				d := filepath.Join(fr.home, "ha-config-2")
				_ = os.MkdirAll(d, 0o755)
				if err := os.WriteFile(filepath.Join(d, "x.yaml"), []byte("a: 1\n"), 0o644); err != nil {
					t.Fatal(err)
				}
			}},
	}
	for _, c := range cases {
		for _, stored := range []bool{false, true} {
			name := c.name + "/none"
			if stored {
				name = c.name + "/stored-empty"
			}
			t.Run(name, func(t *testing.T) {
				fr := newFullRig(t)
				ctx := context.Background()
				c.seedPlan(t, fr)
				if stored {
					if err := fr.e.store.Update(func(d *state.Data) { d.Suffixes = map[string]string{testBase: ""} }); err != nil {
						t.Fatal(err)
					}
				}
				req := fwReq(c.withFull)
				p := must(fr.e.ConnectPlan(ctx, req))
				c.takeTwo(t, fr)
				before := snapshot(t, fr.home)
				writes := fr.f.writes
				req.PlanID = p.PlanID
				_, err := fr.e.ConnectApply(ctx, req)
				if keyOf(err) != keyPlanChanged {
					t.Fatalf("apply: %q, want %q (the suffix was used although something took it)", keyOf(err), keyPlanChanged)
				}
				if fr.f.writes != writes {
					t.Errorf("Home Assistant got %d writes", fr.f.writes-writes)
				}
				sameSnapshot(t, before, snapshot(t, fr.home))
			})
		}
	}
}

// G5: A is connected under the plain names; with the wizard signed in to B the
// Assistants view must not call A's plain entry B's own.
func TestG5_AssistantsViewDoesNotShowAnotherHAsEntryAsOurs(t *testing.T) {
	for _, stored := range []string{"unchosen", "-2"} {
		t.Run(stored, func(t *testing.T) {
			r := newRig(t)
			r.toConnect() // A: testBase
			req := api.ConnectRequest{Assistants: []api.AssistantID{api.AssistantAntigravity, api.AssistantCodex}}
			must(r.apply(req))
			b := newFakeHAOS()
			b.base = fwYBase
			b.facts.LocationName = "Lake"
			r.toConnectAt(fwYAddr, b)
			if stored != "unchosen" {
				if err := r.e.store.Update(func(d *state.Data) { d.Suffixes[fwYBase] = stored }); err != nil {
					t.Fatal(err)
				}
			}
			res, err := r.e.Assistants()
			if err != nil {
				t.Fatal(err)
			}
			seen := 0
			for _, a := range res.Assistants {
				if a.ID != api.AssistantAntigravity && a.ID != api.AssistantCodex {
					continue
				}
				seen++
				if a.Entry == api.EntryOurs {
					t.Errorf("%s: B is shown as already connected (entry %q) because of A's entry", a.ID, a.Entry)
				}
			}
			if seen != 2 {
				t.Fatalf("saw %d assistants", seen)
			}
		})
	}
}

// racyFiles counts Names calls and, once more than `after` calls were made (the plan
// of the apply was built), lets a foreign entry appear first: something taking the
// chosen suffix after the plan was checked. If no Names call happens before the first
// write, it appears at the write.
type racyFiles struct {
	configFiles
	calls, after int
	fire         func()
	fired        bool
}

func (r *racyFiles) trip() {
	if !r.fired && r.fire != nil {
		r.fired = true
		r.fire()
	}
}

func (r *racyFiles) Names(a assistants.Assistant) ([]string, error) {
	r.calls++
	if r.calls > r.after {
		r.trip()
	}
	return r.configFiles.Names(a)
}

func (r *racyFiles) Write(a assistants.Assistant, e assistants.Entry, o writeOptions) (writeResult, error) {
	r.trip()
	return r.configFiles.Write(a, e, o)
}

// G4, the race itself: the suffix is free while the apply rebuilds the plan, and taken
// right after. The apply must check again before it writes, and refuse with plan_changed.
func TestG4_SuffixTakenAfterTheApplyBuiltItsPlanRefuses(t *testing.T) {
	for _, stored := range []bool{false, true} {
		name := "none"
		if stored {
			name = "stored-empty"
		}
		t.Run(name, func(t *testing.T) {
			r := newRig(t)
			r.toConnect()
			ctx := context.Background()
			kindAnti.seedForeign(t, r) // "" is taken
			if stored {
				if err := r.e.store.Update(func(d *state.Data) { d.Suffixes = map[string]string{testBase: ""} }); err != nil {
					t.Fatal(err)
				}
			}
			rf := &racyFiles{configFiles: r.e.files}
			r.e.files = rf
			req := api.ConnectRequest{Assistants: []api.AssistantID{api.AssistantAntigravity}}
			p := must(r.e.ConnectPlan(ctx, req))
			n := rf.calls // Names calls of one plan build
			rf.calls, rf.after = 0, n
			path := kindAnti.path(r)
			rf.fire = func() {
				b := strings.Replace(string(r.readFile(path)), `"homeassistant": {`, `"homeassistant-2": {"serverUrl": "`+foreignURL+`"},
		"homeassistant": {`, 1)
				if err := os.WriteFile(path, []byte(b), 0o600); err != nil {
					t.Error(err)
				}
			}
			req.PlanID = p.PlanID
			_, err := r.e.ConnectApply(ctx, req)
			if keyOf(err) != keyPlanChanged {
				t.Fatalf("apply: %q, want %q (the suffix was used although something took it after the plan was checked)", keyOf(err), keyPlanChanged)
			}
			if got := kindAnti.entryURL(t, r, "homeassistant-2"); got != foreignURL {
				t.Errorf("the entry homeassistant-2 now points at %q", got)
			}
			for _, j := range r.e.store.Get().Journal {
				if j.Kind == kindConfigFile {
					t.Errorf("a config file entry was journalled: %v", j.Params)
				}
			}
		})
	}
}
