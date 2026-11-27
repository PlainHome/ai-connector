//go:build integration

package server

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"syscall"
	"testing"
	"testing/fstest"
	"time"

	"github.com/plainhome/ai-connector/internal/api"
	"github.com/plainhome/ai-connector/internal/assistants"
	"github.com/plainhome/ai-connector/internal/engine"
	"github.com/plainhome/ai-connector/internal/haws"
	"github.com/plainhome/ai-connector/test/harness"
)

// One throwaway Home Assistant, a real engine and a real server; the whole
// flow is driven over HTTP the way the browser does it. The subtests build on
// each other in order.

const (
	seedClaude = `{"numStartups": 42, "mcpServers": {"github": {"type": "http", "url": "https://api.githubcopilot.com/mcp/"}}}
`
	seedGemini = `{"mcpServers": {"context7": {"serverUrl": "https://mcp.context7.com/mcp"}}}
`
	seedCodex = `# Codex settings
model = "gpt-5"

[mcp_servers.docs]
url = "https://docs.example/mcp"
`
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

// runLogin drives Home Assistant's real login page; the headless browser is
// redirected to our real /auth/callback. Only RESULT lines come back.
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

// shortDir is a temp dir with a short name: the state package refuses a
// journalled path that contains a token-shaped run of characters.
func shortDir(t *testing.T) string {
	t.Helper()
	d, err := os.MkdirTemp("", "srv")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(d) })
	return d
}

type liveRig struct {
	t        *testing.T
	base     string
	cookie   *http.Cookie
	startURL string
	errc     chan error
	cancel   context.CancelFunc

	mu      sync.Mutex
	outputs []string // every response body and every SSE line
	events  map[string]int
	secrets []string
}

func (r *liveRig) secret(vals ...string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, v := range vals {
		if len(v) >= 8 {
			r.secrets = append(r.secrets, v)
		}
	}
}

func (r *liveRig) record(s string) {
	r.mu.Lock()
	r.outputs = append(r.outputs, s)
	r.mu.Unlock()
}

// call is one browser fetch(): cookie, same-origin, JSON.
func (r *liveRig) call(method, path string, body any, out any) int {
	r.t.Helper()
	var rd io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rd = bytes.NewReader(b)
	}
	req, err := http.NewRequest(method, r.base+path, rd)
	if err != nil {
		r.t.Fatal(err)
	}
	req.AddCookie(r.cookie)
	req.Header.Set("Sec-Fetch-Site", "same-origin")
	if method != "GET" {
		req.Header.Set("Origin", r.base)
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := (&http.Client{Timeout: 6 * time.Minute}).Do(req)
	if err != nil {
		r.t.Fatalf("%s %s: request failed", method, path)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	r.record(string(b))
	if out != nil && resp.StatusCode == 200 {
		if err := json.Unmarshal(b, out); err != nil {
			r.t.Fatalf("%s %s: bad JSON", method, path)
		}
	}
	return resp.StatusCode
}

func (r *liveRig) must(method, path string, body any, out any) {
	r.t.Helper()
	if st := r.call(method, path, body, out); st != 200 {
		r.t.Fatalf("%s %s: status %d", method, path, st)
	}
}

func (r *liveRig) stream() {
	req, _ := http.NewRequest("GET", r.base+"/api/events", nil)
	req.AddCookie(r.cookie)
	req.Header.Set("Sec-Fetch-Site", "same-origin")
	resp, err := (&http.Client{}).Do(req)
	if err != nil {
		r.t.Fatal("events: request failed")
	}
	ready := make(chan struct{})
	go func() {
		defer resp.Body.Close()
		sc := bufio.NewScanner(resp.Body)
		sc.Buffer(make([]byte, 1<<20), 1<<20)
		first := true
		for sc.Scan() {
			l := sc.Text()
			r.record(l)
			if strings.HasPrefix(l, "event: ") {
				r.mu.Lock()
				r.events[strings.TrimPrefix(l, "event: ")]++
				r.mu.Unlock()
				if first {
					first = false
					close(ready)
				}
			}
		}
	}()
	select {
	case <-ready:
	case <-time.After(10 * time.Second):
		r.t.Fatal("no first event")
	}
}

func adminConn(t *testing.T, inst *harness.Instance) *haws.Conn {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	c, err := haws.Dial(ctx, inst.BaseURL, inst.Creds.LongLivedToken)
	if err != nil {
		t.Fatalf("admin websocket: %v", err)
	}
	t.Cleanup(func() { _ = c.Close() })
	return c
}

func adminCall(t *testing.T, c *haws.Conn, msg map[string]any, out any) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	raw, err := c.Call(ctx, msg)
	if err != nil {
		t.Fatalf("%v: %v", msg["type"], err)
	}
	if out != nil {
		if err := json.Unmarshal(raw, out); err != nil {
			t.Fatalf("%v: decode", msg["type"])
		}
	}
}

// sessionTokens counts the interactive sign-ins (refresh tokens of type
// "normal") that belong to this server's address.
func sessionTokens(t *testing.T, inst *harness.Instance, origin string) int {
	t.Helper()
	var list []struct {
		Type     string `json:"type"`
		ClientID string `json:"client_id"`
	}
	adminCall(t, adminConn(t, inst), map[string]any{"type": "auth/refresh_tokens"}, &list)
	n := 0
	for _, x := range list {
		if x.Type == "normal" && strings.HasPrefix(x.ClientID, origin) {
			n++
		}
	}
	return n
}

var jwtShape = regexp.MustCompile(`eyJ[A-Za-z0-9_-]+\.[A-Za-z0-9_-]+\.[A-Za-z0-9_-]+`)

func TestServerIntegration(t *testing.T) {
	if left, _ := harness.List(context.Background()); len(left) > 0 {
		t.Fatalf("leftover test instances exist: %v (run make harness-reap)", left)
	}
	img, err := harness.MatrixImage("stable")
	if err != nil {
		t.Fatal(err)
	}
	seed, err := filepath.Abs("../engine/testdata/seed")
	if err != nil {
		t.Fatal(err)
	}
	inst := harness.StartT(t, harness.Options{Image: img, SeedDir: seed})
	t.Logf("Home Assistant %s at %s", inst.Version, inst.BaseURL)

	home, stateDir := shortDir(t), shortDir(t)
	for rel, content := range map[string]string{
		".claude.json":                   seedClaude,
		".gemini/config/mcp_config.json": seedGemini,
		".codex/config.toml":             seedCodex,
	} {
		p := filepath.Join(home, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	env := assistants.Env{GOOS: "linux", Home: home, Getenv: func(string) string { return "" },
		LookPath: func(string) (string, error) { return "", errors.New("not found") }}

	hub := NewHub()
	eng, err := engine.New(engine.Options{StateDir: stateDir, HomeDir: home, Hostname: "test-pc",
		Notify: hub.Publish, Now: time.Now})
	if err != nil {
		t.Fatal(err)
	}
	eng.SetEnv(env)
	srv, err := New(fstest.MapFS{"index.html": {Data: []byte("<div id=root></div>")}}, eng)
	if err != nil {
		t.Fatal(err)
	}
	srv.SetHub(hub)
	base, open, err := srv.Listen()
	if err != nil {
		t.Fatal(err)
	}
	base = strings.TrimSuffix(base, "/")
	ctx, cancel := context.WithCancel(context.Background())
	rig := &liveRig{t: t, base: base, errc: make(chan error, 1), cancel: cancel, events: map[string]int{}}
	go func() { rig.errc <- srv.Serve(ctx) }()
	t.Cleanup(func() {
		cancel()
		qctx, c := context.WithTimeout(context.Background(), 10*time.Second)
		defer c()
		_ = eng.Quit(qctx)
	})
	rig.secret(inst.Creds.Password, inst.Creds.AccessToken, inst.Creds.RefreshToken, inst.Creds.LongLivedToken)
	if i := strings.Index(open, "code="); i >= 0 {
		rig.secret(open[i+5:])
	}

	// start code -> cookie, as the browser does on first open
	cl := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := cl.Get(open)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	for _, c := range resp.Cookies() {
		rig.cookie = c
	}
	if resp.StatusCode != 302 || rig.cookie == nil {
		t.Fatalf("start: %d", resp.StatusCode)
	}
	rig.secret(rig.cookie.Value)
	rig.stream()

	ok := t.Run("APIResponsesHaveNoSecrets", func(t *testing.T) {
		rig.t = t
		var st api.State
		rig.must("GET", "/api/state", nil, &st)
		rig.must("GET", "/api/catalog?lang=en", nil, &api.Catalog{})
		rig.must("POST", "/api/goto", api.GotoRequest{Step: api.StepFind}, &st)
		var disc api.DiscoverResponse
		rig.must("POST", "/api/find/discover", nil, &disc)
		var fc api.FindConnectResponse
		rig.must("POST", "/api/find/connect", api.ConnectURLRequest{URL: inst.BaseURL}, &fc)
		if !fc.Onboarded || fc.BaseURL != inst.BaseURL {
			t.Fatalf("find/connect: %+v", fc)
		}
		// a signed-in call before sign-in is refused with an error key and no detail leak
		if got := rig.call("POST", "/api/check", nil, nil); got != 401 {
			t.Fatalf("check before sign-in: %d", got)
		}
		var sb api.SignInBeginResponse
		rig.must("POST", "/api/signin/begin", nil, &sb)
		code, results := runLogin(t, sb.AuthorizeURL, harness.CredentialsPath(inst.Name))
		if code != 0 {
			t.Fatalf("login.mjs exit %d\n%s", code, results)
		}
		for deadline := time.Now().Add(30 * time.Second); !st.SignedIn; time.Sleep(200 * time.Millisecond) {
			rig.must("GET", "/api/state", nil, &st)
			if time.Now().After(deadline) {
				t.Fatal("the callback never signed in")
			}
		}
		var cr api.CheckResult
		rig.must("POST", "/api/check", nil, &cr)
		if !cr.OK || !cr.Facts.IsAdmin {
			t.Fatalf("check: %+v", cr)
		}
		rig.must("POST", "/api/goto", api.GotoRequest{Step: api.StepBackup}, &st)
		var bs api.BackupStatus
		rig.must("POST", "/api/backup/start", nil, &bs)
		for deadline := time.Now().Add(5 * time.Minute); bs.State != api.BackupDone; time.Sleep(300 * time.Millisecond) {
			rig.must("GET", "/api/backup/status", nil, &bs)
			if bs.State == api.BackupFailed || time.Now().After(deadline) {
				t.Fatalf("safety backup: %+v", bs)
			}
		}
		for _, s := range []api.StepID{api.StepAssistants, api.StepAccess, api.StepConnect} {
			var last int
			for i := 0; i < 50; i++ {
				if last = rig.call("POST", "/api/goto", api.GotoRequest{Step: s}, &st); last != 409 {
					break
				}
				time.Sleep(100 * time.Millisecond)
			}
			if last != 200 {
				t.Fatalf("goto %s: %d", s, last)
			}
		}
		var al api.AssistantsResponse
		rig.must("GET", "/api/assistants", nil, &al)
		var mv api.McpView
		rig.must("GET", "/api/mcp", nil, &mv)
		var ev api.ExposeView
		rig.must("GET", "/api/expose", nil, &ev)
		var ids []string
		for _, e := range ev.All() {
			if e.Preselected && !e.Risky && len(ids) < 2 {
				ids = append(ids, e.EntityID)
			}
		}
		if len(ids) == 0 {
			t.Fatal("demo offers nothing to expose")
		}
		req := api.ConnectRequest{Assistants: []api.AssistantID{api.AssistantClaudeCode, api.AssistantAntigravity, api.AssistantCodex}, Expose: ids}
		var plan api.PlanResponse
		rig.must("POST", "/api/connect/plan", req, &plan)
		var res api.ConnectResult
		req.PlanID = plan.PlanID
		rig.must("POST", "/api/connect/apply", req, &res)
		if len(res.Changes) != len(plan.Changes) || len(res.Changes) == 0 {
			t.Fatalf("apply did %d changes, plan %d", len(res.Changes), len(plan.Changes))
		}
		for i, c := range res.Changes {
			if !c.OK {
				t.Fatalf("change %d (%s) failed: %s", i, c.Kind, c.Error)
			}
		}
		for _, id := range []string{"claude_code", "antigravity", "codex"} {
			if v := res.Verify[id]; !v.OK || v.Tools == 0 {
				t.Fatalf("verify %s: %+v", id, v)
			}
		}
		rig.must("POST", "/api/goto", api.GotoRequest{Step: api.StepBackups}, &st)
		var bv api.BackupsView
		rig.must("GET", "/api/backups", nil, &bv)
		rig.must("POST", "/api/backups/apply", api.BackupsApplyRequest{Automatic: true}, &bv)
		// the backup encryption key HA now holds is a secret too
		var cfg struct {
			Config struct {
				CreateBackup struct {
					Password *string `json:"password"`
				} `json:"create_backup"`
			} `json:"config"`
		}
		adminCall(t, adminConn(t, inst), map[string]any{"type": "backup/config/info"}, &cfg)
		if p := cfg.Config.CreateBackup.Password; p != nil {
			rig.secret(*p)
		}
		var jr api.JournalResponse
		rig.must("GET", "/api/journal", nil, &jr)
		if len(jr.Entries) == 0 {
			t.Fatal("empty journal after a full flow")
		}
		rig.must("GET", "/api/state", nil, &st)
		time.Sleep(500 * time.Millisecond) // let the last events arrive

		// the long-lived tokens now sitting in the assistants' files
		found := 0
		for _, rel := range []string{".claude.json", ".gemini/config/mcp_config.json", ".codex/config.toml"} {
			b, err := os.ReadFile(filepath.Join(home, rel))
			if err != nil {
				t.Fatal(err)
			}
			for _, m := range jwtShape.FindAll(b, -1) {
				rig.secret(string(m))
				found++
			}
		}
		if found < 3 {
			t.Fatalf("expected a token in each of the three files, found %d", found)
		}

		rig.mu.Lock()
		defer rig.mu.Unlock()
		if len(rig.outputs) < 30 {
			t.Fatalf("only %d outputs recorded", len(rig.outputs))
		}
		for _, ev := range []string{"state", "backup", "connect"} {
			if rig.events[ev] == 0 {
				t.Errorf("no %q event seen on the stream", ev)
			}
		}
		for _, out := range rig.outputs {
			for _, s := range rig.secrets {
				if strings.Contains(out, s) {
					// never print the secret or the surrounding text
					t.Fatalf("a credential value (%d chars, starts %q...) appears in an API response or SSE frame", len(s), s[:2])
				}
			}
		}
		t.Logf("scanned %d outputs for %d secrets; events seen: %v", len(rig.outputs), len(rig.secrets), rig.events)
	})
	if !ok {
		t.Fatal("the flow failed; the quit check needs it")
	}

	t.Run("QuitRevokes", func(t *testing.T) {
		rig.t = t
		if n := sessionTokens(t, inst, base); n == 0 {
			t.Fatal("before quit, Home Assistant lists no sign-in for this program: the check cannot prove anything")
		}
		rig.must("POST", "/api/quit", nil, nil)
		select {
		case err := <-rig.errc:
			if err != nil {
				t.Fatalf("Serve: %v", err)
			}
		case <-time.After(30 * time.Second):
			t.Fatal("the server did not stop after /api/quit")
		}
		if _, err := (&http.Client{Timeout: 2 * time.Second}).Get(base + "/"); err == nil {
			t.Fatal("still listening after quit")
		}
		if n := sessionTokens(t, inst, base); n != 0 {
			t.Fatalf("Home Assistant still lists %d sign-in(s) for this program after quit", n)
		}
		if !strings.Contains(fmt.Sprint(eng.State().SignedIn), "false") {
			t.Fatal("the engine still holds a signed-in session")
		}
	})
}
