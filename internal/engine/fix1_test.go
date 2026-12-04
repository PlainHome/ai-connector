package engine

// Tests for review fix round 1 (C1-C5, I1-I8, the risky list, the minors and
// the controller's additions). Several port the reviewer's reproductions.

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/plainhome/ai-connector/internal/api"
	"github.com/plainhome/ai-connector/internal/assistants"
	"github.com/plainhome/ai-connector/internal/ha"
	"github.com/plainhome/ai-connector/internal/state"
)

func journalOf(r *rig, kind string) []api.JournalEntry {
	var out []api.JournalEntry
	for _, j := range r.e.Journal().Entries {
		if j.Kind == kind {
			out = append(out, j)
		}
	}
	return out
}

func resultFor(res api.ConnectResult, kind api.ChangeKind, assistant string) api.AppliedChange {
	for _, c := range res.Changes {
		if c.Kind == kind && (assistant == "" || c.Params["assistant_id"] == assistant) {
			return c
		}
	}
	return api.AppliedChange{}
}

// ---------------------------------------------------------------- C1

func TestVerifyNeverFollowsRedirect(t *testing.T) {
	var gotAuth atomic.Value
	gotAuth.Store("")
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth.Store(r.Header.Get("Authorization") + "|hit")
		w.WriteHeader(401)
	}))
	defer other.Close()
	haSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, other.URL+"/api/mcp", http.StatusTemporaryRedirect)
	}))
	defer haSrv.Close()
	c, log := newRecordingClient(newRig(t).e)
	_, err := verifyMCP(context.Background(), c, haSrv.URL, "SECRETTOKEN-not-real-1234")
	if verifyKey(err) != keyVerifyFailed {
		t.Errorf("redirect: err %v, want %s", err, keyVerifyFailed)
	}
	if v := gotAuth.Load().(string); v != "" {
		t.Errorf("the second server was contacted (header present: %v)", strings.HasPrefix(v, "Bearer"))
	}
	hu, _ := url.Parse(haSrv.URL)
	for _, a := range log.list() {
		if a != hu.Host {
			t.Errorf("dialled %s", a)
		}
	}
	if len(log.list()) != 1 {
		t.Errorf("dials %d, want 1", len(log.list()))
	}
	// the engine's one client never follows a redirect, whoever uses it
	r := newRig(t)
	if r.e.client.CheckRedirect == nil {
		t.Fatal("engine client follows redirects")
	}
	req, _ := http.NewRequest("GET", haSrv.URL+"/x", nil)
	resp, err := r.e.client.Do(req)
	if err != nil || resp.StatusCode != http.StatusTemporaryRedirect {
		t.Fatalf("engine client followed the redirect: %v %v", err, resp)
	}
	resp.Body.Close()
}

// ---------------------------------------------------------------- C2

func TestLongPathRefusedBeforeAnyChange(t *testing.T) {
	r := newRig(t)
	long := filepath.Join(r.home, "UserNameWithDigits1234567890abcdefGHIJKLmn")
	if err := os.MkdirAll(long, 0o700); err != nil {
		t.Fatal(err)
	}
	orig := seedHome(t, long)
	r.toConnect()
	r.e.SetEnv(testEnv(long))
	writes := r.f.writes
	_, err := r.e.ConnectPlan(context.Background(), api.ConnectRequest{Assistants: []api.AssistantID{api.AssistantClaudeCode}})
	if errKey(t, err) != keyPathNotStorable {
		t.Fatalf("plan: %v, want %s", err, keyPathNotStorable)
	}
	if _, err := r.apply(api.ConnectRequest{Assistants: []api.AssistantID{api.AssistantClaudeCode}}); errKey(t, err) != keyPathNotStorable {
		t.Fatalf("apply: %v", err)
	}
	if r.f.writes != writes || r.f.liveTokens() != 0 {
		t.Fatal("Home Assistant changed")
	}
	for p, b := range orig {
		if string(r.readFile(p)) != string(b) {
			t.Fatalf("%s changed", p)
		}
	}
}

func TestJournalFailureCompensates(t *testing.T) {
	cases := []struct {
		kind  string
		check func(t *testing.T, r *rig, res api.ConnectResult)
	}{
		{kindMcpEntry, func(t *testing.T, r *rig, res api.ConnectResult) {
			if len(r.f.mcpIDs) != 0 {
				t.Error("mcp entry left behind")
			}
		}},
		{kindMcpScope, func(t *testing.T, r *rig, res api.ConnectResult) {
			if len(r.f.mcpIDs) != 0 {
				t.Error("new broad entry left switched on")
			}
		}},
		{kindExpose, func(t *testing.T, r *rig, res api.ConnectResult) {
			if slices.Contains(r.f.exposed(), "light.kitchen") {
				t.Error("exposure not restored")
			}
		}},
		{kindToken, func(t *testing.T, r *rig, res api.ConnectResult) {
			if r.f.liveTokens() != 0 {
				t.Error("unjournalled token left alive")
			}
		}},
		{kindConfigFile, func(t *testing.T, r *rig, res api.ConnectResult) {
			if r.f.liveTokens() != 0 {
				t.Error("token of an undone write left alive")
			}
			for p, b := range r.orig {
				if string(r.readFile(p)) != string(b) {
					t.Errorf("%s not restored after the journal failure", p)
				}
			}
			for _, j := range journalOf(r, kindToken) {
				if !j.Undone {
					t.Error("rolled-back token still active in the journal")
				}
			}
		}},
	}
	for _, c := range cases {
		t.Run(c.kind, func(t *testing.T) {
			r := newRig(t)
			r.toConnect()
			kind := c.kind
			r.e.failAppend = func(k string) bool { return k == kind }
			res := must(r.apply(fullRequest()))
			var failed *api.AppliedChange
			for i := range res.Changes {
				if !res.Changes[i].OK && res.Changes[i].Error != keyNotAttempted && res.Changes[i].Error != keyTokenRolledBack && res.Changes[i].Error != keyMcpRemovedAgain {
					failed = &res.Changes[i]
					break
				}
			}
			if failed == nil || failed.Error != keyStateReverted {
				t.Fatalf("no change reported %s: %+v", keyStateReverted, failed)
			}
			if r.e.State().Steps[api.StepConnect] == api.StatusDone {
				t.Fatal("connect done after a journal failure")
			}
			c.check(t, r, res)
		})
	}
	t.Run("backups", func(t *testing.T) {
		r := newRig(t)
		r.toConnect()
		must(r.apply(fullRequest()))
		must(r.e.Goto(api.StepBackups))
		r.e.failAppend = func(k string) bool { return k == kindBackups }
		if _, err := r.e.BackupsApply(context.Background(), true, nil); errKey(t, err) != keyStateNothing {
			t.Fatalf("err %v", err)
		}
		if r.f.bcfg.Recurrence != "never" || len(r.f.bcfg.AgentIDs) != 0 {
			t.Fatalf("backup settings not restored: %+v", r.f.bcfg)
		}
	})
}

func TestSupersedeAndAppendAreAtomic(t *testing.T) {
	r := newRig(t)
	r.toConnect()
	req := api.ConnectRequest{Assistants: []api.AssistantID{api.AssistantCodex}}
	must(r.apply(req))
	// the token is revoked in Home Assistant: the next apply rewrites the file
	for id := range r.f.tokens {
		delete(r.f.tokens, id)
	}
	r.e.failAppend = func(k string) bool { return k == kindConfigFile }
	must(r.apply(req))
	r.e.failAppend = nil
	cfgs := journalOf(r, kindConfigFile)
	if len(cfgs) != 1 || cfgs[0].Undone {
		t.Fatalf("config entries %+v", cfgs)
	}
	d := r.e.store.Get()
	for _, j := range d.Journal {
		if j.Kind == kindConfigFile && j.Undo["superseded"] == "true" {
			t.Fatal("earlier entry marked superseded although the append failed")
		}
	}
	must(r.e.Undo(context.Background(), nil))
	for p, b := range r.orig {
		if string(r.readFile(p)) != string(b) {
			t.Errorf("%s not restored", p)
		}
	}
}

// ---------------------------------------------------------------- C3

// journalCheckingFiles records, at the moment of each Write, whether the
// token for that assistant is already journalled.
type journalCheckingFiles struct {
	realFiles
	e       *Engine
	seen    map[string]bool
	failFor string
}

func (f journalCheckingFiles) Write(a assistants.Assistant, en assistants.Entry, o writeOptions) (writeResult, error) {
	for _, j := range f.e.store.Get().Journal {
		if j.Kind == kindToken && j.Target == a.ID && !j.Undone {
			f.seen[a.ID] = true
		}
	}
	if a.ID == f.failFor {
		return writeResult{}, &assistants.Error{Key: assistants.KeyNotWritable, Path: a.ConfigPath}
	}
	return f.realFiles.Write(a, en, o)
}

func TestTokenJournalledBeforeFileWrite(t *testing.T) {
	r := newRig(t)
	r.toConnect()
	f := journalCheckingFiles{e: r.e, seen: map[string]bool{}, failFor: assistants.Antigravity}
	r.e.files = f
	r.f.fail["DeleteToken"] = errors.New("delete refused")
	res := must(r.apply(fullRequest()))
	for _, id := range []string{"claude_code", "antigravity"} {
		if !f.seen[id] {
			t.Errorf("%s: token not journalled when its file was written", id)
		}
	}
	if c := resultFor(res, api.ChangeToken, "antigravity"); c.Error != keyCompToken {
		t.Fatalf("failed rollback reported %q", c.Error)
	}
	var active bool
	for _, j := range journalOf(r, kindToken) {
		if j.Target == "antigravity" && !j.Undone {
			active = true
		}
	}
	if !active {
		t.Fatal("token whose delete failed is not left active for undo")
	}
	delete(r.f.fail, "DeleteToken")
	must(r.e.Undo(context.Background(), nil))
	if r.f.liveTokens() != 0 {
		t.Fatalf("undo left %d tokens", r.f.liveTokens())
	}
}

// ---------------------------------------------------------------- C4

func TestConnectRefusedWhileBackupRuns(t *testing.T) {
	r := newRig(t)
	ctx := context.Background()
	r.toSignedIn()
	must(r.e.Check(ctx))
	must(r.e.Goto(api.StepBackup))
	r.f.block = make(chan struct{})
	must(r.e.BackupStart(ctx))
	if _, err := r.e.Connect(ctx, "192.168.1.99"); errKey(t, err) != keyBusy {
		t.Fatalf("Connect during backup: %v", err)
	}
	close(r.f.block)
	r.waitBackup(api.BackupDone)
	if st := r.e.State(); st.BaseURL != testBase || st.Steps[api.StepBackup] != api.StatusDone {
		t.Fatalf("state %+v", st)
	}
}

func TestHostChangeResetsAndGateIsPerInstance(t *testing.T) {
	r := newRig(t)
	ctx := context.Background()
	r.toConnect()
	must(r.e.Goto(api.StepFind))
	must(r.e.Connect(ctx, "192.168.1.99"))
	st := r.e.State()
	for _, s := range stepsAfterFind {
		if finished(st.Steps[s]) {
			t.Errorf("step %s = %s after a host change", s, st.Steps[s])
		}
	}
	if st.SignedIn || st.Facts != nil || r.e.BackupStatus().State != api.BackupIdle {
		t.Fatalf("old session, facts or backup status kept: %+v %+v", st, r.e.BackupStatus())
	}
	// even with every step forced done, B has no safety backup: connect stays shut
	_ = r.e.store.Update(func(d *state.Data) {
		for _, s := range api.StepOrder[:stepIndex(api.StepConnect)] {
			setStep(d, s, api.StatusDone)
		}
	})
	if reachable(r.e.store.Get(), api.StepConnect) {
		t.Fatal("connect reachable on B with only A's safety backup")
	}
	// back to A: A's backup counts again
	must(r.e.Connect(ctx, "192.168.1.20"))
	_ = r.e.store.Update(func(d *state.Data) {
		for _, s := range api.StepOrder[:stepIndex(api.StepConnect)] {
			setStep(d, s, api.StatusDone)
		}
	})
	if !reachable(r.e.store.Get(), api.StepConnect) {
		t.Fatal("A's own safety backup not honoured")
	}
}

func TestSignInForAnotherHostRefused(t *testing.T) {
	r := newRig(t)
	ctx := context.Background()
	must(r.e.Goto(api.StepFind))
	must(r.e.Connect(ctx, "192.168.1.99")) // stored base is .99; the fake session is .20
	if _, err := r.e.SignInComplete(ctx, "good-state", "code"); errKey(t, err) != keySignInOtherHost {
		t.Fatalf("err %v", err)
	}
	if r.e.State().SignedIn || !r.f.revoked {
		t.Fatal("foreign session kept")
	}
}

// ---------------------------------------------------------------- C5

func TestUndoNeverTouchesAnotherHost(t *testing.T) {
	r := newRig(t)
	ctx := context.Background()
	r.toConnect()
	must(r.apply(fullRequest()))
	tokensA := r.f.liveTokens()
	filesA := map[string]string{}
	for p := range r.orig {
		filesA[p] = string(r.readFile(p))
	}
	fB := newFakeHA()
	fB.base = "http://192.168.1.99:8123"
	for i := range fB.ents {
		if fB.ents[i].ID == "light.kitchen" {
			fB.ents[i].Exposed = true
		}
	}
	must(r.e.Goto(api.StepFind))
	must(r.e.Connect(ctx, "192.168.1.99"))
	r.e.complete = func(context.Context, string, string) (homeAssistant, error) { return fB, nil }
	must(r.e.SignInComplete(ctx, "good-state", "code"))
	u := must(r.e.Undo(ctx, nil))
	other := 0
	for _, x := range u.Results {
		if x.Error == keyUndoOtherHost {
			other++
		}
	}
	if other == 0 || fB.writes != 0 || !slices.Contains(fB.exposed(), "light.kitchen") {
		t.Fatalf("B touched: other=%d writes=%d exposed=%v", other, fB.writes, fB.exposed())
	}
	if r.f.liveTokens() != tokensA {
		t.Fatal("A's tokens changed")
	}
	for _, j := range r.e.Journal().Entries {
		if j.Kind != kindSafetyBackup && j.Undone {
			t.Errorf("A's %s entry marked undone from B", j.Kind)
		}
		if j.Params["address"] == "" {
			t.Errorf("%s entry has no address", j.Kind)
		}
	}
	// "Undo everything" acts only on the Home Assistant the program is connected to:
	// A's assistant files are left exactly as A's run wrote them
	for p, b := range filesA {
		if string(r.readFile(p)) != b {
			t.Errorf("%s changed by an undo as B", p)
		}
	}
	// back on A, undo finishes A's entries
	must(r.e.Connect(ctx, "192.168.1.20"))
	r.e.complete = func(context.Context, string, string) (homeAssistant, error) { return r.f, nil }
	must(r.e.SignInComplete(ctx, "good-state", "code"))
	must(r.e.Undo(ctx, nil))
	if r.f.liveTokens() != 0 || len(r.f.mcpIDs) != 0 {
		t.Fatalf("A not undone: tokens %d entries %v", r.f.liveTokens(), r.f.mcpIDs)
	}
	for p, b := range r.orig {
		if string(r.readFile(p)) != string(b) {
			t.Errorf("%s not restored by an undo as A", p)
		}
	}
}

// ---------------------------------------------------------------- I1, I2

func TestUndoLeavesHandReplacedEntry(t *testing.T) {
	r := newRig(t)
	r.toConnect()
	ctx := context.Background()
	must(r.apply(api.ConnectRequest{Assistants: []api.AssistantID{api.AssistantClaudeCode}}))
	p := filepath.Join(r.home, ".claude.json")
	user := `{"mcpServers":{"homeassistant":{"type":"http","url":"https://my.other/ha","headers":{"Authorization":"Bearer mine-own-value"}}}}`
	if err := os.WriteFile(p, []byte(user), 0o600); err != nil {
		t.Fatal(err)
	}
	u := must(r.e.Undo(ctx, nil))
	for _, x := range u.Results {
		for _, j := range journalOf(r, kindConfigFile) {
			if j.ID == x.ID && x.Error != keyUndoSkipped {
				t.Errorf("config undo: %+v", x)
			}
		}
	}
	if string(r.readFile(p)) != user {
		t.Fatal("the user's own entry was changed by undo")
	}
}

func TestNarrowFailureRemovesNewEntry(t *testing.T) {
	r := newRig(t)
	r.toConnect()
	r.f.noNarrow = true
	res := must(r.apply(fullRequest()))
	if c := resultFor(res, api.ChangeMcpScope, ""); c.Error != keyMcpCannotNarrowNew {
		t.Fatalf("scope change %+v", c)
	}
	if len(r.f.mcpIDs) != 0 {
		t.Fatal("broad entry left switched on")
	}
	for _, j := range journalOf(r, kindMcpEntry) {
		if !j.Undone {
			t.Fatal("deleted entry still active in the journal")
		}
	}
}

// ---------------------------------------------------------------- I3

func TestApplyBoundToApprovedPlan(t *testing.T) {
	r := newRig(t)
	r.toConnect()
	ctx := context.Background()
	req := fullRequest()
	if _, err := r.e.ConnectApply(ctx, req); errKey(t, err) != keyPlanChanged {
		t.Fatalf("apply without plan_id: %v", err)
	}
	p := must(r.e.ConnectPlan(ctx, req))
	if len(p.PlanID) < 16 || len(p.PlanID) >= 40 || state.ContainsSecretShape(p.PlanID) {
		t.Fatalf("plan id shape (len %d)", len(p.PlanID))
	}
	if again := must(r.e.ConnectPlan(ctx, req)); again.PlanID != p.PlanID {
		t.Fatal("plan id not stable")
	}
	// reality changes between plan and apply
	_ = r.f.SetExposed(ctx, []string{"sensor.temp"}, true)
	writes := r.f.writes
	req.PlanID = p.PlanID
	if _, err := r.e.ConnectApply(ctx, req); errKey(t, err) != keyPlanChanged {
		t.Fatalf("stale plan: %v", err)
	}
	if r.f.writes != writes {
		t.Fatal("a refused apply changed Home Assistant")
	}
}

func TestKeepCheckTransientFailureDoesNotReplace(t *testing.T) {
	r := newRig(t)
	r.toConnect()
	ctx := context.Background()
	must(r.apply(fullRequest()))
	files := map[string]string{}
	for p := range r.orig {
		files[p] = string(r.readFile(p))
	}
	r.f.verifyErr = &verifyError{key: keyVerifyFailed}
	if _, err := r.e.ConnectPlan(ctx, fullRequest()); errKey(t, err) != keyKeepCheckFailed {
		t.Fatalf("plan with a failing check: %v", err)
	}
	if r.f.liveTokens() != 3 {
		t.Fatal("tokens changed")
	}
	// a definite 401 does mean replace
	r.f.verifyErr = &verifyError{key: keyVerifyUnauthorized}
	p := must(r.e.ConnectPlan(ctx, fullRequest()))
	if len(p.Changes) != 6 {
		t.Fatalf("401: plan %v", kinds(p.Changes))
	}
	r.f.verifyErr = nil
	for f, b := range files {
		if string(r.readFile(f)) != b {
			t.Fatal("planning wrote a file")
		}
	}
}

func TestHandEditedTokenIsReplaced(t *testing.T) {
	r := newRig(t)
	r.toConnect()
	ctx := context.Background()
	req := api.ConnectRequest{Assistants: []api.AssistantID{api.AssistantClaudeCode}}
	must(r.apply(req))
	p := filepath.Join(r.home, ".claude.json")
	b := r.readFile(p)
	var doc map[string]any
	_ = json.Unmarshal(b, &doc)
	tok := readFileToken(assistants.Assistant{ID: assistants.ClaudeCode, ConfigPath: p})
	other := fakeJWT(randHex(16)) // a token of someone else's
	if err := os.WriteFile(p, []byte(strings.Replace(string(b), tok, other, 1)), 0o600); err != nil {
		t.Fatal(err)
	}
	pl := must(r.e.ConnectPlan(ctx, req))
	if got := kinds(pl.Changes); len(got) != 2 || pl.Changes[0].Text != "change.token.replace.plan" {
		t.Fatalf("plan %v", got)
	}
}

// ---------------------------------------------------------------- I4

// blockingFiles blocks every Write until release is closed.
type blockingFiles struct {
	realFiles
	started chan struct{}
	release chan struct{}
	once    *sync.Once
}

func (f blockingFiles) Write(a assistants.Assistant, en assistants.Entry, o writeOptions) (writeResult, error) {
	f.once.Do(func() { close(f.started) })
	<-f.release
	return f.realFiles.Write(a, en, o)
}

func TestApplyOutlivesCancelledRequestAndQuitWaits(t *testing.T) {
	r := newRig(t)
	r.toConnect()
	bf := blockingFiles{started: make(chan struct{}), release: make(chan struct{}), once: &sync.Once{}}
	r.e.files = bf
	ctx, cancel := context.WithCancel(context.Background())
	p := must(r.e.ConnectPlan(ctx, fullRequest()))
	req := fullRequest()
	req.PlanID = p.PlanID
	var res api.ConnectResult
	done := make(chan struct{})
	go func() {
		res, _ = r.e.ConnectApply(ctx, req)
		close(done)
	}()
	<-bf.started
	cancel() // the HTTP request goes away
	quitDone := make(chan struct{})
	go func() { _ = r.e.Quit(context.Background()); close(quitDone) }()
	time.Sleep(50 * time.Millisecond)
	select {
	case <-quitDone:
		t.Fatal("Quit returned while the apply was running")
	default:
	}
	close(bf.release)
	<-done
	<-quitDone
	for i, c := range res.Changes {
		if !c.OK {
			t.Fatalf("change %d failed after the request was cancelled: %s", i, c.Error)
		}
	}
	if !r.f.revoked {
		t.Fatal("Quit did not revoke")
	}
}

// ---------------------------------------------------------------- I5

func TestNewSignInRequiresCheckAgain(t *testing.T) {
	r := newRig(t)
	ctx := context.Background()
	r.toConnect()
	r.f.facts.IsAdmin = false
	must(r.e.SignInComplete(ctx, "good-state", "code"))
	if st := r.e.State(); finished(st.Steps[api.StepCheck]) || st.Facts != nil {
		t.Fatalf("check %s after a new sign-in", st.Steps[api.StepCheck])
	}
	if _, err := r.e.ConnectPlan(ctx, api.ConnectRequest{Assistants: []api.AssistantID{api.AssistantClaudeCode}}); errKey(t, err) != keyNotReachableStep {
		t.Fatalf("plan after a new sign-in without check: %v", err)
	}
	if res := must(r.e.Check(ctx)); res.OK {
		t.Fatal("non-admin passed")
	}
	if _, err := r.e.Goto(api.StepConnect); errKey(t, err) != keyNotReachableStep {
		t.Fatalf("connect reachable for a non-admin: %v", err)
	}
}

// ---------------------------------------------------------------- I6 and the four backups paths

func TestBackupsFourPaths(t *testing.T) {
	setup := func(t *testing.T, cfg backupConfig, pw string) *rig {
		r := newRig(t)
		r.f.bcfg, r.f.password = cfg, pw
		r.toConnect()
		must(r.apply(fullRequest()))
		must(r.e.Goto(api.StepBackups))
		return r
	}
	ctx := context.Background()
	t.Run("off", func(t *testing.T) {
		r := setup(t, backupConfig{Recurrence: "never"}, "")
		w := r.f.writes
		must(r.e.BackupsApply(ctx, false, nil))
		if r.f.writes != w || r.e.State().Steps[api.StepBackups] != api.StatusSkipped {
			t.Fatal("off path")
		}
		must(r.e.Goto(api.StepDone))
	})
	t.Run("existing partial settings", func(t *testing.T) {
		copies := 7
		r := setup(t, backupConfig{Recurrence: "never", AgentIDs: []string{"backup.local", "onedrive.abc"}, RetentionCopies: &copies}, "USER-KEY0-ABCD-EFGH")
		w := r.f.writes
		v := must(r.e.BackupsApply(ctx, true, []string{"onedrive.abc"}))
		if r.f.writes != w || r.f.password != "USER-KEY0-ABCD-EFGH" || v.EmergencyKitNeeded || *r.f.bcfg.RetentionCopies != 7 {
			t.Fatalf("existing settings changed: writes %d->%d", w, r.f.writes)
		}
		if r.e.State().Steps[api.StepBackups] != api.StatusDone {
			t.Fatal("not done")
		}
		must(r.e.Goto(api.StepDone))
	})
	t.Run("configure then kit", func(t *testing.T) {
		copies := 9
		r := setup(t, backupConfig{Recurrence: "never", RetentionCopies: &copies}, "")
		v := must(r.e.BackupsApply(ctx, true, []string{"onedrive.abc"}))
		if !v.EmergencyKitNeeded || r.f.bcfg.Recurrence != "daily" || *r.f.bcfg.RetentionCopies != 9 {
			t.Fatalf("configure: %+v retention %d", v, *r.f.bcfg.RetentionCopies)
		}
		if _, err := r.e.Goto(api.StepDone); errKey(t, err) != keyNotReachableStep {
			t.Fatal("done reachable before the kit was saved")
		}
		w, agents := r.f.writes, append([]string{}, r.f.bcfg.AgentIDs...)
		v = must(r.applyKit(ctx, true, nil)) // kit only: no agents sent
		if r.f.writes != w || !slices.Equal(r.f.bcfg.AgentIDs, agents) || v.EmergencyKitNeeded {
			t.Fatalf("kit call changed settings: writes %d->%d agents %v", w, r.f.writes, r.f.bcfg.AgentIDs)
		}
		must(r.e.Goto(api.StepDone))
		// undo restores schedule and agents only; retention and key stay
		must(r.e.Undo(ctx, nil))
		if r.f.bcfg.Recurrence != "never" || len(r.f.bcfg.AgentIDs) != 0 || *r.f.bcfg.RetentionCopies != 9 || r.f.password == "" {
			t.Fatalf("undo: %+v", r.f.bcfg)
		}
	})
	t.Run("configure with kit at once", func(t *testing.T) {
		r := setup(t, backupConfig{Recurrence: "never"}, "")
		must(r.applyKit(ctx, true, nil))
		if r.e.State().Steps[api.StepBackups] != api.StatusDone {
			t.Fatal("not done")
		}
		must(r.e.Goto(api.StepDone))
	})
	t.Run("undo skips user-changed settings", func(t *testing.T) {
		r := setup(t, backupConfig{Recurrence: "never"}, "")
		must(r.applyKit(ctx, true, nil))
		r.f.bcfg.Recurrence = "custom_days"
		must(r.e.Undo(ctx, nil))
		if r.f.bcfg.Recurrence != "custom_days" {
			t.Fatal("user's schedule overwritten")
		}
	})
}

// ---------------------------------------------------------------- I7, risky, minors

func TestExistingEntryNarrowingAnnounced(t *testing.T) {
	r := newRig(t)
	r.toConnect()
	r.f.mcpIDs = []string{"e1"}
	r.f.scope["e1"] = mcpScope{AllAPIs: true, RequireAdmin: true}
	p := must(r.e.ConnectPlan(context.Background(), api.ConnectRequest{Assistants: []api.AssistantID{api.AssistantCodex}}))
	if p.Changes[0].Text != "change.mcp_scope.existing.plan" {
		t.Fatalf("text %q", p.Changes[0].Text)
	}
	must(r.apply(api.ConnectRequest{Assistants: []api.AssistantID{api.AssistantCodex}}))
	if j := journalOf(r, kindMcpScope); len(j) != 1 || j[0].Text != "change.mcp_scope.existing.done" {
		t.Fatalf("journal %+v", j)
	}
}

func TestRiskyListAndScripts(t *testing.T) {
	for _, d := range []string{"script", "automation", "scene", "button", "input_button", "vacuum", "lawn_mower", "remote", "lock"} {
		if !RiskyDomains[d] {
			t.Errorf("%s not risky", d)
		}
	}
	r := newRig(t)
	r.f.ents = append(r.f.ents, entity{ID: "script.unlock_front_door", Name: "Unlock"})
	r.toConnect()
	req := api.ConnectRequest{Assistants: []api.AssistantID{api.AssistantCodex}, Expose: []string{"script.unlock_front_door"}}
	if _, err := r.e.ConnectPlan(context.Background(), req); errKey(t, err) != keyRiskyNotConfirmed {
		t.Fatalf("script without confirmation: %v", err)
	}
	for _, en := range buildExposeView(r.f.ents).All() {
		if en.Preselected && en.Domain != "light" && en.Domain != "sensor" && en.Domain != "binary_sensor" {
			t.Errorf("%s preselected", en.EntityID)
		}
	}
}

func TestPlanRefusalsForMcpAndEntities(t *testing.T) {
	r := newRig(t)
	r.toConnect()
	ctx := context.Background()
	req := api.ConnectRequest{Assistants: []api.AssistantID{api.AssistantCodex}}
	r.f.mcpIDs = []string{"e1", "e2"}
	r.f.scope["e1"], r.f.scope["e2"] = mcpScope{AllAPIs: true}, mcpScope{AllAPIs: true}
	if _, err := r.e.ConnectPlan(ctx, req); errKey(t, err) != keyMcpSeveral {
		t.Fatalf("several: %v", err)
	}
	r.f.mcpIDs = []string{"e1"}
	r.f.fail["ReadMcpScope"] = errCannotNarrow
	if _, err := r.e.ConnectPlan(ctx, req); errKey(t, err) != keyMcpUnreadable {
		t.Fatalf("unreadable: %v", err)
	}
	delete(r.f.fail, "ReadMcpScope")
	req.Expose = []string{"light.gone"}
	_, err := r.e.ConnectPlan(ctx, req)
	var ee *Error
	if !errors.As(err, &ee) || ee.Key != keyEntityGone || ee.Detail != "light.gone" {
		t.Fatalf("gone entity: %v", err)
	}
}

func TestExtraTokenDeletedWhenKeeping(t *testing.T) {
	r := newRig(t)
	r.toConnect()
	req := api.ConnectRequest{Assistants: []api.AssistantID{api.AssistantCodex}}
	must(r.apply(req))
	_, _ = r.f.CreateToken(context.Background(), r.e.clientName("codex"), 10) // a second one with our name
	p := must(r.e.ConnectPlan(context.Background(), req))
	if len(p.Changes) != 1 || p.Changes[0].Text != "change.token.delete_extra.plan.one" {
		t.Fatalf("plan %v", kinds(p.Changes))
	}
	must(r.apply(req))
	if r.f.liveTokens() != 1 {
		t.Fatalf("tokens %d", r.f.liveTokens())
	}
	if res := must(r.apply(req)); !res.Verify["codex"].OK {
		t.Fatal("kept token no longer verifies")
	}
}

func TestReplaceManyTokensText(t *testing.T) {
	r := newRig(t)
	r.toConnect()
	for i := 0; i < 2; i++ {
		_, _ = r.f.CreateToken(context.Background(), r.e.clientName("codex"), 10)
	}
	p := must(r.e.ConnectPlan(context.Background(), api.ConnectRequest{Assistants: []api.AssistantID{api.AssistantCodex}}))
	tok := resultFor(api.ConnectResult{Changes: []api.AppliedChange{{Change: p.Changes[2]}}}, api.ChangeToken, "codex")
	if tok.Text != "change.token.replace_many.plan.other" || tok.Params["count"] != "2" {
		t.Fatalf("token change %+v", p.Changes)
	}
}

func TestSupersededEntries(t *testing.T) {
	r := newRig(t)
	r.toConnect()
	ctx := context.Background()
	req := api.ConnectRequest{Assistants: []api.AssistantID{api.AssistantCodex}}
	must(r.apply(req))
	for id := range r.f.tokens {
		delete(r.f.tokens, id)
	}
	must(r.apply(req))
	cfgs := journalOf(r, kindConfigFile)
	if len(cfgs) != 2 {
		t.Fatalf("config entries %d", len(cfgs))
	}
	if len(ownedPaths(r.e.store.Get())) != 1 {
		t.Fatal("ownedPaths counts the superseded entry")
	}
	u := must(r.e.Undo(ctx, []string{cfgs[0].ID}))
	if u.Results[0].Error != keyUndoSuperseded {
		t.Fatalf("explicit undo of superseded: %+v", u.Results)
	}
	must(r.e.Undo(ctx, []string{cfgs[1].ID}))
	for _, j := range journalOf(r, kindConfigFile) {
		if !j.Undone {
			t.Fatal("superseded predecessor not settled with the newest entry")
		}
	}
	if string(r.readFile(filepath.Join(r.home, ".codex/config.toml"))) != codexTOML {
		t.Fatal("codex file not restored")
	}
}

func TestPlainUndoKeepsUntouchedBackupsStep(t *testing.T) {
	r := newRig(t)
	r.f.bcfg = backupConfig{Recurrence: "daily", AgentIDs: []string{"backup.local"}}
	r.toConnect()
	ctx := context.Background()
	must(r.apply(fullRequest()))
	must(r.e.Goto(api.StepBackups))
	must(r.e.BackupsApply(ctx, true, nil))
	must(r.e.Undo(ctx, nil))
	if r.e.State().Steps[api.StepBackups] != api.StatusDone {
		t.Fatal("backups step reset although the engine changed nothing there")
	}
}

func TestVersionUnknownProblem(t *testing.T) {
	ps := problemsFor(api.Facts{Version: "", InstallationType: "Home Assistant OS", IsAdmin: true}, map[string]string{})
	if len(ps) != 1 || ps[0].Code != "version_unknown" || ps[0].Severity != api.SeverityBlock {
		t.Fatalf("problems %+v", ps)
	}
}

// ---------------------------------------------------------------- notify, fakes

func TestNotifyHandlersCanCallBack(t *testing.T) {
	r := newRig(t)
	ctx := context.Background()
	r.toSignedIn()
	must(r.e.Check(ctx))
	must(r.e.Goto(api.StepBackup))
	gotoErr := make(chan error, 1)
	states := 0
	r.e.opts.Notify = func(name string, p any) {
		if name == "state" {
			states++
			_ = r.e.State() // must not deadlock
		}
		if bs, ok := p.(api.BackupStatus); ok && name == "backup" && bs.State == api.BackupDone {
			if r.e.isBusy() {
				gotoErr <- errBusy() // a long operation started now would be refused
				return
			}
			_, err := r.e.Goto(api.StepAssistants)
			gotoErr <- err
		}
	}
	must(r.e.BackupStart(ctx))
	select {
	case err := <-gotoErr:
		if err != nil {
			t.Fatalf("Goto from the backup-done event: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("no backup-done event")
	}
	if _, err := r.e.BackupStart(ctx); err != nil && errKey(t, err) == keyBusy {
		t.Fatal("busy still held after the done event")
	}
	r.waitBackup(api.BackupDone)
}

func TestFakeBackupBusyAndUnconfirmed(t *testing.T) {
	r := newRig(t)
	ctx := context.Background()
	var mu sync.Mutex
	var stages []string
	r.e.opts.Notify = func(name string, p any) {
		if bs, ok := p.(api.BackupStatus); ok {
			mu.Lock()
			stages = append(stages, bs.Stage)
			mu.Unlock()
		}
	}
	r.toSignedIn()
	must(r.e.Check(ctx))
	r.f.busyOnce = true
	must(r.e.BackupStart(ctx))
	r.waitBackup(api.BackupDone)
	mu.Lock()
	if !slices.Contains(stages, "engine.stage.waiting_other") {
		t.Errorf("stages %v", stages)
	}
	mu.Unlock()
	r.f.notConfirmed = true
	must(r.e.BackupStart(ctx))
	if st := r.waitBackup(api.BackupFailed); st.Error != keyBackupNotFound {
		t.Fatalf("unconfirmed backup: %+v", st)
	}
	// SetMcpScope on an unknown entry fails like Home Assistant (404)
	if err := r.f.SetMcpScope(ctx, "nope", mcpScope{}); err == nil {
		t.Fatal("fake accepted an unknown entry")
	}
	var se *ha.StatusError
	if !errors.As(r.f.SetMcpScope(ctx, "nope", mcpScope{}), &se) {
		t.Fatal("not a status error")
	}
}
