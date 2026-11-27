//go:build integration

package ha

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/plainhome/ai-connector/test/harness"
)

func browserDir(t *testing.T) string {
	t.Helper()
	wd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(wd, "..", "..", "proofs", "browser")
	if _, err := os.Stat(filepath.Join(dir, "node_modules", "playwright")); err != nil {
		cmd := exec.Command("npm", "ci", "--no-audit", "--no-fund")
		cmd.Dir = dir
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("npm ci in proofs/browser failed: %v\n%s", err, out)
		}
	}
	return dir
}

// runLogin drives Home Assistant's real login page; it returns the exit code
// and the RESULT lines (which never carry a secret).
func runLogin(t *testing.T, authorizeURL, credsFile string) (int, string) {
	t.Helper()
	dir := browserDir(t)
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, "node", filepath.Join(dir, "login.mjs"), authorizeURL, credsFile)
	cmd.Dir = dir
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	cmd.WaitDelay = 10 * time.Second
	out, err := cmd.CombinedOutput()
	code := 0
	var ee *exec.ExitError
	if errors.As(err, &ee) {
		code = ee.ExitCode()
	} else if err != nil {
		t.Fatalf("running login.mjs: %v", err)
	}
	var results []string
	for _, l := range strings.Split(string(out), "\n") {
		if strings.HasPrefix(l, "RESULT: ") {
			results = append(results, l)
		}
	}
	return code, strings.Join(results, "\n")
}

func TestIntegration(t *testing.T) {
	img, err := harness.MatrixImage("stable")
	if err != nil {
		t.Fatal(err)
	}
	inst := harness.StartT(t, harness.Options{Image: img})
	ctx := context.Background()
	instURL, _ := url.Parse(inst.BaseURL)

	// Every outgoing request and websocket handshake of the package must go to the
	// instance and nowhere else.
	var mu sync.Mutex
	hosts := map[string]bool{}
	wsSeen := 0
	note := func(h string) { mu.Lock(); hosts[h] = true; mu.Unlock() }
	client := &http.Client{Timeout: 30 * time.Second, Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		note(r.URL.Host)
		if r.URL.Path == "/api/websocket" {
			mu.Lock()
			wsSeen++
			mu.Unlock()
		}
		return http.DefaultTransport.RoundTrip(r)
	})}
	t.Run("probe", func(t *testing.T) {
		r, err := ProbeWith(ctx, client, inst.BaseURL)
		if err != nil || !r.Onboarded || r.BaseURL != inst.BaseURL {
			t.Fatalf("Probe(instance) = %+v, %v", r, err)
		}
		// closed port: an ordinary error, not "not Home Assistant"
		ln, _ := net.Listen("tcp", "127.0.0.1:0")
		closed := "http://" + ln.Addr().String()
		ln.Close()
		if _, err := Probe(ctx, closed); err == nil || errors.Is(err, ErrNotHomeAssistant) {
			t.Fatalf("Probe(closed port) = %v", err)
		}
		// a plain web server
		web := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte("hello")) }))
		defer web.Close()
		if _, err := Probe(ctx, web.URL); !errors.Is(err, ErrNotHomeAssistant) {
			t.Fatalf("Probe(plain server) = %v", err)
		}
	})

	// The wizard's own origin: a listener that receives the callback.
	type hit struct{ state, code string }
	hits := make(chan hit, 4)
	cb := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/auth/callback" {
			q := r.URL.Query()
			hits <- hit{q.Get("state"), q.Get("code")}
		}
		_, _ = w.Write([]byte("<!doctype html><title>Signed in</title>ok"))
	}))
	defer cb.Close()

	flow := NewFlow(WithHTTPClient(client)) // one client sees REST, token calls and the websocket handshake
	authURL, err := flow.Begin(inst.BaseURL, cb.URL)
	if err != nil {
		t.Fatal(err)
	}
	au, _ := url.Parse(authURL)
	code, results := runLogin(t, authURL, harness.CredentialsPath(inst.Name))
	if code != 0 {
		t.Fatalf("login.mjs exit %d\n%s", code, results)
	}
	var h hit
	select {
	case h = <-hits:
	case <-time.After(10 * time.Second):
		t.Fatal("callback never hit")
	}
	if h.state != au.Query().Get("state") || h.code == "" {
		t.Fatalf("callback: state matches=%v, code present=%v", h.state == au.Query().Get("state"), h.code != "")
	}
	s, err := flow.Complete(ctx, h.state, h.code)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()

	t.Run("rest and ws", func(t *testing.T) {
		var api struct {
			Message string `json:"message"`
		}
		st, err := s.REST(ctx, "GET", "/api/", nil, &api)
		if err != nil || st != 200 || api.Message == "" {
			t.Fatalf("GET /api/: %d %v", st, err)
		}
		if _, err := s.WSCall(ctx, map[string]any{"type": "get_config"}); err != nil {
			t.Fatalf("WSCall: %v", err)
		}
		// kill the shared connection behind the session's back: the next call re-dials
		c, _ := s.WS(ctx)
		_ = c.Close()
		if _, err := s.WSCall(ctx, map[string]any{"type": "get_config"}); err != nil {
			t.Fatalf("WSCall after the connection dropped: %v", err)
		}
	})

	t.Run("facts", func(t *testing.T) {
		f, err := ReadFacts(ctx, s)
		if err != nil {
			t.Fatal(err)
		}
		if f.Version != inst.Version {
			t.Errorf("Version %q, harness says %q", f.Version, inst.Version)
		}
		if f.InstallationType != "Home Assistant Container" {
			t.Errorf("InstallationType %q", f.InstallationType)
		}
		if !f.IsAdmin {
			t.Errorf("IsAdmin false")
		}
		if f.HasSupervisor {
			t.Errorf("HasSupervisor true on Container")
		}
		if f.UserName == "" || f.LocationName == "" {
			t.Errorf("empty UserName %q or LocationName %q", f.UserName, f.LocationName)
		}
		if !VersionAtLeast(f.Version, 2026, 2) {
			t.Errorf("VersionAtLeast(%q, 2026, 2) false", f.Version)
		}
	})

	t.Run("revoke", func(t *testing.T) {
		old, err := s.AccessToken(ctx)
		if err != nil {
			t.Fatal(err)
		}
		status := func() int {
			req, _ := http.NewRequest("GET", inst.BaseURL+"/api/", nil)
			req.Header.Set("Authorization", "Bearer "+old)
			resp, err := http.DefaultClient.Do(req)
			if err != nil {
				t.Fatalf("GET /api/: request failed")
			}
			resp.Body.Close()
			return resp.StatusCode
		}
		if st := status(); st != 200 {
			t.Fatalf("before revoke: %d", st)
		}
		if err := s.Revoke(ctx); err != nil {
			t.Fatal(err)
		}
		if st := status(); st != 401 {
			t.Fatalf("after revoke the old access token gives %d, want 401", st)
		}
	})

	mu.Lock()
	defer mu.Unlock()
	for h := range hosts {
		if h != instURL.Host {
			t.Errorf("the package dialled %q, only %q is allowed", h, instURL.Host)
		}
	}
	if wsSeen < 3 { // WSCall, the re-dial after the close, ReadFacts
		t.Errorf("the injected client saw %d websocket handshakes, want at least 3", wsSeen)
	}
	if len(hosts) == 0 {
		t.Errorf("the injected client and dial were never used")
	}
}
