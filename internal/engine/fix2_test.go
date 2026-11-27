package engine

// Tests for review fix round 2 (R1-R4, N1-N5, A1, M1-M9, U1-U5).

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/plainhome/ai-connector/internal/api"
	"github.com/plainhome/ai-connector/internal/assistants"
	"github.com/plainhome/ai-connector/internal/haws"
	"github.com/plainhome/ai-connector/internal/state"
)

// toBackups walks to the backups step with the connect step applied.
func (r *rig) toBackups() {
	r.t.Helper()
	r.toConnect()
	must(r.apply(fullRequest()))
	must(r.e.Goto(api.StepBackups))
}

// ---------------------------------------------------------------- R1, R2

func TestConfigureSetsFlagAndRetention(t *testing.T) {
	r := newRig(t)
	r.toBackups()
	ctx := context.Background()
	v := must(r.e.BackupsApply(ctx, true, []string{"onedrive.abc"}))
	if !r.f.bcfg.AutomaticConfigured || r.f.bcfg.RetentionCopies == nil || *r.f.bcfg.RetentionCopies != 3 || r.f.bcfg.RetentionDays != nil {
		t.Fatalf("flag/retention not set: %+v", r.f.bcfg)
	}
	if v.Existing {
		t.Fatal("the engine's own settings reported as existing")
	}
	j := journalOf(r, kindBackups)
	if len(j) != 1 || j[0].Text != "change.backups.done.other" || j[0].Params["copies"] != "3" || j[0].Params["count"] != "2" {
		t.Fatalf("journal %+v", j)
	}
	must(r.applyKit(ctx, true, nil))
	must(r.e.Undo(ctx, nil))
	if r.f.bcfg.AutomaticConfigured || r.f.bcfg.RetentionCopies != nil || r.f.bcfg.Recurrence != "never" || r.f.password == "" {
		t.Fatalf("undo: %+v (key kept: %v)", r.f.bcfg, r.f.password != "")
	}
}

func TestExistingFlagInView(t *testing.T) {
	r := newRig(t)
	r.f.bcfg = backupConfig{Recurrence: "never", AgentIDs: []string{"backup.local"}}
	r.toBackups()
	if v := must(r.e.BackupsView(context.Background())); !v.Existing {
		t.Fatal("someone else's agent setting not reported as existing")
	}
	r2 := newRig(t)
	r2.toBackups()
	if v := must(r2.e.BackupsView(context.Background())); v.Existing {
		t.Fatal("nothing configured reported as existing")
	}
}

// ---------------------------------------------------------------- N2, N3, M9, M1

func TestOffAfterOwnConfigKeepsStepOpen(t *testing.T) {
	r := newRig(t)
	r.toBackups()
	ctx := context.Background()
	must(r.e.BackupsApply(ctx, true, nil))
	must(r.e.BackupsApply(ctx, false, nil))
	if st := r.e.State().Steps[api.StepBackups]; st == api.StatusSkipped || st == api.StatusDone {
		t.Fatalf("step %s while our backups run and the kit is unconfirmed", st)
	}
	if r.f.bcfg.Recurrence != "daily" {
		t.Fatal("off changed the running configuration")
	}
	must(r.applyKit(ctx, false, nil))
	if r.e.State().Steps[api.StepBackups] != api.StatusDone {
		t.Fatal("not done after the kit was confirmed")
	}
}

func TestFailedConfigureIsCompensatedAndRetryable(t *testing.T) {
	r := newRig(t)
	r.toBackups()
	ctx := context.Background()
	// every update fails, but the first one's key reached Home Assistant
	kr := &keyThenFailHA{fakeHA: r.f}
	r.e.mu.Lock()
	r.e.sess = kr
	r.e.mu.Unlock()
	if _, err := r.e.BackupsApply(ctx, true, nil); errKey(t, err) != keyCompBackups {
		t.Fatalf("err %v", err)
	}
	j := journalOf(r, kindBackups)
	if len(j) != 1 || j[0].Undone {
		t.Fatalf("the intent entry must stay active when compensation failed: %+v", j)
	}
	// the last update was the compensation: bounded by its own 30 s (M1)
	if left := r.f.lastLeft["UpdateBackupConfig"]; left <= 0 || left > compensateTimeout {
		t.Fatalf("compensation deadline: %s left", left)
	}
	key := r.f.password
	if key == "" {
		t.Fatal("precondition: the key reached Home Assistant")
	}
	kr.ok = true
	must(r.e.BackupsApply(ctx, true, nil))
	if r.f.bcfg.Recurrence != "daily" || !r.f.bcfg.AutomaticConfigured {
		t.Fatalf("retry did not configure: %+v", r.f.bcfg)
	}
	if r.f.password != key {
		t.Fatal("retry replaced our key that was already there")
	}
}

// keyThenFailHA: until ok, every UpdateBackupConfig fails; a key sent with it
// still reaches Home Assistant.
type keyThenFailHA struct {
	*fakeHA
	ok bool
}

func (f *keyThenFailHA) UpdateBackupConfig(ctx context.Context, u backupUpdate) error {
	if f.ok {
		return f.fakeHA.UpdateBackupConfig(ctx, u)
	}
	f.fakeHA.mu.Lock()
	f.fakeHA.calls = append(f.fakeHA.calls, "UpdateBackupConfig")
	if dl, ok := ctx.Deadline(); ok {
		if f.fakeHA.lastLeft == nil {
			f.fakeHA.lastLeft = map[string]time.Duration{}
		}
		f.fakeHA.lastLeft["UpdateBackupConfig"] = time.Until(dl)
	}
	if u.Password != "" {
		f.fakeHA.password = u.Password
	}
	f.fakeHA.mu.Unlock()
	return &haws.Error{Code: "unknown_error"}
}

// failOnce fails the first UpdateBackupConfig only.
type failOnceHA struct {
	*fakeHA
	failed bool
}

func (f *failOnceHA) UpdateBackupConfig(ctx context.Context, u backupUpdate) error {
	if !f.failed {
		f.failed = true
		if u.Password != "" {
			f.fakeHA.mu.Lock()
			f.fakeHA.password = u.Password // the key reached Home Assistant before the error
			f.fakeHA.mu.Unlock()
		}
		return &haws.Error{Code: "unknown_error"}
	}
	return f.fakeHA.UpdateBackupConfig(ctx, u)
}

func TestCompensationRemovesTheKey(t *testing.T) {
	r := newRig(t)
	r.toBackups()
	fo := &failOnceHA{fakeHA: r.f}
	r.e.mu.Lock()
	r.e.sess = fo
	r.e.mu.Unlock()
	ctx := context.Background()
	if _, err := r.e.BackupsApply(ctx, true, nil); err == nil {
		t.Fatal("failure not reported")
	}
	if r.f.password != "" {
		t.Fatal("the generated key stayed after the compensation (N3)")
	}
	j := journalOf(r, kindBackups)
	if len(j) != 1 || !j[0].Undone || j[0].Params["undo_note"] != noteCompensated {
		t.Fatalf("journal %+v", j)
	}
	if v := must(r.e.BackupsView(ctx)); v.EmergencyKitNeeded || v.Existing {
		t.Fatalf("view after compensation %+v", v)
	}
	// and the next attempt configures normally
	must(r.applyKit(ctx, true, nil))
	if r.f.bcfg.Recurrence != "daily" || r.f.password == "" {
		t.Fatal("next attempt did not configure")
	}
}

func TestBackupsIntentJournalledFirst(t *testing.T) {
	r := newRig(t)
	r.toBackups()
	w := r.f.writes
	r.e.failAppend = func(k string) bool { return k == kindBackups }
	if _, err := r.e.BackupsApply(context.Background(), true, nil); errKey(t, err) != keyStateNothing {
		t.Fatalf("err %v", err)
	}
	if r.f.writes != w || r.f.password != "" {
		t.Fatal("Home Assistant changed although the intent could not be journalled (M9)")
	}
}

// ---------------------------------------------------------------- N4, N5

func TestUndoNeverWidensAnEntryItDeletes(t *testing.T) {
	r := newRig(t)
	r.toConnect()
	ctx := context.Background()
	must(r.apply(fullRequest()))
	id := r.f.mcpIDs[0]
	r.f.fail["DeleteMcpEntry"] = errors.New("refused")
	must(r.e.Undo(ctx, nil))
	if len(r.f.mcpIDs) != 1 || r.f.scope[id].kind() != "assist" {
		t.Fatalf("entry %v scope %s: a broad entry was left on", r.f.mcpIDs, r.f.scope[id].kind())
	}
	delete(r.f.fail, "DeleteMcpEntry")
	must(r.e.Undo(ctx, nil))
	if len(r.f.mcpIDs) != 0 {
		t.Fatal("retry did not delete the entry")
	}
}

func TestCannotNarrowExistingSaysLeftAlone(t *testing.T) {
	r := newRig(t)
	r.toConnect()
	r.f.mcpIDs = []string{"e1"}
	r.f.scope["e1"] = mcpScope{AllAPIs: true, RequireAdmin: true}
	r.f.noNarrow = true
	res := must(r.apply(api.ConnectRequest{Assistants: []api.AssistantID{api.AssistantCodex}}))
	if c := resultFor(res, api.ChangeMcpScope, ""); c.Error != keyMcpCannotNarrowExisting {
		t.Fatalf("error %q", c.Error)
	}
	if len(r.f.mcpIDs) != 1 {
		t.Fatal("the user's own entry was removed")
	}
}

// ---------------------------------------------------------------- A1 and undo sentences

func replaceForeignSetup(t *testing.T) (*rig, string) {
	r := newRig(t)
	r.toConnect()
	gp := filepath.Join(r.home, ".gemini/config/mcp_config.json")
	foreign := strings.Replace(geminiJSON, `"context7": {`, `"homeassistant": {"serverUrl": "http://other:8123/api/mcp"},
		"context7": {`, 1)
	if err := os.WriteFile(gp, []byte(foreign), 0o600); err != nil {
		t.Fatal(err)
	}
	req := api.ConnectRequest{Assistants: []api.AssistantID{api.AssistantAntigravity}, ReplaceForeign: []api.AssistantID{api.AssistantAntigravity}}
	must(r.apply(req))
	return r, gp
}

func TestUndoTellsWhenSavedEntryNotPutBack(t *testing.T) {
	r, gp := replaceForeignSetup(t)
	// the user removes our entry by hand
	if err := os.WriteFile(gp, []byte(geminiJSON), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg := journalOf(r, kindConfigFile)[0]
	prev := cfg.Params["previous_file"]
	res := must(r.e.Undo(context.Background(), []string{cfg.ID}))
	if !res.Results[0].OK {
		t.Fatalf("undo %+v", res.Results)
	}
	if j := journalOf(r, kindConfigFile)[0]; j.Params["undo_note"] != notePreviousNotBack {
		t.Fatalf("note %q, want %s", j.Params["undo_note"], notePreviousNotBack)
	}
	if _, err := os.Stat(prev); err != nil {
		t.Fatal("the sidecar named in the note is gone")
	}
}

func TestUndoRefusesForeignSidecarPath(t *testing.T) {
	r, gp := replaceForeignSetup(t)
	cfgEntry := journalOf(r, kindConfigFile)[0]
	// tamper with the journalled sidecar path
	_ = r.e.store.Update(func(d *state.Data) {
		for i := range d.Journal {
			if d.Journal[i].ID == cfgEntry.ID {
				d.Journal[i].Undo["previous_path"] = "/etc/passwd"
			}
		}
	})
	res := must(r.e.Undo(context.Background(), []string{cfgEntry.ID}))
	if !res.Results[0].OK {
		t.Fatalf("undo %+v", res.Results)
	}
	if j := journalOf(r, kindConfigFile)[0]; j.Params["undo_note"] != notePreviousMissing {
		t.Fatalf("note %q", j.Params["undo_note"])
	}
	if strings.Contains(string(r.readFile(gp)), "/api/mcp\"") && strings.Contains(string(r.readFile(gp)), "192.168.1.20") {
		t.Fatal("our entry stayed")
	}
}

func TestUndoNotesCopiesKept(t *testing.T) {
	r := newRig(t)
	r.toConnect()
	must(r.apply(api.ConnectRequest{Assistants: []api.AssistantID{api.AssistantClaudeCode}}))
	must(r.e.Undo(context.Background(), nil))
	if j := journalOf(r, kindConfigFile)[0]; j.Params["undo_note"] != noteCopiesRemoved {
		t.Fatalf("note %q", j.Params["undo_note"])
	}
}

func TestUndoConfigRefusalSentences(t *testing.T) {
	for k, want := range map[string]string{
		assistants.KeyUnexpectedMarkers: keyUndoConfigMarkers,
		assistants.KeyUnsupportedShape:  keyUndoConfigShape,
		assistants.KeyNotWritable:       keyUndoConfigFailed,
	} {
		var ee *Error
		if !errors.As(undoConfigErr(&assistants.Error{Key: k, Path: "/x"}), &ee) || ee.Key != want {
			t.Errorf("%s -> %v, want %s", k, ee, want)
		}
	}
}

// ---------------------------------------------------------------- M2, M3, M4, M6, M7, M8

func TestSignInRefusedWhileBusy(t *testing.T) {
	r := newRig(t)
	ctx := context.Background()
	r.toSignedIn()
	must(r.e.Check(ctx))
	r.f.block = make(chan struct{})
	must(r.e.BackupStart(ctx))
	if _, err := r.e.SignInComplete(ctx, "good-state", "code"); errKey(t, err) != keyBusy {
		t.Fatalf("sign-in during backup: %v", err)
	}
	close(r.f.block)
	r.waitBackup(api.BackupDone)
}

func TestRemovedEntryRowNotOK(t *testing.T) {
	r := newRig(t)
	r.toConnect()
	r.f.noNarrow = true
	res := must(r.apply(fullRequest()))
	if c := resultFor(res, api.ChangeMcpEntry, ""); c.OK || c.Error != keyMcpRemovedAgain || c.Text != "change.mcp_entry.plan" {
		t.Fatalf("entry row %+v", c)
	}
}

func TestTokenWithoutIDIsRemoved(t *testing.T) {
	r := newRig(t)
	r.toConnect()
	r.f.noIss, r.f.twin = true, true
	res := must(r.apply(api.ConnectRequest{Assistants: []api.AssistantID{api.AssistantCodex}}))
	if c := resultFor(res, api.ChangeToken, "codex"); c.Error != keyTokenUnrecorded {
		t.Fatalf("token row %+v", c)
	}
	if r.f.liveTokens() != 0 {
		t.Fatalf("%d unrecorded tokens left alive", r.f.liveTokens())
	}
}

func TestQuitDoesNotWaitForBackup(t *testing.T) {
	r := newRig(t)
	ctx := context.Background()
	r.toSignedIn()
	must(r.e.Check(ctx))
	r.f.block = make(chan struct{})
	defer close(r.f.block)
	must(r.e.BackupStart(ctx))
	start := time.Now()
	_ = r.e.Quit(ctx)
	if d := time.Since(start); d > 3*time.Second {
		t.Fatalf("Quit waited %s for a backup it only watches", d)
	}
}

func TestPathStorableUsesRealNames(t *testing.T) {
	if !pathStorable("/home/anne/.claude.json") {
		t.Fatal("normal path refused")
	}
	// a 39-character mixed run is fine alone but the sidecar suffix must not
	// be what tips it: the suffix starts with a dot, so it never joins a run
	if !pathStorable("/home/" + strings.Repeat("Ab1", 13)) {
		t.Fatal("39-character segment refused")
	}
	if pathStorable("/home/UserNameWithDigits1234567890abcdefGHIJKLmn/.claude.json") {
		t.Fatal("unstorable segment accepted")
	}
}

func TestFactsBoundToSessionHost(t *testing.T) {
	r := newRig(t)
	r.toSignedIn()
	r.f.base = "http://192.168.1.99:8123" // the session now belongs elsewhere
	if _, err := r.e.Check(context.Background()); errKey(t, err) != keySignInOtherHost {
		t.Fatalf("err %v", err)
	}
	if r.e.State().Facts != nil {
		t.Fatal("another host's facts stored")
	}
}

// ---------------------------------------------------------------- U1-U5

func TestExposeShowsCountAndNames(t *testing.T) {
	r := newRig(t)
	r.toConnect()
	p := must(r.e.ConnectPlan(context.Background(), fullRequest()))
	var c api.Change
	for _, x := range p.Changes {
		if x.Kind == api.ChangeExpose {
			c = x
		}
	}
	if c.Text != "change.expose.plan.other" || c.Params["count"] != "4" || c.Params["entities"] != "" {
		t.Fatalf("expose change %+v", c)
	}
	if want := "Front door\nFront lock\nKitchen light\nTemperature"; c.Params["names"] != want {
		t.Fatalf("names %q", c.Params["names"])
	}
	res := must(r.apply(fullRequest()))
	if e := resultFor(res, api.ChangeExpose, ""); e.Text != "change.expose.done.other" || e.Params["names"] != c.Params["names"] {
		t.Fatalf("applied %+v", e)
	}
	if j := journalOf(r, kindExpose); j[0].Text != "change.expose.done.other" || j[0].Params["names"] != c.Params["names"] {
		t.Fatalf("journal %+v", j[0])
	}
	p1 := must(r.e.ConnectPlan(context.Background(), api.ConnectRequest{Assistants: []api.AssistantID{api.AssistantCodex}, Expose: []string{"media_player.tv"}}))
	for _, x := range p1.Changes {
		if x.Kind == api.ChangeExpose && x.Text != "change.expose.plan.one" {
			t.Fatalf("one device: %q", x.Text)
		}
	}
}

func TestPreselectionIsThingsInTheHouse(t *testing.T) {
	ents := []entity{
		{ID: "sensor.living_temp", Name: "Living", InRegistry: true, Platform: "zha"},
		{ID: "sensor.backup_last_attempt", Name: "Backup", InRegistry: true, Platform: "backup"},
		{ID: "sensor.sun_next_dawn", Name: "Dawn", InRegistry: true, Platform: "sun", Category: "diagnostic"},
		{ID: "sensor.phone_battery", Name: "Battery", InRegistry: true, Platform: "mobile_app", Category: "diagnostic"},
		{ID: "sensor.yaml_only", Name: "Yaml"},
		{ID: "light.yaml_lamp", Name: "Lamp"},
		{ID: "binary_sensor.door", Name: "Door", InRegistry: true, Platform: "zha"},
		{ID: "switch.heater", Name: "Heater", InRegistry: true, Platform: "zha"},
	}
	want := map[string]bool{"sensor.living_temp": true, "light.yaml_lamp": true, "binary_sensor.door": true}
	for _, en := range buildExposeView(ents).All() {
		if en.Preselected != want[en.EntityID] {
			t.Errorf("%s preselected=%v", en.EntityID, en.Preselected)
		}
	}
}

func TestAppliedRowsSayWhatHappened(t *testing.T) {
	r := newRig(t)
	r.toConnect()
	r.e.files = failingFiles{failFor: assistants.Antigravity}
	res := must(r.apply(fullRequest()))
	for _, c := range res.Changes {
		switch {
		case c.OK && (strings.HasSuffix(c.Text, ".plan") || strings.Contains(c.Text, ".plan.")):
			t.Errorf("ok row keeps the plan text: %s %s", c.Kind, c.Text)
		case !c.OK && !strings.Contains(c.Text, ".plan"):
			t.Errorf("failed row lost the plan text: %s %s", c.Kind, c.Text)
		}
	}
}

func TestPluralHelperAndBackupsText(t *testing.T) {
	if plural("x", 1) != "x.one" || plural("x", 0) != "x.other" || plural("x", 2) != "x.other" {
		t.Fatal("plural")
	}
	r := newRig(t)
	r.toBackups()
	must(r.e.BackupsApply(context.Background(), true, nil)) // only this Home Assistant
	if j := journalOf(r, kindBackups); j[0].Text != "change.backups.done.one" {
		t.Fatalf("text %q", j[0].Text)
	}
}

func TestFullUndoLeavesNothingActive(t *testing.T) {
	r := newRig(t)
	r.toBackups()
	ctx := context.Background()
	must(r.applyKit(ctx, true, nil))
	must(r.e.Goto(api.StepDone))
	must(r.e.Undo(ctx, nil))
	st := r.e.State()
	if finished(st.Steps[api.StepConnect]) || st.Current != api.StepDone {
		t.Fatalf("after full undo: connect %s current %s", st.Steps[api.StepConnect], st.Current)
	}
	for _, j := range r.e.Journal().Entries {
		if j.Kind == kindSafetyBackup || j.Kind == kindKitProof {
			if j.Undone {
				t.Error("the safety backup and the kit record are never undone")
			}
			continue
		}
		if !j.Undone {
			t.Errorf("%s entry still active after a full undo", j.Kind)
		}
	}
	if slices.ContainsFunc(r.f.exposed(), func(id string) bool { return id == "light.kitchen" }) {
		t.Error("exposure not undone")
	}
}
