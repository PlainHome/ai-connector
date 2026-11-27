package ha

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"

	"github.com/plainhome/ai-connector/internal/haws"
)

// ---------------------------------------------------------------- fake websocket server

type wsFake struct {
	srv      *httptest.Server
	mu       sync.Mutex
	requests int            // requests that reached /api/websocket
	tokens   []string       // access tokens presented
	frames   map[string]int // command type -> count
	conns    []*websocket.Conn
	onFrame  func(ctx context.Context, c *websocket.Conn, id float64, msg map[string]any) (stop bool)
}

func newWSFake(t *testing.T, onFrame func(ctx context.Context, c *websocket.Conn, id float64, msg map[string]any) bool) *wsFake {
	f := &wsFake{frames: map[string]int{}, onFrame: onFrame}
	f.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		f.requests++
		f.mu.Unlock()
		if r.URL.Path != "/api/websocket" {
			http.NotFound(w, r)
			return
		}
		c, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		defer c.CloseNow()
		f.mu.Lock()
		f.conns = append(f.conns, c)
		f.mu.Unlock()
		ctx := r.Context()
		_ = wsjson.Write(ctx, c, map[string]any{"type": "auth_required"})
		var auth map[string]any
		if wsjson.Read(ctx, c, &auth) != nil {
			return
		}
		tok, _ := auth["access_token"].(string)
		f.mu.Lock()
		f.tokens = append(f.tokens, tok)
		f.mu.Unlock()
		_ = wsjson.Write(ctx, c, map[string]any{"type": "auth_ok"})
		for {
			var msg map[string]any
			if wsjson.Read(ctx, c, &msg) != nil {
				return
			}
			typ, _ := msg["type"].(string)
			id, _ := msg["id"].(float64)
			f.mu.Lock()
			f.frames[typ]++
			f.mu.Unlock()
			if f.onFrame == nil {
				reply(ctx, c, id, nil)
			} else if f.onFrame(ctx, c, id, msg) {
				return
			}
		}
	}))
	t.Cleanup(f.srv.Close)
	return f
}

func (f *wsFake) dropAll() {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, c := range f.conns {
		c.CloseNow()
	}
}
func (f *wsFake) count(typ string) int { f.mu.Lock(); defer f.mu.Unlock(); return f.frames[typ] }
func (f *wsFake) reqs() int            { f.mu.Lock(); defer f.mu.Unlock(); return f.requests }
func (f *wsFake) sawTokens() int       { f.mu.Lock(); defer f.mu.Unlock(); return len(f.tokens) }

func reply(ctx context.Context, c *websocket.Conn, id float64, result any) {
	_ = wsjson.Write(ctx, c, map[string]any{"id": id, "type": "result", "success": true, "result": result})
}

// testSession builds a signed-in Session for base without going through Flow.
func testSession(base string, opts ...Option) *Session {
	f := NewFlow(opts...)
	u, _ := checkBase(base)
	return &Session{baseURL: base, clientID: "http://127.0.0.1:1/", http: pinnedClient(f.client, u), dial: f.dial,
		now: f.now, st: &sessState{access: "TOKEN-ONE", refresh: "REFRESH-ONE", expires: f.now().Add(time.Hour)}}
}

func redirectTo(t *testing.T, target string) *httptest.Server {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, target+r.URL.Path, http.StatusTemporaryRedirect)
	}))
	t.Cleanup(s.Close)
	return s
}

// ---------------------------------------------------------------- C1

func TestWSNeverFollowsRedirectWithToken(t *testing.T) {
	other := newWSFake(t, nil)
	front := redirectTo(t, other.srv.URL)
	for name, opts := range map[string][]Option{
		"default client":                         nil,
		"injected client that follows redirects": {WithHTTPClient(&http.Client{})},
	} {
		t.Run(name, func(t *testing.T) {
			s := testSession(front.URL, opts...)
			if c, err := s.WS(context.Background()); err == nil {
				c.Close()
				t.Fatal("WS succeeded through a redirect")
			} else if strings.Contains(err.Error(), "TOKEN-ONE") {
				t.Fatal("error leaks the token")
			}
			if other.reqs() != 0 || other.sawTokens() != 0 {
				t.Fatalf("the redirect target got %d request(s) and %d token(s)", other.reqs(), other.sawTokens())
			}
		})
	}
}

func TestWSGoesThroughInjectedTransport(t *testing.T) {
	fake := newWSFake(t, nil)
	var hits int32
	cl := &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		if r.URL.Path == "/api/websocket" {
			atomic.AddInt32(&hits, 1)
		}
		return http.DefaultTransport.RoundTrip(r)
	})}
	s := testSession(fake.srv.URL, WithHTTPClient(cl))
	c, err := s.WS(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	_ = c
	if atomic.LoadInt32(&hits) != 1 {
		t.Fatalf("the injected transport saw %d websocket handshakes, want 1", hits)
	}
}

func TestDefaultTransportHasNoProxy(t *testing.T) {
	if defaultTransport().Proxy != nil {
		t.Fatal("default transport must have Proxy == nil")
	}
	u, _ := checkBase("http://127.0.0.1:1")
	if pinnedClient(nil, u).Transport.(*http.Transport).Proxy != nil {
		t.Fatal("pinned default client has a proxy")
	}
}

// ---------------------------------------------------------------- I1, I2

func TestWSRedialsWhenGone(t *testing.T) {
	first := int32(1)
	fake := newWSFake(t, nil)
	_ = first
	var dials int32
	dial := func(ctx context.Context, base, tok string) (*haws.Conn, error) {
		atomic.AddInt32(&dials, 1)
		return haws.Dial(ctx, base, tok)
	}
	s := testSession(fake.srv.URL, WithDial(dial))
	defer s.Close()
	c1, err := s.WS(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if c2, _ := s.WS(context.Background()); c2 != c1 || dials != 1 {
		t.Fatal("a live connection must be reused")
	}
	// the connection dies behind the session's back (a Home Assistant restart)
	fake.dropAll()
	select {
	case <-c1.Done():
	case <-time.After(5 * time.Second):
		t.Fatal("test setup: connection did not die")
	}
	c3, err := s.WS(context.Background())
	if err != nil || c3 == c1 || atomic.LoadInt32(&dials) != 2 {
		t.Fatalf("WS did not re-dial a dead connection: err=%v dials=%d", err, dials)
	}
	if _, err := s.WSCall(context.Background(), map[string]any{"type": "ping"}); err != nil {
		t.Fatalf("WSCall on the new connection: %v", err)
	}
}

func TestWSCallNeverResends(t *testing.T) {
	fake := newWSFake(t, func(ctx context.Context, c *websocket.Conn, id float64, msg map[string]any) bool {
		return msg["type"] == "auth/long_lived_access_token" // accepted, then the connection drops without a reply
	})
	var dials int32
	dial := func(ctx context.Context, base, tok string) (*haws.Conn, error) {
		atomic.AddInt32(&dials, 1)
		return haws.Dial(ctx, base, tok)
	}
	s := testSession(fake.srv.URL, WithDial(dial))
	defer s.Close()
	_, err := s.WSCall(context.Background(), map[string]any{"type": "auth/long_lived_access_token"})
	if err == nil {
		t.Fatal("expected an error")
	}
	var he *haws.Error
	if errors.As(err, &he) {
		t.Fatalf("a dropped connection is not a Home Assistant error reply: %v", err)
	}
	time.Sleep(300 * time.Millisecond)
	if n := fake.count("auth/long_lived_access_token"); n != 1 {
		t.Fatalf("server received %d copies of the command, want exactly 1", n)
	}
	if d := atomic.LoadInt32(&dials); d != 1 {
		t.Fatalf("dialled %d times during one WSCall, want 1", d)
	}
}

// ---------------------------------------------------------------- I3

func signedIn(t *testing.T, fake *fakeHA, clk *clock) *Session {
	t.Helper()
	flow := NewFlow(WithClock(clk.Now))
	state, _ := begin(t, flow, fake.srv.URL)
	s, err := flow.Complete(context.Background(), state, "c")
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestRefreshRejectedIsPermanent(t *testing.T) {
	for _, code := range []int{400, 401} {
		t.Run(fmt.Sprint(code), func(t *testing.T) {
			fake := newFakeHA(t)
			clk := &clock{t: time.Unix(1_800_000_000, 0)}
			s := signedIn(t, fake, clk)
			clk.Add(time.Hour)
			fake.failCode = code
			ctx := context.Background()
			if _, err := s.AccessToken(ctx); !errors.Is(err, ErrSessionExpired) {
				t.Fatalf("AccessToken: %v", err)
			}
			n := len(fake.forms)
			fake.failCode = 0 // even if Home Assistant would now answer, a dead session stays dead
			if _, err := s.AccessToken(ctx); !errors.Is(err, ErrSessionExpired) {
				t.Fatalf("second AccessToken: %v", err)
			}
			if _, err := s.REST(ctx, "GET", "/api/", nil, nil); !errors.Is(err, ErrSessionExpired) {
				t.Fatalf("REST: %v", err)
			}
			if _, err := s.WSCall(ctx, map[string]any{"type": "x"}); !errors.Is(err, ErrSessionExpired) {
				t.Fatalf("WSCall: %v", err)
			}
			if _, err := ReadFacts(ctx, s); !errors.Is(err, ErrSessionExpired) {
				t.Fatalf("ReadFacts: %v", err)
			}
			if len(fake.forms) != n {
				t.Fatalf("a dead session touched the network: %d more token request(s)", len(fake.forms)-n)
			}
			if err := s.Revoke(ctx); err != nil || len(fake.forms) != n {
				t.Fatalf("Revoke of an expired session: err=%v requests=%d", err, len(fake.forms)-n)
			}
		})
	}
}

func TestRefreshServerErrorIsNotPermanent(t *testing.T) {
	fake := newFakeHA(t)
	clk := &clock{t: time.Unix(1_800_000_000, 0)}
	s := signedIn(t, fake, clk)
	clk.Add(time.Hour)
	fake.failCode = 503
	if _, err := s.AccessToken(context.Background()); err == nil || errors.Is(err, ErrSessionExpired) {
		t.Fatalf("503 must be a plain error: %v", err)
	}
	fake.failCode = 0
	if _, err := s.AccessToken(context.Background()); err != nil {
		t.Fatalf("a later call should retry and work: %v", err)
	}
}

func TestContextErrorsPassThrough(t *testing.T) {
	fake := newFakeHA(t)
	clk := &clock{t: time.Unix(1_800_000_000, 0)}
	s := signedIn(t, fake, clk)
	clk.Add(time.Hour)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := s.AccessToken(ctx); !errors.Is(err, context.Canceled) {
		t.Fatalf("AccessToken: %v", err)
	}
	if _, err := s.REST(ctx, "GET", "/api/", nil, nil); !errors.Is(err, context.Canceled) {
		t.Fatalf("REST: %v", err)
	}
	if _, err := s.WSCall(ctx, map[string]any{"type": "x"}); !errors.Is(err, context.Canceled) {
		t.Fatalf("WSCall: %v", err)
	}
	if _, err := s.AccessToken(context.Background()); err != nil {
		t.Fatalf("a cancelled call must not kill the session: %v", err)
	}
}

// ---------------------------------------------------------------- I4

func TestConcurrentRefreshIsOne(t *testing.T) {
	fake := newFakeHA(t)
	clk := &clock{t: time.Unix(1_800_000_000, 0)}
	s := signedIn(t, fake, clk)
	clk.Add(time.Hour)
	fake.delay = 150 * time.Millisecond
	before := len(fake.forms)
	var wg sync.WaitGroup
	toks := make([]string, 16)
	for i := range toks {
		wg.Add(1)
		go func() {
			defer wg.Done()
			toks[i], _ = s.AccessToken(context.Background())
		}()
	}
	wg.Wait()
	if n := len(fake.forms) - before; n != 1 {
		t.Fatalf("%d refresh requests for 16 concurrent callers, want 1", n)
	}
	for _, tk := range toks {
		if tk == "" || tk != toks[0] {
			t.Fatal("callers got different or empty tokens")
		}
	}
}

func TestSecondBeginInvalidatesFirst(t *testing.T) {
	fake := newFakeHA(t)
	flow := NewFlow()
	stateA, _ := begin(t, flow, fake.srv.URL)
	stateB, _ := begin(t, flow, fake.srv.URL)
	if stateA == stateB {
		t.Fatal("states repeat")
	}
	if _, err := flow.Complete(context.Background(), stateA, "c"); !errors.Is(err, ErrBadState) {
		t.Fatalf("first sign-in still valid after a second Begin: %v", err)
	}
	if len(fake.forms) != 0 {
		t.Fatal("token endpoint contacted for the stale state")
	}
	if _, err := flow.Complete(context.Background(), stateB, "c"); err != nil {
		t.Fatalf("second sign-in: %v", err)
	}
}

func TestTokenEndpointRedirectNotFollowed(t *testing.T) {
	other := newFakeHA(t)
	front := redirectTo(t, other.srv.URL)
	t.Run("exchange", func(t *testing.T) {
		flow := NewFlow()
		state, _ := begin(t, flow, front.URL)
		if _, err := flow.Complete(context.Background(), state, "the-code"); err == nil {
			t.Fatal("exchange succeeded through a redirect")
		}
		if len(other.forms) != 0 {
			t.Fatal("the redirect target received the code and verifier")
		}
	})
	t.Run("refresh", func(t *testing.T) {
		s := testSession(front.URL)
		s.st.expires = time.Now() // due
		if _, err := s.AccessToken(context.Background()); err == nil {
			t.Fatal("refresh succeeded through a redirect")
		}
		if len(other.forms) != 0 {
			t.Fatal("the redirect target received the refresh token")
		}
	})
	t.Run("revoke", func(t *testing.T) {
		s := testSession(front.URL)
		if err := s.Revoke(context.Background()); err == nil {
			t.Fatal("revoke succeeded through a redirect")
		}
		if len(other.forms) != 0 {
			t.Fatal("the redirect target received the refresh token")
		}
	})
}

func TestReadFacts(t *testing.T) {
	serve := func(components []string, name string, admin bool, installType string) *wsFake {
		return newWSFake(t, func(ctx context.Context, c *websocket.Conn, id float64, msg map[string]any) bool {
			switch msg["type"] {
			case "get_config":
				reply(ctx, c, id, map[string]any{"version": "2026.9.9", "location_name": "Home", "components": components})
			case "auth/current_user":
				reply(ctx, c, id, map[string]any{"name": name, "is_admin": admin})
			case "system_health/info":
				reply(ctx, c, id, nil)
				if installType != "" {
					_ = wsjson.Write(ctx, c, map[string]any{"id": id, "type": "event", "event": map[string]any{
						"type": "initial", "data": map[string]any{"homeassistant": map[string]any{
							"info": map[string]any{"installation_type": installType}}}}})
				}
			default:
				reply(ctx, c, id, nil)
			}
			return false
		})
	}
	t.Run("supervisor and admin", func(t *testing.T) {
		fake := serve([]string{"api", "hassio", "http"}, "Alice", true, "Home Assistant OS")
		f, err := ReadFacts(context.Background(), testSession(fake.srv.URL))
		if err != nil {
			t.Fatal(err)
		}
		want := Facts{Version: "2026.9.9", InstallationType: "Home Assistant OS", UserName: "Alice", LocationName: "Home", IsAdmin: true, HasSupervisor: true}
		if f != want {
			t.Fatalf("got %+v, want %+v", f, want)
		}
	})
	t.Run("no supervisor, not admin", func(t *testing.T) {
		fake := serve([]string{"api", "hassio_not_really", "http"}, "Guest", false, "Home Assistant Container")
		f, err := ReadFacts(context.Background(), testSession(fake.srv.URL))
		if err != nil {
			t.Fatal(err)
		}
		if f.HasSupervisor || f.IsAdmin || f.UserName != "Guest" || f.InstallationType != "Home Assistant Container" {
			t.Fatalf("got %+v", f)
		}
	})
	t.Run("installation type never arrives", func(t *testing.T) {
		old := installTypeTimeout
		installTypeTimeout = 300 * time.Millisecond
		defer func() { installTypeTimeout = old }()
		fake := serve([]string{"api"}, "Alice", true, "")
		start := time.Now()
		f, err := ReadFacts(context.Background(), testSession(fake.srv.URL))
		if err != nil {
			t.Fatalf("a missing installation type is not an error: %v", err)
		}
		if f.InstallationType != "" || f.Version != "2026.9.9" {
			t.Fatalf("got %+v", f)
		}
		if el := time.Since(start); el > 5*time.Second {
			t.Fatalf("waited %v", el)
		}
	})
	t.Run("overall deadline", func(t *testing.T) {
		old := factsTimeout
		factsTimeout = 300 * time.Millisecond
		defer func() { factsTimeout = old }()
		fake := newWSFake(t, func(ctx context.Context, c *websocket.Conn, id float64, msg map[string]any) bool {
			return false // reads the frame, never answers
		})
		start := time.Now()
		if _, err := ReadFacts(context.Background(), testSession(fake.srv.URL)); err == nil {
			t.Fatal("expected an error")
		}
		if el := time.Since(start); el > 5*time.Second {
			t.Fatalf("waited %v", el)
		}
	})
}

func TestProbeTimeoutAndReadLimit(t *testing.T) {
	t.Run("timeout", func(t *testing.T) {
		old := probeTimeout
		probeTimeout = 150 * time.Millisecond
		defer func() { probeTimeout = old }()
		release := make(chan struct{})
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { <-release }))
		defer srv.Close()
		defer close(release)
		start := time.Now()
		_, err := Probe(context.Background(), srv.URL)
		if err == nil || errors.Is(err, ErrNotHomeAssistant) {
			t.Fatalf("want a plain timeout error, got %v", err)
		}
		if el := time.Since(start); el > 2*time.Second {
			t.Fatalf("took %v", el)
		}
	})
	t.Run("read limit", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			// valid JSON, but only after more than the limit of padding
			_, _ = w.Write([]byte(`[{"step":"user","done":true}`))
			_, _ = w.Write([]byte(strings.Repeat(" ", probeReadLimit+10)))
			_, _ = w.Write([]byte(`]`))
		}))
		defer srv.Close()
		if _, err := Probe(context.Background(), srv.URL); !errors.Is(err, ErrNotHomeAssistant) {
			t.Fatalf("an oversized reply was accepted: %v", err)
		}
	})
}

func TestProbeTryHTTPS(t *testing.T) {
	var target string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, target, http.StatusMovedPermanently)
	}))
	defer srv.Close()
	host := strings.Split(strings.TrimPrefix(srv.URL, "http://"), ":")[0]
	target = "https://" + host + "/"
	if _, err := Probe(context.Background(), srv.URL); !errors.Is(err, ErrTryHTTPS) {
		t.Fatalf("same-host https redirect: %v", err)
	}
	target = "https://elsewhere.example/"
	if _, err := Probe(context.Background(), srv.URL); !errors.Is(err, ErrNotHomeAssistant) {
		t.Fatalf("other-host https redirect: %v", err)
	}
}

func TestHungEndpointsTimeOut(t *testing.T) {
	oldT, oldR := tokenTimeout, restTimeout
	tokenTimeout, restTimeout = 150*time.Millisecond, 150*time.Millisecond
	defer func() { tokenTimeout, restTimeout = oldT, oldR }()
	release := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { <-release }))
	defer srv.Close()
	defer close(release)
	// the injected client has Timeout 0, like a plain &http.Client{}
	s := testSession(srv.URL, WithHTTPClient(&http.Client{}))
	s.st.expires = time.Now() // the token is due, so AccessToken must call out
	for name, call := range map[string]func() error{
		"AccessToken": func() error { _, err := s.AccessToken(context.Background()); return err },
		"REST":        func() error { _, err := s.REST(context.Background(), "GET", "/api/", nil, nil); return err },
		"Revoke":      func() error { return s.Revoke(context.Background()) },
	} {
		done := make(chan error, 1)
		go func() { done <- call() }()
		select {
		case err := <-done:
			if err == nil {
				t.Errorf("%s: no error from a hung server", name)
			}
		case <-time.After(3 * time.Second):
			t.Fatalf("%s blocked on a hung server", name)
		}
	}
}

// ---------------------------------------------------------------- minor items

func TestSessionPrintsNoSecrets(t *testing.T) {
	s := testSession("http://127.0.0.1:1")
	type raw Session // no methods: fmt falls back to printing the fields
	for _, v := range []any{s, *s, raw(*s), &struct{ S *Session }{s}} {
		for _, f := range []string{"%v", "%+v", "%#v", "%s"} {
			if _, isRaw := v.(raw); isRaw && f == "%s" {
				continue // %s is not a verb for a struct; fmt then prints it deeply
			}
			out := fmt.Sprintf(f, v)
			for _, secret := range []string{"TOKEN-ONE", "REFRESH-ONE"} {
				if strings.Contains(out, secret) {
					t.Errorf("%s of %T leaks a token: %.60s", f, v, out)
				}
			}
		}
	}
}

func TestNormalizeOutputParsesAgain(t *testing.T) {
	for _, in := range []string{"http://[fe80::1%25eth0]:8123", "fe80::1%eth0", "[::1]", "host", "https://example.org:8443/x"} {
		got, err := Normalize(in)
		if err != nil {
			t.Fatalf("%q: %v", in, err)
		}
		u, err := checkBase(got)
		if err != nil {
			t.Fatalf("Normalize(%q) = %q does not parse again: %v", in, got, err)
		}
		if again, err := Normalize(baseOf(u)); err != nil || again != got {
			t.Fatalf("not idempotent: %q -> %q (%v)", got, again, err)
		}
	}
}
