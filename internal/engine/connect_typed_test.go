package engine

import (
	"context"
	"errors"
	"testing"

	"github.com/plainhome/ai-connector/internal/ha"
)

// A name the search listed, then typed by the person, leaves the guard: no
// off-network refusal, and the name is no longer guarded for later dials.
// Picked from the list (found true) or an old caller (nil) stays guarded.
func TestConnectFromTypedNameLeavesTheGuard(t *testing.T) {
	for _, tc := range []struct {
		name  string
		from  *bool
		guard bool
	}{{"typed", boolp(false), false}, {"picked", boolp(true), true}, {"old caller", nil, true}} {
		t.Run(tc.name, func(t *testing.T) {
			g := newGuardRig(t, "192.168.1.20")
			e := g.r.e
			listOf(g, announced("192.168.1.20:8123", "homeassistant.local"))
			res := must(e.Discover(context.Background()))
			g.set("8.8.8.8")
			e.probe = func(ctx context.Context, base string) (ha.ProbeResult, error) {
				return ha.ProbeWith(ctx, e.client, base)
			}
			_, err := e.ConnectFrom(context.Background(), res.Instances[0].BaseURL, tc.from)
			var ee *Error
			refused := errors.As(err, &ee) && ee.Key == keyOffNetwork
			if refused != tc.guard {
				t.Errorf("off-network refusal %v, want %v (err %v)", refused, tc.guard, err)
			}
			if got := e.guarded("homeassistant.local"); got != tc.guard {
				t.Errorf("guarded %v, want %v", got, tc.guard)
			}
		})
	}
}

func boolp(b bool) *bool { return &b }
