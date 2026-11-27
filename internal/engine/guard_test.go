package engine

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/plainhome/ai-connector/internal/api"
	"github.com/plainhome/ai-connector/internal/ha"
	"github.com/plainhome/ai-connector/internal/haws"
	"github.com/plainhome/ai-connector/internal/state"
)

// guardRig replaces the resolver and the connection of an engine: nothing here
// touches a network. dialed holds the address each connection was really made to.
type guardRig struct {
	r      *rig
	mu     sync.Mutex
	answer []net.IPAddr
	err    error
	dialed []string
}

func newGuardRig(t *testing.T, answer ...string) *guardRig {
	t.Helper()
	g := &guardRig{r: newRig(t)}
	g.set(answer...)
	g.r.e.lookup = func(context.Context, string) ([]net.IPAddr, error) {
		g.mu.Lock()
		defer g.mu.Unlock()
		return g.answer, g.err
	}
	g.r.e.rawDial = func(_ context.Context, _, addr string) (net.Conn, error) {
		g.mu.Lock()
		g.dialed = append(g.dialed, addr)
		g.mu.Unlock()
		return nil, errors.New("fake: no network in this test")
	}
	return g
}

func (g *guardRig) set(answer ...string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.answer = nil
	for _, a := range answer {
		ip, zone, _ := splitZone(a)
		g.answer = append(g.answer, net.IPAddr{IP: ip, Zone: zone})
	}
}

func splitZone(s string) (net.IP, string, bool) {
	zone := ""
	for i := 0; i < len(s); i++ {
		if s[i] == '%' {
			s, zone = s[:i], s[i+1:]
			break
		}
	}
	ip := net.ParseIP(s)
	return ip, zone, ip != nil
}

func (g *guardRig) get(host string) error {
	req, _ := http.NewRequest("GET", "http://"+host+":8123/api/", nil)
	_, err := g.r.e.client.Do(req)
	return err
}

func (g *guardRig) dials() []string {
	g.mu.Lock()
	defer g.mu.Unlock()
	return append([]string(nil), g.dialed...)
}

// A name that first resolves at home and later on the internet: the first
// connection goes to the checked home address, the second is refused and nothing
// is sent; the text says what happened.
func TestFoundNameThatLaterResolvesPubliclyIsRefused(t *testing.T) {
	g := newGuardRig(t, "192.168.1.50")
	g.r.e.markFound("http://homeassistant.local:8123")
	_ = g.get("homeassistant.local")
	if d := g.dials(); len(d) != 1 || d[0] != "192.168.1.50:8123" {
		t.Fatalf("first connection: %v (the checked address must be used, not the name)", d)
	}
	g.set("8.8.8.8")
	err := g.get("homeassistant.local")
	if err == nil || len(g.dials()) != 1 {
		t.Fatalf("a public answer was connected to: %v %v", err, g.dials())
	}
	if ee := mapErr(err); ee.Key != keyOffNetwork {
		t.Errorf("error maps to %s, want %s", ee.Key, keyOffNetwork)
	}
	// one home answer and one public answer is also refused
	g.set("192.168.1.50", "8.8.8.8")
	_ = g.get("homeassistant.local")
	if len(g.dials()) != 1 {
		t.Errorf("a mixed answer was connected to: %v", g.dials())
	}
	// a failed look-up is a failed connection, not a pass
	g.err = errors.New("no such host")
	if err := g.get("homeassistant.local"); err == nil || len(g.dials()) != 1 {
		t.Errorf("look-up failure: %v %v", err, g.dials())
	}
}

// Every kind of home address is accepted, 100.64.0.0/10 included.
func TestFoundNameResolvingToHomeAddressesIsUsed(t *testing.T) {
	for _, addr := range []string{"10.1.1.1", "172.20.0.5", "192.168.0.9", "169.254.3.4", "fd12::5", "100.64.2.2", "127.0.0.1"} {
		g := newGuardRig(t, addr)
		g.r.e.markFound("http://homeassistant.local:8123")
		_ = g.get("homeassistant.local")
		ip, _, _ := splitZone(addr)
		want := net.JoinHostPort(ip.String(), "8123")
		if d := g.dials(); len(d) != 1 || d[0] != want {
			t.Errorf("%s: dialled %v, want %s", addr, d, want)
		}
	}
}

// A typed address is the person's own choice: no restriction.
func TestTypedNameIsNotRestricted(t *testing.T) {
	g := newGuardRig(t, "8.8.8.8")
	_ = g.get("my.example.org")
	if d := g.dials(); len(d) != 1 || d[0] != "my.example.org:8123" {
		t.Fatalf("typed: dialled %v", d)
	}
}

// Only the name of the Home Assistant in use is guarded; an address written as
// numbers needs no look-up; version.home-assistant.io is not a found instance.
func TestGuardAppliesOnlyToTheFoundInstanceName(t *testing.T) {
	g := newGuardRig(t, "8.8.8.8")
	g.r.e.markFound("http://homeassistant.local:8123")
	_ = g.get("version.home-assistant.io")
	_ = g.get("203.0.113.9")
	if d := g.dials(); len(d) != 2 || d[0] != "version.home-assistant.io:8123" || d[1] != "203.0.113.9:8123" {
		t.Errorf("dialled %v", d)
	}
}

// The zone of a link-local IPv6 address is kept.
func TestGuardKeepsTheIPv6Zone(t *testing.T) {
	g := newGuardRig(t, "fe80::1%eth0")
	g.r.e.markFound("http://homeassistant.local:8123")
	_ = g.get("homeassistant.local")
	if d := g.dials(); len(d) != 1 || d[0] != "[fe80::1%eth0]:8123" {
		t.Errorf("dialled %v", d)
	}
}

// The SSH connection obeys the same guard.
func TestSSHDialIsGuardedToo(t *testing.T) {
	g := newGuardRig(t, "192.168.1.50")
	g.r.e.markFound("http://homeassistant.local:8123")
	dial := g.r.e.sshDialer()
	_, _ = dial(context.Background(), "tcp", "homeassistant.local:22")
	if d := g.dials(); len(d) != 1 || d[0] != "192.168.1.50:22" {
		t.Fatalf("ssh dialled %v", d)
	}
	g.set("8.8.8.8")
	_, err := dial(context.Background(), "tcp", "homeassistant.local:22")
	if !errors.Is(err, errOffNetwork) || len(g.dials()) != 1 {
		t.Fatalf("ssh to a public answer: %v %v", err, g.dials())
	}
	if ee := sshUnreachable("linux", "homeassistant.local", err); ee.Key != keyOffNetwork {
		t.Errorf("ssh error maps to %s", ee.Key)
	}
	// an injected dialler (tests) is checked first as well
	g.r.e.opts.SSHDial = func(context.Context, string, string) (net.Conn, error) { return nil, errors.New("injected") }
	if _, err := g.r.e.sshDialer()(context.Background(), "tcp", "homeassistant.local:22"); !errors.Is(err, errOffNetwork) {
		t.Errorf("injected: %v", err)
	}
}

// the realistic announcement of a Home Assistant: the service target is
// "<uuid>.local", the uuid is in the text records, and the internal URL is a name,
// an address, or absent.
const realUUID = "3992e3c8f6c64bcfa5f04aa1c0b2cd80"

func announced(addr, declared string) api.Instance {
	return api.Instance{Name: "Home", BaseURL: "http://" + addr, Addr: addr, ID: realUUID, Host: realUUID + ".local", Declared: declared}
}

func listOf(g *guardRig, in ...api.Instance) {
	g.r.e.opts.Discover = func(context.Context) ([]api.Instance, error) { return in, nil }
}

// One Home Assistant, one address, the same on every run, whatever it calls
// itself and whether a look-up succeeds.
func TestSearchStoresOneStableAddress(t *testing.T) {
	cases := []struct {
		name     string
		declared string // the name in the internal URL; "" when it is an address or absent
		answer   []string
		err      error
		want     string
	}{
		{"internal URL absent", "", nil, errors.New("not asked"), "http://192.168.1.20:8123"},
		{"internal URL is the address", "", nil, errors.New("not asked"), "http://192.168.1.20:8123"},
		{"internal URL is a name that checks out", "homeassistant.local", []string{"192.168.1.20"}, nil, "http://homeassistant.local:8123"},
		{"... also with an IPv6 home answer", "homeassistant.local", []string{"192.168.1.20", "fd00::20"}, nil, "http://homeassistant.local:8123"},
		{"... but another home address", "homeassistant.local", []string{"192.168.1.21"}, nil, "http://192.168.1.20:8123"},
		{"... but a public answer too", "homeassistant.local", []string{"192.168.1.20", "8.8.8.8"}, nil, "http://192.168.1.20:8123"},
		{"... but a public answer only", "homeassistant.local", []string{"8.8.8.8"}, nil, "http://192.168.1.20:8123"},
		{"... but the look-up fails", "homeassistant.local", nil, errors.New("no such host"), "http://192.168.1.20:8123"},
		{"internal URL is the <uuid>.local target", realUUID + ".local", []string{"192.168.1.20"}, nil, "http://192.168.1.20:8123"},
		{"internal URL is another <uuid>.local", "ffffffffffffffffffffffffffffffff.local", []string{"192.168.1.20"}, nil, "http://192.168.1.20:8123"},
	}
	for _, c := range cases {
		g := newGuardRig(t, c.answer...)
		g.err = c.err
		listOf(g, announced("192.168.1.20:8123", c.declared))
		res := must(g.r.e.Discover(context.Background()))
		if len(res.Instances) != 1 || res.Instances[0].BaseURL != c.want {
			t.Errorf("%s: %+v, want %s", c.name, res.Instances, c.want)
		}
		if strings.Contains(res.Instances[0].BaseURL, realUUID) {
			t.Errorf("%s: the <uuid>.local name became the address", c.name)
		}
		if !g.r.e.foundKeys[hostPort(c.want)] {
			t.Errorf("%s: the listed address is not remembered as found", c.name)
		}
	}
}

// The search row and the standard-name row for the same Home Assistant are one row,
// with the same stored address, whether or not the search found it.
func TestSearchAndStandardNameRowsBecomeOne(t *testing.T) {
	run := func(search bool) []api.Instance {
		g := newGuardRig(t, "192.168.1.20")
		e := g.r.e
		if search {
			listOf(g, announced("192.168.1.20:8123", ""))
		} else {
			listOf(g)
		}
		e.opts.NameResolve = func(_ context.Context, host string) ([]net.IP, error) {
			return []net.IP{net.ParseIP("192.168.1.20")}, nil
		}
		return must(e.Discover(context.Background())).Instances
	}
	withSearch, withoutSearch := run(true), run(false)
	if len(withSearch) != 1 || len(withoutSearch) != 1 {
		t.Fatalf("rows: %+v / %+v", withSearch, withoutSearch)
	}
	if withSearch[0].BaseURL != withoutSearch[0].BaseURL || withSearch[0].BaseURL != "http://192.168.1.20:8123" {
		t.Errorf("stored address differs: %s / %s", withSearch[0].BaseURL, withoutSearch[0].BaseURL)
	}
}

// Two answers from one Home Assistant (two network cards) are one row, and the
// row that stays does not depend on the order the answers came in.
func TestOneIdTwoAddressesIsOneRowInAFixedOrder(t *testing.T) {
	a, b := announced("192.168.1.20:8123", ""), announced("192.168.1.21:8123", "")
	for _, order := range [][]api.Instance{{a, b}, {b, a}} {
		g := newGuardRig(t)
		listOf(g, order...)
		res := must(g.r.e.Discover(context.Background()))
		if len(res.Instances) != 1 || res.Instances[0].BaseURL != "http://192.168.1.20:8123" {
			t.Errorf("order %v: %+v", order, res.Instances)
		}
	}
	// different ids stay two rows
	other := announced("192.168.1.30:8123", "")
	other.ID = "11111111111111111111111111111111"
	g := newGuardRig(t)
	listOf(g, a, other)
	if res := must(g.r.e.Discover(context.Background())); len(res.Instances) != 2 {
		t.Errorf("two Home Assistants merged: %+v", res.Instances)
	}
}

// The standard names are listed only when every answer is a home address; the
// search row still lists the instance.
func TestStandardNameWithAPublicAnswerIsNotListed(t *testing.T) {
	g := newGuardRig(t)
	e := g.r.e
	listOf(g)
	e.opts.NameResolve = func(context.Context, string) ([]net.IP, error) {
		return []net.IP{net.ParseIP("192.168.1.20"), net.ParseIP("2a02:1234::20")}, nil
	}
	if res := must(e.Discover(context.Background())); len(res.Instances) != 0 {
		t.Fatalf("a name with a public answer was listed: %+v", res.Instances)
	}
	listOf(g, announced("192.168.1.20:8123", ""))
	res := must(e.Discover(context.Background()))
	if len(res.Instances) != 1 || res.Instances[0].BaseURL != "http://192.168.1.20:8123" {
		t.Fatalf("the search row must still list it: %+v", res.Instances)
	}
	// every answer a home address: listed, probed IPv4 first
	e.opts.NameResolve = func(context.Context, string) ([]net.IP, error) {
		return []net.IP{net.ParseIP("fd00::20"), net.ParseIP("192.168.1.20")}, nil
	}
	var pmu sync.Mutex
	var probed []string
	e.probe = func(_ context.Context, base string) (ha.ProbeResult, error) {
		pmu.Lock()
		probed = append(probed, base)
		pmu.Unlock()
		return ha.ProbeResult{BaseURL: base, Onboarded: true}, nil
	}
	listOf(g)
	res = must(e.Discover(context.Background()))
	pmu.Lock()
	defer pmu.Unlock()
	if len(res.Instances) != 1 || res.Instances[0].BaseURL != "http://192.168.1.20:8123" || len(probed) == 0 || probed[0] != "http://192.168.1.20:8123" {
		t.Errorf("rows %+v probed %v", res.Instances, probed)
	}
}

// Connect remembers how the address was chosen, and the guard follows.
func TestConnectRemembersFoundOrTyped(t *testing.T) {
	g := newGuardRig(t, "192.168.1.20")
	e := g.r.e
	listOf(g, announced("192.168.1.20:8123", "homeassistant.local"))
	res := must(e.Discover(context.Background()))
	if res.Instances[0].BaseURL != "http://homeassistant.local:8123" {
		t.Fatalf("listed as %s", res.Instances[0].BaseURL)
	}
	// picked from the list
	must(e.Connect(context.Background(), res.Instances[0].BaseURL))
	if d := e.store.Get(); d.BaseHow != howFound {
		t.Fatalf("picked instance stored as %q", d.BaseHow)
	}
	if !e.guarded("homeassistant.local") {
		t.Error("the found name is not guarded")
	}
	// typed, a name that is not in the list
	must(e.Connect(context.Background(), "http://typed.example.org:8123"))
	if d := e.store.Get(); d.BaseHow != howTyped || d.BaseURL != "http://typed.example.org:8123" {
		t.Fatalf("typed address stored as %q (%s)", d.BaseHow, d.BaseURL)
	}
	if e.guarded("typed.example.org") {
		t.Error("a typed name is guarded")
	}
	// the older found host stays guarded: its sign-out and anything else that can still reach it
	if !e.guarded("homeassistant.local") {
		t.Error("the found host was released when another address was picked")
	}
}

// The sign-out of the older session happens after the person picked another
// address; it still goes through the guard.
func TestOldSessionSignOutStaysGuarded(t *testing.T) {
	g := newGuardRig(t, "192.168.1.20")
	e := g.r.e
	listOf(g, announced("192.168.1.20:8123", "homeassistant.local"))
	res := must(e.Discover(context.Background()))
	must(e.Connect(context.Background(), res.Instances[0].BaseURL))
	g.set("8.8.8.8") // the name now leads outside, and the person picks another instance
	e.probe = func(ctx context.Context, base string) (ha.ProbeResult, error) {
		return ha.ProbeResult{BaseURL: base, Onboarded: true}, nil
	}
	must(e.Connect(context.Background(), "http://192.168.1.77:8123"))
	if err := g.get("homeassistant.local"); err == nil || len(g.dials()) != 0 {
		t.Fatalf("the old host was reachable: %v %v", err, g.dials())
	}
}

// Overlapping Connect calls do not release each other's hosts.
func TestOverlappingConnectsKeepEveryFoundHostGuarded(t *testing.T) {
	g := newGuardRig(t, "192.168.1.20")
	e := g.r.e
	listOf(g, announced("192.168.1.20:8123", "homeassistant.local"))
	res := must(e.Discover(context.Background()))
	e.probe = func(ctx context.Context, base string) (ha.ProbeResult, error) {
		time.Sleep(20 * time.Millisecond)
		return ha.ProbeResult{BaseURL: base, Onboarded: true}, nil
	}
	var wg sync.WaitGroup
	for _, u := range []string{res.Instances[0].BaseURL, "http://typed-a.example.org:8123", res.Instances[0].BaseURL, "http://typed-b.example.org:8123"} {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, _ = e.Connect(context.Background(), u)
		}()
	}
	wg.Wait()
	if !e.guarded("homeassistant.local") {
		t.Error("an overlapping Connect released the found host")
	}
	if e.guarded("typed-a.example.org") || e.guarded("typed-b.example.org") {
		t.Error("a typed host was guarded")
	}
}

// A connection refused during Connect gives the plain off-network answer.
func TestConnectToFoundNameOutsideHomeSaysSo(t *testing.T) {
	g := newGuardRig(t, "192.168.1.20")
	e := g.r.e
	listOf(g, announced("192.168.1.20:8123", "homeassistant.local"))
	res := must(e.Discover(context.Background()))
	g.set("8.8.8.8")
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

// Only the refusal itself is reported as "outside your home network": a typed
// address that does not answer, right after a refusal, is just unreachable.
func TestOnlyARealRefusalIsReportedAsOffNetwork(t *testing.T) {
	g := newGuardRig(t, "192.168.1.20")
	e := g.r.e
	e.markFound("http://homeassistant.local:8123")
	g.set("8.8.8.8")
	_ = g.get("homeassistant.local") // a refusal
	e.probe = func(ctx context.Context, base string) (ha.ProbeResult, error) {
		return ha.ProbeWith(ctx, e.client, base) // a typed address; nothing answers (the fake dial fails)
	}
	_, err := e.Connect(context.Background(), "http://192.168.1.99:8123")
	var ee *Error
	if !errors.As(err, &ee) || ee.Key != keyUnreachable {
		t.Fatalf("a typed address that does not answer reports %v, want %s", err, keyUnreachable)
	}
	// plain network errors and an ssh failure after a refusal stay what they are
	if k := mapErr(&net.OpError{Op: "dial", Err: errors.New("i/o timeout")}).Key; k != keyUnreachable {
		t.Errorf("net error: %s", k)
	}
	if k := sshUnreachable("linux", "192.168.1.99", errors.New("could not connect")).Key; k != keySSHUnreachable {
		t.Errorf("ssh error: %s", k)
	}
}

// The refusal is a typed cause through every layer that flattens errors to text.
func TestRefusalSurvivesTheLayers(t *testing.T) {
	g := newGuardRig(t, "8.8.8.8")
	e := g.r.e
	e.markFound("http://homeassistant.local:8123")
	// the web probe (flattened by the ha package)
	_, perr := ha.ProbeWith(context.Background(), e.client, "http://homeassistant.local:8123")
	if k := mapErr(perr).Key; k != keyOffNetwork {
		t.Errorf("probe: %s (%v)", k, perr)
	}
	// the live (websocket) connection
	_, werr := haws.DialWith(context.Background(), e.client, "http://homeassistant.local:8123", "token")
	if k := mapErr(werr).Key; k != keyOffNetwork {
		t.Errorf("websocket: %s (%v)", k, werr)
	}
	// the app step and the copy of the backup keep it
	if k := appErr("linux", keySSHAppInstall, fmt.Errorf("install: %w", errOffNetwork)).(*Error).Key; k != keyOffNetwork {
		t.Errorf("app step: %s", k)
	}
	rr := newRig(t)
	rr.f.fail["BackupAgents"] = fmt.Errorf("agents: %w", errOffNetwork)
	if got := rr.e.runCopy(rr.f, "http://homeassistant.local:8123", "b1"); got.Error != keyOffNetwork {
		t.Errorf("copy: %+v", got)
	}
	if len(g.dials()) != 0 {
		t.Errorf("dialled %v", g.dials())
	}
}

// After a restart the guard comes back from the state file.
func TestGuardSurvivesARestart(t *testing.T) {
	r := newRig(t)
	if err := r.e.store.Update(func(d *state.Data) { d.BaseURL, d.BaseHow = "http://homeassistant.local:8123", howFound }); err != nil {
		t.Fatal(err)
	}
	e2 := r.open()
	t.Cleanup(func() { _ = e2.Quit(context.Background()) })
	if !e2.guarded("homeassistant.local") {
		t.Error("guard after restart: not guarded")
	}
}
