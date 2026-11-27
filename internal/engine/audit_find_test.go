package engine

import (
	"context"
	"errors"
	"testing"

	"github.com/plainhome/ai-connector/internal/ha"
)

// HIGH-05 guard: a Home Assistant the search found, whose name now answers with
// an address outside the home network, is still refused (nothing is sent, and
// the error says "outside your home network"). Whatever is changed so that a
// typed address is no longer held to a found name, this must keep holding for the
// found one.
func TestAuditFoundNameThatMovedOutsideIsStillRefusedByConnect(t *testing.T) {
	g := newGuardRig(t, "192.168.1.20")
	e := g.r.e
	listOf(g, announced("192.168.1.20:8123", "homeassistant.local"))
	res := must(e.Discover(context.Background()))
	if len(res.Instances) != 1 || res.Instances[0].BaseURL != "http://homeassistant.local:8123" {
		t.Fatalf("search result: %+v", res.Instances)
	}
	g.set("8.8.8.8") // the name now points at the internet
	e.probe = func(ctx context.Context, base string) (ha.ProbeResult, error) {
		return ha.ProbeWith(ctx, e.client, base)
	}
	_, err := e.Connect(context.Background(), res.Instances[0].BaseURL)
	var ee *Error
	if !errors.As(err, &ee) || ee.Key != keyOffNetwork {
		t.Fatalf("error %v, want %s", err, keyOffNetwork)
	}
	if len(g.dials()) != 0 {
		t.Errorf("dialled %v", g.dials())
	}
}
