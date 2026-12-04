package engine

// The Full level's hand-holding files (task F of the own-window round):
//   - helper scripts in the working folder (ws.py everywhere, ha_ssh.ps1 on
//     Windows), owned by fingerprint like the house rules;
//   - a short marked note in each connected assistant's own global
//     instructions file, so a chat anywhere knows where the folder is;
//   - the record that the person tried an assistant and it worked.

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/plainhome/ai-connector/internal/api"
	"github.com/plainhome/ai-connector/internal/assistants"
	"github.com/plainhome/ai-connector/internal/full"
	"github.com/plainhome/ai-connector/internal/state"
)

const (
	kindInstructions = "instructions"
	kindTried        = "tried"
	// kindHelpers: the helper scripts written into the working folder (kept like the folder itself)
	kindHelpers = "helpers"
	// kindWorkdirDeleted: the person asked for the working folder to be deleted, and it was
	kindWorkdirDeleted = "workdir_deleted"
)

// noteDeletedWithFolder: an entry of the working folder (the folder itself, its helper scripts) after the folder was deleted.
// noteFolderAgain: the record of a deletion, after a new working folder was made.
const (
	noteDeletedWithFolder = "engine.note.deleted_with_folder"
	noteFolderAgain       = "engine.note.folder_again"
)

// noteHelpersRewritten: an earlier entry for helper scripts written again later.
const noteHelpersRewritten = "engine.note.helpers_rewritten"

// noteInstructionsRewritten: an earlier entry for a file whose note was written again.
const noteInstructionsRewritten = "engine.note.instructions_rewritten"

// helperFPPrefix starts the Undo keys of the workdir entry that hold the
// fingerprint of each helper file the program wrote.
const helperFPPrefix = "helper_fp_"

type helperFile struct{ name, text string }

type instrTarget struct{ id, path string }

// instructionRel is the global instructions file of each assistant, below the
// home folder. Claude: CLAUDE.md in .claude; ChatGPT (Codex): AGENTS.md in
// .codex; Antigravity: GEMINI.md in .gemini (listed among Antigravity's global
// rules files in its own documentation, checked 2026-11-23).
func instructionRel(id string) []string {
	switch id {
	case assistants.ClaudeCode:
		return []string{".claude", "CLAUDE.md"}
	case assistants.Codex:
		return []string{".codex", "AGENTS.md"}
	case assistants.Antigravity:
		return []string{".gemini", "GEMINI.md"}
	}
	return nil
}

// winJoin joins Windows path parts with backslashes, whatever system this
// runs on (the plan of a Windows computer is made, and tested, anywhere).
func winJoin(parts ...string) string {
	out := parts[0]
	for _, p := range parts[1:] {
		out = strings.TrimRight(out, `/\`) + `\` + p
	}
	return out
}

func (e *Engine) sshExeExists(env assistants.Env) bool {
	root := `C:\Windows`
	if env.Getenv != nil {
		if r := env.Getenv("SystemRoot"); len(r) > 3 && r[1] == ':' {
			root = r
		}
	}
	return e.kit.fileExists(winJoin(root, "System32", "OpenSSH", "ssh.exe"))
}

// sshConfigSuffix ends the name of the program's own ssh settings file, next to the key.
const sshConfigSuffix = "_ssh_config"

// prepareHelpers decides which helper files the program writes into the
// working folder and under which names (a person's file in the way sends the
// new text to a ".new" side file, and the house rules must name the file that
// was really written). wj is the workdir entry of an earlier run, nil for a
// folder this run makes. Nothing is written. Without house rules there are
// no helpers.
func (e *Engine) prepareHelpers(env assistants.Env, st *fullSetup, wj *state.Entry) {
	st.helpers, st.helperKind, st.psName, st.wsName, st.sshConfigPath = nil, "", "", "", ""
	if e.opts.Rules == nil {
		return
	}
	st.helpers = []helperFile{{full.HelperWSName, full.WSScript}}
	st.helperKind = "other"
	if env.GOOS == "windows" {
		switch {
		case !e.sshExeExists(env):
			st.helperKind = "windows_nossh"
		default:
			cfgPath := winJoin(env.Home, sshDirName, st.keyName+sshConfigSuffix)
			text, err := full.HelperPS1(full.HelperVars{ConfigPath: cfgPath, ProfilePath: winJoin(env.Home, profileName), Suffix: st.suffix})
			_, cerr := full.SSHConfigText(full.SSHConfigVars{Host: st.host, User: st.user, Port: st.port,
				KeyPath: winJoin(env.Home, sshDirName, st.keyName), KnownHostsPath: winJoin(env.Home, sshDirName, st.keyName+knownHostsSuffix)})
			if err != nil || cerr != nil {
				// the script cannot be made for these names: only the helper is skipped
				st.helperKind = "windows_notmade"
			} else {
				st.helperKind = "windows"
				st.sshConfigPath = cfgPath
				st.helpers = append([]helperFile{{full.HelperPS1Name, text}}, st.helpers...)
			}
		}
	}
	for _, h := range st.helpers {
		name := h.name
		if wj != nil {
			if act, err := e.kit.filePlan(st.workdir, h.name, h.text, wj.Undo[helperFPPrefix+h.name]); err == nil && act == full.RulesSideFile {
				name = full.FolderFileSide(st.workdir, h.name, h.text)
			}
		}
		switch h.name {
		case full.HelperPS1Name:
			st.psName = name
		case full.HelperWSName:
			st.wsName = name
		}
	}
}

// helpersRow adds the row for the helper scripts (see prepareHelpers).
func (e *Engine) helpersRow(rows *[]plannedChange, st *fullSetup, wj *state.Entry) {
	if len(st.helpers) == 0 {
		return
	}
	text := "change.helpers." + st.helperKind + ".plan"
	var sides []string
	cfgParams := map[string]string{}
	if st.sshConfigPath != "" {
		cfgParams["ssh_config_file"] = st.sshConfigPath
	}
	if wj != nil {
		// the settings file counts as work when it is missing or differs
		work := st.sshConfigPath != "" && !e.sshConfigCurrent(st)
		for _, h := range st.helpers {
			act, perr := e.kit.filePlan(st.workdir, h.name, h.text, wj.Undo[helperFPPrefix+h.name])
			if perr != nil {
				continue
			}
			if act != full.RulesKeep {
				work = true
			}
			if act == full.RulesSideFile {
				sides = append(sides, full.FolderFileSide(st.workdir, h.name, h.text))
			}
		}
		if !work {
			return
		}
		if len(sides) > 0 {
			text = "change.helpers.side.plan"
		}
	}
	*rows = append(*rows, plannedChange{
		change: api.Change{Kind: api.ChangeWorkdir, Target: "helpers", Text: text,
			Params: mergeParams(map[string]string{"folder": st.workdir, "side": strings.Join(sides, ", ")}, cfgParams)},
		// no fixed done text: runHelpers says which of the two it was
		run: e.runHelpers,
	})
}

// runHelpers writes the helper files by the ownership rule and keeps their
// fingerprints in the working folder's journal entry.
func (e *Engine) runHelpers(ctx context.Context, r *applyRun) (string, error) {
	st := r.full.setup
	if st.sshConfigPath != "" {
		if err := e.writeSSHConfig(r); err != nil {
			return "", err
		}
	}
	wj, ok := activeFor(e.store.Get(), kindWorkdir, st.workdir)
	if !ok {
		return "", &Error{Key: keyHelpersFailed, Status: http.StatusConflict, Params: map[string]string{"folder": st.workdir}}
	}
	fps := map[string]string{}
	var sides []string
	for _, h := range st.helpers {
		rec := wj.Undo[helperFPPrefix+h.name]
		act, side, err := e.kit.fileApply(st.workdir, h.name, h.text, rec)
		if err != nil {
			return "", &Error{Key: keyHelpersFailed, Status: http.StatusInternalServerError, Params: map[string]string{"folder": st.workdir}}
		}
		switch act {
		case full.RulesAdd, full.RulesReplace:
			fps[h.name] = full.FolderFileFingerprint(h.text)
		case full.RulesKeep:
			if rec == "" {
				fps[h.name] = full.FolderFileFingerprint(h.text)
			}
		case full.RulesSideFile:
			sides = append(sides, side)
		}
	}
	text := "change.helpers.done"
	switch {
	case len(sides) > 0:
		text = "change.helpers.side.done"
	case st.sshConfigPath != "":
		text = "change.helpers.windows.done"
	}
	params := mergeParams(map[string]string{"folder": st.workdir, "side": strings.Join(sides, ", ")}, map[string]string{"ssh_config_file": st.sshConfigPath})
	// the helper scripts have a row of their own in the list of what changed
	en := e.newEntry(r.base, kindHelpers, st.workdir, text, params, map[string]string{"path": st.workdir})
	jid, err := e.appendEntry(en, func(d *state.Data) {
		for i := range d.Journal[:len(d.Journal)-1] {
			j := &d.Journal[i]
			if j.ID == wj.ID && !j.Undone {
				// the fingerprints of what was written, for the next run's ownership decision
				for n, fp := range fps {
					j.Undo[helperFPPrefix+n] = fp
				}
				if len(sides) > 0 {
					j.Params["helper_side"] = strings.Join(sides, ", ")
				}
			}
			if j.Kind == kindHelpers && !j.Undone && j.Undo["path"] == st.workdir {
				markIn(d, j.ID, noteHelpersRewritten)
			}
		}
	})
	if err != nil {
		return "", err
	}
	r.results[r.current].Text = text
	r.results[r.current].Params = params
	return jid, nil
}

func mergeParams(a, b map[string]string) map[string]string {
	for k, v := range b {
		if v != "" {
			a[k] = v
		}
	}
	return a
}

// sshConfigVars are the values of the settings file for this apply.
func (st *fullSetup) sshConfigVars(home, user string, port int) full.SSHConfigVars {
	return full.SSHConfigVars{Host: st.host, User: user, Port: port,
		KeyPath: winJoin(home, sshDirName, st.keyName), KnownHostsPath: winJoin(home, sshDirName, st.keyName+knownHostsSuffix)}
}

// sshConfigCurrent: the settings file is there with exactly the text planned now.
func (e *Engine) sshConfigCurrent(st *fullSetup) bool {
	e.mu.Lock()
	home := e.env.Home
	e.mu.Unlock()
	want, err := full.SSHConfigText(st.sshConfigVars(home, st.user, st.port))
	if err != nil {
		return true
	}
	b, err := os.ReadFile(st.sshConfigPath)
	return err == nil && string(b) == want
}

// writeSSHConfig writes the program's own ssh settings file next to the key
// and names it in the key's journal entry, so that Undo removes it with the key.
func (e *Engine) writeSSHConfig(r *applyRun) error {
	st := r.full.setup
	e.mu.Lock()
	home := e.env.Home
	e.mu.Unlock()
	user, port := r.full.user, r.full.port
	if user == "" {
		user, port = st.user, st.port
	}
	err := e.store.Update(func(d *state.Data) {
		for i := range d.Journal {
			x := &d.Journal[i]
			if x.Kind == kindSSHKey && !x.Undone && x.Undo["private_path"] == st.keyPath && x.Undo["ssh_config_path"] == "" {
				x.Undo["ssh_config_path"] = st.sshConfigPath
				if x.Params == nil {
					x.Params = map[string]string{}
				}
				x.Params["ssh_config_file"] = st.sshConfigPath
			}
		}
	})
	if err != nil {
		return errStateWriteNothing()
	}
	if err := e.kit.writeSSHConfig(st.sshConfigPath, st.sshConfigVars(home, user, port)); err != nil {
		if errors.Is(err, full.ErrSSHConfigInTheWay) {
			return &Error{Key: keySSHConfigInTheWay, Status: http.StatusConflict, Params: map[string]string{"ssh_config_file": st.sshConfigPath}}
		}
		return &Error{Key: keyHelpersFailed, Status: http.StatusInternalServerError, Params: map[string]string{"folder": st.workdir}}
	}
	return nil
}

// recordHelperFPs: a helper file equal to the current text with no
// fingerprint kept (an earlier run wrote it before fingerprints were kept):
// keep it now, so a later change replaces it instead of making a side file.
func (e *Engine) recordHelperFPs(st *fullSetup, wj state.Entry) {
	if len(st.helpers) == 0 {
		return
	}
	fps := map[string]string{}
	for _, h := range st.helpers {
		if wj.Undo[helperFPPrefix+h.name] != "" {
			continue
		}
		if b, err := os.ReadFile(filepath.Join(st.workdir, h.name)); err == nil && string(b) == h.text {
			fps[h.name] = full.FolderFileFingerprint(h.text)
		}
	}
	if len(fps) == 0 {
		return
	}
	_ = e.store.Update(func(d *state.Data) {
		for i := range d.Journal {
			if j := &d.Journal[i]; j.ID == wj.ID && !j.Undone {
				for n, fp := range fps {
					if j.Undo[helperFPPrefix+n] == "" {
						j.Undo[helperFPPrefix+n] = fp
					}
				}
			}
		}
	})
}

// ---------------------------------------------------------------- the notes in the assistants' own files

// instructionRows adds one row for each connected assistant: the note about
// the working folder in its own instructions file (added, created, updated), a
// row that says the file is left alone (a link, a changed block, a file that
// cannot be written), or a row recording that the person unticked the note.
func (e *Engine) instructionRows(rows *[]plannedChange, st *fullSetup, d state.Data, lang string, req api.ConnectRequest, env assistants.Env) {
	if e.opts.GlobalNote == nil || st.rules == "" {
		return
	}
	note := e.opts.GlobalNote(lang, map[string]string{"folder": st.workdir, "rules": orDefault(st.rulesName, full.RulesName),
		"suffix": st.suffix, "entry": st.entryName, "location": st.location, "address": st.host})
	if note == "" {
		return
	}
	var shapes []string
	if e.opts.GlobalNoteTemplates != nil {
		shapes = e.opts.GlobalNoteTemplates()
	}
	note = full.NoteWithSuffix(st.suffix, note) // the block of a second Home Assistant has markers of its own
	st.instrNote, st.instrShapes = note, shapes
	block, err := full.InstructionsBlock(note)
	if err != nil {
		return
	}
	for _, aid := range req.Assistants {
		id := string(aid)
		rel := instructionRel(id)
		if rel == nil {
			continue
		}
		path := filepath.Join(append([]string{env.Home}, rel...)...)
		params := map[string]string{"assistant": displayName(id), "assistant_id": id, "file": path, "folder": st.workdir, "app": appNameOf(id)}
		if slices.Contains(req.SkipNotes, aid) {
			*rows = append(*rows, plannedChange{
				change: api.Change{Kind: api.ChangeInstructions, Target: path, Text: "change.instructions.declined.plan", Params: params},
				done:   "change.instructions.declined.done",
				run: func(ctx context.Context, r *applyRun) (string, error) {
					return e.recordDeclined(r, id, path, params)
				},
			})
			continue
		}
		info, ierr := e.kit.instrInspect(path, st.suffix, shapes)
		pj, pOurs := activeInstructions(d, path, st.suffix)
		text, done := "change.instructions.add.plan", "change.instructions.add.done"
		switch {
		case isFolder(path):
			// a folder where the file should be: left alone, and said so
			*rows = append(*rows, e.leftAloneRow("change.instructions.folder", path, params))
			continue
		case ierr == nil && info.Exists && !e.kit.instrWritable(path):
			// read-only: a Windows attribute or a mode the person set; not written through
			*rows = append(*rows, e.leftAloneRow("change.instructions.readonly", path, params))
			continue
		case ierr != nil || (info.HasBlock && !info.OwnShape && !(pOurs && info.BlockFingerprint == pj.Undo["block_fp"])):
			// a link, a damaged or edited block: the program leaves the file alone
			*rows = append(*rows, e.leftAloneRow("change.instructions.skip", path, params))
			continue
		case !info.Exists:
			text, done = "change.instructions.create.plan", "change.instructions.create.done"
		case info.HasBlock:
			if info.BlockFingerprint == full.InstructionsBlockFingerprint(block) {
				continue // already says exactly this
			}
			text, done = "change.instructions.update.plan", "change.instructions.update.done"
		}
		*rows = append(*rows, plannedChange{
			change: api.Change{Kind: api.ChangeInstructions, Target: path, Text: text, Params: params},
			// no fixed done text: runInstructions says whether it was written or left alone
			run: func(ctx context.Context, r *applyRun) (string, error) {
				return e.runInstructions(r, id, path, done, params)
			},
		})
	}
}

func (e *Engine) leftAloneRow(base, path string, params map[string]string) plannedChange {
	return plannedChange{
		change: api.Change{Kind: api.ChangeInstructions, Target: path, Text: base + ".plan", Params: params},
		done:   base + ".done",
		run:    func(context.Context, *applyRun) (string, error) { return "", nil },
	}
}

// recordDeclined writes the journal note that the person unticked the note
// for this assistant. Nothing on the computer is touched.
func (e *Engine) recordDeclined(r *applyRun, id, path string, params map[string]string) (string, error) {
	suffix := r.full.setup.suffix
	if _, ok := activeInstructions(e.store.Get(), path, suffix); ok {
		return "", nil // an earlier entry stands for this file; nothing is added or taken away
	}
	en := e.newEntry(r.base, kindInstructions, path, "change.instructions.declined.done",
		map[string]string{"assistant": params["assistant"], "assistant_id": id, "file": path},
		map[string]string{"path": path, "assistant_id": id, "declined": "true", "suffix": suffix})
	return e.appendEntry(en, nil)
}

func (e *Engine) runInstructions(r *applyRun, id, path, done string, params map[string]string) (string, error) {
	st := r.full.setup
	res, err := e.kit.instrWrite(path, st.instrNote, e.now())
	if err != nil {
		// a file that cannot be written (read-only, locked by a sync program, changed
		// meanwhile) is a row that left the file alone, not a stopped run
		r.results[r.current].Text = "change.instructions.locked.done"
		return "", nil
	}
	d := e.store.Get()
	created := res.Created
	if prev, ok := activeFor(d, kindInstructions, path); ok {
		created = prev.Undo["created"] == "true" // the file as it was before the first write
	}
	p := map[string]string{"assistant": params["assistant"], "assistant_id": id, "file": path, "app": params["app"], "folder": st.workdir}
	if res.BackupPath != "" {
		p["backup_file"] = res.BackupPath
	}
	en := e.newEntry(r.base, kindInstructions, path, done, p, map[string]string{
		"path": path, "created": boolStr(created), "block_fp": res.BlockFingerprint, "assistant_id": id, "suffix": st.suffix})
	r.results[r.current].Text = done
	jid, err := e.appendEntry(en, func(d *state.Data) {
		for i := range d.Journal[:len(d.Journal)-1] {
			x := &d.Journal[i]
			if x.Kind == kindInstructions && !x.Undone && x.Undo["path"] == path && x.Undo["suffix"] == st.suffix {
				markIn(d, x.ID, noteInstructionsRewritten)
			}
		}
	})
	if err != nil {
		if _, rerr := e.kit.instrRemove(path, st.suffix, res.Created, res.BlockFingerprint, st.instrShapes, e.now()); rerr != nil {
			return "", errComp(keyCompInstructions)
		}
		return "", errStateWriteReverted()
	}
	return jid, nil
}

// undoInstructions takes exactly the note out. A note that was changed since,
// a damaged one or a file that became a link is left alone.
func (e *Engine) undoInstructions(j state.Entry) error {
	if j.Undo["declined"] == "true" {
		return nil // a note that the person unticked this one: nothing was written
	}
	path := j.Undo["path"]
	if path == "" {
		return &Error{Key: keyUndoNotPossible, Status: http.StatusConflict}
	}
	var shapes []string
	if e.opts.GlobalNoteTemplates != nil {
		shapes = e.opts.GlobalNoteTemplates()
	}
	_, err := e.kit.instrRemove(path, j.Undo["suffix"], j.Undo["created"] == "true", j.Undo["block_fp"], shapes, e.now())
	switch {
	case err == nil:
		return nil
	case errors.Is(err, full.ErrChanged), errors.Is(err, full.ErrProfileDamaged), errors.Is(err, full.ErrProfileLink):
		return errSkipped
	}
	return &Error{Key: keyUndoInstructionsFailed, Status: http.StatusConflict}
}

// ---------------------------------------------------------------- tried, and the folder

// AssistantTried records that the person tried assistant id and it worked. It
// is a note of what the person did; there is nothing to take back. Twice is
// once. Only an assistant this program connected can be recorded.
func (e *Engine) AssistantTried(id api.AssistantID) (api.JournalResponse, error) {
	switch string(id) {
	case assistants.ClaudeCode, assistants.Codex, assistants.Antigravity:
	default:
		return api.JournalResponse{}, &Error{Key: keyAssistantNotAvail, Detail: string(id), Status: http.StatusBadRequest}
	}
	d := e.store.Get()
	connected := false
	for _, j := range activeEntries(d, kindConfigFile) {
		if j.Undo["assistant"] == string(id) || j.Params["assistant_id"] == string(id) {
			connected = true
		}
	}
	if !connected {
		return api.JournalResponse{}, &Error{Key: keyTriedNotConnected, Status: http.StatusConflict}
	}
	if len(d.BaseURL) == 0 {
		return api.JournalResponse{}, errNotReachable()
	}
	if t, ok := activeFor2(d, kindTried, string(id), d.BaseURL); !ok || t.ID == "" {
		en := e.newEntry(d.BaseURL, kindTried, string(id), "change.tried.done",
			map[string]string{"assistant": displayName(string(id)), "assistant_id": string(id)}, map[string]string{"assistant_id": string(id)})
		if _, err := e.appendEntry(en, nil); err != nil {
			return api.JournalResponse{}, err
		}
	}
	return e.Journal(), nil
}

// activeFor2 finds the active entry of kind for target on base.
func activeFor2(d state.Data, kind, target, base string) (state.Entry, bool) {
	for i := len(d.Journal) - 1; i >= 0; i-- {
		j := d.Journal[i]
		if j.Kind == kind && !j.Undone && j.Target == target && j.Undo["base_url"] == base {
			return j, true
		}
	}
	return state.Entry{}, false
}

// FolderOpen shows the working folder the program made in the system's file
// manager. The target is fixed (the folder named in this program's own notes
// under the home folder); nothing comes from the page.
func (e *Engine) FolderOpen() (api.OKResponse, error) {
	d := e.store.Get()
	e.mu.Lock()
	env := e.env
	e.mu.Unlock()
	wj, ok := workdirEntryFor(d, d.BaseURL)
	dir := filepath.Clean(wj.Undo["path"])
	if !ok || !isOwnFolderName(env.Home, dir) {
		return api.OKResponse{}, &Error{Key: keyFolderMissing, Status: http.StatusConflict}
	}
	if fi, err := os.Lstat(dir); err != nil || !fi.IsDir() {
		return api.OKResponse{}, &Error{Key: keyFolderMissing, Status: http.StatusConflict}
	}
	if err := e.openFolder(env, dir); err != nil {
		return api.OKResponse{}, &Error{Key: keyFolderOpenFailed, Status: http.StatusConflict, Params: map[string]string{"folder": dir}}
	}
	return api.OKResponse{OK: true}, nil
}

// workdirEntryFor is the newest active working-folder entry of the Home Assistant at
// base: each Home Assistant has a folder of its own (ha-config, ha-config-cabin ...).
func workdirEntryFor(d state.Data, base string) (state.Entry, bool) {
	var wj state.Entry
	ok := false
	if base == "" {
		return wj, false
	}
	for _, j := range activeEntries(d, kindWorkdir) {
		if j.Undo["base_url"] == base {
			wj, ok = j, true
		}
	}
	return wj, ok
}

// isOwnFolderName: dir sits directly below home and is named ha-config or ha-config-<suffix>.
func isOwnFolderName(home, dir string) bool {
	if filepath.Clean(filepath.Dir(dir)) != filepath.Clean(home) {
		return false
	}
	n := filepath.Base(dir)
	return n == workdirName || (strings.HasPrefix(n, workdirName+"-") && full.CheckSuffix(strings.TrimPrefix(n, workdirName)) == nil)
}

// activeInstructions is activeFor for an instructions file, for the block of one name suffix.
func activeInstructions(d state.Data, path, suffix string) (state.Entry, bool) {
	var found state.Entry
	ok := false
	for _, j := range activeEntries(d, kindInstructions) {
		if j.Undo["path"] == path && j.Undo["suffix"] == suffix {
			found, ok = j, true
		}
	}
	return found, ok
}

// clearTriedIn marks the "tried" notes of these assistants undone: the note belongs to one
// connection, and a new apply or an undo of the connection ends it.
func clearTriedIn(d *state.Data, ids ...string) {
	for i := range d.Journal {
		j := &d.Journal[i]
		if j.Kind == kindTried && !j.Undone && slices.Contains(ids, j.Target) {
			j.Undone = true
		}
	}
}

// ---------------------------------------------------------------- deleting the working folder

// fullLive: a login key or a profile block of the program is still in place for base: the
// working folder is then in use by the Full helper level.
func fullLive(d state.Data, base string) bool {
	for _, j := range d.Journal {
		if !j.Undone && (j.Kind == kindProfile || j.Kind == kindSSHKey) && j.Undo["base_url"] == base {
			return true
		}
	}
	return false
}

// FolderDelete deletes the working folder this program made, when the person asks. Only the
// folder named by the program's own journal entry (created by it, directly below the home
// folder under its fixed name, a real folder and no link) and only when Full access for it is
// not in place any more. The folder is first renamed to a sibling name: if that fails (something
// has it open) nothing was removed. Files marked read-only (git's own are, on Windows) are
// cleared first. Nothing comes from the caller.
func (e *Engine) FolderDelete() (api.OKResponse, error) {
	d := e.store.Get()
	e.mu.Lock()
	env := e.env
	e.mu.Unlock()
	home := filepath.Clean(env.Home)
	// the newest active entry of the working folder of the Home Assistant now connected, whatever
	// path it records: what it records is checked below
	wj, ok := workdirEntryFor(d, d.BaseURL)
	dir := filepath.Clean(wj.Undo["path"])
	if !ok {
		return api.OKResponse{}, &Error{Key: keyFolderMissing, Status: http.StatusConflict}
	}
	if wj.Undo["created"] != "true" || !isOwnFolderName(home, dir) {
		// not one this program made, or not where the program puts it: never touched
		return api.OKResponse{}, &Error{Key: keyFolderNotOurs, Status: http.StatusConflict, Params: map[string]string{"folder": dir}}
	}
	if fullLive(d, wj.Undo["base_url"]) {
		return api.OKResponse{}, &Error{Key: keyFolderLive, Status: http.StatusConflict, Params: map[string]string{"folder": dir}}
	}
	fi, err := os.Lstat(dir)
	if err != nil {
		return api.OKResponse{}, &Error{Key: keyFolderMissing, Status: http.StatusConflict}
	}
	if fi.Mode()&os.ModeSymlink != 0 || !fi.IsDir() {
		return api.OKResponse{}, &Error{Key: keyFolderNotOurs, Status: http.StatusConflict, Params: map[string]string{"folder": dir}}
	}
	busy := &Error{Key: keyFolderBusy, Status: http.StatusConflict, Params: map[string]string{"folder": dir}}
	var tb [4]byte
	_, _ = rand.Read(tb[:])
	tmp := dir + ".deleting-" + hex.EncodeToString(tb[:])
	if err := e.kit.renameFolder(dir, tmp); err != nil {
		return api.OKResponse{}, busy // something has it open: nothing was removed
	}
	if err := e.kit.removeFolder(tmp); err != nil {
		_ = e.kit.renameFolder(tmp, dir) // keep it where the person finds it; what is left is still the folder
		return api.OKResponse{}, busy
	}
	en := e.newEntry(wj.Undo["base_url"], kindWorkdirDeleted, dir, "change.workdir_deleted.done", map[string]string{"folder": dir}, map[string]string{"path": dir})
	_, _ = e.appendEntry(en, func(d *state.Data) {
		for i := range d.Journal[:len(d.Journal)-1] {
			x := &d.Journal[i]
			switch {
			case x.ID == wj.ID:
				markIn(d, x.ID, noteDeletedWithFolder) // the folder is gone: nothing offers to open it any more
			case x.Kind == kindHelpers && !x.Undone && filepath.Clean(x.Undo["path"]) == dir:
				markIn(d, x.ID, noteDeletedWithFolder) // the helper scripts went with it
			}
		}
	})
	return api.OKResponse{OK: true}, nil
}

// removeFolderClearingReadOnly removes dir with everything in it. Files and folders marked
// read-only (on Windows git's own files are) are made writable first. Links are removed, never followed.
func removeFolderClearingReadOnly(dir string) error {
	_ = filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.Type()&fs.ModeSymlink != 0 {
			return nil
		}
		if d.IsDir() {
			_ = os.Chmod(p, 0o700)
		} else {
			_ = os.Chmod(p, 0o600)
		}
		return nil
	})
	return os.RemoveAll(dir)
}

// isFolder reports whether a folder (not a link to one) sits at path.
func isFolder(path string) bool {
	fi, err := os.Lstat(path)
	return err == nil && fi.IsDir()
}
