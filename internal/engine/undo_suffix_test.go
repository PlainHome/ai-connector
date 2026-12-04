package engine

// Tests for "undo removes only its own, by name" (design 5.18 rule 5, beta.2 task 4).
// Written from the requirement, not from the code. The real case (Mac, 2026-12-04,
// 0.7.0-beta.1): after "Undo everything" every original was restored, but
// ~/.profile.plainhome-ai-connector-<stamp>.bak was left behind.

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/plainhome/ai-connector/internal/api"
)

const userNote = "# my own notes\nKeep answers short.\n"

// seedUndoStart builds the start state of the real case: a foreign
// "homeassistant" entry in Claude's and Codex's files, a markerless older
// profile block, a foreign ~/.ssh/ha, a non-empty ~/ha-config, and instruction
// files with user text.
func seedUndoStart(t *testing.T, fr *fullRig) {
	t.Helper()
	claudeForeign := strings.Replace(claudeJSON, `"github": {`, `"homeassistant": {"type": "http", "url": "`+foreignURL+`"},
    "github": {`, 1)
	must(struct{}{}, os.WriteFile(filepath.Join(fr.home, ".claude.json"), []byte(claudeForeign), 0o600))
	must(struct{}{}, os.WriteFile(filepath.Join(fr.home, ".codex", "config.toml"), []byte(codexTOML+"\n"+foreignTOML), 0o600))
	must(struct{}{}, os.MkdirAll(filepath.Join(fr.home, ".claude"), 0o700))
	must(struct{}{}, os.WriteFile(filepath.Join(fr.home, ".claude", "CLAUDE.md"), []byte(userNote), 0o600))
	must(struct{}{}, os.WriteFile(filepath.Join(fr.home, ".codex", "AGENTS.md"), []byte(userNote), 0o600))
	must(struct{}{}, os.WriteFile(fr.profilePath(), []byte(suffixOldProfile), 0o600))
	must(struct{}{}, os.MkdirAll(fr.sshDir(), 0o700))
	must(struct{}{}, os.WriteFile(filepath.Join(fr.sshDir(), "ha"), []byte(foreignKeyBody), 0o600))
	must(struct{}{}, os.MkdirAll(fr.workdir(), 0o755))
	must(struct{}{}, os.WriteFile(filepath.Join(fr.workdir(), "configuration.yaml"), []byte("homeassistant:\n  name: Pi\n"), 0o644))
}

// copiesLeft lists every dated copy or "previous" sidecar the program left under home.
func copiesLeft(snap map[string]string) []string {
	var out []string
	for p := range snap {
		b := filepath.Base(p)
		if strings.Contains(b, ".plainhome-ai-connector-") && (strings.HasSuffix(b, ".bak") || strings.Contains(b, "previous")) {
			out = append(out, p)
		}
	}
	return out
}

func journalIDs(r *rig) map[string]bool {
	out := map[string]bool{}
	for _, j := range r.e.store.Get().Journal {
		out[j.ID] = true
	}
	return out
}

func newJournalIDs(r *rig, before map[string]bool) []string {
	var ids []string
	for _, j := range r.e.store.Get().Journal {
		if !before[j.ID] {
			ids = append(ids, j.ID)
		}
	}
	return ids
}

func TestUndo_SuffixedLeavesOriginalsByteForByte(t *testing.T) {
	fr := newFullRig(t)
	echoParams(fr)
	seedUndoStart(t, fr)
	start := snapshot(t, fr.home)
	cabinHA(fr)
	req := fullReq(api.AssistantClaudeCode, api.AssistantCodex)
	mustApplyOK(t, fr, req)
	if _, err := os.Stat(filepath.Join(fr.sshDir(), "ha-cabin")); err != nil {
		t.Fatalf("precondition: no suffixed key after apply: %v", err)
	}
	if len(copiesLeft(snapshot(t, fr.home))) == 0 {
		t.Fatal("precondition: the apply made no dated copy, the test proves nothing")
	}

	must(fr.e.Undo(context.Background(), nil))

	after := snapshot(t, fr.home)
	cabinDir := filepath.Join(fr.home, "ha-config-cabin")
	for p, v := range start {
		if after[p] != v {
			t.Errorf("original changed or gone: %s", strings.TrimPrefix(p, fr.home))
		}
	}
	for p := range after {
		if _, ok := start[p]; ok {
			continue
		}
		// the folder is kept, as today; nothing else may be left
		if p != cabinDir && !strings.HasPrefix(p, cabinDir+string(filepath.Separator)) {
			t.Errorf("left behind: %s", strings.TrimPrefix(p, fr.home))
		}
	}
	if l := copiesLeft(after); len(l) > 0 {
		t.Errorf("dated or previous copies left: %v", l)
	}
	for _, rel := range []string{".ssh/ha-cabin", ".ssh/ha-cabin.pub"} {
		if _, err := os.Lstat(filepath.Join(fr.home, rel)); err == nil {
			t.Errorf("%s is still there", rel)
		}
	}
	for _, j := range fr.e.store.Get().Journal {
		if (j.Kind == kindConfigFile || j.Kind == kindProfile || j.Kind == kindSSHKey) && !j.Undone {
			t.Errorf("%s entry still active", j.Kind)
		}
	}
}

func TestUndo_ProfileBakKeptWhenEdited(t *testing.T) {
	fr := newFullRig(t)
	must(struct{}{}, os.WriteFile(fr.profilePath(), []byte(suffixOldProfile), 0o600))
	mustApplyOK(t, fr, fullReq(api.AssistantCodex))
	var bak string
	for _, j := range fr.e.store.Get().Journal {
		if j.Kind == kindProfile && j.Params["backup_file"] != "" {
			bak = j.Params["backup_file"]
		}
	}
	if bak == "" {
		t.Fatal("precondition: the journal names no profile copy")
	}
	f, err := os.OpenFile(fr.profilePath(), os.O_APPEND|os.O_WRONLY, 0)
	must(struct{}{}, err)
	_, err = f.WriteString("export LATER=1\n")
	must(struct{}{}, err)
	must(struct{}{}, f.Close())

	must(fr.e.Undo(context.Background(), nil))

	if _, err := os.Stat(bak); err != nil {
		t.Errorf("the copy was deleted although the profile is no longer what it was: %v", err)
	}
	prof := string(fr.readFile(fr.profilePath()))
	if !strings.Contains(prof, "export LATER=1\n") || strings.Contains(prof, "plainhome-ai-connector") {
		t.Errorf("profile after undo:\n%s", strings.ReplaceAll(prof, "HA_TOKEN", "T"))
	}
	// the result names the kept copy: journal params of the profile entry (as for config files)
	named := false
	for _, j := range fr.e.store.Get().Journal {
		if j.Kind == kindProfile && j.Undone && j.Params["kept_copy"] == bak && j.Params["undo_note"] != "" {
			named = true
		}
	}
	if !named {
		t.Error("the profile entry's undo note does not name the kept copy (params kept_copy and undo_note)")
	}
}

func TestUndo_ClearsSuffixWhenNothingLeft(t *testing.T) {
	setup := func(t *testing.T) *fullRig {
		fr := newFullRig(t)
		must(struct{}{}, os.MkdirAll(fr.sshDir(), 0o700))
		must(struct{}{}, os.WriteFile(filepath.Join(fr.sshDir(), "ha"), []byte(foreignKeyBody), 0o600))
		cabinHA(fr)
		mustApplyOK(t, fr, fullReq(api.AssistantCodex))
		if s, ok := fr.e.store.Get().Suffixes[cabinBase]; !ok || s != "-cabin" {
			t.Fatalf("precondition: stored suffix %q (set %v)", s, ok)
		}
		return fr
	}
	t.Run("everything undone", func(t *testing.T) {
		fr := setup(t)
		must(fr.e.Undo(context.Background(), nil))
		if s, ok := fr.e.store.Get().Suffixes[cabinBase]; ok {
			t.Errorf("suffix %q is still stored after undoing everything", s)
		}
	})
	t.Run("only part undone", func(t *testing.T) {
		fr := setup(t)
		var ids []string
		for _, j := range fr.e.store.Get().Journal {
			if j.Kind == kindConfigFile {
				ids = append(ids, j.ID)
			}
		}
		if len(ids) == 0 {
			t.Fatal("no config file entry")
		}
		must(fr.e.Undo(context.Background(), ids))
		if s := fr.e.store.Get().Suffixes[cabinBase]; s != "-cabin" {
			t.Errorf("suffix %q after a partial undo, want -cabin kept", s)
		}
	})
}

func TestUndo_CopiesKeptPerEntryName(t *testing.T) {
	fr := newFullRig(t)
	echoParams(fr)
	must(struct{}{}, os.MkdirAll(filepath.Join(fr.home, ".claude"), 0o700))
	must(struct{}{}, os.WriteFile(filepath.Join(fr.home, ".claude", "CLAUDE.md"), []byte(userNote), 0o600))
	req := fullReq(api.AssistantClaudeCode, api.AssistantCodex)
	mustApplyOK(t, fr, req) // the plain entry, profile block, key, notes
	plain := snapshot(t, fr.home)
	var plainCopies []string
	for _, j := range fr.e.store.Get().Journal {
		for _, k := range []string{"backup_file", "previous_file"} {
			if c := j.Params[k]; c != "" && strings.HasPrefix(c, fr.home) {
				plainCopies = append(plainCopies, c)
			}
		}
	}
	if len(plainCopies) == 0 {
		t.Fatal("precondition: the plain run made no dated copy")
	}

	before := journalIDs(fr.rig)
	cabinHA(fr)
	mustApplyOK(t, fr, req)
	ids := newJournalIDs(fr.rig, before)
	if len(ids) == 0 {
		t.Fatal("the cabin run journalled nothing")
	}
	must(fr.e.Undo(context.Background(), ids))

	after := snapshot(t, fr.home)
	cabinDir := filepath.Join(fr.home, "ha-config-cabin")
	for p, v := range plain {
		if after[p] != v {
			t.Errorf("the plain run's item changed or gone: %s", strings.TrimPrefix(p, fr.home))
		}
	}
	for p := range after {
		if _, ok := plain[p]; ok {
			continue
		}
		if p != cabinDir && !strings.HasPrefix(p, cabinDir+string(filepath.Separator)) {
			t.Errorf("left behind by the cabin run: %s", strings.TrimPrefix(p, fr.home))
		}
	}
	for _, c := range plainCopies {
		if _, err := os.Stat(c); err != nil {
			t.Errorf("a copy of the plain entry was deleted by the cabin undo: %s", strings.TrimPrefix(c, fr.home))
		}
	}
	if s, ok := fr.e.store.Get().Suffixes[testBase]; !ok || s != "" {
		t.Errorf("the plain Home Assistant's stored suffix is %q (set %v), want kept as empty", s, ok)
	}
	for _, j := range fr.e.store.Get().Journal {
		if before[j.ID] && j.Undone && (j.Kind == kindConfigFile || j.Kind == kindProfile || j.Kind == kindSSHKey) {
			t.Errorf("a plain-run %s entry was undone", j.Kind)
		}
	}
}

// The program's pre-apply copy of a settings file is deleted only while the file
// is still what undo restores. When the person changed the file after apply, the
// copy is kept and recorded (kept_copy, undo_note).
func TestUndo_SettingsBackupKeptWhenPersonChangedIt(t *testing.T) {
	fr := newFullRig(t)
	must(struct{}{}, os.WriteFile(filepath.Join(fr.home, ".codex", "config.toml"), []byte(codexTOML+"\n"+foreignTOML), 0o600))
	mustApplyOK(t, fr, fullReq(api.AssistantCodex))
	cfg := filepath.Join(fr.home, ".codex", "config.toml")
	var bak string
	for _, j := range fr.e.store.Get().Journal {
		if j.Kind == kindConfigFile && j.Undo["path"] == cfg && j.Params["backup_file"] != "" {
			bak = j.Params["backup_file"]
		}
	}
	if bak == "" {
		t.Fatal("precondition: the journal names no pre-apply copy of the settings file")
	}
	f, err := os.OpenFile(cfg, os.O_APPEND|os.O_WRONLY, 0)
	must(struct{}{}, err)
	_, err = f.WriteString("\n[mcp_servers.extra]\nurl = \"https://extra.example/mcp\"\n")
	must(struct{}{}, err)
	must(struct{}{}, f.Close())

	must(fr.e.Undo(context.Background(), nil))

	if _, err := os.Stat(bak); err != nil {
		t.Errorf("the pre-apply copy was deleted although the file changed since: %v", err)
	}
	named := false
	for _, j := range fr.e.store.Get().Journal {
		if j.Kind == kindConfigFile && j.Undo["path"] == cfg && j.Undone && j.Params["kept_copy"] == bak && j.Params["undo_note"] != "" {
			named = true
		}
	}
	if !named {
		t.Error("no config file entry records the kept copy (params kept_copy and undo_note)")
	}
}

func TestUndo_ReapplyThenUndoLeavesNoCopies(t *testing.T) {
	fr := newFullRig(t)
	echoParams(fr)
	must(struct{}{}, os.MkdirAll(filepath.Join(fr.home, ".claude"), 0o700))
	must(struct{}{}, os.WriteFile(filepath.Join(fr.home, ".claude", "CLAUDE.md"), []byte(userNote), 0o600))
	must(struct{}{}, os.WriteFile(filepath.Join(fr.home, ".codex", "AGENTS.md"), []byte(userNote), 0o600))
	must(struct{}{}, os.WriteFile(fr.profilePath(), []byte(suffixOldProfile), 0o600))
	req := fullReq(api.AssistantClaudeCode, api.AssistantCodex)
	mustApplyOK(t, fr, req)
	mustApplyOK(t, fr, req)

	must(fr.e.Undo(context.Background(), nil))

	if l := copiesLeft(snapshot(t, fr.home)); len(l) > 0 {
		t.Errorf("copies left after re-apply and undo: %v", l)
	}
	for _, j := range fr.e.store.Get().Journal {
		if j.Params["kept_copy"] != "" {
			t.Errorf("%s entry reports a kept copy: %s", j.Kind, j.Params["kept_copy"])
		}
	}
}
