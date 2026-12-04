package engine

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/plainhome/ai-connector/internal/api"
	"github.com/plainhome/ai-connector/internal/assistants"
	"github.com/plainhome/ai-connector/internal/ha"
	"github.com/plainhome/ai-connector/internal/haws"
	"github.com/plainhome/ai-connector/internal/state"
)

func errKey(t *testing.T, err error) string {
	t.Helper()
	var ee *Error
	if !errors.As(err, &ee) {
		t.Fatalf("error %v is not *engine.Error", err)
	}
	return ee.Key
}

// ---------------------------------------------------------------- gating

func TestGating(t *testing.T) {
	r := newRig(t)
	ctx := context.Background()
	st := r.e.State()
	if st.Current != api.StepWelcome || st.Steps[api.StepWelcome] != api.StatusActive || st.SignedIn {
		t.Fatalf("fresh state: %+v", st)
	}
	if len(st.Steps) != 11 {
		t.Fatalf("steps: %d", len(st.Steps))
	}
	_, err := r.e.Goto(api.StepSignin)
	if errKey(t, err) != keyNotReachableStep {
		t.Fatalf("goto signin from welcome: %v", err)
	}
	if p := err.(*Error).Params; p["step"] != string(api.StepFind) || err.(*Error).Status != 409 {
		t.Fatalf("the refusal must name the step to finish: %+v", err)
	}
	if _, err := r.e.Goto("nope"); errKey(t, err) != keyBadInput {
		t.Fatalf("bad step: %v", err)
	}
	st = must(r.e.Goto(api.StepFind))
	if st.Steps[api.StepWelcome] != api.StatusDone {
		t.Fatalf("welcome not done after moving on")
	}
	if _, err := r.e.SignInBegin(); errKey(t, err) != keyNoAddress {
		t.Fatalf("signin before address: %v", err)
	}
	must(r.e.Connect(ctx, "192.168.1.20"))
	st = r.e.State()
	if st.BaseURL != testBase || st.Links["updates"] != testBase+"/config/updates" {
		t.Fatalf("base/links: %q %v", st.BaseURL, st.Links["updates"])
	}
	u := must(r.e.SignInBegin())
	if !strings.HasPrefix(u.AuthorizeURL, testBase+"/auth/authorize?") ||
		!strings.Contains(u.AuthorizeURL, "redirect_uri=http%3A%2F%2F127.0.0.1%3A41234%2Fauth%2Fcallback") {
		t.Fatalf("authorize url: %s", u.AuthorizeURL)
	}
	// steps after sign-in need the sign-in
	if _, err := r.e.Check(ctx); errKey(t, err) != keyNotSignedIn {
		t.Fatalf("check without sign-in: %v", err)
	}
	if _, err := r.e.SignInComplete(ctx, "evil", "code"); errKey(t, err) != keySignInBadState {
		t.Fatalf("bad state: %v", err)
	}
	st = must(r.e.SignInComplete(ctx, "good-state", "code"))
	if !st.SignedIn || st.Current != api.StepCheck {
		t.Fatalf("after sign-in: %+v", st)
	}
	// backup unreachable before check
	if _, err := r.e.BackupStart(ctx); errKey(t, err) != keyNotReachableStep {
		t.Fatalf("backup before check: %v", err)
	}
	must(r.e.Check(ctx))
	// connect unreachable without a safety backup
	if _, err := r.e.Goto(api.StepConnect); errKey(t, err) != keyNotReachableStep {
		t.Fatalf("connect before backup: %v", err)
	}
	if _, err := r.apply(fullRequest()); errKey(t, err) != keyNotReachableStep {
		t.Fatalf("apply before backup: %v", err)
	}
	if r.f.writes != 0 {
		t.Fatalf("Home Assistant was changed: %d writes", r.f.writes)
	}
}

func TestBackupFailureKeepsConnectLocked(t *testing.T) {
	r := newRig(t)
	ctx := context.Background()
	r.toSignedIn()
	must(r.e.Check(ctx))
	r.f.backupErr = &haws.Error{Code: "home_assistant_error", Message: "Backup manager busy"}
	must(r.e.BackupStart(ctx))
	st := r.waitBackup(api.BackupFailed)
	if st.Error != keyBackupFailed {
		t.Fatalf("error key %q", st.Error)
	}
	if r.e.State().Steps[api.StepBackup] == api.StatusDone {
		t.Fatal("backup step done after a failed backup")
	}
	if _, err := r.e.Goto(api.StepAssistants); errKey(t, err) != keyNotReachableStep {
		t.Fatalf("assistants reachable after failed backup: %v", err)
	}
	// retry works
	r.f.backupErr = nil
	must(r.e.BackupStart(ctx))
	st = r.waitBackup(api.BackupDone)
	if st.Stage != stageDoneUnencrypt || !strings.HasPrefix(st.Name, "plainhome-ai-connector safety backup 2026-11-22 ") {
		t.Fatalf("done status %+v", st)
	}
}

func TestBackupUsesAutomaticSettingsWhenKeySet(t *testing.T) {
	r := newRig(t)
	ctx := context.Background()
	r.f.password = "EXISTING-KEY0-AAAA-BBBB"
	r.f.bcfg.AgentIDs = []string{"backup.local"}
	r.toSignedIn()
	must(r.e.Check(ctx))
	must(r.e.BackupStart(ctx))
	st := r.waitBackup(api.BackupDone)
	if st.Stage != stageDoneAutomatic {
		t.Fatalf("stage %q, want automatic", st.Stage)
	}
}

// Found by the end-to-end run: a key with no backup locations (what an undo of
// our automatic backups leaves, or a user who removed every location) made the
// safety backup fail every time, because Home Assistant refuses an automatic
// backup without an agent ("At least one available backup agent must be
// selected"). The user could never get past the safety backup.
func TestBackupWithKeyButNoAgentsIsPlain(t *testing.T) {
	r := newRig(t)
	ctx := context.Background()
	r.f.password = "EXISTING-KEY0-AAAA-BBBB"
	r.f.bcfg.AgentIDs = nil
	r.toSignedIn()
	must(r.e.Check(ctx))
	must(r.e.BackupStart(ctx))
	st := r.waitBackup(api.BackupDone)
	// R4: a plain backup, and its text says the key was not used for it
	if st.Stage != stageDoneKeyNoPlace {
		t.Fatalf("stage %q, want the plain-backup-with-unused-key text", st.Stage)
	}
}

func TestBusyRefusesSecondLongOperation(t *testing.T) {
	r := newRig(t)
	ctx := context.Background()
	r.toSignedIn()
	must(r.e.Check(ctx))
	r.f.block = make(chan struct{})
	st := must(r.e.BackupStart(ctx))
	if st.State != api.BackupRunning {
		t.Fatalf("BackupStart returned %s", st.State)
	}
	if _, err := r.e.BackupStart(ctx); errKey(t, err) != keyBusy {
		t.Fatalf("second backup: %v", err)
	}
	if _, err := r.e.Undo(ctx, nil); errKey(t, err) != keyBusy {
		t.Fatalf("undo during backup: %v", err)
	}
	var ee *Error
	_, err := r.e.Undo(ctx, nil)
	if errors.As(err, &ee) && ee.Status != 409 {
		t.Fatalf("busy status %d", ee.Status)
	}
	close(r.f.block)
	r.waitBackup(api.BackupDone)
	must(r.e.Undo(ctx, nil))
}

func TestResumeAfterRestart(t *testing.T) {
	r := newRig(t)
	r.toConnect()
	_ = r.e.Quit(context.Background())
	e2 := r.open()
	st := e2.State()
	if st.SignedIn || st.Current != api.StepSignin {
		t.Fatalf("after restart: signed_in=%v current=%s", st.SignedIn, st.Current)
	}
	if st.Steps[api.StepSignin] == api.StatusDone || st.Steps[api.StepCheck] == api.StatusDone {
		t.Errorf("signin %s / check %s after restart, want not done", st.Steps[api.StepSignin], st.Steps[api.StepCheck])
	}
	for _, s := range []api.StepID{api.StepWelcome, api.StepFind, api.StepBackup, api.StepAssistants, api.StepAccess} {
		if st.Steps[s] != api.StatusDone {
			t.Errorf("step %s = %s after restart, want done", s, st.Steps[s])
		}
	}
	if st.BaseURL != testBase {
		t.Errorf("base url lost")
	}
	if bs := e2.BackupStatus(); bs.State != api.BackupDone || bs.Name == "" {
		t.Errorf("backup status after restart: %+v", bs)
	}
	if _, err := e2.Goto(api.StepConnect); errKey(t, err) != keyNotReachableStep {
		t.Errorf("connect without sign-in after restart: %v", err)
	}
}

// ---------------------------------------------------------------- check

func TestProblems(t *testing.T) {
	l := map[string]string{"updates": "U", "profile_security": "P"}
	cases := []struct {
		name  string
		f     api.Facts
		codes []string
		block bool
	}{
		{"fine", api.Facts{Version: "2026.11.2", InstallationType: "Home Assistant OS", IsAdmin: true}, nil, false},
		{"not admin", api.Facts{Version: "2026.11.2", InstallationType: "Home Assistant OS"}, []string{"not_admin"}, true},
		{"old", api.Facts{Version: "2026.1.3", InstallationType: "Home Assistant OS", IsAdmin: true}, []string{"version_too_old"}, true},
		{"floor", api.Facts{Version: "2026.10.0", InstallationType: "Home Assistant OS", IsAdmin: true}, nil, false},
		{"container", api.Facts{Version: "2026.11.2", InstallationType: "Home Assistant Container", IsAdmin: true}, []string{"container_limited"}, false},
		{"unknown type", api.Facts{Version: "2026.11.2", IsAdmin: true}, []string{"install_type_unknown"}, false},
	}
	for _, c := range cases {
		ps := problemsFor(c.f, l)
		var codes []string
		block := false
		for _, p := range ps {
			codes = append(codes, p.Code)
			block = block || p.Severity == api.SeverityBlock
			if p.Text != "problem."+p.Code {
				t.Errorf("%s: text %q", c.name, p.Text)
			}
			if p.Code == "version_too_old" && p.Link != "U" {
				t.Errorf("%s: old version without updates link", c.name)
			}
		}
		if !slices.Equal(codes, c.codes) || block != c.block {
			t.Errorf("%s: codes %v block %v, want %v %v", c.name, codes, block, c.codes, c.block)
		}
	}
}

func TestCheckBlocksNonAdmin(t *testing.T) {
	r := newRig(t)
	r.f.facts.IsAdmin = false
	r.toSignedIn()
	res := must(r.e.Check(context.Background()))
	if res.OK || r.e.State().Steps[api.StepCheck] != api.StatusBlocked {
		t.Fatalf("non-admin not blocked: %+v", res)
	}
	if _, err := r.e.Goto(api.StepBackup); errKey(t, err) != keyNotReachableStep {
		t.Fatalf("backup reachable when blocked: %v", err)
	}
}

// ---------------------------------------------------------------- views

func TestExposeView(t *testing.T) {
	v := buildExposeView(newFakeHA().ents)
	var doms []string
	for _, g := range v.Other {
		doms = append(doms, g.Domain)
		for _, en := range g.Entities {
			wantPre := !en.Exposed && (g.Domain == "light" || en.EntityID == "sensor.temp" || en.EntityID == "binary_sensor.door")
			if en.Preselected != wantPre {
				t.Errorf("%s preselected=%v", en.EntityID, en.Preselected)
			}
			if g.Risky && en.Preselected {
				t.Errorf("risky %s preselected", en.EntityID)
			}
		}
		if g.Risky != RiskyDomains[g.Domain] {
			t.Errorf("%s risky=%v", g.Domain, g.Risky)
		}
	}
	// pre-selected non-risky kinds, then the other non-risky kinds, then risky
	if want := []string{"binary_sensor", "light", "sensor", "media_player", "switch"}; !slices.Equal(doms, want) {
		t.Errorf("group order %v, want %v", doms, want)
	}
	if len(v.Shared) != 1 || v.Shared[0].EntityID != "light.hall" || v.Shared[0].Preselected || !v.Shared[0].Exposed {
		t.Errorf("shared: %+v", v.Shared)
	}
	if len(v.Locks.Loose) != 1 || v.Locks.Loose[0].EntityID != "lock.front" || v.Locks.Loose[0].Preselected || v.Locks.Loose[0].Kind != "unlock" {
		t.Errorf("locks group: %+v", v.Locks)
	}
}

func TestAssistantsOwnershipFromJournal(t *testing.T) {
	r := newRig(t)
	// a Home Assistant entry the user made by hand, with our URL shape
	p := filepath.Join(r.home, ".claude.json")
	hand := strings.Replace(claudeJSON, `"github": {`, `"homeassistant": {"type": "http", "url": "`+testBase+`/api/mcp", "headers": {"Authorization": "Bearer hand"}},
    "github": {`, 1)
	if err := os.WriteFile(p, []byte(hand), 0o600); err != nil {
		t.Fatal(err)
	}
	list := must(r.e.Assistants())
	got := map[api.AssistantID]api.Assistant{}
	for _, a := range list.Assistants {
		got[a.ID] = a
	}
	if got[api.AssistantClaudeCode].Entry != api.EntryForeign {
		t.Fatalf("hand-made entry reported %s, want foreign", got[api.AssistantClaudeCode].Entry)
	}
	if !got[api.AssistantCodex].Installed || got[api.AssistantCodex].Entry != api.EntryAbsent {
		t.Fatalf("codex: %+v", got[api.AssistantCodex])
	}
	if len(got) != 3 {
		t.Fatalf("%d assistants, want 3: %+v", len(got), got)
	}
	// found by its settings folder and the catalogue data comes with it
	cx := got[api.AssistantCodex]
	if cx.Found != api.FoundSettings || cx.AppName != "ChatGPT" || cx.Maker != "OpenAI" || cx.Plan.Need != api.PlanFree ||
		!strings.HasPrefix(cx.DownloadURL, "https://") || !strings.HasPrefix(cx.SignUpURL, "https://") || !strings.HasPrefix(cx.PriceURL, "https://") {
		t.Fatalf("codex view: %+v", cx)
	}
	cc := got[api.AssistantClaudeCode]
	if cc.Plan.Need != api.PlanPaid || cc.Plan.SmallestPlan != "Pro" {
		t.Fatalf("claude plan: %+v", cc.Plan)
	}
	if ag := got[api.AssistantAntigravity]; !ag.Installed || ag.Found != api.FoundSettings || ag.Plan.Need != api.PlanFree {
		t.Fatalf("antigravity: %+v", ag)
	}
}

// An older journal might name the retired claude_desktop assistant (no build
// could write one, but a hand-edited or foreign state file might). It must not
// break the list, and undo must refuse it by name and touch no file.
func TestOldClaudeDesktopJournalEntryDoesNotBreak(t *testing.T) {
	r := newRig(t)
	old := filepath.Join(r.home, "claude_desktop_config.json")
	if err := os.WriteFile(old, []byte(`{"mcpServers":{"homeassistant":{"command":"x"}}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	before := r.readFile(old)
	id, err := r.e.store.Append(state.Entry{ID: "j-old", Time: "2026-11-21T10:00:00Z", Kind: kindConfigFile,
		Target: old, Text: "engine.journal.config_file",
		Params: map[string]string{"assistant": "Claude"},
		Undo:   map[string]string{"assistant": "claude_desktop", "path": old}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.e.Assistants(); err != nil {
		t.Fatal(err)
	}
	res, err := r.e.Undo(context.Background(), []string{id})
	if err != nil {
		t.Fatalf("undo failed as a whole: %v", err)
	}
	found := false
	for _, x := range res.Results {
		if x.ID == id {
			found = true
			if x.OK || x.Error != keyUndoFileUnknown {
				t.Errorf("old entry result: %+v, want a refusal with %s", x, keyUndoFileUnknown)
			}
		}
	}
	if !found {
		t.Fatalf("no result for the old entry: %+v", res)
	}
	if !bytes.Equal(r.readFile(old), before) {
		t.Error("the old file was touched")
	}
	entries, _ := os.ReadDir(r.home)
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), "claude_desktop_config.json.") {
			t.Errorf("a copy was made beside the old file: %s", e.Name())
		}
	}
}

// ---------------------------------------------------------------- plan and refusals

func kinds(cs []api.Change) []string {
	var out []string
	for _, c := range cs {
		out = append(out, string(c.Kind)+":"+c.Target)
	}
	return out
}

func TestPlanFromReality(t *testing.T) {
	r := newRig(t)
	r.toConnect()
	ctx := context.Background()
	p := must(r.e.ConnectPlan(ctx, fullRequest()))
	want := []string{"mcp_entry:mcp_server", "mcp_scope:mcp_server", "expose:conversation",
		"token:claude_code", "config_file:" + filepath.Join(r.home, ".claude.json"),
		"token:antigravity", "config_file:" + filepath.Join(r.home, ".gemini/config/mcp_config.json"),
		"token:codex", "config_file:" + filepath.Join(r.home, ".codex/config.toml")}
	if got := kinds(p.Changes); !slices.Equal(got, want) {
		t.Fatalf("plan:\n got %v\nwant %v", got, want)
	}
	if p.Changes[2].Params["count"] != "4" {
		t.Fatalf("expose count %q", p.Changes[2].Params["count"])
	}
	if r.f.writes != 1 { // only the safety backup
		t.Fatalf("planning changed Home Assistant: %d writes", r.f.writes)
	}
	for f, b := range r.orig {
		if string(r.readFile(f)) != string(b) {
			t.Fatalf("planning changed %s", f)
		}
	}
	// a present broad entry is narrowed, a present Assist entry is left
	r.f.mcpIDs = []string{"e1"}
	r.f.scope["e1"] = mcpScope{AllAPIs: false, APIs: []string{"assist"}, RequireAdmin: true}
	p = must(r.e.ConnectPlan(ctx, api.ConnectRequest{Assistants: []api.AssistantID{api.AssistantCodex}}))
	if got := kinds(p.Changes); len(got) != 2 || !strings.HasPrefix(got[0], "token:") {
		t.Fatalf("plan with assist entry: %v", got)
	}
	r.f.scope["e1"] = mcpScope{AllAPIs: false, APIs: []string{"assist", "homeassistant"}}
	p = must(r.e.ConnectPlan(ctx, api.ConnectRequest{Assistants: []api.AssistantID{api.AssistantCodex}}))
	if p.Changes[0].Kind != api.ChangeMcpScope || p.Changes[0].Params["from"] != "broad" {
		t.Fatalf("broad entry not narrowed: %v", kinds(p.Changes))
	}
}

func TestRefusalsChangeNothing(t *testing.T) {
	r := newRig(t)
	r.toConnect()
	ctx := context.Background()
	// the antigravity file holds a foreign entry: no longer a refusal, but it must stay untouched by every refusal
	gp := filepath.Join(r.home, ".gemini/config/mcp_config.json")
	foreign := strings.Replace(geminiJSON, `"context7": {`, `"homeassistant": {"serverUrl": "http://other:8123/api/mcp"},
		"context7": {`, 1)
	if err := os.WriteFile(gp, []byte(foreign), 0o600); err != nil {
		t.Fatal(err)
	}
	r.orig[gp] = []byte(foreign)
	cases := []struct {
		name string
		req  api.ConnectRequest
		key  string
	}{
		{"risky", api.ConnectRequest{Assistants: []api.AssistantID{api.AssistantCodex}, Expose: []string{"light.kitchen", "lock.front"}}, keyRiskyNotConfirmed},
		{"risky other domain confirmed", api.ConnectRequest{Assistants: []api.AssistantID{api.AssistantCodex}, Expose: []string{"switch.heater"}, ConfirmRisky: []string{"lock"}}, keyRiskyNotConfirmed},
		{"retired claude desktop id", api.ConnectRequest{Assistants: []api.AssistantID{"claude_desktop"}}, keyAssistantNotAvail},
		{"unknown assistant", api.ConnectRequest{Assistants: []api.AssistantID{"vim"}}, keyAssistantNotAvail},
		{"none", api.ConnectRequest{}, keyNoAssistant},
		{"unknown entity", api.ConnectRequest{Assistants: []api.AssistantID{api.AssistantCodex}, Expose: []string{"light.nope"}}, keyEntityGone},
	}
	for _, c := range cases {
		if _, err := r.e.ConnectApply(ctx, c.req); err == nil || errKey(t, err) != c.key {
			t.Errorf("%s: err %v, want %s", c.name, err, c.key)
		}
		if _, err := r.e.ConnectPlan(ctx, c.req); err == nil || errKey(t, err) != c.key {
			t.Errorf("%s (plan): err %v, want %s", c.name, err, c.key)
		}
	}
	// a not-installed assistant
	_ = os.RemoveAll(filepath.Join(r.home, ".codex"))
	if _, err := r.apply(api.ConnectRequest{Assistants: []api.AssistantID{api.AssistantCodex}}); errKey(t, err) != keyAssistantNotAvail {
		t.Errorf("not installed: %v", err)
	}
	if r.f.writes != 1 {
		t.Fatalf("refusals changed Home Assistant: %d writes", r.f.writes)
	}
	for f, b := range r.orig {
		if f == filepath.Join(r.home, ".codex/config.toml") {
			continue
		}
		if string(r.readFile(f)) != string(b) {
			t.Fatalf("refusal changed %s", f)
		}
	}
	if n := len(r.e.Journal().Entries); n != 1 {
		t.Fatalf("journal has %d entries, want only the safety backup", n)
	}
}

// ---------------------------------------------------------------- apply

func TestApplyThenIdempotent(t *testing.T) {
	r := newRig(t)
	r.toConnect()
	ctx := context.Background()
	res := must(r.apply(fullRequest()))
	for i, c := range res.Changes {
		if !c.OK {
			t.Fatalf("change %d %s failed: %s", i, c.Kind, c.Error)
		}
		if c.JournalID == "" {
			t.Errorf("change %d %s has no journal id", i, c.Kind)
		}
	}
	for _, id := range []string{"claude_code", "antigravity", "codex"} {
		if v := res.Verify[id]; !v.OK || v.Tools != 6 {
			t.Errorf("verify %s: %+v", id, v)
		}
	}
	if r.e.State().Steps[api.StepConnect] != api.StatusDone {
		t.Fatal("connect not done")
	}
	if r.f.liveTokens() != 3 {
		t.Fatalf("tokens: %d", r.f.liveTokens())
	}
	if got := r.f.exposed(); !slices.Contains(got, "lock.front") || !slices.Contains(got, "light.hall") {
		t.Fatalf("exposed %v", got)
	}
	// events: one per change, in order
	var idx []int
	for len(r.events) > 0 {
		ev := <-r.events
		if ev.name == "connect" {
			idx = append(idx, ev.payload.(api.ConnectEvent).Index)
		}
	}
	if len(idx) < len(res.Changes) {
		t.Fatalf("connect events %v for %d changes", idx, len(res.Changes))
	}
	// the assistants now report "ours"
	for _, a := range must(r.e.Assistants()).Assistants {
		if a.Supported && a.Entry != api.EntryOurs {
			t.Errorf("%s entry %s after apply", a.ID, a.Entry)
		}
	}

	writes := r.f.writes
	files := map[string]string{}
	for f := range r.orig {
		files[f] = string(r.readFile(f))
	}
	p := must(r.e.ConnectPlan(ctx, fullRequest()))
	if len(p.Changes) != 0 {
		t.Fatalf("second plan not empty: %v", kinds(p.Changes))
	}
	res2 := must(r.apply(fullRequest()))
	if len(res2.Changes) != 0 || r.f.writes != writes {
		t.Fatalf("second apply changed things: %v, writes %d -> %d", res2.Changes, writes, r.f.writes)
	}
	for _, id := range []string{"claude_code", "antigravity", "codex"} {
		if v := res2.Verify[id]; !v.OK {
			t.Errorf("second verify %s: %+v", id, v)
		}
	}
	for f, b := range files {
		if string(r.readFile(f)) != b {
			t.Fatalf("second apply rewrote %s", f)
		}
	}
	// a token revoked in Home Assistant is replaced on the next apply
	for id, ti := range r.f.tokens {
		if strings.Contains(ti.ClientName, "Codex") {
			delete(r.f.tokens, id)
		}
	}
	p = must(r.e.ConnectPlan(ctx, fullRequest()))
	if got := kinds(p.Changes); len(got) != 2 || got[0] != "token:codex" || p.Changes[1].Text != "change.config_file.update.plan" {
		t.Fatalf("plan after revoked token: %v", got)
	}
}

func TestApplyStopsAtFirstFailure(t *testing.T) {
	r := newRig(t)
	r.toConnect()
	r.f.fail["SetExposed"] = &haws.Error{Code: "unknown_error", Message: "x"}
	res := must(r.apply(fullRequest()))
	var failedAt = -1
	for i, c := range res.Changes {
		switch {
		case c.Kind == api.ChangeExpose:
			failedAt = i
			if c.OK || c.Error != keyHARefused {
				t.Fatalf("expose: %+v", c)
			}
		case failedAt >= 0:
			if c.OK || c.Error != keyNotAttempted {
				t.Fatalf("change %d after failure: %+v", i, c)
			}
		default:
			if !c.OK {
				t.Fatalf("change %d before failure failed: %+v", i, c)
			}
		}
	}
	if r.f.liveTokens() != 0 {
		t.Fatalf("tokens created after a failure: %d", r.f.liveTokens())
	}
	if r.e.State().Steps[api.StepConnect] == api.StatusDone {
		t.Fatal("connect done after failure")
	}
	// what was done is journalled
	var jk []string
	for _, j := range r.e.Journal().Entries {
		jk = append(jk, j.Kind)
	}
	if !slices.Equal(jk, []string{"safety_backup", "mcp_entry", "mcp_scope"}) {
		t.Fatalf("journal %v", jk)
	}
}

func TestNarrowImpossibleStopsBeforeTokens(t *testing.T) {
	r := newRig(t)
	r.toConnect()
	r.f.noNarrow = true
	res := must(r.apply(fullRequest()))
	if res.Changes[1].Kind != api.ChangeMcpScope || res.Changes[1].Error != keyMcpCannotNarrowNew {
		t.Fatalf("scope change: %+v", res.Changes[1])
	}
	if r.f.liveTokens() != 0 {
		t.Fatal("tokens created although the entry is broad")
	}
	for f, b := range r.orig {
		if string(r.readFile(f)) != string(b) {
			t.Fatalf("%s written although the entry is broad", f)
		}
	}
}

// failingFiles fails Write for one assistant.
type failingFiles struct {
	realFiles
	failFor string
}

func (f failingFiles) Write(a assistants.Assistant, e assistants.Entry, o writeOptions) (writeResult, error) {
	if a.ID == f.failFor {
		return writeResult{}, &assistants.Error{Key: assistants.KeyNotWritable, Path: a.ConfigPath}
	}
	return f.realFiles.Write(a, e, o)
}

func TestConfigFailureDeletesNewToken(t *testing.T) {
	r := newRig(t)
	r.toConnect()
	r.e.files = failingFiles{failFor: assistants.Antigravity}
	res := must(r.apply(fullRequest()))
	var tokKind, cfgKind api.AppliedChange
	for _, c := range res.Changes {
		if c.Target == "antigravity" {
			tokKind = c
		}
		if c.Kind == api.ChangeConfigFile && strings.Contains(c.Target, ".gemini") {
			cfgKind = c
		}
	}
	if tokKind.OK || tokKind.Error != keyTokenRolledBack || cfgKind.Error != assistants.KeyNotWritable {
		t.Fatalf("token %+v config %+v", tokKind, cfgKind)
	}
	// claude_code's token stays (its file was written); antigravity's is gone
	if r.f.liveTokens() != 1 {
		t.Fatalf("live tokens %d, want 1", r.f.liveTokens())
	}
	for _, j := range r.e.Journal().Entries {
		if j.Kind == kindToken && j.Params["assistant_id"] == "antigravity" && !j.Undone {
			t.Fatal("rolled-back token still active in the journal")
		}
	}
	if res.Verify["claude_code"].OK != true || res.Verify["antigravity"].OK {
		t.Fatalf("verify %+v", res.Verify)
	}
}

func TestForeignEntryGetsSecondEntryAndUndoRemovesOnlyOurs(t *testing.T) {
	r := newRig(t)
	r.f.facts.LocationName = "Cabin"
	r.toConnect()
	ctx := context.Background()
	gp := filepath.Join(r.home, ".gemini/config/mcp_config.json")
	foreign := strings.Replace(geminiJSON, `"context7": {`, `"homeassistant": {"serverUrl": "http://other:8123/api/mcp"},
		"context7": {`, 1)
	if err := os.WriteFile(gp, []byte(foreign), 0o600); err != nil {
		t.Fatal(err)
	}
	req := api.ConnectRequest{Assistants: []api.AssistantID{api.AssistantAntigravity}}
	p := must(r.e.ConnectPlan(ctx, req))
	if p.Changes[len(p.Changes)-1].Text != "change.config_file.add_beside.plan" {
		t.Fatalf("plan text %q", p.Changes[len(p.Changes)-1].Text)
	}
	res := must(r.apply(req))
	if !res.Verify["antigravity"].OK {
		t.Fatalf("verify %+v / %+v", res.Verify, res.Changes)
	}
	if !strings.Contains(string(r.readFile(gp)), `"homeassistant": {"serverUrl": "http://other:8123/api/mcp"}`) {
		t.Fatal("the foreign entry changed")
	}
	must(r.e.Undo(ctx, nil))
	if got := string(r.readFile(gp)); got != foreign {
		t.Fatalf("undo left more or less than the foreign file (len %d, want %d)", len(got), len(foreign))
	}
}

// ---------------------------------------------------------------- undo

func TestUndoEverything(t *testing.T) {
	r := newRig(t)
	r.toConnect()
	ctx := context.Background()
	exposedBefore := r.f.exposed()
	must(r.apply(fullRequest()))
	must(r.e.Goto(api.StepBackups))
	must(r.applyKit(ctx, true, []string{"onedrive.abc"}))
	res := must(r.e.Undo(ctx, nil))
	for _, x := range res.Results {
		if !x.OK {
			t.Errorf("undo %s: %s", x.ID, x.Error)
		}
	}
	for f, b := range r.orig {
		if got := r.readFile(f); string(got) != string(b) {
			t.Errorf("%s not restored (len %d, want %d)", f, len(got), len(b))
		}
	}
	if r.f.liveTokens() != 0 || len(r.f.mcpIDs) != 0 {
		t.Errorf("tokens %d, mcp entries %v", r.f.liveTokens(), r.f.mcpIDs)
	}
	if got := r.f.exposed(); !slices.Equal(got, exposedBefore) {
		t.Errorf("exposure %v, want %v", got, exposedBefore)
	}
	if r.f.bcfg.Recurrence != "never" || len(r.f.bcfg.AgentIDs) != 0 {
		t.Errorf("backup config not restored: %+v", r.f.bcfg)
	}
	if r.f.password == "" {
		t.Error("undo removed the encryption key (it must stay)")
	}
	st := r.e.State()
	if st.Steps[api.StepConnect] == api.StatusDone || st.Steps[api.StepBackups] == api.StatusDone || st.Steps[api.StepBackup] != api.StatusDone {
		t.Errorf("steps after undo: %v", st.Steps)
	}
	for _, j := range r.e.Journal().Entries {
		if (j.Kind == kindSafetyBackup || j.Kind == kindKitProof) == j.Undone {
			t.Errorf("journal %s undone=%v", j.Kind, j.Undone)
		}
	}
	// undo twice is harmless
	res = must(r.e.Undo(ctx, nil))
	if len(res.Results) != 0 {
		t.Errorf("second undo did %v", res.Results)
	}
}

func TestUndoLeavesUserChanges(t *testing.T) {
	r := newRig(t)
	r.toConnect()
	ctx := context.Background()
	must(r.apply(fullRequest()))
	// the user widens the MCP entry and un-exposes one of ours
	id := r.f.mcpIDs[0]
	r.f.scope[id] = mcpScope{AllAPIs: true, RequireAdmin: true}
	_ = r.f.SetExposed(ctx, []string{"sensor.temp"}, false)
	// undo only the scope and the exposure
	var ids []string
	for _, j := range r.e.Journal().Entries {
		if j.Kind == kindMcpScope || j.Kind == kindExpose {
			ids = append(ids, j.ID)
		}
	}
	res := must(r.e.Undo(ctx, append(ids, "deadbeef")))
	got := map[string]api.UndoResult{}
	for _, x := range res.Results {
		got[x.ID] = x
	}
	if got["deadbeef"].Error != keyUnknownJournal {
		t.Errorf("unknown id: %+v", got["deadbeef"])
	}
	for _, j := range r.e.Journal().Entries {
		switch j.Kind {
		case kindMcpScope:
			if got[j.ID].OK || got[j.ID].Error != keyUndoSkipped || !j.Undone || j.Params["undo_note"] != keyUndoSkipped {
				t.Errorf("scope undo: %+v %+v", got[j.ID], j)
			}
		case kindExpose:
			if !got[j.ID].OK {
				t.Errorf("expose undo: %+v", got[j.ID])
			}
		}
	}
	if r.f.scope[id].kind() != "broad" {
		t.Error("user's wider scope was overwritten")
	}
	if slices.Contains(r.f.exposed(), "light.kitchen") || !slices.Contains(r.f.exposed(), "light.hall") {
		t.Errorf("exposure after undo: %v", r.f.exposed())
	}
	// file parts work without a sign-in; Home Assistant parts wait for one
	r.e.dropSession()
	res = must(r.e.Undo(ctx, nil))
	for _, x := range res.Results {
		for _, j := range r.e.Journal().Entries {
			if j.ID != x.ID {
				continue
			}
			if j.Kind == kindConfigFile && !x.OK {
				t.Errorf("config undo without sign-in: %+v", x)
			}
			if j.Kind == kindToken && x.Error != keyNotSignedIn {
				t.Errorf("token undo without sign-in: %+v", x)
			}
		}
	}
	for f, b := range r.orig {
		if string(r.readFile(f)) != string(b) {
			t.Errorf("%s not restored without sign-in", f)
		}
	}
}

// ---------------------------------------------------------------- backups step

func TestBackupsApply(t *testing.T) {
	r := newRig(t)
	r.toConnect()
	ctx := context.Background()
	must(r.apply(fullRequest()))
	must(r.e.Goto(api.StepBackups))
	if _, err := r.e.BackupsApply(ctx, true, []string{"dropbox.x"}); errKey(t, err) != keyUnknownAgent {
		t.Fatalf("unknown agent: %v", err)
	}
	v := must(r.e.BackupsApply(ctx, true, []string{"onedrive.abc"}))
	if !v.Automatic || !v.EmergencyKitNeeded {
		t.Fatalf("view %+v", v)
	}
	if !slices.Equal(sorted(r.f.bcfg.AgentIDs), []string{"backup.local", "onedrive.abc"}) || r.f.bcfg.Recurrence != "daily" {
		t.Fatalf("config %+v", r.f.bcfg)
	}
	if !regexp.MustCompile(`^[A-HJ-NP-Z2-9]{4}(-[A-HJ-NP-Z2-9]{4}){6}$`).MatchString(r.f.password) {
		t.Fatalf("password shape wrong (len %d)", len(r.f.password))
	}
	if r.e.State().Steps[api.StepBackups] == api.StatusDone {
		t.Fatal("backups done before the kit was saved")
	}
	pw := r.f.password
	v = must(r.applyKit(ctx, true, []string{"onedrive.abc"}))
	if v.EmergencyKitNeeded || r.e.State().Steps[api.StepBackups] != api.StatusDone {
		t.Fatalf("after kit saved: %+v %v", v, r.e.State().Steps)
	}
	if r.f.password != pw {
		t.Fatal("password changed on second apply")
	}
	if strings.Contains(jsonOf(t, r.e.Journal()), pw) || strings.Contains(string(r.readFile(filepath.Join(r.state, "state.json"))), pw) {
		t.Fatal("backup password stored")
	}
}

func TestBackupsExistingSettingsLeftAlone(t *testing.T) {
	r := newRig(t)
	r.f.bcfg = backupConfig{Recurrence: "custom_days", Days: []string{"mon"}, AgentIDs: []string{"backup.local"}, AutomaticConfigured: true}
	r.f.password = "USER-KEY0-ABCD-EFGH"
	r.toConnect()
	ctx := context.Background()
	must(r.apply(fullRequest()))
	must(r.e.Goto(api.StepBackups))
	writes := r.f.writes
	v := must(r.e.BackupsApply(ctx, true, nil))
	if r.f.writes != writes || r.f.password != "USER-KEY0-ABCD-EFGH" || v.Schedule != "custom_days mon" {
		t.Fatalf("existing settings touched: writes %d->%d view %+v", writes, r.f.writes, v)
	}
	// encrypted automatic backups that were already there: the kit is asked for
	// all the same, and the step is not done until it is proven
	if !v.EmergencyKitNeeded || !v.Encrypted || v.KitProven || r.e.State().Steps[api.StepBackups] == api.StatusDone {
		t.Fatalf("an existing key must ask for the kit: %+v step %s", v, r.e.State().Steps[api.StepBackups])
	}
	must(r.e.VerifyKit(ctx, api.KitVerifyRequest{Last4: "EFGH"}))
	v = must(r.e.BackupsApply(ctx, true, nil))
	if v.EmergencyKitNeeded || !v.KitProven || v.KitProvenAt == "" || r.e.State().Steps[api.StepBackups] != api.StatusDone {
		t.Fatalf("after the proof: %+v step %s", v, r.e.State().Steps[api.StepBackups])
	}
	if r.f.writes != writes {
		t.Fatal("the proof changed Home Assistant")
	}
}

func TestBackupsSkip(t *testing.T) {
	r := newRig(t)
	r.toConnect()
	ctx := context.Background()
	must(r.apply(fullRequest()))
	must(r.e.Goto(api.StepBackups))
	must(r.e.BackupsApply(ctx, false, nil))
	if r.e.State().Steps[api.StepBackups] != api.StatusSkipped || r.f.bcfg.Recurrence != "never" {
		t.Fatal("skip did not skip")
	}
	must(r.e.Goto(api.StepDone))
}

// ---------------------------------------------------------------- secrets

// TestStateAndJournalHaveNoSecrets drives a full flow and scans everything
// the engine returns or stores for every credential the fake handed out.
func TestStateAndJournalHaveNoSecrets(t *testing.T) {
	r := newRig(t)
	r.toConnect()
	ctx := context.Background()
	var outputs []string
	add := func(v any) { outputs = append(outputs, jsonOf(t, v)) }
	add(must(r.e.ConnectPlan(ctx, fullRequest())))
	add(must(r.apply(fullRequest())))
	must(r.e.Goto(api.StepBackups))
	add(must(r.e.BackupsApply(ctx, true, nil)))
	add(must(r.applyKit(ctx, true, nil)))
	add(r.e.State())
	add(r.e.Journal())
	add(r.e.BackupStatus())
	add(must(r.e.Assistants()))
	for len(r.events) > 0 {
		add((<-r.events).payload)
	}
	add(must(r.e.Undo(ctx, nil)))
	add(r.e.Journal())
	outputs = append(outputs, string(r.readFile(filepath.Join(r.state, "state.json"))))
	secrets := append(r.f.tokenValues(), r.f.password, r.f.secretVal)
	if len(secrets) < 5 {
		t.Fatalf("only %d secrets to look for", len(secrets))
	}
	for i, s := range secrets {
		if len(s) < 8 {
			t.Fatalf("secret %d too short to scan (len %d)", i, len(s))
		}
		for j, o := range outputs {
			if strings.Contains(o, s) {
				t.Errorf("secret %d (len %d) found in output %d", i, len(s), j)
			}
		}
	}
	// the token values must still be findable where they belong (proves the scan can hit)
	if !strings.Contains(fmt.Sprint(secrets), ".") {
		t.Fatal("no token-shaped secret")
	}
}

func TestScanCanFail(t *testing.T) {
	// guard for the scan above: a journal entry carrying a token is refused by state
	r := newRig(t)
	if _, err := r.e.appendEntry(r.e.newEntry(testBase, "token", "x", "t", map[string]string{"v": fakeJWT(randHex(16))}, nil), nil); err == nil {
		t.Fatal("state accepted a token-shaped journal value")
	}
}

// ---------------------------------------------------------------- errors and small parts

func TestErrorMapping(t *testing.T) {
	cases := []struct {
		err    error
		key    string
		status int
	}{
		{ha.ErrNotHomeAssistant, keyNotHA, 502},
		{ha.ErrTryHTTPS, keyTryHTTPS, 400},
		{fmt.Errorf("x: %w", ha.ErrSessionExpired), keySessionExpired, 401},
		{ha.ErrBadState, keySignInBadState, 400},
		{ha.ErrNoPendingSignIn, keySignInNotStarted, 409},
		{ha.ErrSignInExpired, keySignInExpired, 400},
		{&haws.Error{Code: "unauthorized", Message: "secret-ish text"}, keyHARefused, 502},
		{&ha.StatusError{Method: "POST", Path: "/api/x", Status: 500}, keyHARefused, 502},
		{&assistants.Error{Key: assistants.KeyForeignEntry, Path: "/p"}, assistants.KeyForeignEntry, 400},
		{&assistants.Error{Key: assistants.KeyInvalidJSON, Path: "/p"}, assistants.KeyInvalidJSON, 500},
		{context.DeadlineExceeded, keyUnreachable, 502},
		{&net.OpError{Op: "dial", Err: errors.New("refused")}, keyUnreachable, 502},
		{&transportError{what: "GET /"}, keyUnreachable, 502},
		{errors.New("whatever"), keyInternal, 500},
	}
	for _, c := range cases {
		e := mapErr(c.err)
		if e.Key != c.key || e.Status != c.status {
			t.Errorf("%v: got %s/%d want %s/%d", c.err, e.Key, e.Status, c.key, c.status)
		}
		if strings.Contains(e.Detail, "secret") {
			t.Errorf("%v: detail carries the message: %q", c.err, e.Detail)
		}
	}
}

func TestSessionExpiredSignsOut(t *testing.T) {
	r := newRig(t)
	r.toConnect()
	r.f.fail["Entities"] = fmt.Errorf("get_states: %w", ha.ErrSessionExpired)
	_, err := r.e.ExposeView(context.Background())
	if errKey(t, err) != keySessionExpired {
		t.Fatalf("err %v", err)
	}
	var ee *Error
	errors.As(err, &ee)
	st := r.e.State()
	if ee.Status != 401 || st.SignedIn || st.Current != api.StepSignin {
		t.Fatalf("after expiry: status %d state %+v", ee.Status, st)
	}
	if st.Steps[api.StepBackup] != api.StatusDone {
		t.Fatal("earlier steps lost")
	}
}

func TestDifferentAddressResetsSteps(t *testing.T) {
	r := newRig(t)
	r.toConnect()
	must(r.e.Goto(api.StepFind))
	must(r.e.Connect(context.Background(), "192.168.1.99"))
	st := r.e.State()
	if st.SignedIn || st.Steps[api.StepBackup] == api.StatusDone || !r.f.revoked {
		t.Fatalf("new address kept old progress: %+v", st)
	}
}

func TestConnectErrors(t *testing.T) {
	r := newRig(t)
	ctx := context.Background()
	if _, err := r.e.Connect(ctx, "http://[::1"); errKey(t, err) != keyBadAddress {
		t.Fatalf("bad address: %v", err)
	}
	for in, key := range map[error]string{ha.ErrNotHomeAssistant: keyNotHA, ha.ErrTryHTTPS: keyTryHTTPS, errors.New("GET /api/onboarding: request failed"): keyUnreachable} {
		r.e.probe = func(context.Context, string) (ha.ProbeResult, error) { return ha.ProbeResult{}, in }
		if _, err := r.e.Connect(ctx, "10.0.0.1"); errKey(t, err) != key {
			t.Errorf("%v: %v", in, err)
		}
	}
	r.e.probe = func(_ context.Context, b string) (ha.ProbeResult, error) { return ha.ProbeResult{BaseURL: b}, nil }
	res := must(r.e.Connect(ctx, "10.0.0.1"))
	if res.Onboarded || r.e.State().Steps[api.StepFind] == api.StatusDone {
		t.Fatal("not onboarded instance accepted")
	}
}

func TestDiscover(t *testing.T) {
	r := newRig(t)
	res := must(r.e.Discover(context.Background()))
	if res.Instances == nil || len(res.Instances) != 0 || r.e.State().DiscoveryEnabled {
		t.Fatalf("nil discover: %+v", res)
	}
	r.e.opts.Discover = func(context.Context) ([]api.Instance, error) {
		return []api.Instance{{Name: "Home", BaseURL: testBase}}, nil
	}
	res = must(r.e.Discover(context.Background()))
	if len(res.Instances) != 1 || !r.e.State().DiscoveryEnabled {
		t.Fatalf("discover: %+v", res)
	}
}

func TestQuitRevokesAndIsIdempotent(t *testing.T) {
	r := newRig(t)
	r.toSignedIn()
	if err := r.e.Quit(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := r.e.Quit(context.Background()); err != nil {
		t.Fatal(err)
	}
	if !r.f.revoked || r.f.closed == 0 || r.e.State().SignedIn {
		t.Fatal("quit did not revoke and close")
	}
	if _, err := r.e.BackupStart(context.Background()); err == nil {
		t.Fatal("work accepted after quit")
	}
}

func TestSmallParts(t *testing.T) {
	if got := sanitizeHostname("  anne\x00-laptop​\n "); got != "anne-laptop" {
		t.Errorf("hostname %q", got)
	}
	if got := sanitizeHostname(strings.Repeat("x", 60)); len(got) != 40 {
		t.Errorf("hostname length %d", len(got))
	}
	if got := sanitizeHostname(""); got == "" {
		t.Error("empty hostname")
	}
	id := randHex(16)
	if tokenIssuer(fakeJWT(id)) != id || tokenIssuer("garbage") != "" {
		t.Error("tokenIssuer")
	}
	seen := map[string]bool{}
	for i := 0; i < 50; i++ {
		pw, err := newBackupPassword()
		if err != nil || len(pw) != 34 || seen[pw] || strings.ContainsAny(pw, "01IO") {
			t.Fatalf("password %d bad (len %d)", i, len(pw))
		}
		seen[pw] = true
	}
	if stageKey("upload_to_agents") != "engine.stage.upload_to_agents" || stageKey("new_thing") != stageWorking {
		t.Error("stageKey")
	}
	_ = time.Now
}

// Found by the end-to-end run: undo is offered on the Done page, and the user
// must see its result there (and reach Finish). Moving the current step back to
// Connect unmounted the Done page in the wizard mid-undo, so the result and the
// "undone" heading were never shown and Finish was out of reach.
func TestUndoFromDoneStaysOnDone(t *testing.T) {
	r := newRig(t)
	r.toConnect()
	ctx := context.Background()
	must(r.apply(fullRequest()))
	must(r.e.Goto(api.StepBackups))
	must(r.applyKit(ctx, true, []string{"onedrive.abc"}))
	must(r.e.Goto(api.StepDone))
	must(r.e.Undo(ctx, nil))
	st := r.e.State()
	if st.Current != api.StepDone {
		t.Errorf("current after undo from Done = %s, want done", st.Current)
	}
	if st.Steps[api.StepConnect] == api.StatusDone {
		t.Errorf("connect still done after undo: %v", st.Steps)
	}
}

// A person who is not signed in is told to sign in, not to finish steps; the
// state says which steps can be opened, by the same rule Goto uses.
func TestCanVisitMirrorsGoto(t *testing.T) {
	ctx := context.Background()
	cases := []struct {
		name   string
		build  func(r *rig)
		signed bool
	}{
		{"fresh, signed out", func(r *rig) {}, false},
		{"signed in on check", func(r *rig) { r.toSignedIn() }, true},
		{"signed in, everything before connect done", func(r *rig) { r.toConnect() }, true},
		{"resumed: later steps done, session ended", func(r *rig) { r.toConnect(); r.e.dropSession() }, false},
		{"resumed after a restart", func(r *rig) { r.toConnect(); r.e = r.open() }, false},
		{"on the install step, signed out", func(r *rig) { must(r.e.Goto(api.StepInstall)) }, false},
		{"on the install step, signed in", func(r *rig) { r.toConnect(); must(r.e.Goto(api.StepInstall)) }, true},
		{"after an undo", func(r *rig) {
			r.toConnect()
			must(r.apply(fullRequest()))
			must(r.e.Undo(ctx, nil))
		}, true},
		{"on Done, signed in", func(r *rig) {
			r.toConnect()
			must(r.apply(fullRequest()))
			must(r.e.Goto(api.StepBackups))
			must(r.applyKit(ctx, true, []string{"onedrive.abc"}))
			must(r.e.Goto(api.StepDone))
		}, true},
		{"on Done, signed out", func(r *rig) {
			r.toConnect()
			must(r.apply(fullRequest()))
			must(r.e.Goto(api.StepBackups))
			must(r.applyKit(ctx, true, []string{"onedrive.abc"}))
			must(r.e.Goto(api.StepDone))
			r.e.dropSession()
		}, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			visitable := func(r *rig) (map[api.StepID]bool, api.StepID) {
				st := r.e.State()
				if st.SignedIn != c.signed {
					t.Fatalf("case set up wrongly: signed_in=%v", st.SignedIn)
				}
				m := map[api.StepID]bool{}
				for _, v := range st.CanVisit {
					m[v] = true
				}
				return m, st.Current
			}
			r0 := newRig(t)
			c.build(r0)
			want, cur := visitable(r0)
			opened := 0
			for _, s := range api.StepOrder {
				// Goto changes state, so every probe starts from a fresh build.
				r := newRig(t)
				c.build(r)
				_, err := r.e.Goto(s)
				if s == cur {
					if want[s] {
						t.Fatalf("the current step %s is listed", s)
					}
					continue
				}
				if want[s] != (err == nil) {
					t.Fatalf("step %s: can_visit=%v, Goto err=%v", s, want[s], err)
				}
				if err == nil {
					opened++
				}
				// signed out: nothing after sign-in opens, except Done
				if !c.signed && want[s] && s != api.StepDone && s != api.StepWelcome && s != api.StepInstall && s != api.StepFind && s != api.StepSignin {
					t.Fatalf("step %s is visitable while signed out", s)
				}
			}
			if opened == 0 {
				t.Fatal("no step can be visited: the rule would be vacuous")
			}
		})
	}
}

// When the sign-in ends while the program runs, the new state (with a fresh
// can_visit) is sent at once.
func TestSessionEndSendsFreshCanVisit(t *testing.T) {
	r := newRig(t)
	r.toConnect()
	for len(r.events) > 0 {
		<-r.events
	}
	r.e.dropSession()
	var last api.State
	got := false
	for len(r.events) > 0 {
		if ev := <-r.events; ev.name == "state" {
			last, got = ev.payload.(api.State), true
		}
	}
	if !got || last.SignedIn {
		t.Fatalf("no signed-out state was sent: %v %+v", got, last)
	}
	for _, v := range last.CanVisit {
		if v == api.StepAssistants || v == api.StepConnect || v == api.StepBackups {
			t.Fatalf("stale can_visit after sign-out: %v", last.CanVisit)
		}
	}
}

func TestGotoRefusalsCarryTheirReason(t *testing.T) {
	r := newRig(t)
	must(r.e.Goto(api.StepFind))
	// an earlier step is not finished: it is named
	_, err := r.e.Goto(api.StepCheck)
	if errKey(t, err) != keyNotReachableStep || err.(*Error).Params["step"] != string(api.StepFind) {
		t.Fatalf("check before the address is chosen must name that step: %v", err)
	}
	if st := r.e.State(); st.Current != api.StepFind {
		t.Fatalf("a refusal must not move: %s", st.Current)
	}
	// earlier steps done, but nobody signed in
	r.e.store.Update(func(d *state.Data) {
		for _, s := range []api.StepID{api.StepWelcome, api.StepInstall, api.StepFind, api.StepSignin, api.StepCheck, api.StepBackup} {
			setStep(d, s, api.StatusDone)
		}
		d.BaseURL = testBase
		d.Journal = append(d.Journal, state.Entry{ID: "j-sb", Kind: kindSafetyBackup, Undo: map[string]string{"base_url": testBase}})
	})
	_, err = r.e.Goto(api.StepAssistants)
	if errKey(t, err) != keyNotSignedInGoto || err.(*Error).Status != 401 {
		t.Fatalf("signed-out goto: %v", err)
	}
	for _, v := range r.e.State().CanVisit {
		if v == api.StepAssistants {
			t.Fatal("assistants listed as visitable while signed out")
		}
	}
}

// An action refused because an earlier step is open names that step, like Goto.
func TestActionRefusalNamesTheStep(t *testing.T) {
	r := newRig(t)
	r.toSignedIn() // check is not passed yet
	_, err := r.e.BackupStart(context.Background())
	if errKey(t, err) != keyNotReachableStep || err.(*Error).Params["step"] != string(api.StepCheck) {
		t.Fatalf("backup before check must name the check step: %+v", err)
	}
}

// The result row of a settings-file change and the journal entry (which the
// Connect and Done pages recap) say the same thing, with the same values.
func TestConfigFileResultRowSaysWhatTheJournalSays(t *testing.T) {
	r := newRig(t)
	r.toConnect()
	gp := filepath.Join(r.home, ".gemini/config/mcp_config.json")
	foreign := strings.Replace(geminiJSON, `"context7": {`, `"homeassistant": {"serverUrl": "http://other:8123/api/mcp"},
		"context7": {`, 1)
	if err := os.WriteFile(gp, []byte(foreign), 0o600); err != nil {
		t.Fatal(err)
	}
	req := api.ConnectRequest{Assistants: []api.AssistantID{api.AssistantAntigravity}}
	res := must(r.apply(req))
	n := 0
	for _, c := range res.Changes {
		if c.Kind != api.ChangeConfigFile {
			continue
		}
		n++
		var j *api.JournalEntry
		for _, x := range r.e.Journal().Entries {
			if x.ID == c.JournalID {
				x := x
				j = &x
			}
		}
		if j == nil || c.Text != j.Text || c.Text != "change.config_file.add_beside.done" || j.Params["previous_file"] != "" || c.Params["previous_file"] != "" {
			t.Fatalf("row %q %v, entry %+v", c.Text, c.Params, j)
		}
	}
	if n != 1 {
		t.Fatalf("%d settings-file rows", n)
	}
}
