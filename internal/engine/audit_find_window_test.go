package engine

import (
	"context"
	"errors"
	"net/http"
	"testing"
	"time"

	"github.com/plainhome/ai-connector/internal/ha"
)

// Review of fix round 1 (Important 1): while a typed Connect probes a name that
// is also the stored, found Home Assistant, every other dial of that name
// (a session request with the access key, from a second tab or a reload) is
// unguarded. Expected: such a dial is still refused when the name points
// outside the home network. This test fails today and shows the window.
func TestAuditOverlappingDialDuringTypedProbeStaysGuarded(t *testing.T) {
	g, name := typedRig(t)
	e := g.r.e
	if _, err := e.ConnectFrom(context.Background(), name, fp(true)); err != nil { // stored as found
		t.Fatalf("found pick: %v", err)
	}
	g.set("8.8.8.8") // a hostile network now answers the name with a public address
	inProbe := make(chan struct{})
	release := make(chan struct{})
	e.probe = func(ctx context.Context, base string) (ha.ProbeResult, error) {
		close(inProbe)
		select {
		case <-release:
		case <-ctx.Done():
		}
		return ha.ProbeResult{BaseURL: base, Onboarded: true}, nil
	}
	done := make(chan error, 1)
	go func() {
		_, err := e.ConnectFrom(context.Background(), name, fp(false))
		done <- err
	}()
	<-inProbe
	// a session request (carries the access key) made by something else while the probe runs
	req, _ := http.NewRequest("GET", name+"/api/backup/info", nil)
	req.Header.Set("Authorization", "Bearer secret-for-test")
	before := len(g.dials())
	resp, err := e.client.Do(req)
	if err == nil {
		_ = resp.Body.Close()
	}
	leaked := len(g.dials()) - before
	close(release)
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("typed connect did not return")
	}
	if leaked > 0 && !errors.Is(err, errOffNetwork) {
		t.Errorf("an overlapping dial of the found name was made to the outside (%v): %v", g.dials(), err)
	}
}
