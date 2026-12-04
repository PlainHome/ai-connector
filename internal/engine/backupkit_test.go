package engine

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/plainhome/ai-connector/internal/api"
	"github.com/plainhome/ai-connector/internal/state"
)

// kitText is a kit file as Home Assistant 2026.11.2 writes it (measured):
// the key stands on a line of its own after a translated label.
func kitText(key, label string) string {
	return "Home Assistant Backup Emergency Kit\n\nThis emergency kit contains your backup encryption key. You need this key to be able to restore your Home Assistant backups.\n\n" +
		"Date: November 23, 2026 at 6:47 AM\n\nInstance:\nHome\n\nURL:\nhttp://localhost:32997\n\n" + label + "\n" + key +
		"\n\nFor more information, visit https://www.home-assistant.io/more-info/backup-emergency-kit"
}

// toKit walks to the backups page with the key set (by the program, as it does).
func (r *rig) toKit() string {
	r.t.Helper()
	r.toBackups()
	v := must(r.e.BackupsApply(context.Background(), true, nil))
	if !v.EmergencyKitNeeded || r.f.password == "" {
		r.t.Fatalf("no key or no kit needed: %+v", v)
	}
	return r.f.password
}

func (r *rig) kitNeeded() bool {
	return must(r.e.BackupsView(context.Background())).EmergencyKitNeeded
}

func TestKitFileProof(t *testing.T) {
	r := newRig(t)
	key := r.toKit()
	ctx := context.Background()
	other := "ZZZZ-" + key[5:]
	cases := []struct {
		name, text string
		ok         bool
	}{
		{"right file", kitText(key, "Encryption key:"), true},
		{"translated label", kitText(key, "Krypteringsnøgle:"), true},
		{"windows line ends", strings.ReplaceAll(kitText(key, "Encryption key:"), "\n", "\r\n"), true},
		{"key on the label's line", "Encryption key: " + key + "\n", true},
		{"another key", kitText(other, "Encryption key:"), false},
		{"key inside a longer word", kitText("x"+key, "Encryption key:"), false},
		{"key followed by more", kitText(key+"9", "Encryption key:"), false},
		{"a part of the key", kitText(key[:20], "Encryption key:"), false},
		{"no key at all", "Home Assistant Backup Emergency Kit\n", false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			r.e.mu.Lock()
			r.e.kitTries = nil
			r.e.mu.Unlock()
			res, err := r.e.VerifyKit(ctx, api.KitVerifyRequest{File: c.text})
			if err != nil || res.OK != c.ok {
				t.Fatalf("got %+v %v, want ok=%v", res, err, c.ok)
			}
			if c.ok != !r.kitNeeded() {
				t.Fatalf("kit needed %v after ok=%v", r.kitNeeded(), c.ok)
			}
			if c.ok { // put the mark back for the next case
				_ = r.e.store.Update(func(d *state.Data) {
					for i := range d.Journal {
						if d.Journal[i].Kind == kindBackups {
							d.Journal[i].Undo["kit_saved"] = "false"
						}
					}
				})
			}
		})
	}
}

func TestKitLastFourProof(t *testing.T) {
	r := newRig(t)
	key := r.toKit()
	ctx := context.Background()
	last := key[len(key)-4:]
	type kitCase struct {
		in string
		ok bool
	}
	cases := []kitCase{{"0000", false}}
	if strings.ToLower(last) != last { // the lowercase form differs only when the last four hold a letter
		cases = append(cases, kitCase{strings.ToLower(last), false}) // exact, the key's own letters
	}
	cases = append(cases,
		kitCase{key[len(key)-5 : len(key)-1], false},
		kitCase{" " + last + " ", true}, // spaces around are not part of it
		kitCase{last, true})
	for _, c := range cases {
		r.e.mu.Lock()
		r.e.kitTries = nil
		r.e.mu.Unlock()
		res, err := r.e.VerifyKit(ctx, api.KitVerifyRequest{Last4: c.in})
		if err != nil || res.OK != c.ok {
			t.Fatalf("%q: got %+v %v, want %v", c.in, res, err, c.ok)
		}
		if c.ok != !r.kitNeeded() {
			t.Fatalf("%q: kit needed %v", c.in, r.kitNeeded())
		}
		if c.ok {
			break
		}
	}
	for _, bad := range []string{"123", "12345", ""} {
		_, err := r.e.VerifyKit(ctx, api.KitVerifyRequest{Last4: bad})
		if errKey(t, err) != keyBadInput {
			t.Fatalf("%q: %v", bad, err)
		}
	}
}

func TestKitProofNeedsExactlyOneInput(t *testing.T) {
	r := newRig(t)
	key := r.toKit()
	ctx := context.Background()
	for _, req := range []api.KitVerifyRequest{{}, {File: kitText(key, "x"), Last4: key[len(key)-4:]}} {
		if _, err := r.e.VerifyKit(ctx, req); errKey(t, err) != keyBadInput {
			t.Fatalf("%+v: %v", req, err)
		}
	}
	if _, err := r.e.VerifyKit(ctx, api.KitVerifyRequest{File: strings.Repeat("a ", KitMaxBytes)}); errKey(t, err) != keyBadInput {
		t.Fatalf("a file over the limit: %v", err)
	}
	if countCalls(r.f, "KeyMatches") != 0 {
		t.Fatal("a refused request reached Home Assistant")
	}
}

// The old route (a tick) cannot confirm: BackupsApply has no such input, and
// applying again and again never sets the mark.
func TestKitNeverConfirmedWithoutProof(t *testing.T) {
	r := newRig(t)
	r.toKit()
	ctx := context.Background()
	for i := 0; i < 3; i++ {
		v := must(r.e.BackupsApply(ctx, true, nil))
		if !v.EmergencyKitNeeded || r.e.State().Steps[api.StepBackups] == api.StatusDone {
			t.Fatalf("round %d: kit needed %v, step %s", i, v.EmergencyKitNeeded, r.e.State().Steps[api.StepBackups])
		}
	}
	// a wrong proof changes nothing either
	must(r.e.VerifyKit(ctx, api.KitVerifyRequest{Last4: "0000"}))
	if !r.kitNeeded() || r.e.State().Steps[api.StepBackups] == api.StatusDone {
		t.Fatal("a wrong proof moved the step")
	}
	// the right one lets the step finish
	r.e.mu.Lock()
	r.e.kitTries = nil
	r.e.mu.Unlock()
	must(r.e.VerifyKit(ctx, api.KitVerifyRequest{Last4: r.f.password[len(r.f.password)-4:]}))
	v := must(r.e.BackupsApply(ctx, true, nil))
	if v.EmergencyKitNeeded || r.e.State().Steps[api.StepBackups] != api.StatusDone {
		t.Fatalf("after the proof: kit needed %v, step %s", v.EmergencyKitNeeded, r.e.State().Steps[api.StepBackups])
	}
}

func TestKitFiveTriesAMinute(t *testing.T) {
	r := newRig(t)
	r.toKit()
	ctx := context.Background()
	for i := 0; i < 5; i++ {
		if res, err := r.e.VerifyKit(ctx, api.KitVerifyRequest{Last4: "0000"}); err != nil || res.OK {
			t.Fatalf("try %d: %+v %v", i, res, err)
		}
	}
	_, err := r.e.VerifyKit(ctx, api.KitVerifyRequest{Last4: r.f.password[len(r.f.password)-4:]})
	var ee *Error
	if errKey(t, err) != keyKitRate || !errors.As(err, &ee) || ee.Status != 429 || ee.Detail == "" {
		t.Fatalf("sixth try: %v", err)
	}
	if n := countCalls(r.f, "KeyMatches"); n != 5 {
		t.Fatalf("a refused try reached Home Assistant (%d reads)", n)
	}
	// a minute later it works again
	r.e.mu.Lock()
	for i := range r.e.kitTries {
		r.e.kitTries[i] = r.e.kitTries[i].Add(-61 * time.Second)
	}
	r.e.mu.Unlock()
	if res, err := r.e.VerifyKit(ctx, api.KitVerifyRequest{Last4: r.f.password[len(r.f.password)-4:]}); err != nil || !res.OK {
		t.Fatalf("after the wait: %+v %v", res, err)
	}
}

func TestKitWithoutAKey(t *testing.T) {
	r := newRig(t)
	r.toBackups()
	if _, err := r.e.VerifyKit(context.Background(), api.KitVerifyRequest{Last4: "1234"}); errKey(t, err) != keyKitNoKey {
		t.Fatalf("got %v", err)
	}
}

// The key is never in the journal, the state file, an event, a result or an error.
func TestKitKeyNeverLeaks(t *testing.T) {
	r := newRig(t)
	key := r.toKit()
	ctx := context.Background()
	var seen []string
	add := func(v any, err error) {
		seen = append(seen, jsonOf(t, v))
		if err != nil {
			seen = append(seen, err.Error(), jsonOf(t, err))
		}
	}
	add(r.e.VerifyKit(ctx, api.KitVerifyRequest{File: kitText("ZZZZ-"+key[5:], "Encryption key:")}))
	add(r.e.VerifyKit(ctx, api.KitVerifyRequest{File: kitText(key, "Encryption key:")}))
	r.e.mu.Lock()
	r.e.kitTries = nil
	r.e.mu.Unlock()
	add(r.e.VerifyKit(ctx, api.KitVerifyRequest{Last4: key[len(key)-4:]}))
	r.f.fail["KeyMatches"] = os.ErrDeadlineExceeded
	add(r.e.VerifyKit(ctx, api.KitVerifyRequest{Last4: "0000"}))
	delete(r.f.fail, "KeyMatches")
	add(r.e.BackupsView(ctx))
	add(r.e.BackupsApply(ctx, true, nil))
	add(r.e.Journal(), nil)
	add(r.e.State(), nil)
	for len(r.events) > 0 {
		seen = append(seen, jsonOf(t, (<-r.events).payload))
	}
	if b, err := os.ReadFile(filepath.Join(r.state, "state.json")); err == nil {
		seen = append(seen, string(b))
	} else {
		t.Fatal(err)
	}
	for _, s := range seen {
		if strings.Contains(s, key) || strings.Contains(s, key[5:]) {
			t.Fatalf("the key is in: %.120s", s)
		}
	}
}

func TestKitMatchersAreWholeWordAndConstantTime(t *testing.T) {
	key := "ABCD-EFGH-JKLM-NPQR-STUV-WXYZ-2345"
	if !keyInText("a\n" + key + "\nb")(key) {
		t.Fatal("whole word not found")
	}
	if keyInText("a\n" + key + "x\nb")(key) {
		t.Fatal("a longer word matched")
	}
	if keyEndsWith("2345")("123") {
		t.Fatal("a key shorter than four matched")
	}
}

// ---- an existing key (task C, kit warning round)

const userKey = "USER-KEY0-ABCD-EFGH"

// toExistingKey: Home Assistant already has automatic backups with the person's
// own key, which the program leaves alone.
func (r *rig) toExistingKey() {
	r.t.Helper()
	r.f.bcfg = backupConfig{Recurrence: "daily", AgentIDs: []string{"backup.local"}, AutomaticConfigured: true}
	r.f.password = userKey
	r.toConnect()
	must(r.apply(fullRequest()))
	must(r.e.Goto(api.StepBackups))
}

func TestExistingKeyKitGate(t *testing.T) {
	r := newRig(t)
	r.toExistingKey()
	ctx := context.Background()
	writes := r.f.writes
	v := must(r.e.BackupsApply(ctx, true, nil))
	if !v.Encrypted || !v.EmergencyKitNeeded || r.e.State().Steps[api.StepBackups] == api.StatusDone {
		t.Fatalf("without proof: %+v step %s", v, r.e.State().Steps[api.StepBackups])
	}
	// Continue again changes nothing
	must(r.e.BackupsApply(ctx, true, nil))
	if r.e.State().Steps[api.StepBackups] == api.StatusDone {
		t.Fatal("the step finished without proof")
	}
	if res := must(r.e.VerifyKit(ctx, api.KitVerifyRequest{Last4: "0000"})); res.OK {
		t.Fatal("wrong proof accepted")
	}
	if r.e.State().Steps[api.StepBackups] == api.StatusDone || !r.kitNeeded() {
		t.Fatal("a wrong proof unlocked the step")
	}
	must(r.e.VerifyKit(ctx, api.KitVerifyRequest{File: kitText(userKey, "Encryption key:")}))
	v = must(r.e.BackupsApply(ctx, true, nil))
	if v.EmergencyKitNeeded || !v.KitProven || r.e.State().Steps[api.StepBackups] != api.StatusDone {
		t.Fatalf("after proof: %+v", v)
	}
	if r.f.writes != writes {
		t.Fatal("Home Assistant was changed")
	}
	// the record: one kept entry, no key in it
	n := 0
	for _, j := range r.e.Journal().Entries {
		if j.Kind == kindKitProof {
			n++
			if j.Text != "change.kit_proof.proven" || strings.Contains(jsonOf(t, j), userKey) {
				t.Fatalf("entry %+v", j)
			}
		}
	}
	if n != 1 {
		t.Fatalf("%d kit_proof entries", n)
	}
	// a second proof adds no second entry
	r.e.mu.Lock()
	r.e.kitTries = nil
	r.e.mu.Unlock()
	must(r.e.VerifyKit(ctx, api.KitVerifyRequest{Last4: "EFGH"}))
	for _, j := range r.e.Journal().Entries {
		if j.Kind == kindKitProof {
			n--
		}
	}
	if n != 0 {
		t.Fatal("a second entry was written for the same proof")
	}
}

func TestExistingKeyWayOut(t *testing.T) {
	r := newRig(t)
	r.toExistingKey()
	ctx := context.Background()
	must(r.e.BackupsApply(ctx, true, nil))
	if _, err := r.e.KitWaive(ctx, api.KitWaiveRequest{}); errKey(t, err) != keyBadInput {
		t.Fatalf("without the deliberate flag: %v", err)
	}
	if r.e.State().Steps[api.StepBackups] == api.StatusDone {
		t.Fatal("done without the way out")
	}
	must(r.e.KitWaive(ctx, api.KitWaiveRequest{Understood: true}))
	must(r.e.KitWaive(ctx, api.KitWaiveRequest{Understood: true})) // once is enough
	v := must(r.e.BackupsApply(ctx, true, nil))
	if v.EmergencyKitNeeded || v.KitProven || !v.KitWaived || !v.Encrypted || r.e.State().Steps[api.StepBackups] != api.StatusDone {
		t.Fatalf("after the way out: %+v", v)
	}
	n := 0
	for _, j := range r.e.Journal().Entries {
		if j.Kind == kindKitProof {
			n++
			if j.Text != "change.kit_proof.waived" {
				t.Fatalf("entry %+v", j)
			}
		}
	}
	if n != 1 {
		t.Fatalf("%d entries", n)
	}
	// undo leaves the record alone
	res := must(r.e.Undo(ctx, nil))
	for _, x := range res.Results {
		if x.Error == keyUndoKitProof {
			t.Fatal("undo-everything reported the record")
		}
	}
}

func TestUnencryptedBackupsAskForNothing(t *testing.T) {
	// existing automatic backups without a key
	r := newRig(t)
	r.f.bcfg = backupConfig{Recurrence: "daily", AgentIDs: []string{"backup.local"}, AutomaticConfigured: true}
	r.toConnect()
	must(r.apply(fullRequest()))
	must(r.e.Goto(api.StepBackups))
	v := must(r.e.BackupsApply(context.Background(), true, nil))
	if v.Encrypted || v.EmergencyKitNeeded || r.e.State().Steps[api.StepBackups] != api.StatusDone {
		t.Fatalf("no key: %+v", v)
	}
	// a key but automatic backups off: nothing is encrypted that anyone relies on
	r2 := newRig(t)
	r2.f.bcfg = backupConfig{Recurrence: "never", AgentIDs: []string{"backup.local"}, AutomaticConfigured: true}
	r2.f.password = userKey
	r2.toConnect()
	must(r2.apply(fullRequest()))
	must(r2.e.Goto(api.StepBackups))
	v = must(r2.e.BackupsApply(context.Background(), false, []string{"backup.local"}))
	if v.Encrypted || v.EmergencyKitNeeded {
		t.Fatalf("automatic off: %+v", v)
	}
}

func TestKitMarkIsPerHomeAssistant(t *testing.T) {
	a, b := "http://a.test:8123", "http://b.test:8123"
	mk := func(base, st string) state.Entry {
		return state.Entry{Kind: kindKitProof, Time: "2026-11-23T10:00:00Z", Undo: map[string]string{"base_url": base, "state": st}}
	}
	d := state.Data{Journal: []state.Entry{mk(a, "proven")}}
	cfg := backupConfig{Recurrence: "daily", HasPassword: true}
	if p, at := kitProven(d, a); !p || at == "" {
		t.Fatal("not proven for the instance it was proven on")
	}
	if p, _ := kitProven(d, b); p || !kitOutstanding(d, cfg, b) || kitOutstanding(d, cfg, a) {
		t.Fatal("the mark leaked to another Home Assistant")
	}
	d = state.Data{Journal: []state.Entry{mk(a, "waived")}}
	if !kitWaived(d, a) || kitWaived(d, b) || kitOutstanding(d, cfg, a) || !kitOutstanding(d, cfg, b) {
		t.Fatal("the way out is not per Home Assistant")
	}
}

// The proof can be given on the safety backup step, once the backup exists, and
// the backup status then says so.
func TestKitProofOnTheSafetyBackupStep(t *testing.T) {
	r := newRig(t)
	r.f.password = userKey
	r.f.bcfg = backupConfig{Recurrence: "daily", AgentIDs: []string{"backup.local"}, AutomaticConfigured: true}
	ctx := context.Background()
	r.toSignedIn()
	must(r.e.Check(ctx))
	must(r.e.Goto(api.StepBackup))
	if _, err := r.e.VerifyKit(ctx, api.KitVerifyRequest{Last4: "EFGH"}); err == nil {
		t.Fatal("proof accepted before any backup exists")
	}
	must(r.e.BackupStart(ctx))
	st := r.waitBackup(api.BackupDone)
	if !st.Encrypted || st.KitProven {
		t.Fatalf("status %+v", st)
	}
	if res := must(r.e.VerifyKit(ctx, api.KitVerifyRequest{Last4: "EFGH"})); !res.OK {
		t.Fatal("right proof refused")
	}
	if st := r.e.BackupStatus(); !st.KitProven {
		t.Fatalf("status after proof %+v", st)
	}
	// later steps do not ask again
	must(r.e.Goto(api.StepAssistants))
	must(r.e.Goto(api.StepAccess))
	must(r.e.Goto(api.StepConnect))
	must(r.apply(fullRequest()))
	must(r.e.Goto(api.StepBackups))
	if v := must(r.e.BackupsApply(ctx, true, nil)); v.EmergencyKitNeeded || r.e.State().Steps[api.StepBackups] != api.StatusDone {
		t.Fatalf("asked again: %+v", v)
	}
}
