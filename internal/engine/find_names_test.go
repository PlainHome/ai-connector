package engine

import (
	"context"
	"errors"
	"net"
	"sync"
	"testing"
	"time"

	"github.com/plainhome/ai-connector/catalog"
	"github.com/plainhome/ai-connector/internal/api"
	"github.com/plainhome/ai-connector/internal/ha"
)

type nameRig struct {
	r      *rig
	mu     sync.Mutex
	probed []string
	asked  []string
}

// newNameRig injects the resolver and the prober: nothing here touches a network.
func newNameRig(t *testing.T, names map[string][]string, accept func(base string) bool) *nameRig {
	t.Helper()
	n := &nameRig{r: newRig(t)}
	n.r.e.opts.Discover = func(context.Context) ([]api.Instance, error) { return []api.Instance{}, nil }
	n.r.e.opts.NameResolve = func(_ context.Context, host string) ([]net.IP, error) {
		n.mu.Lock()
		n.asked = append(n.asked, host)
		n.mu.Unlock()
		v, ok := names[host]
		if !ok {
			return nil, errors.New("no such host")
		}
		var ips []net.IP
		for _, s := range v {
			ips = append(ips, net.ParseIP(s))
		}
		return ips, nil
	}
	n.r.e.probe = func(ctx context.Context, base string) (ha.ProbeResult, error) {
		n.mu.Lock()
		n.probed = append(n.probed, base)
		n.mu.Unlock()
		if dl, ok := ctx.Deadline(); !ok || time.Until(dl) > 2100*time.Millisecond {
			t.Errorf("probe without the 2 s bound")
		}
		if accept != nil && !accept(base) {
			return ha.ProbeResult{}, ha.ErrNotHomeAssistant
		}
		return ha.ProbeResult{BaseURL: base, Onboarded: true}, nil
	}
	return n
}

func TestNamesBothResolveToOneInstance(t *testing.T) {
	n := newNameRig(t, map[string][]string{"homeassistant.local": {"192.168.1.50"}, "homeassistant": {"192.168.1.50"}}, nil)
	res := must(n.r.e.Discover(context.Background()))
	if len(res.Instances) != 1 || res.Instances[0].BaseURL != "http://192.168.1.50:8123" || res.Instances[0].Name == "" {
		t.Fatalf("%+v", res.Instances)
	}
	for _, b := range n.probed {
		if b != "http://192.168.1.50:8123" {
			t.Fatalf("probed %q: the resolved address must be probed, not the name", b)
		}
	}
}

func TestNamesPlainHostnameWhenOnlyThatResolves(t *testing.T) {
	n := newNameRig(t, map[string][]string{"homeassistant": {"10.0.0.7"}}, nil)
	res := must(n.r.e.Discover(context.Background()))
	if len(res.Instances) != 1 || res.Instances[0].BaseURL != "http://10.0.0.7:8123" || res.Instances[0].Name != "homeassistant" {
		t.Fatalf("%+v", res.Instances)
	}
}

func TestNamesKeepOnlyPrivateAddresses(t *testing.T) {
	n := newNameRig(t, map[string][]string{"homeassistant.local": {"8.8.8.8", "127.0.0.1", "0.0.0.0", "2001:4860:4860::8888"}, "homeassistant": {"fe80::1"}}, nil)
	res := must(n.r.e.Discover(context.Background()))
	for _, b := range n.probed {
		if b == "http://8.8.8.8:8123" || b == "http://127.0.0.1:8123" || b == "http://0.0.0.0:8123" {
			t.Fatalf("probed a non-private address %q", b)
		}
	}
	if len(n.probed) != 1 || n.probed[0] != "http://[fe80::1]:8123" || len(res.Instances) != 1 {
		t.Fatalf("probed %v listed %+v", n.probed, res.Instances)
	}
}

func TestNamesNeedAProbeThatAccepts(t *testing.T) {
	n := newNameRig(t, map[string][]string{"homeassistant.local": {"192.168.1.50"}}, func(string) bool { return false })
	if res := must(n.r.e.Discover(context.Background())); len(res.Instances) != 0 {
		t.Fatalf("listed without a probe accepting it: %+v", res.Instances)
	}
}

func TestNamesDedupeAgainstMDNS(t *testing.T) {
	n := newNameRig(t, map[string][]string{"homeassistant.local": {"192.168.1.50"}}, nil)
	n.r.e.opts.Discover = func(context.Context) ([]api.Instance, error) {
		return []api.Instance{{Name: "Home", BaseURL: "http://192.168.1.50:8123"}}, nil
	}
	res := must(n.r.e.Discover(context.Background()))
	if len(res.Instances) != 1 || res.Instances[0].Name != "Home" {
		t.Fatalf("%+v", res.Instances)
	}
	// a different instance is added next to it
	n.r.e.opts.Discover = func(context.Context) ([]api.Instance, error) {
		return []api.Instance{{Name: "Other", BaseURL: "http://192.168.1.99:8123"}}, nil
	}
	if res := must(n.r.e.Discover(context.Background())); len(res.Instances) != 2 {
		t.Fatalf("%+v", res.Instances)
	}
}

func TestNamesDoNotRunWithoutDiscovery(t *testing.T) {
	n := newNameRig(t, map[string][]string{"homeassistant.local": {"192.168.1.50"}}, nil)
	n.r.e.opts.Discover = nil // --no-discovery
	res := must(n.r.e.Discover(context.Background()))
	if len(res.Instances) != 0 || len(n.asked) != 0 || len(n.probed) != 0 {
		t.Fatalf("ran: %+v asked %v probed %v", res.Instances, n.asked, n.probed)
	}
	if n.r.e.State().DiscoveryEnabled {
		t.Fatal("DiscoveryEnabled")
	}
}

func TestNameResolverIsBoundedAndErrorsAreQuiet(t *testing.T) {
	old := nameTimeout
	nameTimeout = 100 * time.Millisecond
	defer func() { nameTimeout = old }()
	r := newRig(t)
	r.e.opts.Discover = func(context.Context) ([]api.Instance, error) {
		return []api.Instance{{Name: "Home", BaseURL: testBase}}, nil
	}
	r.e.opts.NameResolve = func(ctx context.Context, host string) ([]net.IP, error) {
		<-ctx.Done() // a resolver that hangs
		return nil, ctx.Err()
	}
	t0 := time.Now()
	res := must(r.e.Discover(context.Background()))
	if len(res.Instances) != 1 || time.Since(t0) > time.Second {
		t.Fatalf("%+v after %v", res.Instances, time.Since(t0))
	}
}

func TestMDNSFailureStillReturnsNameResults(t *testing.T) {
	n := newNameRig(t, map[string][]string{"homeassistant.local": {"192.168.1.50"}}, nil)
	n.r.e.opts.Discover = func(context.Context) ([]api.Instance, error) { return nil, errors.New("no multicast") }
	res, err := n.r.e.Discover(context.Background())
	if err != nil || len(res.Instances) != 1 {
		t.Fatalf("%+v %v", res, err)
	}
	// with nothing from either side the failure is reported as before
	n2 := newNameRig(t, nil, nil)
	n2.r.e.opts.Discover = func(context.Context) ([]api.Instance, error) { return nil, errors.New("no multicast") }
	if _, err := n2.r.e.Discover(context.Background()); err == nil {
		t.Fatal("a failed search with no result must still be an error")
	}
}

func TestNamesTryPort80AfterPort8123(t *testing.T) {
	// only port 80 answers (Home Assistant OS 18)
	n := newNameRig(t, map[string][]string{"homeassistant.local": {"192.168.1.50"}},
		func(base string) bool { return base == "http://192.168.1.50" })
	res := must(n.r.e.Discover(context.Background()))
	if len(res.Instances) != 1 || res.Instances[0].BaseURL != "http://192.168.1.50" {
		t.Fatalf("%+v probed %v", res.Instances, n.probed)
	}
	if len(n.probed) < 2 || n.probed[0] != "http://192.168.1.50:8123" || n.probed[1] != "http://192.168.1.50" {
		t.Fatalf("probe order %v", n.probed)
	}
	// 8123 answers: port 80 is not tried
	n = newNameRig(t, map[string][]string{"homeassistant.local": {"192.168.1.50"}}, nil)
	res = must(n.r.e.Discover(context.Background()))
	if len(res.Instances) != 1 || res.Instances[0].BaseURL != "http://192.168.1.50:8123" || len(n.probed) != 1 {
		t.Fatalf("%+v probed %v", res.Instances, n.probed)
	}
	// the same instance found by mDNS at port 80 is not listed twice
	n = newNameRig(t, map[string][]string{"homeassistant.local": {"192.168.1.50"}},
		func(base string) bool { return base == "http://192.168.1.50" })
	n.r.e.opts.Discover = func(context.Context) ([]api.Instance, error) {
		return []api.Instance{{Name: "Home", BaseURL: "http://192.168.1.50"}}, nil
	}
	if res := must(n.r.e.Discover(context.Background())); len(res.Instances) != 1 || res.Instances[0].Name != "Home" {
		t.Fatalf("%+v", res.Instances)
	}
}

func TestConnectPortFallback(t *testing.T) {
	for _, c := range []struct {
		typed  string
		answer func(string) bool
		want   string // base url, "" = error
		tried  []string
	}{
		{"10.0.0.9", func(b string) bool { return b == "http://10.0.0.9" }, "http://10.0.0.9", []string{"http://10.0.0.9:8123", "http://10.0.0.9"}},
		{"10.0.0.9", func(b string) bool { return b == "http://10.0.0.9:8123" }, "http://10.0.0.9:8123", []string{"http://10.0.0.9:8123"}},
		{"10.0.0.9:8123", func(b string) bool { return b == "http://10.0.0.9" }, "http://10.0.0.9", []string{"http://10.0.0.9:8123", "http://10.0.0.9"}},
		{"10.0.0.9:8080", func(b string) bool { return true }, "http://10.0.0.9:8080", []string{"http://10.0.0.9:8080"}},
		{"10.0.0.9:8080", func(b string) bool { return b == "http://10.0.0.9" }, "", []string{"http://10.0.0.9:8080"}},
		{"10.0.0.9", func(string) bool { return false }, "", []string{"http://10.0.0.9:8123", "http://10.0.0.9"}},
	} {
		r := newRig(t)
		var tried []string
		r.e.probe = func(_ context.Context, b string) (ha.ProbeResult, error) {
			tried = append(tried, b)
			if c.answer(b) {
				return ha.ProbeResult{BaseURL: b, Onboarded: true}, nil
			}
			if len(tried) == 1 {
				return ha.ProbeResult{}, errors.New("first candidate failed")
			}
			return ha.ProbeResult{}, ha.ErrNotHomeAssistant
		}
		res, err := r.e.Connect(context.Background(), c.typed)
		if c.want == "" {
			ee, ok := err.(*Error)
			// the error is the FIRST candidate's: unreachable, not "not home assistant"
			if !ok || ee.Key != keyUnreachable {
				t.Errorf("%s: err %v", c.typed, err)
			}
		} else if err != nil || res.BaseURL != c.want || r.e.State().BaseURL != c.want {
			t.Errorf("%s: %+v %v state %q", c.typed, res, err, r.e.State().BaseURL)
		}
		if len(tried) != len(c.tried) {
			t.Errorf("%s: tried %v, want %v", c.typed, tried, c.tried)
			continue
		}
		for i := range tried {
			if tried[i] != c.tried[i] {
				t.Errorf("%s: tried %v, want %v", c.typed, tried, c.tried)
			}
		}
	}
}

func TestConnectTryHTTPSHintStopsTheFallback(t *testing.T) {
	r := newRig(t)
	var tried []string
	r.e.probe = func(_ context.Context, b string) (ha.ProbeResult, error) {
		tried = append(tried, b)
		return ha.ProbeResult{}, ha.ErrTryHTTPS
	}
	_, err := r.e.Connect(context.Background(), "10.0.0.9")
	if ee, ok := err.(*Error); !ok || ee.Key != keyTryHTTPS || len(tried) != 1 {
		t.Fatalf("%v tried %v", err, tried)
	}
}

// Every name the engine asks the system's name lookup for is one the documented
// list names, and the engine's own record agrees with what the resolver saw.
func TestNamesAskedAreTheDocumentedOnes(t *testing.T) {
	cat, err := catalog.Load()
	if err != nil {
		t.Fatal(err)
	}
	n := newNameRig(t, map[string][]string{"homeassistant.local": {"192.168.1.50"}}, nil)
	must(n.r.e.Discover(context.Background()))
	got := n.r.e.dials.listNames()
	if len(got) == 0 || len(got) != len(n.asked) {
		t.Fatalf("recorded %v, resolver saw %v", got, n.asked)
	}
	for _, name := range got {
		if !cat.Promise().AllowedName(name) {
			t.Errorf("asked for %q, which the documented list does not name", name)
		}
	}
}
