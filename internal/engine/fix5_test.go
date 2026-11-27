package engine

// Fix round 5: Home Assistant OS (local agent hassio.local; job id is not
// the backup id; refused versus failed backups).

import (
	"context"
	"slices"
	"testing"

	"github.com/plainhome/ai-connector/internal/api"
	"github.com/plainhome/ai-connector/internal/haws"
)

var profiles = []struct {
	name  string
	fake  func() *fakeHA
	local string
}{
	{"container", newFakeHA, "backup.local"},
	{"haos", newFakeHAOS, "hassio.local"},
}

func rigFor(t *testing.T, fake func() *fakeHA) *rig {
	r := newRig(t)
	r.f = fake()
	return r
}

func TestBackupsUnderBothProfiles(t *testing.T) {
	for _, p := range profiles {
		t.Run(p.name, func(t *testing.T) {
			r := rigFor(t, p.fake)
			ctx := context.Background()
			r.toConnect() // includes the safety backup
			if st := r.e.BackupStatus(); st.State != api.BackupDone || st.Stage != stageDoneUnencrypt {
				t.Fatalf("safety backup %+v", st)
			}
			must(r.apply(fullRequest()))
			must(r.e.Goto(api.StepBackups))
			v := must(r.e.BackupsApply(ctx, true, []string{"onedrive.abc"}))
			if want := []string{p.local, "onedrive.abc"}; !slices.Equal(sorted(r.f.bcfg.AgentIDs), sorted(want)) {
				t.Fatalf("agents %v, want %v", r.f.bcfg.AgentIDs, want)
			}
			if !v.EmergencyKitNeeded || v.Existing {
				t.Fatalf("view %+v", v)
			}
			if j := backupsEntry(r); j.Undo["local_agent"] != p.local {
				t.Fatalf("local agent journalled %q", j.Undo["local_agent"])
			}
			for _, a := range v.Agents {
				if a.ID == p.local && a.Name != "local" {
					t.Errorf("local agent name %q", a.Name)
				}
			}
			n := countCalls(r.f, "UpdateBackupConfig")
			must(r.applyKit(ctx, true, nil)) // kit only
			if countCalls(r.f, "UpdateBackupConfig") != n || r.e.State().Steps[api.StepBackups] != api.StatusDone {
				t.Fatal("kit confirm resent or step not done")
			}
			must(r.e.Undo(ctx, []string{backupsEntry(r).ID}))
			if r.f.bcfg.Recurrence != "never" || len(r.f.bcfg.AgentIDs) != 0 {
				t.Fatalf("undo %+v", r.f.bcfg)
			}
			must(r.e.Goto(api.StepBackups))
			must(r.e.BackupsApply(ctx, true, nil)) // re-run with our key
			if !slices.Equal(r.f.bcfg.AgentIDs, []string{p.local}) || r.f.bcfg.Recurrence != "daily" {
				t.Fatalf("re-run %+v", r.f.bcfg)
			}
		})
	}
}

func TestNoLocalAgentIsSaidPlainly(t *testing.T) {
	r := newRig(t)
	r.f.agents = []backupAgent{{ID: "onedrive.abc", Name: "OneDrive"}}
	r.toSignedIn()
	ctx := context.Background()
	must(r.e.Check(ctx))
	must(r.e.BackupStart(ctx))
	if st := r.waitBackup(api.BackupFailed); st.Error != keyNoLocalAgent {
		t.Fatalf("error %q", st.Error)
	}
}

// C: refused at once and started-then-failed have different, true texts.
func TestRefusedBackupHasItsOwnText(t *testing.T) {
	for _, c := range []struct {
		err  error
		want string
	}{
		{&Error{Key: keyBackupRefused, Detail: "code home_assistant_error", Status: 502}, keyBackupRefused},
		{&haCallErr{call: "backup", err: &haws.Error{Code: "backup_failed"}}, keyBackupFailed},
	} {
		r := newRig(t)
		r.toSignedIn()
		ctx := context.Background()
		must(r.e.Check(ctx))
		r.f.backupErr = c.err
		must(r.e.BackupStart(ctx))
		if st := r.waitBackup(api.BackupFailed); st.Error != c.want {
			t.Errorf("error %q, want %q", st.Error, c.want)
		}
	}
}

func TestFindNewBackup(t *testing.T) {
	before := []string{"aaaa1111", "bbbb2222"}
	cases := []struct {
		name      string
		after     []backupRef
		job, nm   string
		automatic bool
		want      string
	}{
		{"container: job id is the backup id", []backupRef{{"aaaa1111", "x"}, {"cccc3333", "Automatic"}}, "cccc3333", "", true, "cccc3333"},
		{"haos automatic: job id differs, one new", []backupRef{{"aaaa1111", "x"}, {"bbbb2222", "y"}, {"53797470", "Automatic backup"}}, "336291bc0f99aa00336291bc0f99aa00", "", true, "53797470"},
		{"haos automatic: two new, no clue", []backupRef{{"c1", "A"}, {"c2", "B"}}, "deadbeefdeadbeefdeadbeefdeadbeef", "", true, ""},
		{"manual: our name among two new", []backupRef{{"c1", "other"}, {"c2", "plainhome-ai-connector safety backup"}}, "nomatch", "plainhome-ai-connector safety backup", false, "c2"},
		{"manual: an OLD backup with our name is not ours", []backupRef{{"aaaa1111", "plainhome-ai-connector safety backup"}}, "nomatch", "plainhome-ai-connector safety backup", false, ""},
		{"nothing new", []backupRef{{"aaaa1111", "x"}}, "nomatch", "", true, ""},
	}
	for _, c := range cases {
		b, ok := findNewBackup(before, c.after, c.job, c.nm, c.automatic)
		if got := map[bool]string{true: b.ID, false: ""}[ok]; got != c.want {
			t.Errorf("%s: got %q, want %q", c.name, got, c.want)
		}
	}
}
