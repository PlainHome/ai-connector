package engine

import (
	"context"
	"errors"
	"net/http"
	"testing"

	"github.com/plainhome/ai-connector/internal/ha"
	"github.com/plainhome/ai-connector/internal/state"
)

// HIGH-05 proof (written by the reviewer, not by the fixer). The probe used here
// really goes through the engine's guarded client: a refusal by the guard shows
// as errOffNetwork, any other outcome (the fake network is down) counts as an
// answer, so "connects" means "the guard let it through".
func typedRig(t *testing.T) (*guardRig, string) {
	t.Helper()
	g := newGuardRig(t, "192.168.1.20")
	e := g.r.e
	listOf(g, announced("192.168.1.20:8123", "homeassistant.local"))
	res := must(e.Discover(context.Background()))
	if len(res.Instances) != 1 || res.Instances[0].BaseURL != "http://homeassistant.local:8123" {
		t.Fatalf("search result: %+v", res.Instances)
	}
	e.probe = func(ctx context.Context, base string) (ha.ProbeResult, error) {
		req, _ := http.NewRequestWithContext(ctx, "GET", base+"/api/", nil)
		if resp, err := e.client.Do(req); err != nil && errors.Is(err, errOffNetwork) {
			return ha.ProbeResult{}, err
		} else if err == nil {
			_ = resp.Body.Close()
		}
		return ha.ProbeResult{BaseURL: base, Onboarded: true}, nil
	}
	return g, res.Instances[0].BaseURL
}

func isOffNetwork(err error) bool {
	var ee *Error
	return errors.As(err, &ee) && ee.Key == keyOffNetwork
}

func fp(b bool) *bool { return &b }

func TestAuditTypedNameOnceFoundConnectsAndIsStoredAsTyped(t *testing.T) {
	g, name := typedRig(t)
	e := g.r.e
	g.set("8.8.8.8") // the name now points outside
	if _, err := e.ConnectFrom(context.Background(), name, fp(false)); err != nil {
		t.Fatalf("typed connect refused: %v", err)
	}
	if d := e.store.Get(); d.BaseHow != howTyped || d.BaseURL != name {
		t.Fatalf("stored as %q (%s), want typed %s", d.BaseHow, d.BaseURL, name)
	}
	if e.guarded("homeassistant.local") {
		t.Error("the typed name is still guarded")
	}
	before := len(g.dials())
	if err := g.get("homeassistant.local"); err != nil && errors.Is(err, errOffNetwork) {
		t.Errorf("later dial of the typed name refused: %v", err)
	}
	if len(g.dials()) != before+1 {
		t.Errorf("later dial not made: %v", g.dials())
	}
}

func TestAuditFoundPickOfNameResolvingOutsideStillRefused(t *testing.T) {
	g, name := typedRig(t)
	g.set("8.8.8.8")
	_, err := g.r.e.ConnectFrom(context.Background(), name, fp(true))
	if !isOffNetwork(err) {
		t.Fatalf("error %v, want %s", err, keyOffNetwork)
	}
	if len(g.dials()) != 0 {
		t.Errorf("dialled %v", g.dials())
	}
	if !g.r.e.guarded("homeassistant.local") {
		t.Error("guard lost after a refused found pick")
	}
}

func TestAuditAbsentFlagOnFoundNameStillRefused(t *testing.T) {
	g, name := typedRig(t)
	g.set("8.8.8.8")
	_, err := g.r.e.ConnectFrom(context.Background(), name, nil)
	if !isOffNetwork(err) {
		t.Fatalf("error %v, want %s", err, keyOffNetwork)
	}
	if len(g.dials()) != 0 {
		t.Errorf("dialled %v", g.dials())
	}
	// and the plain Connect behaves the same
	if _, err := g.r.e.Connect(context.Background(), name); !isOffNetwork(err) {
		t.Fatalf("Connect: %v", err)
	}
}

func TestAuditTypedNeverFoundBehavesAsBefore(t *testing.T) {
	g, name := typedRig(t)
	e := g.r.e
	if _, err := e.ConnectFrom(context.Background(), name, fp(true)); err != nil { // picked, at home
		t.Fatalf("found pick: %v", err)
	}
	g.set("8.8.8.8")
	if _, err := e.ConnectFrom(context.Background(), "http://typed.example.org:8123", fp(false)); err != nil {
		t.Fatalf("typed: %v", err)
	}
	if d := e.store.Get(); d.BaseHow != howTyped || d.BaseURL != "http://typed.example.org:8123" {
		t.Fatalf("stored %q (%s)", d.BaseHow, d.BaseURL)
	}
	if e.guarded("typed.example.org") {
		t.Error("typed name guarded")
	}
	// the found host of the search stays guarded: a typed other name does not release it
	if !e.guarded("homeassistant.local") {
		t.Error("an unrelated typed address released the found host")
	}
}

func TestAuditRestartWithStoredTypedAddressHasNoGuard(t *testing.T) {
	r := newRig(t)
	if err := r.e.store.Update(func(d *state.Data) { d.BaseURL, d.BaseHow = "http://homeassistant.local:8123", howTyped }); err != nil {
		t.Fatal(err)
	}
	e2 := r.open()
	t.Cleanup(func() { _ = e2.Quit(context.Background()) })
	if e2.guarded("homeassistant.local") {
		t.Error("guard came back for a typed address")
	}
}

func TestAuditRestartWithStoredFoundAddressIsGuarded(t *testing.T) {
	r := newRig(t)
	if err := r.e.store.Update(func(d *state.Data) { d.BaseURL, d.BaseHow = "http://homeassistant.local:8123", howFound }); err != nil {
		t.Fatal(err)
	}
	e2 := r.open()
	t.Cleanup(func() { _ = e2.Quit(context.Background()) })
	if !e2.guarded("homeassistant.local") {
		t.Error("guard missing after restart with a found address")
	}
}

// Typed after found, then restart: the typed choice is what the state file says.
func TestAuditTypedAfterFoundThenRestartIsNotGuarded(t *testing.T) {
	g, name := typedRig(t)
	g.set("8.8.8.8")
	if _, err := g.r.e.ConnectFrom(context.Background(), name, fp(false)); err != nil {
		t.Fatal(err)
	}
	e2 := g.r.open()
	t.Cleanup(func() { _ = e2.Quit(context.Background()) })
	if e2.guarded("homeassistant.local") {
		t.Error("guard came back after restart")
	}
}

// REVIEW FINDING (expected to fail until fixed): the guard is released before the
// typed address is even probed. A typed try that FAILS (a typo, a device that is
// off) leaves the stored, still-found Home Assistant unguarded for the rest of the
// run, although the state file still says "found" (so after a restart it is
// guarded again). The guard may only leave when the typed address was accepted
// and stored as typed.
func TestAuditFailedTypedTryDoesNotReleaseTheStoredFoundHost(t *testing.T) {
	g, name := typedRig(t)
	e := g.r.e
	if _, err := e.ConnectFrom(context.Background(), name, fp(true)); err != nil { // picked, stored as found
		t.Fatalf("found pick: %v", err)
	}
	if d := e.store.Get(); d.BaseHow != howFound {
		t.Fatalf("stored as %q", d.BaseHow)
	}
	e.probe = func(ctx context.Context, base string) (ha.ProbeResult, error) {
		return ha.ProbeResult{}, errors.New("fake: unreachable")
	}
	if _, err := e.ConnectFrom(context.Background(), name, fp(false)); err == nil {
		t.Fatal("the failing probe should fail the connect")
	}
	if d := e.store.Get(); d.BaseHow != howFound {
		t.Fatalf("a failed try changed the stored way to %q", d.BaseHow)
	}
	if !e.guarded("homeassistant.local") {
		t.Error("the stored found host lost its guard because a typed try failed")
	}
}
