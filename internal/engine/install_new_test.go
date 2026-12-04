package engine

// Beta.2 task 5, design 5.18: after an install, the new Home Assistant comes first.
// Written from the requirement: the program remembers which Home Assistants it could
// see when an install way started (state.Data.InstallSeen, InstallSeenOK) and marks
// each listed one "new", "old" or "".

import (
	"context"
	"errors"
	"net"
	"sync/atomic"
	"testing"

	"github.com/plainhome/ai-connector/internal/api"
	"github.com/plainhome/ai-connector/internal/ha"
	"github.com/plainhome/ai-connector/internal/state"
)

const (
	nwHouse = "http://192.0.2.10"
	nwMini  = "http://192.0.2.20"
	nwOther = "http://192.0.2.30"
)

func nwStart(t *testing.T, r *installRig) {
	t.Helper()
	if _, err := r.e.InstallPlace(context.Background(), "minipc", 0); err != nil {
		t.Fatalf("starting a way must not fail, whatever the search did: %v", err)
	}
}

func nwWatch(t *testing.T, r *installRig) []api.InstallInstance {
	t.Helper()
	v, err := r.e.InstallWatch(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return v.Found
}

func nwNames(f []api.InstallInstance) []string {
	var o []string
	for _, i := range f {
		o = append(o, i.Name+"/"+i.Mark)
	}
	return o
}

func nwWant(t *testing.T, got []api.InstallInstance, want ...string) {
	t.Helper()
	g := nwNames(got)
	if len(g) != len(want) {
		t.Fatalf("listed %v, want %v", g, want)
	}
	for i := range want {
		if g[i] != want[i] {
			t.Fatalf("listed %v, want %v", g, want)
		}
	}
}

// The Mac/mini PC case: the house was there at the start; the mini PC appears later.
func TestWatch_NewOneFirstOldOneMarked(t *testing.T) {
	r := newInstallRig(t, "darwin")
	r.found = []api.Instance{{Name: "Home", BaseURL: nwHouse, Version: "2026.11.2"}}
	r.state[nwHouse] = ha.OnboardingDone
	nwStart(t, r)

	r.found = []api.Instance{
		{Name: "Home", BaseURL: nwHouse, Version: "2026.11.2"},
		{Name: "Home-2", BaseURL: nwMini, Version: "2026.12.0"},
	}
	r.state[nwMini] = ha.OnboardingOpen
	got := nwWatch(t, r)
	nwWant(t, got, "Home-2/new", "Home/old")

	// once the new one has finished its first-time set-up it stays "new"
	r.state[nwMini] = ha.OnboardingDone
	nwWant(t, nwWatch(t, r), "Home-2/new", "Home/old")
}

// The first search failed (Local Network permission): nothing may be called "new" because of it.
func TestWatch_FailedSnapshotMarksNothing(t *testing.T) {
	r := newInstallRig(t, "darwin")
	r.derr = errors.New("502")
	nwStart(t, r)
	if d := openState(t, r); d.InstallSeenOK {
		t.Fatal("a failed search was stored as a good snapshot")
	}

	r.derr = nil
	r.found = []api.Instance{
		{Name: "Home", BaseURL: nwHouse, Version: "2026.11.2"},
		{Name: "Home-2", BaseURL: nwMini, Version: "2026.12.0"},
	}
	r.state[nwHouse] = ha.OnboardingDone
	r.state[nwMini] = ha.OnboardingOpen
	nwWant(t, nwWatch(t, r), "Home-2/new", "Home/")
}

func openState(t *testing.T, r *installRig) state.Data {
	t.Helper()
	s, err := state.Open(r.dir)
	if err != nil {
		t.Fatal(err)
	}
	return s.Get()
}

// A hit through homeassistant.local that was not in the snapshot and never onboarded is not "new".
func TestWatch_WellKnownNameHitIsNeverNew(t *testing.T) {
	r := newInstallRig(t, "linux")
	named := false
	r.e.opts.NameResolve = func(_ context.Context, host string) ([]net.IP, error) {
		if !named || host != "homeassistant.local" {
			return nil, errors.New("no such host")
		}
		return []net.IP{net.ParseIP("192.168.1.50")}, nil
	}
	r.e.probe = func(_ context.Context, base string) (ha.ProbeResult, error) {
		return ha.ProbeResult{BaseURL: base, Onboarded: true}, nil
	}
	nwStart(t, r) // the snapshot is good and empty: the name did not answer then
	if d := openState(t, r); d.InstallSeenOK {
		t.Fatalf("an empty snapshot counted as OK (%v)", d.InstallSeen)
	}

	named = true
	r.state["http://192.168.1.50:8123"] = ha.OnboardingDone
	r.found = []api.Instance{{Name: "Fresh", BaseURL: nwMini, Version: "2026.12.0"}}
	r.state[nwMini] = ha.OnboardingOpen
	got := nwWatch(t, r)
	if len(got) != 2 {
		t.Fatalf("listed %v", nwNames(got))
	}
	for _, f := range got {
		switch f.URL {
		case nwMini:
			if f.Mark != "new" {
				t.Errorf("the onboarding one is %q, want new", f.Mark)
			}
		default:
			if f.Mark != "" {
				t.Errorf("the name hit %s is %q, want empty", f.URL, f.Mark)
			}
		}
	}
	if got[0].URL != nwMini {
		t.Errorf("the new one is not first: %v", nwNames(got))
	}
}

// The snapshot is in the state file and survives a restart of the program.
func TestWatch_SnapshotSurvivesRestart(t *testing.T) {
	r := newInstallRig(t, "windows")
	r.found = []api.Instance{{Name: "Home", BaseURL: nwHouse, Version: "2026.11.2"}}
	r.state[nwHouse] = ha.OnboardingDone
	nwStart(t, r)
	d := openState(t, r)
	if !d.InstallSeenOK || len(d.InstallSeen) != 1 {
		t.Fatalf("on disk: %v ok %v", d.InstallSeen, d.InstallSeenOK)
	}

	e2 := r.restart()
	e2.opts.Discover = func(context.Context) ([]api.Instance, error) {
		return []api.Instance{
			{Name: "Home", BaseURL: nwHouse, Version: "2026.11.2"},
			{Name: "Home-2", BaseURL: nwMini, Version: "2026.12.0"},
		}, nil
	}
	e2.onboarding = func(_ context.Context, base string) (ha.OnboardingState, error) {
		if base == nwMini {
			return ha.OnboardingOpen, nil
		}
		return ha.OnboardingDone, nil
	}
	e2.probe = func(context.Context, string) (ha.ProbeResult, error) { return ha.ProbeResult{}, ha.ErrNotHomeAssistant }
	v, err := e2.InstallWatch(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	nwWant(t, v.Found, "Home-2/new", "Home/old")
}

// The snapshot is taken once per way start: a page reload (the same place again) does not retake it.
func TestWatch_SnapshotTakenOncePerStart(t *testing.T) {
	r := newInstallRig(t, "linux")
	var calls int32
	r.found = []api.Instance{{Name: "Home", BaseURL: nwHouse}}
	r.state[nwHouse] = ha.OnboardingDone
	r.e.opts.Discover = func(context.Context) ([]api.Instance, error) {
		atomic.AddInt32(&calls, 1)
		return r.found, r.derr
	}
	nwStart(t, r)
	if n := atomic.LoadInt32(&calls); n != 1 {
		t.Fatalf("the start searched %d times, want 1", n)
	}
	// the mini PC shows up, then the page is reloaded (the same place is stored again)
	r.found = append(r.found, api.Instance{Name: "Home-2", BaseURL: nwMini})
	r.state[nwMini] = ha.OnboardingOpen
	nwStart(t, r)
	if n := atomic.LoadInt32(&calls); n != 1 {
		t.Fatalf("a reload searched again (%d calls)", n)
	}
	if d := openState(t, r); len(d.InstallSeen) != 1 {
		t.Fatalf("the snapshot was changed by the reload: %v", d.InstallSeen)
	}
	// and the watch rounds do not retake it either
	atomic.StoreInt32(&calls, 0)
	nwWant(t, nwWatch(t, r), "Home-2/new", "Home/old")
}

// Order: new, then unmarked, then old; by name inside each group.
func TestWatch_OrderNewUnmarkedOld(t *testing.T) {
	// no good snapshot: marks are "new" (seen onboarding only) or ""
	r := newInstallRig(t, "linux")
	r.derr = errors.New("no")
	nwStart(t, r)
	r.derr = nil
	r.found = []api.Instance{
		{Name: "Beta", BaseURL: "http://192.0.2.41"},
		{Name: "Yank", BaseURL: "http://192.0.2.42"},
		{Name: "Alpha", BaseURL: "http://192.0.2.43"},
		{Name: "Xray", BaseURL: "http://192.0.2.44", Landing: true}, // preparing is no evidence
	}
	r.state["http://192.0.2.45"] = ha.OnboardingOpen
	r.found = append(r.found, api.Instance{Name: "Wolf", BaseURL: "http://192.0.2.45"})
	r.state["http://192.0.2.41"] = ha.OnboardingDone
	r.state["http://192.0.2.42"] = ha.OnboardingOpen
	r.state["http://192.0.2.43"] = ha.OnboardingDone
	nwWant(t, nwWatch(t, r), "Wolf/new", "Yank/new", "Alpha/", "Beta/", "Xray/")

	// good snapshot: new first, then the old ones by name
	r2 := newInstallRig(t, "linux")
	r2.found = []api.Instance{{Name: "Cee", BaseURL: nwHouse}, {Name: "Aye", BaseURL: nwOther}}
	r2.state[nwHouse] = ha.OnboardingDone
	r2.state[nwOther] = ha.OnboardingDone
	nwStart(t, r2)
	r2.found = append(r2.found, api.Instance{Name: "Zed", BaseURL: nwMini})
	r2.state[nwMini] = ha.OnboardingOpen
	nwWant(t, nwWatch(t, r2), "Zed/new", "Aye/old", "Cee/old")
}

// R1: a start search that failed in any part is not a clean snapshot.
func TestWatch_PartialSnapshotIsNotOK(t *testing.T) {
	r := newInstallRig(t, "linux")
	r.derr = errors.New("mdns broke")
	r.e.opts.NameResolve = func(_ context.Context, host string) ([]net.IP, error) {
		if host != "homeassistant.local" {
			return nil, errors.New("no such host")
		}
		return []net.IP{net.ParseIP("192.168.1.50")}, nil
	}
	r.e.probe = func(_ context.Context, base string) (ha.ProbeResult, error) {
		return ha.ProbeResult{BaseURL: base, Onboarded: true}, nil
	}
	nwStart(t, r)
	if d := openState(t, r); d.InstallSeenOK {
		t.Fatalf("a snapshot with a failed part counted as OK (%v)", d.InstallSeen)
	}
	// the house is not "new" later, because absence from this snapshot proves nothing
	r.derr = nil
	r.found = []api.Instance{{Name: "Home", BaseURL: "http://192.168.1.60:8123"}}
	r.state["http://192.168.1.60:8123"] = ha.OnboardingDone
	r.state["http://192.168.1.50:8123"] = ha.OnboardingDone
	for _, f := range nwWatch(t, r) {
		if f.Mark != "" {
			t.Errorf("%s is %q, want empty", f.Name, f.Mark)
		}
	}
}

// R1: an empty start search is not OK either; a house that appears later is not "new" by absence.
func TestWatch_EmptySnapshotMarksNoAbsenceNew(t *testing.T) {
	r := newInstallRig(t, "linux")
	nwStart(t, r)
	if d := openState(t, r); d.InstallSeenOK {
		t.Fatal("an empty snapshot counted as OK")
	}
	r.found = []api.Instance{{Name: "Home", BaseURL: nwHouse, Version: "2026.11.2"}}
	r.state[nwHouse] = ha.OnboardingDone
	nwWant(t, nwWatch(t, r), "Home/")
}

// R1: first-timer guard: nothing before, one seen being set up: it is the new one.
func TestWatch_EmptySnapshotNewOneSeenOnboardingIsNew(t *testing.T) {
	r := newInstallRig(t, "linux")
	nwStart(t, r)
	r.found = []api.Instance{{Name: "Home", BaseURL: nwMini, Version: "2026.12.0"}}
	r.state[nwMini] = ha.OnboardingOpen
	nwWant(t, nwWatch(t, r), "Home/new")
}

const nwID = "0123456789abcdef0123456789abcdef"

// R2: seen at start without an id (a name hit); later the same host:port with an id is the same one.
func TestWatch_SnapshotKeyHostPortMatchesLaterID(t *testing.T) {
	r := newInstallRig(t, "linux")
	named := true
	r.e.opts.NameResolve = func(_ context.Context, host string) ([]net.IP, error) {
		if !named || host != "homeassistant.local" {
			return nil, errors.New("no such host")
		}
		return []net.IP{net.ParseIP("192.168.1.50")}, nil
	}
	r.e.probe = func(_ context.Context, base string) (ha.ProbeResult, error) {
		return ha.ProbeResult{BaseURL: base, Onboarded: true}, nil
	}
	r.found = []api.Instance{}
	nwStart(t, r)
	if d := openState(t, r); !d.InstallSeenOK {
		t.Fatal("a clean search with one hit must be OK")
	}
	named = false
	r.found = []api.Instance{{Name: "Home", ID: nwID, BaseURL: "http://192.168.1.50:8123", Version: "2026.11.2"}}
	r.state["http://192.168.1.50:8123"] = ha.OnboardingDone
	nwWant(t, nwWatch(t, r), "Home/old")
}

// R2: seen at start with an id; later the same id on another port is the same one.
func TestWatch_SnapshotKeyIDMatchesOtherPort(t *testing.T) {
	r := newInstallRig(t, "linux")
	r.found = []api.Instance{{Name: "Home", ID: nwID, BaseURL: nwHouse}} // port 80
	r.state[nwHouse] = ha.OnboardingDone
	nwStart(t, r)
	r.found = []api.Instance{{Name: "Home", ID: nwID, BaseURL: nwHouse + ":8123"}}
	r.state[nwHouse+":8123"] = ha.OnboardingDone
	nwWant(t, nwWatch(t, r), "Home/old")
}

// R3: an instance in a good snapshot is never "new", whatever it shows later (a restart passes through both).
func TestWatch_SnapshotMemberStaysOldThroughRestartStates(t *testing.T) {
	r := newInstallRig(t, "linux")
	r.found = []api.Instance{{Name: "Home", BaseURL: nwHouse, Version: "2026.11.2"}}
	r.state[nwHouse] = ha.OnboardingDone
	nwStart(t, r)
	r.found = []api.Instance{{Name: "Home", BaseURL: nwHouse, Landing: true}}
	nwWant(t, nwWatch(t, r), "Home/old")
	r.found = []api.Instance{{Name: "Home", BaseURL: nwHouse, Version: "2026.11.2"}}
	r.state[nwHouse] = ha.OnboardingOpen
	nwWant(t, nwWatch(t, r), "Home/old")
	r.state[nwHouse] = ha.OnboardingDone
	nwWant(t, nwWatch(t, r), "Home/old")
}

// R4: "seen being set up" is kept in the state file (install_new) and survives a restart.
func TestWatch_SeenOnboardingSurvivesRestart(t *testing.T) {
	r := newInstallRig(t, "linux")
	r.found = []api.Instance{{Name: "Home", BaseURL: nwHouse, Version: "2026.11.2"}}
	r.state[nwHouse] = ha.OnboardingDone
	nwStart(t, r)
	r.found = append(r.found, api.Instance{Name: "Home-2", BaseURL: nwMini, Version: "2026.12.0"})
	r.state[nwMini] = ha.OnboardingOpen
	nwWant(t, nwWatch(t, r), "Home-2/new", "Home/old")
	if got := string(stateKeys(t, r.dir)["install_new"]); got == "" || got == "null" || got == "[]" {
		t.Fatalf("install_new in the file = %q", got)
	}

	e2 := r.restart()
	e2.opts.Discover = func(context.Context) ([]api.Instance, error) {
		return []api.Instance{
			{Name: "Home", BaseURL: nwHouse, Version: "2026.11.2"},
			{Name: "Home-2", BaseURL: nwMini, Version: "2026.12.0"},
		}, nil
	}
	e2.onboarding = func(context.Context, string) (ha.OnboardingState, error) { return ha.OnboardingDone, nil }
	e2.probe = func(context.Context, string) (ha.ProbeResult, error) { return ha.ProbeResult{}, ha.ErrNotHomeAssistant }
	v, err := e2.InstallWatch(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	nwWant(t, v.Found, "Home-2/new", "Home/old")
}
