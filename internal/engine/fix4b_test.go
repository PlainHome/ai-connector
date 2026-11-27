package engine

// Fix round 4, part 2: the one backups rule, checked against Home
// Assistant's current settings (ported TestZZW_* reproductions).

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/plainhome/ai-connector/internal/api"
	"github.com/plainhome/ai-connector/internal/state"
)

func countCalls(f *fakeHA, name string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	n := 0
	for _, c := range f.calls {
		if c == name {
			n++
		}
	}
	return n
}

func backupsEntry(r *rig) state.Entry {
	d := r.e.store.Get()
	for i := len(d.Journal) - 1; i >= 0; i-- {
		if d.Journal[i].Kind == kindBackups {
			return d.Journal[i]
		}
	}
	return state.Entry{}
}

// a.
func TestRuleFailedThenUserConfiguresThenNext(t *testing.T) {
	r := newRig(t)
	r.toBackups()
	ctx := context.Background()
	r.f.fail["UpdateBackupConfig"] = errors.New("boom") // configure and its take-back both fail
	_, _ = r.e.BackupsApply(ctx, true, nil)
	delete(r.f.fail, "UpdateBackupConfig")
	r.f.bcfg = backupConfig{Recurrence: "custom_days", Days: []string{"sun"}, AgentIDs: []string{"onedrive.abc"}, AutomaticConfigured: true}
	v := must(r.e.BackupsView(ctx))
	if !v.Existing {
		t.Fatal("the user's settings not reported as existing")
	}
	n := countCalls(r.f, "UpdateBackupConfig")
	v = must(r.e.BackupsApply(ctx, true, []string{"onedrive.abc"}))
	if countCalls(r.f, "UpdateBackupConfig") != n || r.f.bcfg.Recurrence != "custom_days" {
		t.Fatal("settings sent over the user's own configuration")
	}
	if v.EmergencyKitNeeded || r.e.State().Steps[api.StepBackups] != api.StatusDone {
		t.Fatalf("kit %v step %s", v.EmergencyKitNeeded, r.e.State().Steps[api.StepBackups])
	}
	if j := backupsEntry(r); !j.Undone || j.Params["undo_note"] != noteAttemptClosed {
		t.Fatalf("open entry not closed truthfully: undone=%v note=%q", j.Undone, j.Params["undo_note"])
	}
}

// b.
func TestRuleAppliedMarkLost(t *testing.T) {
	r := newRig(t)
	r.toBackups()
	ctx := context.Background()
	must(r.e.BackupsApply(ctx, true, nil))
	id := backupsEntry(r).ID
	lose := func() {
		_ = r.e.store.Update(func(d *state.Data) {
			for i := range d.Journal {
				if d.Journal[i].ID == id {
					delete(d.Journal[i].Undo, "applied")
					d.Journal[i].Text = "change.backups.started"
				}
			}
		})
	}
	// equal to what we sent: treated as applied, text fixed, nothing resent
	lose()
	n := countCalls(r.f, "UpdateBackupConfig")
	must(r.e.BackupsApply(ctx, true, nil))
	if countCalls(r.f, "UpdateBackupConfig") != n {
		t.Fatal("resent although Home Assistant shows our settings")
	}
	if j := backupsEntry(r); j.Undo["applied"] != "true" || !strings.HasPrefix(j.Text, "change.backups.done") {
		t.Fatalf("mark not restored: %+v", j)
	}
	// different: the user's; nothing sent
	lose()
	r.f.bcfg.Recurrence, r.f.bcfg.Days = "custom_days", []string{"mon"}
	must(r.applyKit(ctx, true, nil))
	if countCalls(r.f, "UpdateBackupConfig") != n || r.f.bcfg.Recurrence != "custom_days" {
		t.Fatal("the user's change was overwritten")
	}
}

// c.
func TestRuleUserTurnsOffThenKit(t *testing.T) {
	r := newRig(t)
	r.toBackups()
	ctx := context.Background()
	must(r.e.BackupsApply(ctx, true, nil))
	if must(r.e.BackupsView(ctx)).Existing {
		t.Fatal("ours as applied reported as existing")
	}
	r.f.bcfg.Recurrence = "never"
	if !must(r.e.BackupsView(ctx)).Existing {
		t.Fatal("ours changed by the user is not reported as existing")
	}
	n := countCalls(r.f, "UpdateBackupConfig")
	must(r.e.BackupsApply(ctx, true, nil))
	must(r.applyKit(ctx, true, nil))
	if countCalls(r.f, "UpdateBackupConfig") != n || r.f.bcfg.Recurrence != "never" {
		t.Fatal("the user's off switch was overridden")
	}
	if r.e.State().Steps[api.StepBackups] != api.StatusDone {
		t.Fatal("step not done")
	}
}

// d.
func TestRuleUndoThenSkipWithoutKit(t *testing.T) {
	r := newRig(t)
	r.toBackups()
	ctx := context.Background()
	must(r.e.BackupsApply(ctx, true, nil))
	must(r.e.Undo(ctx, []string{backupsEntry(r).ID}))
	if j := backupsEntry(r); j.Params["undo_note"] != noteBackupsKeyKept {
		t.Fatalf("undo note %q does not say where the key is", j.Params["undo_note"])
	}
	v := must(r.e.BackupsView(ctx))
	if v.EmergencyKitNeeded || v.Existing {
		t.Fatalf("after undo: %+v", v)
	}
	must(r.e.Goto(api.StepBackups))
	must(r.e.BackupsApply(ctx, false, nil))
	if r.e.State().Steps[api.StepBackups] != api.StatusSkipped {
		t.Fatal("not skippable after undo")
	}
	must(r.e.Goto(api.StepDone))
	// turning on again with our own key: kit needed again (never confirmed)
	must(r.e.Goto(api.StepBackups))
	v = must(r.e.BackupsApply(ctx, true, nil))
	if !v.EmergencyKitNeeded {
		t.Fatal("kit not needed again for an unconfirmed key")
	}
}

func TestRuleReuseConfirmedKeyNoKit(t *testing.T) {
	r := newRig(t)
	r.toBackups()
	ctx := context.Background()
	must(r.applyKit(ctx, true, nil))
	key := r.f.password
	must(r.e.Undo(ctx, []string{backupsEntry(r).ID}))
	must(r.e.Goto(api.StepBackups))
	r.f.fail["UpdateBackupConfig"] = errors.New("boom")
	_, _ = r.e.BackupsApply(ctx, true, nil) // reuse fails, compensation fails too
	delete(r.f.fail, "UpdateBackupConfig")
	_, _ = r.e.BackupsApply(ctx, true, nil) // the take-back worked or not: key must stay
	if r.f.password != key {
		t.Fatal("our earlier key was removed or replaced")
	}
	if v := must(r.e.BackupsView(ctx)); v.EmergencyKitNeeded {
		t.Fatal("kit asked again for a key already confirmed")
	}
}

// f.
func TestRuleExistingKeyTextMentionsRetention(t *testing.T) {
	r := newRig(t)
	r.toBackups()
	ctx := context.Background()
	must(r.applyKit(ctx, true, nil))
	must(r.e.Undo(ctx, []string{backupsEntry(r).ID}))
	must(r.e.Goto(api.StepBackups))
	must(r.e.BackupsApply(ctx, true, nil))
	j := backupsEntry(r)
	if !strings.HasPrefix(j.Text, "change.backups.done_existing_key.") || j.Params["copies"] != "3" {
		t.Fatalf("text %q params %v", j.Text, j.Params)
	}
}

// e.
func TestTokenLiveNoteRevertsWhenTokenLaterCancelled(t *testing.T) {
	r := newRig(t)
	r.toConnect()
	ctx := context.Background()
	must(r.apply(api.ConnectRequest{Assistants: []api.AssistantID{api.AssistantClaudeCode}}))
	r.f.fail["DeleteToken"] = errors.New("boom")
	must(r.e.Undo(ctx, nil))
	delete(r.f.fail, "DeleteToken")
	must(r.e.Undo(ctx, nil))
	if j := journalOf(r, kindConfigFile)[0]; j.Params["undo_note"] != noteCopiesRemoved {
		t.Fatalf("note %q after the token was cancelled", j.Params["undo_note"])
	}
}
