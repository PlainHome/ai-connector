package engine

// Tests for fix round 3, part 2 (the final whole-branch review).

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/plainhome/ai-connector/internal/api"
	"github.com/plainhome/ai-connector/internal/haws"
	"github.com/plainhome/ai-connector/internal/state"
)

// C1 (reviewer's TestZZKitConfirmOverwritesUserChange, asserting).
func TestKitConfirmNeverOverwritesUserChange(t *testing.T) {
	r := newRig(t)
	r.toBackups()
	ctx := context.Background()
	must(r.e.BackupsApply(ctx, true, nil))
	r.f.mu.Lock()
	r.f.bcfg.Recurrence = "custom_days"
	r.f.bcfg.Days = []string{"mon"}
	r.f.bcfg.AgentIDs = []string{"backup.local", "onedrive.abc"}
	r.f.mu.Unlock()
	w := r.f.writes
	must(r.applyKit(ctx, true, nil))
	if r.f.writes != w || r.f.bcfg.Recurrence != "custom_days" || len(r.f.bcfg.AgentIDs) != 2 {
		t.Fatalf("kit confirm changed Home Assistant: writes %d->%d %+v", w, r.f.writes, r.f.bcfg)
	}
	if r.e.State().Steps[api.StepBackups] != api.StatusDone {
		t.Fatal("step not done")
	}
}

// I2, under the round-4 rule: while our configuration is in place and the
// kit is unconfirmed the step is never skipped or done, and kit_saved is
// never dropped on the automatic:false branch. (After an undo no kit is
// asked for: TestRuleUndoThenSkipWithoutKit.)
func TestNeverSkippedWhileKitPending(t *testing.T) {
	r := newRig(t)
	r.toBackups()
	ctx := context.Background()
	must(r.e.BackupsApply(ctx, true, nil))
	must(r.e.BackupsApply(ctx, false, nil))
	if st := r.e.State().Steps[api.StepBackups]; st == api.StatusSkipped || st == api.StatusDone {
		t.Fatalf("step %s while the kit is pending", st)
	}
	must(r.applyKit(ctx, false, nil))
	if r.e.State().Steps[api.StepBackups] != api.StatusDone || must(r.e.BackupsView(ctx)).EmergencyKitNeeded {
		t.Fatal("kit confirmation dropped on the automatic:false branch")
	}
}

// I2 re-run: only OUR key is left after an undo; turning on again keeps it.
func TestReRunWithOwnKeyOnly(t *testing.T) {
	r := newRig(t)
	r.toBackups()
	ctx := context.Background()
	must(r.applyKit(ctx, true, nil))
	key := r.f.password
	must(r.e.Undo(ctx, []string{journalOf(r, kindBackups)[0].ID}))
	v := must(r.e.BackupsView(ctx))
	if v.Existing || v.EmergencyKitNeeded {
		t.Fatalf("view after undo: %+v", v)
	}
	must(r.e.BackupsApply(ctx, true, nil))
	if r.f.bcfg.Recurrence != "daily" || r.f.password != key {
		t.Fatalf("re-run: recurrence %q, key replaced %v", r.f.bcfg.Recurrence, r.f.password != key)
	}
	j := journalOf(r, kindBackups)
	if last := j[len(j)-1]; !strings.HasPrefix(last.Text, "change.backups.done_existing_key.") {
		t.Fatalf("text %q", last.Text)
	}
	if must(r.e.BackupsView(ctx)).EmergencyKitNeeded || r.e.State().Steps[api.StepBackups] != api.StatusDone {
		t.Fatal("kit asked again although it was confirmed for this key")
	}
	// a fresh state file: the same key counts as the user's and is left alone
	r2 := newRig(t)
	r2.f.password = "USER-KEY0-ABCD-EFGH"
	r2.toBackups()
	if !must(r2.e.BackupsView(ctx)).Existing {
		t.Fatal("a key without our journal is not the user's")
	}
}

// I5: the copies note tells the truth about the token.
func TestCopiesNoteDependsOnTokenOutcome(t *testing.T) {
	r := newRig(t)
	r.toConnect()
	ctx := context.Background()
	must(r.apply(api.ConnectRequest{Assistants: []api.AssistantID{api.AssistantClaudeCode}}))
	r.f.fail["DeleteToken"] = &haws.Error{Code: "unknown_error"}
	must(r.e.Undo(ctx, nil))
	if j := journalOf(r, kindConfigFile)[0]; j.Params["undo_note"] != noteCopiesTokenLive {
		t.Fatalf("note %q with the token still alive", j.Params["undo_note"])
	}
	r2 := newRig(t)
	r2.toConnect()
	must(r2.apply(api.ConnectRequest{Assistants: []api.AssistantID{api.AssistantClaudeCode}}))
	must(r2.e.Undo(ctx, nil))
	if j := journalOf(r2, kindConfigFile)[0]; j.Params["undo_note"] != noteCopiesRemoved {
		t.Fatalf("note %q with the token cancelled", j.Params["undo_note"])
	}
}

// I3: the wizard's retention sentence exists and takes {copies}; the number
// lives in one exported constant.
func TestRetentionTextAndConstant(t *testing.T) {
	if BackupCopiesKept != 3 {
		t.Fatalf("BackupCopiesKept = %d", BackupCopiesKept)
	}
	_, file, _, _ := runtime.Caller(0)
	b, err := os.ReadFile(filepath.Join(filepath.Dir(file), "..", "..", "catalog", "locales", "en", "ui.json"))
	if err != nil {
		t.Fatal(err)
	}
	var texts map[string]string
	if err := json.Unmarshal(b, &texts); err != nil {
		t.Fatal(err)
	}
	if _, ok := texts["ui.backups.will.keep.one"]; !ok {
		t.Fatal("ui.backups.will.keep.one missing")
	}
	if v, ok := texts["ui.backups.will.keep.other"]; !ok || !strings.Contains(v, "{copies}") {
		t.Fatalf("ui.backups.will.keep.other missing or without {copies} (present: %v)", ok)
	}
	// The wizard holds the same number in one constant until the contract carries it.
	ts, err := os.ReadFile(filepath.Join(filepath.Dir(file), "..", "..", "wizard", "src", "backups.ts"))
	if err != nil {
		t.Fatal(err)
	}
	if want := fmt.Sprintf("BACKUP_COPIES_KEPT = %d\n", BackupCopiesKept); !strings.Contains(string(ts)+"\n", want) {
		t.Fatalf("wizard/src/backups.ts does not say %q", strings.TrimSpace(want))
	}
}

// m1: the narrow-failure path whose delete fails says the true thing.
func TestNarrowFailureDeleteFailedText(t *testing.T) {
	r := newRig(t)
	r.toConnect()
	r.f.noNarrow = true
	r.f.fail["DeleteMcpEntry"] = &haws.Error{Code: "unknown_error"}
	res := must(r.apply(fullRequest()))
	if c := resultFor(res, api.ChangeMcpScope, ""); c.Error != keyCompMcpNarrow {
		t.Fatalf("error %q", c.Error)
	}
}

// m2 (was: inherited previous_file): a re-run after an entry was added beside a foreign
// one updates our own named entry; it adds no third entry and keeps no previous copy.
func TestRerunAfterBesideUpdatesOwnNamedEntry(t *testing.T) {
	r, gp, _ := besideSetup(t)
	for id := range r.f.tokens {
		delete(r.f.tokens, id)
	}
	must(r.apply(api.ConnectRequest{Assistants: []api.AssistantID{api.AssistantAntigravity}}))
	txt := string(r.readFile(gp))
	if !strings.Contains(txt, `"homeassistant-cabin"`) || strings.Contains(txt, `"homeassistant-2"`) {
		t.Fatalf("entries after the re-run:\n%s", txt)
	}
	for _, j := range journalOf(r, kindConfigFile) {
		if j.Params["previous_file"] != "" {
			t.Fatalf("previous_file in params: %+v", j.Params)
		}
	}
}

// m3: two plans with the same names and count but other entities differ.
func TestPlanIDCoversEntityIDs(t *testing.T) {
	r := newRig(t)
	r.f.ents = append(r.f.ents, entity{ID: "light.kitchen_2", Name: "Kitchen light"})
	r.toConnect()
	ctx := context.Background()
	a := must(r.e.ConnectPlan(ctx, api.ConnectRequest{Assistants: []api.AssistantID{api.AssistantCodex}, Expose: []string{"light.kitchen"}}))
	b := must(r.e.ConnectPlan(ctx, api.ConnectRequest{Assistants: []api.AssistantID{api.AssistantCodex}, Expose: []string{"light.kitchen_2"}}))
	if a.PlanID == b.PlanID {
		t.Fatal("plan id ignores which entities are exposed")
	}
}

// m4: undo leaves retention the user changed since.
func TestUndoKeepsUserRetention(t *testing.T) {
	r := newRig(t)
	r.toBackups()
	ctx := context.Background()
	must(r.applyKit(ctx, true, nil))
	seven := 7
	r.f.bcfg.RetentionCopies = &seven
	must(r.e.Undo(ctx, nil))
	if r.f.bcfg.RetentionCopies == nil || *r.f.bcfg.RetentionCopies != 7 || r.f.bcfg.Recurrence != "never" {
		t.Fatalf("after undo %+v", r.f.bcfg)
	}
}

// m5 + m11: an attempt that never reached Home Assistant does not read
// "Turned on…" and asks for no kit.
func TestFailedAttemptTextAndKit(t *testing.T) {
	r := newRig(t)
	r.toBackups()
	r.f.fail["UpdateBackupConfig"] = &haws.Error{Code: "unknown_error"}
	_, _ = r.e.BackupsApply(context.Background(), true, nil)
	j := journalOf(r, kindBackups)
	if len(j) != 1 || strings.HasPrefix(j[0].Text, "change.backups.done") {
		t.Fatalf("failed attempt journalled as done: %+v", j)
	}
	delete(r.f.fail, "UpdateBackupConfig")
	if must(r.e.BackupsView(context.Background())).EmergencyKitNeeded {
		t.Fatal("kit asked for a key that never reached Home Assistant")
	}
}

// m7: a phone's sensors are not pre-selected.
func TestPhoneSensorsNotPreselected(t *testing.T) {
	v := buildExposeView([]entity{
		{ID: "sensor.phone_geocoded_location", Name: "Location", InRegistry: true, Platform: "mobile_app"},
		{ID: "sensor.phone_steps", Name: "Steps", InRegistry: true, Platform: "mobile_app"},
		{ID: "sensor.owntracks_x", Name: "Where", InRegistry: true, Platform: "owntracks"},
	})
	for _, en := range v.All() {
		if en.Preselected {
			t.Errorf("%s pre-selected", en.EntityID)
		}
	}
}

// m6: a sign-in that finishes while a long call started is refused.
func TestSignedInRefusesWhenBusy(t *testing.T) {
	r := newRig(t)
	r.toSignedIn()
	r.e.mu.Lock()
	r.e.busy = true
	r.e.mu.Unlock()
	if _, err := r.e.signedIn(context.Background(), newFakeHA()); errKey(t, err) != keyBusy {
		t.Fatalf("err %v", err)
	}
	r.e.mu.Lock()
	r.e.busy = false
	r.e.mu.Unlock()
}

var _ = slices.Contains[[]string]
var _ = state.Entry{}
