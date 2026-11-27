package engine

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/plainhome/ai-connector/catalog"
	"github.com/plainhome/ai-connector/internal/api"
	"github.com/plainhome/ai-connector/internal/assistants"
	"github.com/plainhome/ai-connector/internal/full"
	"github.com/plainhome/ai-connector/internal/state"
)

// withNote gives the engine the real note texts (the rig has house rules but no note).
func withNote(t *testing.T, fr *fullRig) {
	t.Helper()
	cat, err := catalog.Load()
	if err != nil {
		t.Fatal(err)
	}
	fr.e.opts.GlobalNote = cat.GlobalNote
	fr.e.opts.GlobalNoteTemplates = cat.GlobalNoteTemplates
}

func rowsOfKind(cs []api.Change, k api.ChangeKind) []api.Change {
	var out []api.Change
	for _, c := range cs {
		if c.Kind == k {
			out = append(out, c)
		}
	}
	return out
}

func okAll(t *testing.T, res api.ConnectResult) {
	t.Helper()
	for _, c := range res.Changes {
		if !c.OK {
			t.Fatalf("%s %s failed: %s", c.Kind, c.Target, c.Error)
		}
	}
}

func TestFolderHelpersWrittenOnceAndKept(t *testing.T) {
	fr := newFullRig(t)
	res := must(fr.apply(fullReq()))
	okAll(t, res)
	ws := filepath.Join(fr.workdir(), "ws.py")
	if b, err := os.ReadFile(ws); err != nil || string(b) != full.WSScript {
		t.Fatalf("ws.py: %v %q", err, b)
	}
	if _, err := os.Lstat(filepath.Join(fr.workdir(), "ha_ssh.ps1")); err == nil {
		t.Fatal("ha_ssh.ps1 written on a system that is not Windows")
	}
	wj := activeOf(fr.rig, kindWorkdir)
	if len(wj) != 1 || wj[0].Undo[helperFPPrefix+"ws.py"] != full.FolderFileFingerprint(full.WSScript) {
		t.Fatalf("workdir entry %+v", wj)
	}
	// nothing more to do now: no helper row
	for _, c := range rowsOfKind(must(fr.e.ConnectPlan(context.Background(), fullReq())).Changes, api.ChangeWorkdir) {
		if c.Target == "helpers" {
			t.Fatalf("a helper row for files that are in place: %+v", c)
		}
	}
	// Undo leaves the folder and the helpers as they are
	must(fr.e.Undo(context.Background(), nil))
	if _, err := os.Stat(ws); err != nil {
		t.Fatal("undo removed ws.py")
	}
}

func TestFolderHelperChangedFileIsNeverOverwritten(t *testing.T) {
	fr := newFullRig(t)
	okAll(t, must(fr.apply(fullReq())))
	ws := filepath.Join(fr.workdir(), "ws.py")
	os.WriteFile(ws, []byte("# the person's own version\n"), 0o644)
	// the text of the script differs from what is recorded only through the file: force a row by forgetting the file's state
	p := must(fr.e.ConnectPlan(context.Background(), fullReq()))
	var row *api.Change
	for i, c := range p.Changes {
		if c.Target == "helpers" {
			row = &p.Changes[i]
		}
	}
	if row == nil || row.Text != "change.helpers.side.plan" || row.Params["side"] != "ws.new.py" {
		t.Fatalf("plan row %+v", row)
	}
	req := fullReq()
	req.PlanID = p.PlanID
	res := must(fr.e.ConnectApply(context.Background(), req))
	okAll(t, res)
	if b, _ := os.ReadFile(ws); string(b) != "# the person's own version\n" {
		t.Fatalf("the person's file was changed: %q", b)
	}
	if b, _ := os.ReadFile(filepath.Join(fr.workdir(), "ws.new.py")); string(b) != full.WSScript {
		t.Fatalf("side file %q", b)
	}
	last := res.Changes[len(res.Changes)-1]
	if last.Text != "change.helpers.side.done" || last.Params["side"] != "ws.new.py" {
		t.Fatalf("done %+v", last)
	}
}

func TestFolderHelperWithoutRecordedFingerprintIsRecordedWhenEqual(t *testing.T) {
	fr := newFullRig(t)
	okAll(t, must(fr.apply(fullReq())))
	// an earlier build kept no fingerprint
	_ = fr.e.store.Update(func(d *state.Data) {
		for i := range d.Journal {
			delete(d.Journal[i].Undo, helperFPPrefix+"ws.py")
		}
	})
	okAll(t, must(fr.apply(fullReq())))
	wj := activeOf(fr.rig, kindWorkdir)
	if wj[0].Undo[helperFPPrefix+"ws.py"] == "" {
		t.Fatal("fingerprint not recorded again")
	}
}

func TestWindowsPlanWritesThePowerShellHelperAndItsSettings(t *testing.T) {
	for _, withSSH := range []bool{true, false} {
		fr := newFullRig(t)
		env := windowsEnv("git")
		env.Home = `C:\Users\O'Brien and Sons`
		fr.e.SetEnv(env)
		fr.e.kit.fileExists = func(p string) bool {
			return withSSH && strings.HasSuffix(p, `System32\OpenSSH\ssh.exe`)
		}
		p, err := fr.e.buildPlan(context.Background(), fr.f, fullReq())
		if err != nil {
			t.Fatal(err)
		}
		var row api.Change
		for _, pc := range p.changes {
			if pc.change.Target == "helpers" {
				row = pc.change
			}
		}
		names := []string{}
		for _, h := range p.full.helpers {
			names = append(names, h.name)
		}
		if withSSH {
			if row.Text != "change.helpers.windows.plan" || strings.Join(names, ",") != "ha_ssh.ps1,ws.py" ||
				row.Params["ssh_config_file"] != `C:\Users\O'Brien and Sons\.ssh\ha_ssh_config` {
				t.Fatalf("with ssh: %q %v %v", row.Text, names, row.Params)
			}
			ps := p.full.helpers[0].text
			for _, want := range []string{`$haConfig = 'C:\Users\O''Brien and Sons\.ssh\ha_ssh_config'`, `$haProfile = 'C:\Users\O''Brien and Sons\.profile'`} {
				if !strings.Contains(ps, want) {
					t.Errorf("ha_ssh.ps1 lacks %q:\n%s", want, ps)
				}
			}
			if p.full.psName != "ha_ssh.ps1" || p.full.wsName != "ws.py" {
				t.Errorf("names %q %q", p.full.psName, p.full.wsName)
			}
		} else {
			if row.Text != "change.helpers.windows_nossh.plan" || strings.Join(names, ",") != "ws.py" || p.full.psName != "" || p.full.sshConfigPath != "" {
				t.Fatalf("without ssh: %q %v", row.Text, names)
			}
		}
	}
}

// A helper that cannot be made skips only the helper: the plan still stands, with ws.py.
func TestWindowsHelperThatCannotBeMadeSkipsOnlyTheHelper(t *testing.T) {
	fr := newFullRig(t)
	env := windowsEnv("git")
	env.Home = `\\server\share\Anne` // not on a drive letter
	fr.e.SetEnv(env)
	fr.e.kit.fileExists = func(string) bool { return true }
	p, err := fr.e.buildPlan(context.Background(), fr.f, fullReq())
	if err != nil {
		t.Fatalf("the whole plan was refused: %v", err)
	}
	var row api.Change
	for _, pc := range p.changes {
		if pc.change.Target == "helpers" {
			row = pc.change
		}
	}
	if row.Text != "change.helpers.windows_notmade.plan" || len(p.full.helpers) != 1 || p.full.helpers[0].name != "ws.py" || p.full.psName != "" {
		t.Fatalf("row %q helpers %+v", row.Text, p.full.helpers)
	}
}

// Full helper on Windows does not need Git for Windows: the plan goes on, only the history is skipped.
func TestWindowsWithoutGitStillPlansEverything(t *testing.T) {
	fr := newFullRig(t)
	fr.e.SetEnv(windowsEnv(""))
	fr.e.kit.fileExists = func(string) bool { return true }
	p, err := fr.e.buildPlan(context.Background(), fr.f, fullReq())
	if err != nil {
		t.Fatal(err)
	}
	var texts []string
	for _, pc := range p.changes {
		texts = append(texts, pc.change.Text)
	}
	joined := strings.Join(texts, " ")
	for _, want := range []string{"change.workdir.no_git.plan", "change.helpers.windows.plan", "nogit.plan"} {
		if !strings.Contains(joined, want) {
			t.Errorf("no row %q in %v", want, texts)
		}
	}
}

func TestInstructionRowsCreateAddUpdateAndUndoExactly(t *testing.T) {
	fr := newFullRig(t)
	withNote(t, fr)
	claude := filepath.Join(fr.home, ".claude", "CLAUDE.md")
	codex := filepath.Join(fr.home, ".codex", "AGENTS.md")
	gemini := filepath.Join(fr.home, ".gemini", "GEMINI.md")
	os.MkdirAll(filepath.Dir(claude), 0o755)
	const mine = "# my own notes\nbe brief\n"
	os.WriteFile(claude, []byte(mine), 0o644)
	p := must(fr.e.ConnectPlan(context.Background(), fullReq()))
	texts := map[string]string{}
	for _, c := range rowsOfKind(p.Changes, api.ChangeInstructions) {
		texts[c.Target] = c.Text
		if c.Params["assistant"] == "" || c.Params["assistant"] == "Claude Code" || c.Params["assistant"] == "Codex" {
			t.Errorf("assistant name %q", c.Params["assistant"])
		}
	}
	if texts[claude] != "change.instructions.add.plan" || texts[codex] != "change.instructions.create.plan" || texts[gemini] != "change.instructions.create.plan" {
		t.Fatalf("plan %v", texts)
	}
	req := fullReq()
	req.PlanID = p.PlanID
	okAll(t, must(fr.e.ConnectApply(context.Background(), req)))
	b, _ := os.ReadFile(claude)
	if !strings.HasPrefix(string(b), mine) || !strings.Contains(string(b), fr.workdir()) || !strings.Contains(string(b), "AGENTS.md") {
		t.Fatalf("claude file:\n%s", b)
	}
	es := activeOf(fr.rig, kindInstructions)
	if len(es) != 3 {
		t.Fatalf("%d entries", len(es))
	}
	for _, e := range es {
		if e.Params["backup_file"] != "" {
			if bk, _ := os.ReadFile(e.Params["backup_file"]); string(bk) != mine {
				t.Errorf("the dated copy differs: %q", bk)
			}
		}
	}
	// the same plan again: nothing to say
	if rows := rowsOfKind(must(fr.e.ConnectPlan(context.Background(), fullReq())).Changes, api.ChangeInstructions); len(rows) != 0 {
		t.Fatalf("rows again: %+v", rows)
	}
	// Undo takes out exactly the lines, and the files it made
	must(fr.e.Undo(context.Background(), nil))
	if b, _ := os.ReadFile(claude); string(b) != mine {
		t.Fatalf("claude file after undo: %q", b)
	}
	for _, p := range []string{codex, gemini} {
		if _, err := os.Lstat(p); err == nil {
			t.Errorf("%s still there after undo", p)
		}
	}
}

func TestInstructionRowLeavesALinkAndAnEditedBlockAlone(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("links need rights on Windows")
	}
	fr := newFullRig(t)
	withNote(t, fr)
	target := filepath.Join(fr.home, "elsewhere.md")
	os.WriteFile(target, []byte("precious\n"), 0o644)
	gemini := filepath.Join(fr.home, ".gemini", "GEMINI.md")
	os.MkdirAll(filepath.Dir(gemini), 0o755)
	if err := os.Symlink(target, gemini); err != nil {
		t.Skip(err)
	}
	okAll(t, must(fr.apply(fullReq())))
	if b, _ := os.ReadFile(target); string(b) != "precious\n" {
		t.Fatalf("the link target was written: %q", b)
	}
	for _, e := range activeOf(fr.rig, kindInstructions) {
		if e.Target == gemini {
			t.Fatal("a link was journalled")
		}
	}
	// an edited block is not touched, by the plan or by undo
	claude := filepath.Join(fr.home, ".claude", "CLAUDE.md")
	b, _ := os.ReadFile(claude)
	edited := strings.Replace(string(b), "Read AGENTS.md", "Do not read AGENTS.md", 1)
	os.WriteFile(claude, []byte(edited), 0o644)
	var skip bool
	for _, c := range rowsOfKind(must(fr.e.ConnectPlan(context.Background(), fullReq())).Changes, api.ChangeInstructions) {
		if c.Target == claude && c.Text == "change.instructions.skip.plan" {
			skip = true
		}
	}
	if !skip {
		t.Fatal("no row that leaves the edited file alone")
	}
	res := must(fr.e.Undo(context.Background(), nil))
	left := false
	for _, r := range res.Results {
		if r.Error == keyUndoSkipped {
			left = true
		}
	}
	if !left {
		t.Fatalf("undo results %+v", res.Results)
	}
	if b, _ := os.ReadFile(claude); string(b) != edited {
		t.Fatal("the edited file was changed by undo")
	}
}

func TestAssistantTriedAndFolderOpen(t *testing.T) {
	fr := newFullRig(t)
	if _, err := fr.e.AssistantTried(api.AssistantCodex); keyOf(err) != keyTriedNotConnected {
		t.Fatalf("not connected yet: %v", err)
	}
	var opened []string
	fr.e.openFolder = func(env assistants.Env, dir string) error { opened = append(opened, dir); return nil }
	if _, err := fr.e.FolderOpen(); keyOf(err) != keyFolderMissing {
		t.Fatalf("no folder yet: %v", err)
	}
	okAll(t, must(fr.apply(fullReq())))
	for i := 0; i < 2; i++ {
		if _, err := fr.e.AssistantTried(api.AssistantCodex); err != nil {
			t.Fatal(err)
		}
	}
	if n := len(activeOf(fr.rig, kindTried)); n != 1 {
		t.Fatalf("%d tried entries", n)
	}
	if _, err := fr.e.AssistantTried("nonsense"); err == nil {
		t.Fatal("an unknown assistant was accepted")
	}
	// it is a note of what the person did: undo everything leaves it, and says so when asked
	res := must(fr.e.Undo(context.Background(), nil))
	for _, r := range res.Results {
		for _, e := range entriesOf(fr.rig, kindTried) {
			if r.ID == e.ID {
				t.Error("the tried note was undone")
			}
		}
	}
	if v, err := fr.e.FolderOpen(); err != nil || !v.OK || len(opened) != 1 || opened[0] != fr.workdir() {
		t.Fatalf("open: %v %v %v", v, err, opened)
	}
	// nothing from the caller picks the folder: a missing folder is refused
	os.RemoveAll(fr.workdir())
	if _, err := fr.e.FolderOpen(); keyOf(err) != keyFolderMissing {
		t.Fatalf("folder gone: %v", err)
	}
}

func TestJournalShowsThePersonsNamesForOldEntries(t *testing.T) {
	fr := newFullRig(t)
	_ = fr.e.store.Update(func(d *state.Data) {
		d.Journal = append(d.Journal, state.Entry{ID: "old1", Kind: kindConfigFile, Target: "/x", Text: "change.config_file.done",
			Params: map[string]string{"assistant": "Claude Code", "assistant_id": "claude_code", "file": "/x"}, Undo: map[string]string{}})
	})
	for _, e := range fr.e.Journal().Entries {
		if e.ID == "old1" && e.Params["assistant"] != "Claude" {
			t.Fatalf("name %q", e.Params["assistant"])
		}
	}
}

// The house rules and the note are told the names of the files the program really wrote.
func TestRulesAreToldTheRealHelperNames(t *testing.T) {
	fr := newFullRig(t)
	var got []map[string]string
	fr.e.opts.Rules = func(lang string, p map[string]string) string {
		got = append(got, p)
		return "# rules " + p["helper"] + " " + p["ws"] + "\n"
	}
	okAll(t, must(fr.apply(fullReq())))
	last := got[len(got)-1]
	if last["ws"] != "ws.py" || last["helper"] != "" {
		t.Fatalf("a new folder on Linux: %v", last)
	}
	// a person's own ws.py in the way: the program's goes to ws.new.py, and the rules name that one
	os.WriteFile(filepath.Join(fr.workdir(), "ws.py"), []byte("# mine\n"), 0o644)
	must(fr.e.ConnectPlan(context.Background(), fullReq()))
	last = got[len(got)-1]
	if last["ws"] != "ws.new.py" {
		t.Fatalf("person's ws.py in the way: %v", last)
	}
}

func TestGlobalNoteNamesTheRulesFileThatWasWritten(t *testing.T) {
	fr := newFullRig(t)
	var notes []map[string]string
	fr.e.opts.GlobalNote = func(lang string, p map[string]string) string {
		notes = append(notes, p)
		return "Folder " + p["folder"] + "\nRead " + p["rules"] + " there."
	}
	fr.e.opts.GlobalNoteTemplates = func() []string { return []string{"Folder {folder}\nRead {rules} there."} }
	okAll(t, must(fr.apply(fullReq())))
	if n := notes[len(notes)-1]; n["rules"] != "AGENTS.md" {
		t.Fatalf("%v", n)
	}
	// an AGENTS.md the program has no record of (changed 2026-11-26: the record is
	// removed, because a file the program wrote and the person then edited is now
	// kept AND named, see full_rules_kept_test.go): the new rules go to
	// AGENTS.new.md, and the note says so
	_ = fr.e.store.Update(func(d *state.Data) {
		for i := range d.Journal {
			delete(d.Journal[i].Undo, "rules_fp")
		}
	})
	os.WriteFile(filepath.Join(fr.workdir(), "AGENTS.md"), []byte("# my own\n"), 0o644)
	must(fr.e.ConnectPlan(context.Background(), fullReq()))
	if n := notes[len(notes)-1]; n["rules"] != "AGENTS.new.md" {
		t.Fatalf("%v", n)
	}
}

// The settings file of the Windows helper: written next to the key, named in the key's
// entry, removed by Undo with the key, and a file that is not the program's stays.
func TestSSHConfigIsWrittenNamedInTheKeyEntryAndUndone(t *testing.T) {
	fr := newFullRig(t)
	okAll(t, must(fr.apply(fullReq())))
	keys := activeOf(fr.rig, kindSSHKey)
	if len(keys) != 1 {
		t.Fatalf("%d key entries", len(keys))
	}
	cfg := filepath.Join(fr.sshDir(), "ha_ssh_config")
	st := &fullSetup{keyName: "ha", keyPath: keys[0].Undo["private_path"], sshConfigPath: cfg, host: "192.168.1.20", user: "root", port: 22, workdir: fr.workdir()}
	r := &applyRun{full: &fullRun{setup: st, user: "root", port: 22}}
	if err := fr.e.writeSSHConfig(r); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(cfg)
	if err != nil || !strings.Contains(string(b), "Host plainhome-ai-connector-helper") || !strings.Contains(string(b), "Ciphers aes256-gcm@openssh.com") {
		t.Fatalf("%v\n%s", err, b)
	}
	if fi, _ := os.Stat(cfg); fi.Mode().Perm() != 0o600 {
		t.Errorf("mode %v", fi.Mode())
	}
	if k := activeOf(fr.rig, kindSSHKey)[0]; k.Undo["ssh_config_path"] != cfg {
		t.Fatalf("not named in the key entry: %+v", k.Undo)
	}
	must(fr.e.Undo(context.Background(), nil))
	if _, err := os.Lstat(cfg); err == nil {
		t.Error("the settings file is still there after undo")
	}
	// a file that is not the program's is never replaced
	// (the undo took the empty .ssh folder the program had made with the key)
	os.MkdirAll(filepath.Dir(cfg), 0o700)
	os.WriteFile(cfg, []byte("Host *\n  ProxyCommand x\n"), 0o600)
	err = fr.e.writeSSHConfig(r)
	var ee *Error
	if !errors.As(err, &ee) || ee.Key != keySSHConfigInTheWay {
		t.Fatalf("%v", err)
	}
	if b, _ := os.ReadFile(cfg); string(b) != "Host *\n  ProxyCommand x\n" {
		t.Error("the person's file was changed")
	}
}

func TestInstructionRowForAFolderAtTheFilesPathSaysItIsAFolder(t *testing.T) {
	fr := newFullRig(t)
	withNote(t, fr)
	claude := filepath.Join(fr.home, ".claude", "CLAUDE.md")
	if err := os.MkdirAll(claude, 0o755); err != nil { // a folder where the file should be
		t.Fatal(err)
	}
	p := must(fr.e.ConnectPlan(context.Background(), fullReq()))
	got := ""
	for _, c := range rowsOfKind(p.Changes, api.ChangeInstructions) {
		if c.Params["assistant_id"] == "claude_code" {
			got = c.Text
		}
	}
	if got != "change.instructions.folder.plan" {
		t.Fatalf("row text %q", got)
	}
}

func TestInstructionRowsReadOnlyLockedAndDeclined(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("modes differ on Windows")
	}
	fr := newFullRig(t)
	withNote(t, fr)
	claude := filepath.Join(fr.home, ".claude", "CLAUDE.md")
	os.MkdirAll(filepath.Dir(claude), 0o755)
	os.WriteFile(claude, []byte("# mine\n"), 0o444)
	req := fullReq()
	req.SkipNotes = []api.AssistantID{api.AssistantCodex}
	p := must(fr.e.ConnectPlan(context.Background(), req))
	texts := map[string]string{}
	for _, c := range rowsOfKind(p.Changes, api.ChangeInstructions) {
		texts[c.Params["assistant_id"]] = c.Text
	}
	if texts["claude_code"] != "change.instructions.readonly.plan" || texts["codex"] != "change.instructions.declined.plan" || texts["antigravity"] != "change.instructions.create.plan" {
		t.Fatalf("plan %v", texts)
	}
	req.PlanID = p.PlanID
	res := must(fr.e.ConnectApply(context.Background(), req))
	okAll(t, res)
	if b, _ := os.ReadFile(claude); string(b) != "# mine\n" {
		t.Fatalf("the read-only file was written: %q", b)
	}
	if _, err := os.Lstat(filepath.Join(fr.home, ".codex", "AGENTS.md")); err == nil {
		t.Error("an unticked note was written")
	}
	declined := 0
	for _, e := range activeOf(fr.rig, kindInstructions) {
		if e.Undo["declined"] == "true" && e.Params["assistant_id"] == "codex" {
			declined++
		}
	}
	if declined != 1 {
		t.Fatalf("%d declined entries", declined)
	}
	// undo settles the declined note without touching anything
	out := must(fr.e.Undo(context.Background(), nil))
	for _, r := range out.Results {
		if r.Error != "" && r.Error != keyUndoOtherHost {
			t.Errorf("undo result %+v", r)
		}
	}
	// a file that cannot be written when the run comes to it is a row that left it alone
	os.Chmod(claude, 0o644)
	p = must(fr.e.ConnectPlan(context.Background(), fullReq()))
	fr.e.kit.instrWrite = func(string, string, time.Time) (full.InstructionsResult, error) {
		return full.InstructionsResult{}, os.ErrPermission
	}
	req = fullReq()
	req.PlanID = p.PlanID
	res = must(fr.e.ConnectApply(context.Background(), req))
	okAll(t, res)
	found := false
	for _, c := range res.Changes {
		if c.Text == "change.instructions.locked.done" {
			found = true
		}
	}
	if !found {
		t.Fatalf("no locked row in %+v", res.Changes)
	}
}

// Every row the apply made has an entry of its own in the list of what changed, and every
// entry has words in both languages.
func TestEveryAppliedRowHasItsOwnEntryWithWords(t *testing.T) {
	fr := newFullRig(t)
	withNote(t, fr)
	res := must(fr.apply(fullReq()))
	okAll(t, res)
	seen := map[string]string{}
	for _, c := range res.Changes {
		if c.Kind == api.ChangeSSHLogin {
			continue // the login test writes nothing of its own: the known-hosts file is named by the key's entry
		}
		if c.JournalID == "" {
			t.Errorf("row %s %s (%s) has no journal entry", c.Kind, c.Target, c.Text)
			continue
		}
		if other, dup := seen[c.JournalID]; dup {
			t.Errorf("rows %q and %q share the entry %s: one of them has no row of its own in the list", other, string(c.Kind)+" "+c.Target, c.JournalID)
		}
		seen[c.JournalID] = string(c.Kind) + " " + c.Target
	}
	kinds := map[string]bool{}
	cat, err := catalog.Load()
	if err != nil {
		t.Fatal(err)
	}
	for _, j := range fr.e.Journal().Entries {
		kinds[j.Kind] = true
		for _, l := range cat.Languages() {
			if cat.Texts(l.Code)[j.Text] == "" {
				t.Errorf("%s: the %s entry's text %q has no words", l.Code, j.Kind, j.Text)
			}
		}
	}
	for _, want := range []string{kindWorkdir, kindHelpers, kindInstructions, kindProfile, kindSSHKey, kindToken, kindConfigFile} {
		if !kinds[want] {
			t.Errorf("no journal entry of kind %s", want)
		}
	}
}

func TestTriedEndsWithANewApplyAndWithUndoOfTheConnection(t *testing.T) {
	fr := newFullRig(t)
	okAll(t, must(fr.apply(fullReq())))
	must(fr.e.AssistantTried(api.AssistantCodex))
	must(fr.e.AssistantTried(api.AssistantClaudeCode))
	if len(activeOf(fr.rig, kindTried)) != 2 {
		t.Fatal("not recorded")
	}
	// a new apply for ChatGPT only ends that note
	okAll(t, must(fr.apply(fullReq(api.AssistantCodex))))
	left := activeOf(fr.rig, kindTried)
	if len(left) != 1 || left[0].Target != "claude_code" {
		t.Fatalf("after a new apply: %+v", left)
	}
	// undoing the connection of the other one ends its note too
	must(fr.e.Undo(context.Background(), nil))
	if n := len(activeOf(fr.rig, kindTried)); n != 0 {
		t.Fatalf("%d tried notes after undo", n)
	}
	// and a new apply starts clean: nothing is "worked"
	okAll(t, must(fr.apply(fullReq())))
	if n := len(activeOf(fr.rig, kindTried)); n != 0 {
		t.Fatalf("%d tried notes after undo and a new apply", n)
	}
}

// ---------------------------------------------------------------- deleting the working folder

func folderRig(t *testing.T) *fullRig {
	t.Helper()
	fr := newFullRig(t)
	okAll(t, must(fr.apply(fullReq())))
	return fr
}

func TestFolderDeleteOnlyAfterUndoAndOnlyTheRecordedFolder(t *testing.T) {
	fr := folderRig(t)
	// Full access is still in place: refused, nothing removed
	if _, err := fr.e.FolderDelete(); keyOf(err) != keyFolderLive {
		t.Fatalf("while Full is live: %v", err)
	}
	if fileGone(filepath.Join(fr.workdir(), "configuration.yaml")) {
		t.Fatal("the folder was touched")
	}
	must(fr.e.Undo(context.Background(), nil))
	// files that are read-only (git's are, on Windows) do not stop it
	ro := filepath.Join(fr.workdir(), "readonly", "x.txt")
	os.MkdirAll(filepath.Dir(ro), 0o755)
	os.WriteFile(ro, []byte("x"), 0o444)
	os.Chmod(filepath.Dir(ro), 0o555)
	v, err := fr.e.FolderDelete()
	if err != nil || !v.OK {
		t.Fatalf("delete: %v %v", v, err)
	}
	if _, err := os.Lstat(fr.workdir()); err == nil {
		t.Fatal("the folder is still there")
	}
	if m, _ := filepath.Glob(fr.workdir() + ".deleting-*"); len(m) != 0 {
		t.Fatalf("a temporary name was left: %v", m)
	}
	var deleted bool
	for _, e := range fr.e.Journal().Entries {
		if e.Kind == kindWorkdirDeleted {
			deleted = true
		}
		if e.Kind == kindWorkdir && !e.Undone {
			t.Error("the folder entry is still active")
		}
	}
	if !deleted {
		t.Error("no journal entry for the deletion")
	}
	// nothing left to delete
	if _, err := fr.e.FolderDelete(); keyOf(err) != keyFolderMissing {
		t.Fatalf("twice: %v", err)
	}
}

func TestFolderDeleteRefusesAFolderThatIsNotOurs(t *testing.T) {
	// an empty folder that was there before the program filled it: not created by the program
	fr := newFullRig(t)
	os.MkdirAll(fr.workdir(), 0o755)
	okAll(t, must(fr.apply(fullReq())))
	must(fr.e.Undo(context.Background(), nil))
	if j := activeOf(fr.rig, kindWorkdir); len(j) != 1 || j[0].Undo["created"] == "true" {
		t.Fatalf("setup: %+v", j)
	}
	if _, err := fr.e.FolderDelete(); keyOf(err) != keyFolderNotOurs {
		t.Fatalf("a folder the program did not create: %v", err)
	}
	if fileGone(filepath.Join(fr.workdir(), "configuration.yaml")) {
		t.Fatal("the folder was touched")
	}
}

func TestFolderDeleteRefusesWhenTheRecordedPathIsNotTheHomeFoldersOwn(t *testing.T) {
	for name, path := range map[string]func(*fullRig) string{
		"the home folder itself": func(fr *fullRig) string { return fr.home },
		"somewhere else":         func(fr *fullRig) string { return filepath.Join(filepath.Dir(fr.home), "elsewhere") },
		"a deeper folder":        func(fr *fullRig) string { return filepath.Join(fr.workdir(), "sub") },
		"another name":           func(fr *fullRig) string { return filepath.Join(fr.home, "Documents") },
	} {
		fr := folderRig(t)
		must(fr.e.Undo(context.Background(), nil))
		target := path(fr)
		os.MkdirAll(target, 0o755)
		os.WriteFile(filepath.Join(target, "precious.txt"), []byte("mine"), 0o644)
		_ = fr.e.store.Update(func(d *state.Data) {
			for i := range d.Journal {
				if d.Journal[i].Kind == kindWorkdir {
					d.Journal[i].Undo["path"] = target // the journal says something else
				}
			}
		})
		if _, err := fr.e.FolderDelete(); keyOf(err) != keyFolderNotOurs {
			t.Errorf("%s: %v", name, err)
		}
		if _, err := os.Stat(filepath.Join(target, "precious.txt")); err != nil {
			t.Errorf("%s: %v", name, err)
		}
		if fileGone(filepath.Join(fr.workdir(), "configuration.yaml")) {
			t.Errorf("%s: the real folder was touched", name)
		}
	}
}

func TestFolderDeleteRefusesALink(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("links need rights on Windows")
	}
	fr := folderRig(t)
	must(fr.e.Undo(context.Background(), nil))
	target := filepath.Join(fr.home, "real-docs")
	os.MkdirAll(target, 0o755)
	os.WriteFile(filepath.Join(target, "mine.txt"), []byte("mine"), 0o644)
	os.RemoveAll(fr.workdir())
	if err := os.Symlink(target, fr.workdir()); err != nil {
		t.Skip(err)
	}
	if _, err := fr.e.FolderDelete(); keyOf(err) != keyFolderNotOurs {
		t.Fatalf("a link: %v", err)
	}
	if _, err := os.Stat(filepath.Join(target, "mine.txt")); err != nil {
		t.Fatal("the link's target was touched")
	}
	if fi, err := os.Lstat(fr.workdir()); err != nil || fi.Mode()&os.ModeSymlink == 0 {
		t.Fatal("the link itself was removed")
	}
}

func TestFolderDeleteWhenSomethingHasItOpenRemovesNothing(t *testing.T) {
	fr := folderRig(t)
	must(fr.e.Undo(context.Background(), nil))
	fr.e.kit.renameFolder = func(from, to string) error { return os.ErrPermission } // the folder is in use
	_, err := fr.e.FolderDelete()
	if keyOf(err) != keyFolderBusy {
		t.Fatalf("%v", err)
	}
	for _, n := range []string{"configuration.yaml", "AGENTS.md", "ws.py"} {
		if fileGone(filepath.Join(fr.workdir(), n)) {
			t.Errorf("%s was removed although the rename failed", n)
		}
	}
	for _, e := range fr.e.Journal().Entries {
		if e.Kind == kindWorkdirDeleted || e.Kind == kindWorkdir && e.Undone {
			t.Errorf("the journal says the folder is gone: %+v", e)
		}
	}
	if m, _ := filepath.Glob(fr.workdir() + ".deleting-*"); len(m) != 0 {
		t.Fatalf("a temporary name was left: %v", m)
	}
}

func TestFolderDeleteThatFailsHalfwayPutsTheFolderBack(t *testing.T) {
	fr := folderRig(t)
	must(fr.e.Undo(context.Background(), nil))
	fr.e.kit.removeFolder = func(p string) error { return os.ErrPermission }
	if _, err := fr.e.FolderDelete(); keyOf(err) != keyFolderBusy {
		t.Fatalf("%v", err)
	}
	if fileGone(filepath.Join(fr.workdir(), "configuration.yaml")) {
		t.Fatal("the folder is not back under its own name")
	}
	if m, _ := filepath.Glob(fr.workdir() + ".deleting-*"); len(m) != 0 {
		t.Fatalf("a temporary name was left: %v", m)
	}
}

// The rows of the folder follow the folder: after a delete they say so, and after a later apply
// the new folder is the current one and the deletion is history.
func TestRowsFollowTheFolderThroughDeleteAndANewApply(t *testing.T) {
	fr := folderRig(t)
	must(fr.e.Undo(context.Background(), nil))
	if _, err := fr.e.FolderDelete(); err != nil {
		t.Fatal(err)
	}
	for _, e := range entriesOf(fr.rig, kindHelpers) {
		if !e.Undone || e.Params["undo_note"] != noteDeletedWithFolder {
			t.Errorf("a helpers entry after the delete: %+v", e)
		}
	}
	for _, e := range entriesOf(fr.rig, kindWorkdir) {
		if !e.Undone || e.Params["undo_note"] != noteDeletedWithFolder {
			t.Errorf("the folder entry after the delete: %+v", e)
		}
	}
	if d := activeOf(fr.rig, kindWorkdirDeleted); len(d) != 1 {
		t.Fatalf("%d deletion records", len(d))
	}
	// a new apply makes a new folder
	okAll(t, must(fr.apply(fullReq())))
	if w := activeOf(fr.rig, kindWorkdir); len(w) != 1 {
		t.Fatalf("%d current folder entries", len(w))
	}
	if h := activeOf(fr.rig, kindHelpers); len(h) != 1 {
		t.Fatalf("%d current helpers entries", len(h))
	}
	if d := activeOf(fr.rig, kindWorkdirDeleted); len(d) != 0 {
		t.Fatalf("the earlier deletion is still current: %+v", d)
	}
	var old []state.Entry
	for _, e := range entriesOf(fr.rig, kindWorkdirDeleted) {
		old = append(old, e)
	}
	if len(old) != 1 || !old[0].Undone || old[0].Params["undo_note"] != noteFolderAgain {
		t.Fatalf("the deletion record: %+v", old)
	}
}
