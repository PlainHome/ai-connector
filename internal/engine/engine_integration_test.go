//go:build integration

package engine

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"sort"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/plainhome/ai-connector/catalog"
	"github.com/plainhome/ai-connector/internal/api"
	"github.com/plainhome/ai-connector/internal/assistants"
	"github.com/plainhome/ai-connector/internal/haws"
	"github.com/plainhome/ai-connector/test/harness"
)

// One throwaway Home Assistant (stable, seeded with default_config + demo)
// for the whole file. The subtests of TestEngineIntegration are a deliberate
// SEQUENCE and run in order: FullPath -> ConnectApplyTwiceIsIdempotent ->
// ResumeAfterRestart -> UndoLeavesForeignChanges -> UndoEverything ->
// StateAndJournalHaveNoSecrets -> OnlyDialsHomeAssistant. Each checks its
// precondition and fails with a clear message when an earlier one did not
// leave what it needs; a failed subtest stops the sequence.

func browserDirI(t *testing.T) string {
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

// runLoginI drives Home Assistant's real login page (RESULT lines only).
func runLoginI(t *testing.T, authorizeURL, credsFile string) (int, string) {
	t.Helper()
	dir := browserDirI(t)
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

// fixture is shared by the subtests.
type fixture struct {
	inst    *harness.Instance
	home    string
	stateD  string
	orig    map[string][]byte
	engines []*Engine
	e       *Engine

	hasKey bool   // set by backupSummary: an encryption key is set
	key4   string // the last four characters of that key (test proof input)

	mu      sync.Mutex
	outputs []string // every JSON the engine returned or emitted
	secrets []string // every credential value known to the test
}

func (fx *fixture) record(t *testing.T, v any) {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	fx.mu.Lock()
	fx.outputs = append(fx.outputs, string(b))
	fx.mu.Unlock()
}

func (fx *fixture) secret(vals ...string) {
	fx.mu.Lock()
	defer fx.mu.Unlock()
	for _, v := range vals {
		if len(v) >= 8 && !slices.Contains(fx.secrets, v) {
			fx.secrets = append(fx.secrets, v)
		}
	}
}

// newEngine opens an engine on the fixture's state dir and home, with a
// callback listener as its origin.
func (fx *fixture) newEngine(t *testing.T) (*Engine, *httptest.Server, chan error) {
	t.Helper()
	done := make(chan error, 4)
	var e *Engine
	cb := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/auth/callback" {
			http.NotFound(w, r)
			return
		}
		q := r.URL.Query()
		st, err := e.SignInComplete(r.Context(), q.Get("state"), q.Get("code"))
		if err == nil {
			fx.record(t, st)
		}
		done <- err
		_, _ = w.Write([]byte("<!doctype html><title>ok</title>ok"))
	}))
	t.Cleanup(cb.Close)
	var err error
	e, err = New(Options{StateDir: fx.stateD, HomeDir: fx.home, Hostname: "test-pc",
		Notify: func(name string, p any) { fx.record(t, p) }})
	if err != nil {
		t.Fatal(err)
	}
	e.SetEnv(testEnv(fx.home))
	e.SetOrigin(cb.URL)
	fx.engines = append(fx.engines, e)
	return e, cb, done
}

func (fx *fixture) signIn(t *testing.T, e *Engine, done chan error) {
	t.Helper()
	u, err := e.SignInBegin()
	if err != nil {
		t.Fatalf("SignInBegin: %v", err)
	}
	code, results := runLoginI(t, u.AuthorizeURL, harness.CredentialsPath(fx.inst.Name))
	if code != 0 {
		t.Fatalf("login.mjs exit %d\n%s", code, results)
	}
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("SignInComplete: %v", err)
		}
	case <-time.After(20 * time.Second):
		t.Fatal("callback never completed")
	}
	if !e.State().SignedIn {
		t.Fatal("not signed in after the callback")
	}
}

// admin is a direct websocket with the harness's own token, for checks.
func (fx *fixture) admin(t *testing.T) *haws.Conn {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	c, err := haws.Dial(ctx, fx.inst.BaseURL, fx.inst.Creds.LongLivedToken)
	if err != nil {
		t.Fatalf("admin websocket: %v", err)
	}
	t.Cleanup(func() { _ = c.Close() })
	return c
}

func call(t *testing.T, c *haws.Conn, msg map[string]any, out any) {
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

func (fx *fixture) exposedNow(t *testing.T) []string {
	t.Helper()
	var r struct {
		Exposed map[string]map[string]bool `json:"exposed_entities"`
	}
	call(t, fx.admin(t), map[string]any{"type": "homeassistant/expose_entity/list"}, &r)
	var out []string
	for id, a := range r.Exposed {
		if a["conversation"] {
			out = append(out, id)
		}
	}
	sort.Strings(out)
	return out
}

func (fx *fixture) mcpEntries(t *testing.T) []string {
	t.Helper()
	var l []struct {
		EntryID string `json:"entry_id"`
	}
	call(t, fx.admin(t), map[string]any{"type": "config_entries/get", "domain": "mcp_server"}, &l)
	var out []string
	for _, e := range l {
		out = append(out, e.EntryID)
	}
	return out
}

// settle waits until Home Assistant has finished exposing the demo entities
// it exposes by itself at start-up (the list is unchanged for 5 s).
func (fx *fixture) settle(t *testing.T) {
	t.Helper()
	prev := strings.Join(fx.exposedNow(t), ",")
	stable := time.Now()
	for deadline := time.Now().Add(2 * time.Minute); time.Now().Before(deadline); {
		time.Sleep(time.Second)
		cur := strings.Join(fx.exposedNow(t), ",")
		if cur != prev || cur == "" {
			prev, stable = cur, time.Now()
			continue
		}
		if time.Since(stable) >= 5*time.Second {
			return
		}
	}
	t.Fatal("exposure never settled")
}

// backupSummary is the backup schedule and agents, with the password
// registered as a secret and dropped.
func (fx *fixture) backupSummary(t *testing.T) string {
	t.Helper()
	var r struct {
		Config struct {
			CreateBackup struct {
				AgentIDs []string `json:"agent_ids"`
				Password *string  `json:"password"`
			} `json:"create_backup"`
			Schedule struct {
				Recurrence string `json:"recurrence"`
			} `json:"schedule"`
			Retention  json.RawMessage `json:"retention"`
			Configured bool            `json:"automatic_backups_configured"`
		} `json:"config"`
	}
	call(t, fx.admin(t), map[string]any{"type": "backup/config/info"}, &r)
	fx.hasKey = false
	if p := r.Config.CreateBackup.Password; p != nil && *p != "" {
		fx.secret(*p)
		fx.hasKey = true
		fx.key4 = (*p)[len(*p)-4:]
	}
	return fmt.Sprintf("%s %v configured=%v retention=%s", r.Config.Schedule.Recurrence, sorted(r.Config.CreateBackup.AgentIDs),
		r.Config.Configured, r.Config.Retention)
}

// fileTokens reads our tokens back from the three config files.
func (fx *fixture) fileTokens(t *testing.T) map[string]string {
	t.Helper()
	out := map[string]string{}
	for _, a := range assistants.All(testEnv(fx.home)) {
		if !a.Supported {
			continue
		}
		if tok := readFileToken(a); tok != "" {
			out[a.ID] = tok
			fx.secret(tok)
		}
	}
	return out
}

func apiStatus(t *testing.T, base, token string) int {
	t.Helper()
	req, _ := http.NewRequest("GET", base+"/api/", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("GET /api/: request failed")
	}
	resp.Body.Close()
	return resp.StatusCode
}

func (fx *fixture) filesEqualOriginal(t *testing.T) {
	t.Helper()
	for p, b := range fx.orig {
		got, err := os.ReadFile(p)
		if err != nil {
			t.Errorf("%s: %v", p, err)
			continue
		}
		if !bytes.Equal(got, b) {
			t.Errorf("%s differs from the original (len %d, want %d)", p, len(got), len(b))
		}
	}
}

// chooseExpose picks entities to expose: up to two pre-selected ones, and
// one risky one (with its domain confirmed) if there is any.
func chooseExpose(v api.ExposeView) (ids, confirm []string) {
	for _, en := range v.All() {
		if en.Preselected && len(ids) < 2 {
			ids = append(ids, en.EntityID)
		}
	}
	for _, en := range v.All() {
		if en.Risky && !en.Exposed {
			return append(ids, en.EntityID), []string{en.Domain}
		}
	}
	return ids, nil
}

func (fx *fixture) request(t *testing.T, e *Engine) api.ConnectRequest {
	t.Helper()
	v, err := e.ExposeView(context.Background())
	if err != nil {
		t.Fatalf("ExposeView: %v", err)
	}
	fx.record(t, v)
	// the device and room registries are read: the demo's entries belong to devices, and the lock devices are whole
	devices := len(v.Locks.Devices)
	for _, r := range v.Rooms {
		devices += len(r.Devices)
	}
	if devices == 0 {
		t.Errorf("no entry of the demo is listed under a device: %+v", v.Locks)
	}
	ids, confirm := chooseExpose(v)
	if len(ids) == 0 {
		t.Fatal("demo offers nothing to expose")
	}
	return api.ConnectRequest{
		Assistants:   []api.AssistantID{api.AssistantClaudeCode, api.AssistantAntigravity, api.AssistantCodex},
		Expose:       ids,
		ConfirmRisky: confirm,
	}
}

func (fx *fixture) apply(t *testing.T, e *Engine, req api.ConnectRequest) api.ConnectResult {
	t.Helper()
	ctx := context.Background()
	p, err := e.ConnectPlan(ctx, req)
	if err != nil {
		t.Fatalf("ConnectPlan: %v", err)
	}
	fx.record(t, p)
	req.PlanID = p.PlanID
	res, err := e.ConnectApply(ctx, req)
	if err != nil {
		t.Fatalf("ConnectApply: %v", err)
	}
	fx.record(t, res)
	if len(res.Changes) != len(p.Changes) {
		t.Fatalf("apply did %d changes, plan announced %d", len(res.Changes), len(p.Changes))
	}
	for i, c := range res.Changes {
		if c.Kind != p.Changes[i].Kind || c.Target != p.Changes[i].Target {
			t.Fatalf("change %d differs from the plan: %s %s", i, c.Kind, c.Target)
		}
		if !c.OK {
			t.Fatalf("change %d (%s %s) failed: %s", i, c.Kind, c.Target, c.Error)
		}
		if strings.Contains(c.Text, ".plan") {
			t.Fatalf("change %d (%s) applied but still says %s (U3)", i, c.Kind, c.Text)
		}
		if c.Kind == api.ChangeExpose && (c.Params["names"] == "" || strings.Contains(c.Params["names"], ".")) {
			t.Fatalf("expose names are not friendly names (U1)")
		}
	}
	for _, id := range []string{"claude_code", "antigravity", "codex"} {
		if v := res.Verify[id]; !v.OK || v.Tools == 0 {
			t.Fatalf("verify %s: %+v", id, v)
		}
	}
	fx.fileTokens(t)
	return res
}

func TestEngineIntegration(t *testing.T) {
	if left, _ := harness.List(context.Background()); len(left) > 0 {
		t.Fatalf("leftover test instances exist: %v (run make harness-reap)", left)
	}
	img, err := harness.MatrixImage("stable")
	if err != nil {
		t.Fatal(err)
	}
	seed, err := filepath.Abs("testdata/seed")
	if err != nil {
		t.Fatal(err)
	}
	inst := harness.StartT(t, harness.Options{Image: img, SeedDir: seed})
	t.Logf("Home Assistant %s at %s", inst.Version, inst.BaseURL)
	fx := &fixture{inst: inst, home: shortTemp(t), stateD: shortTemp(t)}
	fx.orig = seedHome(t, fx.home)
	fx.secret(inst.Creds.Password, inst.Creds.AccessToken, inst.Creds.RefreshToken, inst.Creds.LongLivedToken)
	ctx := context.Background()
	instURL, _ := url.Parse(inst.BaseURL)

	var before struct {
		exposed []string
		backup  string
	}
	var req api.ConnectRequest

	ok := t.Run("FullPath", func(t *testing.T) {
		fx.settle(t)
		before.backup = fx.backupSummary(t)
		if len(fx.mcpEntries(t)) != 0 {
			t.Fatal("the fresh instance already has an mcp_server entry")
		}
		e, _, done := fx.newEngine(t)
		fx.e = e
		if _, err := e.Goto(api.StepFind); err != nil {
			t.Fatal(err)
		}
		fc, err := e.Connect(ctx, inst.BaseURL)
		if err != nil || !fc.Onboarded || fc.BaseURL != inst.BaseURL {
			t.Fatalf("Connect: %+v %v", fc, err)
		}
		fx.signIn(t, e, done)
		cr, err := e.Check(ctx)
		if err != nil {
			t.Fatalf("Check: %v", err)
		}
		fx.record(t, cr)
		if !cr.OK || cr.Facts.Version != inst.Version || !cr.Facts.IsAdmin {
			t.Fatalf("Check: %+v", cr)
		}
		if len(cr.Problems) != 1 || cr.Problems[0].Code != "container_limited" {
			t.Fatalf("problems on Container: %+v", cr.Problems)
		}
		if _, err := e.Goto(api.StepBackup); err != nil {
			t.Fatal(err)
		}
		if _, err := e.BackupStart(ctx); err != nil {
			t.Fatalf("BackupStart: %v", err)
		}
		deadline := time.Now().Add(5 * time.Minute)
		var bs api.BackupStatus
		for time.Now().Before(deadline) {
			if bs = e.BackupStatus(); bs.State == api.BackupDone || bs.State == api.BackupFailed {
				break
			}
			time.Sleep(200 * time.Millisecond)
		}
		fx.record(t, bs)
		if bs.State != api.BackupDone || bs.BackupID == "" || !strings.HasPrefix(bs.Name, "plainhome-ai-connector safety backup ") || bs.Stage != stageDoneUnencrypt {
			t.Fatalf("safety backup: %+v", bs)
		}
		var info struct {
			Backups []struct {
				ID string `json:"backup_id"`
			} `json:"backups"`
		}
		call(t, fx.admin(t), map[string]any{"type": "backup/info"}, &info)
		found := false
		for _, b := range info.Backups {
			found = found || b.ID == bs.BackupID
		}
		if !found {
			t.Fatal("the safety backup is not in backup/info")
		}
		// the copy on this computer, downloaded from the real Home Assistant
		if bs.Size <= 0 || bs.Copy == nil || bs.Copy.State != api.BackupIdle {
			t.Fatalf("the finished backup shows no size or no idle copy: %+v", bs)
		}
		if _, err := e.BackupCopy(ctx); err != nil {
			t.Fatalf("BackupCopy: %v", err)
		}
		var cs api.BackupStatus
		for time.Now().Before(deadline) {
			if cs = e.BackupStatus(); cs.Copy != nil && (cs.Copy.State == api.BackupDone || cs.Copy.State == api.BackupFailed) {
				break
			}
			time.Sleep(100 * time.Millisecond)
		}
		fx.record(t, cs)
		if cs.Copy == nil || cs.Copy.State != api.BackupDone || filepath.Dir(cs.Copy.Path) != fx.home {
			t.Fatalf("the copy: %+v", cs.Copy)
		}
		if fi, err := os.Stat(cs.Copy.Path); err != nil || fi.Size() != bs.Size || fi.Mode().Perm()&0o077 != 0 && runtime.GOOS != "windows" {
			t.Fatalf("copy file: %v %v", fi, err)
		}
		for i := 0; i < 50 && e.beginLong() != nil; i++ {
			time.Sleep(50 * time.Millisecond)
		}
		e.endLong()
		for _, s := range []api.StepID{api.StepAssistants, api.StepAccess, api.StepConnect} {
			if _, err := e.Goto(s); err != nil {
				t.Fatalf("Goto %s: %v", s, err)
			}
		}
		mv, err := e.McpView(ctx)
		if err != nil || mv.Entry != api.McpAbsent {
			t.Fatalf("McpView before: %+v %v", mv, err)
		}
		al, _ := e.Assistants()
		fx.record(t, al)
		req = fx.request(t, e)
		checkPreselection(t, e)
		// refusal before anything changes: the risky domain unconfirmed
		if len(req.ConfirmRisky) > 0 {
			bad := req
			bad.ConfirmRisky = nil
			if _, err := e.ConnectApply(ctx, bad); err == nil || err.(*Error).Key != keyRiskyNotConfirmed {
				t.Fatalf("unconfirmed risky: %v", err)
			}
			if len(fx.mcpEntries(t)) != 0 {
				t.Fatal("a refused apply changed Home Assistant")
			}
		}
		before.exposed = fx.exposedNow(t)
		fx.apply(t, e, req)
		mv, err = e.McpView(ctx)
		if err != nil || mv.Entry != api.McpPresent || mv.Scope != api.ScopeAssist {
			t.Fatalf("McpView after: %+v %v", mv, err)
		}
		probeSecondMcpEntry(t, fx, e, req)
		for _, id := range req.Expose {
			if !slices.Contains(fx.exposedNow(t), id) {
				t.Fatalf("%s not exposed", id)
			}
		}
		if st := e.State(); st.Steps[api.StepConnect] != api.StatusDone {
			t.Fatalf("connect step %s", st.Steps[api.StepConnect])
		}
		if _, err := e.Goto(api.StepBackups); err != nil {
			t.Fatal(err)
		}
		bv, err := e.BackupsView(ctx)
		if err != nil || bv.Automatic || len(bv.Agents) == 0 {
			t.Fatalf("BackupsView: %+v %v", bv, err)
		}
		bv, err = e.BackupsApply(ctx, true, nil)
		if err != nil || !bv.Automatic || !bv.EmergencyKitNeeded {
			t.Fatalf("BackupsApply: %+v %v", bv, err)
		}
		fx.record(t, bv)
		s := fx.backupSummary(t)
		if !strings.HasPrefix(s, "daily ") || !fx.hasKey {
			t.Fatalf("backup config after apply: %s, key set %v", s, fx.hasKey)
		}
		// R1: nothing was set before, so the engine also set the flag and
		// "keep the 3 newest"; Home Assistant shows exactly that
		if !strings.Contains(before.backup, `retention={"copies":null,"days":null}`) {
			t.Fatalf("precondition: a fresh instance has no retention: %s", before.backup)
		}
		if !strings.Contains(s, "configured=true") || !strings.HasSuffix(s, `retention={"copies":3,"days":null}`) {
			t.Fatalf("R1 on the real server: %s", s)
		}
		// the kit is proven against the key the real Home Assistant holds: a
		// wrong proof says no and changes nothing, the right one sets the mark
		bad, err := e.VerifyKit(ctx, api.KitVerifyRequest{Last4: "0000"})
		if err != nil || bad.OK {
			t.Fatalf("a wrong proof: %+v %v", bad, err)
		}
		if bv, err = e.BackupsView(ctx); err != nil || !bv.EmergencyKitNeeded {
			t.Fatalf("a wrong proof must leave the kit needed: %+v %v", bv, err)
		}
		good, err := e.VerifyKit(ctx, api.KitVerifyRequest{Last4: fx.key4})
		fx.record(t, good)
		if err != nil || !good.OK {
			t.Fatalf("the right proof: %+v %v", good, err)
		}
		bv, err = e.BackupsApply(ctx, true, nil)
		if err != nil || bv.EmergencyKitNeeded || e.State().Steps[api.StepBackups] != api.StatusDone {
			t.Fatalf("kit saved: %+v %v", bv, err)
		}
		fx.record(t, e.Journal())
		fx.record(t, e.State())
	})
	if !ok {
		return
	}

	ok = t.Run("ConnectApplyTwiceIsIdempotent", func(t *testing.T) {
		e := fx.e
		if e == nil || len(req.Assistants) == 0 || e.State().Steps[api.StepConnect] != api.StatusDone {
			t.Fatal("precondition: FullPath must have connected the assistants")
		}
		files := map[string][]byte{}
		for p := range fx.orig {
			files[p], _ = os.ReadFile(p)
		}
		journalLen := len(e.Journal().Entries)
		p, err := e.ConnectPlan(ctx, req)
		if err != nil || len(p.Changes) != 0 {
			t.Fatalf("second plan: %d changes %v", len(p.Changes), err)
		}
		res := fx.apply(t, e, req)
		if len(res.Changes) != 0 {
			t.Fatalf("second apply made %d changes", len(res.Changes))
		}
		for p, b := range files {
			if got, _ := os.ReadFile(p); !bytes.Equal(got, b) {
				t.Errorf("%s rewritten by the second apply", p)
			}
		}
		if n := len(e.Journal().Entries); n != journalLen {
			t.Errorf("journal grew %d -> %d", journalLen, n)
		}
	})
	if !ok {
		return
	}

	ok = t.Run("ResumeAfterRestart", func(t *testing.T) {
		if fx.e == nil || len(fx.engines) == 0 {
			t.Fatal("precondition: an engine from FullPath")
		}
		if err := fx.e.Quit(ctx); err != nil {
			t.Fatal(err)
		}
		e, _, done := fx.newEngine(t)
		fx.e = e
		st := e.State()
		if st.SignedIn || st.Current != api.StepSignin || st.BaseURL != inst.BaseURL {
			t.Fatalf("after restart: %+v", st)
		}
		if finished(st.Steps[api.StepSignin]) || finished(st.Steps[api.StepCheck]) {
			t.Fatalf("signin %s / check %s after restart, want todo", st.Steps[api.StepSignin], st.Steps[api.StepCheck])
		}
		for _, s := range []api.StepID{api.StepFind, api.StepBackup, api.StepConnect, api.StepBackups} {
			if st.Steps[s] != api.StatusDone {
				t.Fatalf("step %s = %s after restart", s, st.Steps[s])
			}
		}
		fx.signIn(t, e, done)
		if _, err := e.Check(ctx); err != nil {
			t.Fatal(err)
		}
		if _, err := e.Goto(api.StepConnect); err != nil {
			t.Fatalf("Goto connect after restart: %v", err)
		}
		// the journal still proves which entries are ours: nothing to do
		p, err := e.ConnectPlan(ctx, req)
		if err != nil || len(p.Changes) != 0 {
			t.Fatalf("plan after restart: %d changes %v", len(p.Changes), err)
		}
		al, _ := e.Assistants()
		for _, a := range al.Assistants {
			if a.Supported && a.Entry != api.EntryOurs {
				t.Fatalf("%s entry %s after restart", a.ID, a.Entry)
			}
		}
	})
	if !ok {
		return
	}

	ok = t.Run("UndoLeavesForeignChanges", func(t *testing.T) {
		e := fx.e
		toks := fx.fileTokens(t)
		if e == nil || !e.State().SignedIn || len(toks) != 3 || len(fx.mcpEntries(t)) != 1 {
			t.Fatal("precondition: a signed-in engine with three connected assistants and our MCP entry")
		}
		// the user adds a server of their own to the Claude Code file
		cp := filepath.Join(fx.home, ".claude.json")
		cur, _ := os.ReadFile(cp)
		userAdded := bytes.Replace(cur, []byte(`"theme": "dark",`), []byte(`"theme": "dark",
  "userSetting": true,`), 1)
		if bytes.Equal(userAdded, cur) {
			t.Fatal("could not add the user's setting")
		}
		if err := os.WriteFile(cp, userAdded, 0o600); err != nil {
			t.Fatal(err)
		}
		// ... and widens the MCP entry in Home Assistant's UI
		entry := fx.mcpEntries(t)[0]
		widen(t, inst, entry)
		res, err := e.Undo(ctx, nil)
		if err != nil {
			t.Fatalf("Undo: %v", err)
		}
		fx.record(t, res)
		byKind := map[string]api.UndoResult{}
		for _, r := range res.Results {
			for _, j := range e.Journal().Entries {
				if j.ID == r.ID {
					byKind[j.Kind] = r
				}
			}
		}
		if r := byKind[kindMcpScope]; !r.OK {
			// N4: our entry is deleted by the same undo, so its scope is not
			// restored (never widened before a delete), whatever the user set
			t.Errorf("scope undo with the entry deleted in the same undo: %+v", r)
		}
		for _, k := range []string{kindToken, kindConfigFile, kindMcpEntry, kindExpose, kindBackups} {
			if r := byKind[k]; !r.OK {
				t.Errorf("undo %s: %+v", k, r)
			}
		}
		got, _ := os.ReadFile(cp)
		want := bytes.Replace(fx.orig[cp], []byte(`"theme": "dark",`), []byte(`"theme": "dark",
  "userSetting": true,`), 1)
		if !bytes.Equal(got, want) {
			t.Errorf("Claude Code file after undo: len %d, want the original plus the user's line (len %d)", len(got), len(want))
		}
		for id, tok := range toks {
			if st := apiStatus(t, inst.BaseURL, tok); st != http.StatusUnauthorized {
				t.Errorf("%s token after undo: GET /api/ %d, want 401", id, st)
			}
		}
		if len(fx.mcpEntries(t)) != 0 {
			t.Error("our mcp_server entry survived undo")
		}
		if got := fx.exposedNow(t); !slices.Equal(got, before.exposed) {
			t.Errorf("exposure after undo: %v, want %v", got, before.exposed)
		}
		if s := fx.backupSummary(t); s != before.backup {
			t.Errorf("backup schedule/agents/retention after undo: %s, want %s", s, before.backup)
		}
		if !fx.hasKey {
			t.Error("undo (which never sends a password) left no encryption key: backup/config/update cleared an omitted password")
		}
		// put the user's file back to the original for the next subtest
		if err := os.WriteFile(cp, fx.orig[cp], 0o600); err != nil {
			t.Fatal(err)
		}
	})
	if !ok {
		return
	}

	ok = t.Run("UndoEverything", func(t *testing.T) {
		e := fx.e
		if e == nil || !e.State().SignedIn {
			t.Fatal("precondition: a signed-in engine")
		}
		fx.filesEqualOriginal(t)
		if _, err := e.Goto(api.StepConnect); err != nil {
			t.Fatalf("Goto connect: %v", err)
		}
		req = fx.request(t, e)
		before.exposed = fx.exposedNow(t)
		fx.apply(t, e, req)
		toks := fx.fileTokens(t)
		if len(toks) != 3 {
			t.Fatalf("tokens in files: %d", len(toks))
		}
		if _, err := e.Goto(api.StepBackups); err != nil {
			t.Fatal(err)
		}
		if _, err := e.BackupsApply(ctx, true, nil); err != nil {
			t.Fatal(err)
		}
		res, err := e.Undo(ctx, nil)
		if err != nil {
			t.Fatalf("Undo: %v", err)
		}
		fx.record(t, res)
		for _, r := range res.Results {
			if !r.OK {
				t.Errorf("undo %s: %s", r.ID, r.Error)
			}
		}
		fx.filesEqualOriginal(t)
		for id, tok := range toks {
			if st := apiStatus(t, inst.BaseURL, tok); st != http.StatusUnauthorized {
				t.Errorf("%s token after undo: %d, want 401", id, st)
			}
		}
		if n := len(fx.mcpEntries(t)); n != 0 {
			t.Errorf("mcp entries after undo: %d", n)
		}
		if got := fx.exposedNow(t); !slices.Equal(got, before.exposed) {
			t.Errorf("exposure after undo: %v, want %v", got, before.exposed)
		}
		if s := fx.backupSummary(t); s != before.backup {
			t.Errorf("backup config after undo: %s, want %s", s, before.backup)
		}
		st := e.State()
		if finished(st.Steps[api.StepConnect]) || st.Steps[api.StepBackup] != api.StatusDone {
			t.Errorf("steps after undo: %v", st.Steps)
		}
		fx.record(t, st)
		fx.record(t, e.Journal())
	})
	if !ok {
		return
	}

	t.Run("StateAndJournalHaveNoSecrets", func(t *testing.T) {
		fx.backupSummary(t) // registers the encryption key Home Assistant now holds
		b, err := os.ReadFile(filepath.Join(fx.stateD, "state.json"))
		if err != nil {
			t.Fatal(err)
		}
		fx.mu.Lock()
		outputs := append(append([]string{}, fx.outputs...), string(b))
		secrets := append([]string{}, fx.secrets...)
		fx.mu.Unlock()
		// long-lived tokens (6: two applies of three), harness credentials (4), the backup key (1)
		if len(secrets) < 11 {
			t.Fatalf("only %d secrets known to the test; the scan would prove little", len(secrets))
		}
		for i, s := range secrets {
			for j, o := range outputs {
				if strings.Contains(o, s) {
					t.Errorf("secret %d (len %d) appears in output %d (len %d)", i, len(s), j, len(o))
				}
			}
		}
		t.Logf("scanned %d outputs for %d secrets", len(outputs), len(secrets))
	})

	t.Run("OnlyDialsHomeAssistant", func(t *testing.T) {
		// The rule is the documented list (catalog/promise.json): the test and
		// the page that promises it cannot differ.
		cat, err := catalog.Load()
		if err != nil {
			t.Fatal(err)
		}
		total := 0
		for _, e := range fx.engines {
			for _, a := range e.dials.list() {
				total++
				if !cat.Promise().AllowedDial(a, instURL.Host) {
					t.Errorf("the engine dialled %q, which the documented list in catalog/promise.json does not allow", a)
				}
			}
			for _, a := range e.dials.listSSH() {
				if !cat.Promise().AllowedSSHDial(a, instURL.Host) {
					t.Errorf("the engine's SSH client dialled %q, which the documented list does not allow", a)
				}
			}
			for _, n := range e.dials.listNames() {
				if !cat.Promise().AllowedName(n) && n != instURL.Hostname() {
					t.Errorf("the engine asked the name lookup for %q, which the documented list does not allow", n)
				}
			}
		}
		if total == 0 {
			t.Fatal("no dials recorded: the recording client was not used")
		}
		t.Logf("%d dials, all to %s", total, instURL.Host)
	})

	for _, e := range fx.engines {
		_ = e.Quit(ctx)
	}
}

// widen sets the mcp_server entry back to all APIs through the options flow,
// as a user would in Home Assistant's UI.
func widen(t *testing.T, inst *harness.Instance, entry string) {
	t.Helper()
	post := func(path string, body any) map[string]any {
		b, _ := json.Marshal(body)
		r, _ := http.NewRequest("POST", inst.BaseURL+path, bytes.NewReader(b))
		r.Header.Set("Authorization", "Bearer "+inst.Creds.LongLivedToken)
		r.Header.Set("Content-Type", "application/json")
		resp, err := http.DefaultClient.Do(r)
		if err != nil {
			t.Fatalf("POST %s: request failed", path)
		}
		defer resp.Body.Close()
		var m map[string]any
		_ = json.NewDecoder(resp.Body).Decode(&m)
		if resp.StatusCode != 200 {
			t.Fatalf("POST %s: %d", path, resp.StatusCode)
		}
		return m
	}
	st := post(optionsPath, map[string]any{"handler": entry})
	id, _ := st["flow_id"].(string)
	done := post(optionsPath+"/"+id, map[string]any{"all_llm_apis": true, "llm_hass_api": []string{}, "require_admin": true, "read_only": false})
	if done["type"] != "create_entry" {
		t.Fatalf("widen: %v", done["type"])
	}
}

// probeSecondMcpEntry asks Home Assistant for a second mcp_server entry. If
// it allows one, the plan must refuse with engine.mcp_several_entries; the
// extra entry is deleted again either way.
func probeSecondMcpEntry(t *testing.T, fx *fixture, e *Engine, req api.ConnectRequest) {
	t.Helper()
	post := func(method, path string, body any) map[string]any {
		var rd *bytes.Reader
		if body != nil {
			b, _ := json.Marshal(body)
			rd = bytes.NewReader(b)
		} else {
			rd = bytes.NewReader(nil)
		}
		r, _ := http.NewRequest(method, fx.inst.BaseURL+path, rd)
		r.Header.Set("Authorization", "Bearer "+fx.inst.Creds.LongLivedToken)
		r.Header.Set("Content-Type", "application/json")
		resp, err := http.DefaultClient.Do(r)
		if err != nil {
			t.Fatalf("%s %s: request failed", method, path)
		}
		defer resp.Body.Close()
		var m map[string]any
		_ = json.NewDecoder(resp.Body).Decode(&m)
		return m
	}
	st := post("POST", flowPath, map[string]any{"handler": "mcp_server"})
	if st["type"] == "abort" {
		t.Logf("a second mcp_server entry is refused by Home Assistant: abort reason=%v", st["reason"])
		return
	}
	id, _ := st["flow_id"].(string)
	done := post("POST", flowPath+"/"+id, map[string]any{})
	if done["type"] != "create_entry" {
		t.Logf("second mcp_server flow ended in %v (reason %v)", done["type"], done["reason"])
		if id != "" {
			post("DELETE", flowPath+"/"+id, nil)
		}
		return
	}
	res, _ := done["result"].(map[string]any)
	extra, _ := res["entry_id"].(string)
	t.Logf("Home Assistant allows a second mcp_server entry (title %v)", done["title"])
	_, err := e.ConnectPlan(context.Background(), req)
	var ee *Error
	if !errors.As(err, &ee) || ee.Key != keyMcpSeveral {
		t.Errorf("plan with two mcp_server entries: %v, want %s", err, keyMcpSeveral)
	}
	post("DELETE", "/api/config/config_entries/entry/"+extra, nil)
	if n := len(fx.mcpEntries(t)); n != 1 {
		t.Fatalf("after deleting the extra entry: %d entries", n)
	}
}

// checkPreselection: on the real demo instance, nothing from Home Assistant's
// housekeeping (backup, sun) or diagnostic is pre-selected (U2).
func checkPreselection(t *testing.T, e *Engine) {
	t.Helper()
	ents, err := func() ([]entity, error) {
		s, err := e.session()
		if err != nil {
			return nil, err
		}
		return s.Entities(context.Background())
	}()
	if err != nil {
		t.Fatalf("entities: %v", err)
	}
	pre, housekeeping := 0, 0
	for _, en := range ents {
		if NotPreselectedPlatforms[en.Platform] || en.Category != "" {
			housekeeping++
			if preselect(en) {
				t.Errorf("%s (%s, %q) pre-selected", en.ID, en.Platform, en.Category)
			}
		}
		if preselect(en) {
			pre++
		}
	}
	if housekeeping == 0 {
		t.Fatal("precondition: the instance has housekeeping sensors (backup, sun)")
	}
	t.Logf("pre-selected %d of %d entities; %d housekeeping or diagnostic left out", pre, len(ents), housekeeping)
}
