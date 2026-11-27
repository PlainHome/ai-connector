package engine

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/plainhome/ai-connector/internal/api"
	"github.com/plainhome/ai-connector/internal/ha"
	"github.com/plainhome/ai-connector/internal/state"
)

// finishedRig walks the whole wizard to the last page and restarts the program.
func finishedRig(t *testing.T) (*rig, *Engine) {
	t.Helper()
	r := newRig(t)
	ctx := context.Background()
	r.f.bcfg = backupConfig{Recurrence: "never"}
	r.toBackups()
	must(r.e.BackupsApply(ctx, false, nil))
	must(r.e.Goto(api.StepDone))
	_ = r.e.Quit(ctx)
	r.f.revoked = false
	return r, r.open()
}

func TestRestartOfFinishedWizardLandsOnDone(t *testing.T) {
	r, e2 := finishedRig(t)
	if st := e2.State(); st.Current != api.StepSignin || st.Steps[api.StepDone] != api.StatusDone {
		t.Fatalf("after restart: current %s, done %s", st.Current, st.Steps[api.StepDone])
	}
	st := must(e2.SignInComplete(context.Background(), "good-state", "code"))
	if st.Current != api.StepDone || st.Steps[api.StepCheck] != api.StatusDone || st.Facts == nil {
		t.Fatalf("current %s, check %s", st.Current, st.Steps[api.StepCheck])
	}
	for _, s := range []api.StepID{api.StepBackups, api.StepAccess, api.StepAssistants} {
		if !slices.Contains(st.CanVisit, s) {
			t.Errorf("%s missing from can_visit %v", s, st.CanVisit)
		}
	}
	_ = r
}

func TestRestartOfFinishedWizardFailingCheckStaysOnCheck(t *testing.T) {
	r, e2 := finishedRig(t)
	r.f.facts.IsAdmin = false
	st := must(e2.SignInComplete(context.Background(), "good-state", "code"))
	if st.Current != api.StepCheck || st.Steps[api.StepCheck] == api.StatusDone {
		t.Fatalf("current %s, check %s", st.Current, st.Steps[api.StepCheck])
	}
}

func TestRestartOfUnfinishedWizardIsAsBefore(t *testing.T) {
	r := newRig(t)
	r.toBackups() // connect done, last page never reached
	_ = r.e.Quit(context.Background())
	r.f.revoked = false
	e2 := r.open()
	st := must(e2.SignInComplete(context.Background(), "good-state", "code"))
	if st.Current != api.StepCheck || st.Steps[api.StepCheck] == api.StatusDone {
		t.Fatalf("current %s, check %s", st.Current, st.Steps[api.StepCheck])
	}
}

func TestUndoMakesWizardUnfinished(t *testing.T) {
	r := newRig(t)
	ctx := context.Background()
	r.f.bcfg = backupConfig{Recurrence: "never"}
	r.toBackups()
	must(r.e.BackupsApply(ctx, false, nil))
	must(r.e.Goto(api.StepDone))
	must(r.e.Undo(ctx, nil))
	if wizardFinished(r.e.store.Get()) {
		t.Fatal("still finished after undo")
	}
}

func TestRestartOtherUserStaysOnCheckAndIsRemembered(t *testing.T) {
	r, e2 := finishedRig(t)
	ctx := context.Background()
	r.f.facts.UserID, r.f.facts.UserName = "id-ben", "Ben"
	st := must(e2.SignInComplete(ctx, "good-state", "code"))
	if st.Current != api.StepCheck || st.Steps[api.StepCheck] != api.StatusDone {
		t.Fatalf("other user: current %s, check %s", st.Current, st.Steps[api.StepCheck])
	}
	// Accepted (decided): a second admin who signs in, sees the check page, passes it and goes on
	// has gone through the check knowingly, so the next restart treats them as the user. The silent
	// check alone does not: if Ben closes the program from the check page without going on, he is
	// still not the stored user.
	if u := e2.store.Get().User; u == userFingerprint(ha.Facts{UserID: "id-ben", UserName: "Ben"}) {
		t.Fatal("the silent check stored the second admin as the user")
	}
	_ = e2.Quit(ctx)
	r.f.revoked = false
	e3 := r.open()
	st = must(e3.SignInComplete(ctx, "good-state", "code"))
	if st.Current != api.StepCheck {
		t.Fatalf("closed from the check page: the next start lands on %s, not on the check page", st.Current)
	}
	// Ben passes the visible check: now he is the user, and his next restart lands on the last page
	if res := must(e3.Check(ctx)); !res.OK {
		t.Fatalf("check %+v", res)
	}
	_ = e3.Quit(ctx)
	r.f.revoked = false
	st = must(r.open().SignInComplete(ctx, "good-state", "code"))
	if st.Current != api.StepDone {
		t.Fatalf("same user again: current %s", st.Current)
	}
}

func TestRestartUserIsToldApartByIDNotName(t *testing.T) {
	r := newRig(t)
	ctx := context.Background()
	r.f.facts.UserID = "id-anne"
	r.f.bcfg = backupConfig{Recurrence: "never"}
	r.toBackups()
	must(r.e.BackupsApply(ctx, false, nil))
	must(r.e.Goto(api.StepDone))
	_ = r.e.Quit(ctx)
	r.f.revoked = false
	r.f.facts.UserName = "Anne renamed" // same id: the same person
	if st := must(r.open().SignInComplete(ctx, "good-state", "code")); st.Current != api.StepDone {
		t.Fatalf("renamed user: current %s", st.Current)
	}
}

func TestRestartWithoutStoredUserStaysOnCheck(t *testing.T) {
	r := newRig(t)
	ctx := context.Background()
	r.f.bcfg = backupConfig{Recurrence: "never"}
	r.toBackups()
	must(r.e.BackupsApply(ctx, false, nil))
	must(r.e.Goto(api.StepDone))
	must(0, r.e.store.Update(func(d *state.Data) { d.User = "" })) // a file from an older build
	_ = r.e.Quit(ctx)
	r.f.revoked = false
	st := must(r.open().SignInComplete(ctx, "good-state", "code"))
	if st.Current != api.StepCheck || st.Steps[api.StepCheck] != api.StatusDone {
		t.Fatalf("current %s, check %s", st.Current, st.Steps[api.StepCheck])
	}
	// the silent check does not store the user; the visible one does
	e2 := r.open()
	if e2.store.Get().User != "" {
		t.Fatal("the silent check stored the user")
	}
	must(e2.SignInComplete(ctx, "good-state", "code"))
	must(e2.Check(ctx))
	if r.open().store.Get().User == "" {
		t.Fatal("the check that passed did not store the user")
	}
}

func TestRestartAtAnotherAddressStaysOnCheck(t *testing.T) {
	r, e2 := finishedRig(t)
	ctx := context.Background()
	must(e2.Connect(ctx, "192.168.1.21"))
	r.f.base = e2.State().BaseURL // the fake Home Assistant now lives at the new address
	if e2.State().Steps[api.StepDone] == api.StatusDone {
		t.Fatal("the last page is still remembered for another address")
	}
	st := must(e2.SignInComplete(ctx, "good-state", "code"))
	if st.Current != api.StepCheck {
		t.Fatalf("current %s", st.Current)
	}
}

func TestRestartSilentCheckErrorsDoNotLandOnDone(t *testing.T) {
	for name, cause := range map[string]error{"expired": ha.ErrSessionExpired, "other": os.ErrDeadlineExceeded} {
		t.Run(name, func(t *testing.T) {
			r, e2 := finishedRig(t)
			r.f.fail = map[string]error{"Facts": cause}
			st := must(e2.SignInComplete(context.Background(), "good-state", "code"))
			if st.Current == api.StepDone || st.Steps[api.StepCheck] == api.StatusDone {
				t.Fatalf("current %s, check %s", st.Current, st.Steps[api.StepCheck])
			}
		})
	}
}

func TestLegacyStateFinishedIsMigratedWhereverItWasLastWritten(t *testing.T) {
	for _, at := range []api.StepID{api.StepDone, api.StepSignin, api.StepBackups} {
		r := newRig(t)
		ctx := context.Background()
		r.f.bcfg = backupConfig{Recurrence: "never"}
		r.toBackups()
		must(r.e.BackupsApply(ctx, false, nil))
		must(r.e.Goto(api.StepDone))
		must(0, r.e.store.Update(func(d *state.Data) {
			d.Steps[string(api.StepDone)] = string(api.StatusTodo)
			d.Current = string(at)
		}))
		_ = r.e.Quit(ctx)
		if st := r.open().State(); st.Steps[api.StepDone] != api.StatusDone {
			t.Errorf("last written at %s: done is %s", at, st.Steps[api.StepDone])
		}
	}
	// an unfinished one is not migrated
	r := newRig(t)
	r.toBackups()
	_ = r.e.Quit(context.Background())
	if st := r.open().State(); st.Steps[api.StepDone] == api.StatusDone {
		t.Error("an unfinished wizard was migrated")
	}
}

func TestUndoLandsOnCheckAfterRestart(t *testing.T) {
	r := newRig(t)
	ctx := context.Background()
	r.f.bcfg = backupConfig{Recurrence: "never"}
	r.toBackups()
	must(r.e.BackupsApply(ctx, false, nil))
	must(r.e.Goto(api.StepDone))
	must(r.e.Undo(ctx, nil))
	_ = r.e.Quit(ctx)
	r.f.revoked = false
	if st := must(r.open().SignInComplete(ctx, "good-state", "code")); st.Current == api.StepDone {
		t.Fatal("an undone set-up landed on the last page")
	}
}

func TestReportAndStateFileNeverHoldTheUserNameOrID(t *testing.T) {
	r, _ := finishedRig(t)
	fp := r.e.store.Get().User
	if fp == "" || strings.Contains(fp, "Anne") || strings.Contains(fp, "id-anne") {
		t.Fatalf("fingerprint %q", fp)
	}
	report := r.e.buildReport()
	for _, bad := range []string{fp, "id-anne", `"user"`} {
		if strings.Contains(report, bad) {
			t.Fatalf("the report holds %q", bad)
		}
	}
	b, err := os.ReadFile(filepath.Join(r.state, "state.json"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), fp) {
		t.Fatal("the state file does not hold the fingerprint")
	}
	for _, bad := range []string{"id-anne", "Anne"} {
		if strings.Contains(string(b), bad) {
			t.Fatalf("the state file holds %q", bad)
		}
	}
}

func TestRestartTwoUserIDsAreTwoUsers(t *testing.T) {
	// the same name, two ids: not the same person (fails if the id is not in the fingerprint)
	r, e2 := finishedRig(t)
	r.f.facts.UserID = "id-other"
	if st := must(e2.SignInComplete(context.Background(), "good-state", "code")); st.Current != api.StepCheck {
		t.Fatalf("another id, same name: current %s", st.Current)
	}
}

func TestUserFingerprint(t *testing.T) {
	a := userFingerprint(ha.Facts{UserID: "1", UserName: "x"})
	if a == "" || a == userFingerprint(ha.Facts{UserID: "2", UserName: "x"}) || a != userFingerprint(ha.Facts{UserID: "1", UserName: "y"}) {
		t.Fatal("the id must decide")
	}
	if userFingerprint(ha.Facts{UserName: "x"}) == userFingerprint(ha.Facts{UserName: "y"}) || userFingerprint(ha.Facts{UserName: "x"}) == a {
		t.Fatal("the name decides only without an id")
	}
	if userFingerprint(ha.Facts{}) != "" {
		t.Fatal("no id and no name must give no fingerprint")
	}
}

func TestRestartNoUserAtAllNeverLandsOnDone(t *testing.T) {
	r := newRig(t)
	ctx := context.Background()
	r.f.facts.UserID, r.f.facts.UserName = "", ""
	r.f.bcfg = backupConfig{Recurrence: "never"}
	r.toBackups()
	must(r.e.BackupsApply(ctx, false, nil))
	must(r.e.Goto(api.StepDone))
	_ = r.e.Quit(ctx)
	r.f.revoked = false
	if st := must(r.open().SignInComplete(ctx, "good-state", "code")); st.Current != api.StepCheck {
		t.Fatalf("no user known: current %s", st.Current)
	}
}

func TestLegacyStateWithoutJournalledSafetyBackupIsNotFinished(t *testing.T) {
	r := newRig(t)
	ctx := context.Background()
	r.f.bcfg = backupConfig{Recurrence: "never"}
	r.toBackups()
	must(r.e.BackupsApply(ctx, false, nil))
	must(r.e.Goto(api.StepDone))
	must(0, r.e.store.Update(func(d *state.Data) {
		d.Steps[string(api.StepDone)] = string(api.StatusTodo)
		var keep []state.Entry
		for _, j := range d.Journal {
			if j.Kind != kindSafetyBackup {
				keep = append(keep, j)
			}
		}
		d.Journal = keep
	}))
	_ = r.e.Quit(ctx)
	e2 := r.open()
	if e2.State().Steps[api.StepDone] == api.StatusDone || wizardFinished(e2.store.Get()) {
		t.Fatal("finished without a journalled safety backup")
	}
}

func TestExpiredSessionDuringSilentCheckAnnouncesOnce(t *testing.T) {
	r, e2 := finishedRig(t)
	r.f.fail = map[string]error{"Facts": ha.ErrSessionExpired}
	for len(r.events) > 0 {
		<-r.events
	}
	must(e2.SignInComplete(context.Background(), "good-state", "code"))
	n := 0
	for len(r.events) > 0 {
		if (<-r.events).name == "state" {
			n++
		}
	}
	if n != 1 {
		t.Fatalf("%d state announcements, want 1", n)
	}
}

// A state file that was edited by hand to say "current: done" and "check: done" gives nothing before
// the sign-in: nothing past sign-in can be opened, the last page is refused, and only a signed-in
// person who passes the check lands on it. (The engine's methods are what the server calls one to one.)
func TestHandEditedStateFileOpensNothingBeforeSignIn(t *testing.T) {
	r, _ := finishedRig(t)
	ctx := context.Background()
	path := filepath.Join(r.state, "state.json")
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var raw map[string]any
	if err := json.Unmarshal(b, &raw); err != nil {
		t.Fatal(err)
	}
	raw["current"] = "done"
	steps := raw["steps"].(map[string]any)
	steps["check"], steps["signin"], steps["done"] = "done", "done", "done"
	b, _ = json.Marshal(raw)
	if err := os.WriteFile(path, b, 0o600); err != nil {
		t.Fatal(err)
	}
	e := r.open()
	st := e.State()
	if st.SignedIn {
		t.Fatal("signed in without a sign-in")
	}
	if st.Current != api.StepSignin {
		t.Fatalf("a program that opens signed out must show Sign in, not %s", st.Current)
	}
	for _, s := range st.CanVisit {
		if i := slices.Index(api.StepOrder, s); i > slices.Index(api.StepOrder, api.StepSignin) {
			t.Errorf("can_visit holds %s before the sign-in", s)
		}
	}
	if _, err := e.Goto(api.StepDone); err == nil {
		t.Fatal("goto done was accepted before the sign-in")
	}
	if _, err := e.Check(ctx); err == nil {
		t.Fatal("the check ran without a session")
	}
	st = must(e.SignInComplete(ctx, "good-state", "code"))
	if st.Current != api.StepDone {
		t.Fatalf("signed in, check passed: current %s", st.Current)
	}
}
