package engine

import (
	"context"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/plainhome/ai-connector/internal/api"
	"github.com/plainhome/ai-connector/internal/assistants"
	"github.com/plainhome/ai-connector/internal/state"
)

// Undo outcomes, chosen once and kept for every kind:
//   - already gone or already back as it was (token deleted, entry removed,
//     entity no longer exposed, file entry absent): ok true, marked undone;
//   - changed by the user to something else since (MCP scope no longer
//     Assist, backup schedule/agents changed, our config entry now holds
//     another URL): nothing done, ok false with engine.undo_skipped_changed,
//     marked undone with that note in params.undo_note so it is not retried;
//   - a Home Assistant part of an entry made on ANOTHER instance than the one
//     now chosen: nothing done, ok false with engine.undo_other_host, NOT
//     marked undone (sign in to that instance to undo it; the entry's
//     params.address names it);
//   - a Home Assistant part with nobody signed in: ok false with
//     engine.not_signed_in, left for retry;
//   - the safety backup: never undone (engine.undo_safety_backup when asked);
//   - a superseded config write (a newer write of the same file carries the
//     undo): asked explicitly → engine.undo_superseded; settled together
//     with the newer entry.
//
// No journal kind mixes a file part and a Home Assistant part: config_file,
// ssh_key and profile entries are file-only (undone on any instance, with or
// without sign-in), all other kinds are Home Assistant-only. So an entry is
// never "partly undone". The working folder (workdir) is kept like the
// safety backup: never undone (design 5.2a). The same holds for the copy of
// the safety backup on this computer (backup_copy).
var undoable = map[string]bool{kindToken: true, kindConfigFile: true, kindMcpEntry: true, kindMcpScope: true, kindExpose: true, kindBackups: true,
	kindSSHKey: true, kindSSHApp: true, kindProfile: true, kindInstructions: true}

func needsHA(kind string) bool {
	switch kind {
	case kindConfigFile, kindSSHKey, kindProfile, kindWorkdir, kindBackupCopy, kindKitProof, kindInstructions, kindTried, kindHelpers, kindWorkdirDeleted:
		return false
	}
	return true
}

// errSkipped is returned by an undo step when the user changed the thing.
var errSkipped = &Error{Key: keyUndoSkipped, Status: http.StatusConflict}

const undoTimeout = 5 * time.Minute

// Undo reverts the journal entries ids, newest first. An empty list means
// every entry that is not undone yet (the safety backup excluded). It blocks
// and is not cut short by a cancelled request.
func (e *Engine) Undo(ctx context.Context, ids []string) (api.UndoResponse, error) {
	if err := e.beginLong(); err != nil {
		return api.UndoResponse{}, err
	}
	var out api.UndoResponse
	func() {
		defer e.endLong()
		lctx, cancel := e.longCtx(ctx, undoTimeout)
		defer cancel()
		out = e.undoLocked(lctx, ids)
	}()
	e.notifyState()
	return out, nil
}

func (e *Engine) undoLocked(ctx context.Context, ids []string) api.UndoResponse {
	d := e.store.Get()
	base := d.BaseURL
	want := map[string]bool{}
	for _, id := range ids {
		want[id] = true
	}
	known := map[string]bool{}
	for _, j := range d.Journal {
		known[j.ID] = true
	}
	out := api.UndoResponse{Results: []api.UndoResult{}}
	for _, id := range ids {
		if !known[id] {
			out.Results = append(out.Results, api.UndoResult{ID: id, OK: false, Error: keyUnknownJournal})
		}
	}
	e.mu.Lock()
	s := e.sess
	e.mu.Unlock()
	if s != nil && s.BaseURL() != base {
		s = nil
	}
	// N4: an entry this undo is about to delete is never widened first.
	deleting := map[string]bool{}
	for _, j := range d.Journal {
		if j.Kind == kindMcpEntry && !j.Undone && j.Undo["base_url"] == base && (len(ids) == 0 || want[j.ID]) {
			deleting[j.Undo["entry_id"]] = true
		}
	}
	backupsUndone := false
	for i := len(d.Journal) - 1; i >= 0; i-- {
		j := d.Journal[i]
		if len(ids) == 0 {
			if j.Undone || !undoable[j.Kind] || j.Undo["superseded"] == "true" {
				continue
			}
			if needsHA(j.Kind) && j.Undo["base_url"] != base {
				// another instance's change: reported, not touched
				out.Results = append(out.Results, api.UndoResult{ID: j.ID, Error: keyUndoOtherHost})
				continue
			}
		} else if !want[j.ID] {
			continue
		}
		r := api.UndoResult{ID: j.ID}
		switch {
		case j.Undone:
			r.OK = true
		case j.Kind == kindSafetyBackup:
			r.Error = keyUndoSafetyBackup
		case j.Kind == kindWorkdir, j.Kind == kindHelpers:
			r.Error = keyUndoWorkdir
		case j.Kind == kindWorkdirDeleted:
			r.Error = keyUndoKitProof // a note of what the person asked for; nothing to take back
		case j.Kind == kindKitProof:
			r.Error = keyUndoKitProof // a record of what the person did; nothing to take back
		case j.Kind == kindTried:
			r.Error = keyUndoKitProof // a note of what the person did; nothing to take back
		case j.Kind == kindBackupCopy:
			r.Error = keyUndoBackupCopy // the copy is never deleted or touched
		case !undoable[j.Kind]:
			r.Error = keyUndoNotPossible
		case j.Kind == kindConfigFile && j.Undo["superseded"] == "true":
			r.Error = keyUndoSuperseded
		case needsHA(j.Kind) && j.Undo["base_url"] != base:
			r.Error = keyUndoOtherHost
		case needsHA(j.Kind) && s == nil:
			r.Error = keyNotSignedIn
		case j.Kind == kindMcpScope && deleting[j.Undo["entry_id"]]:
			// the entry goes away in this undo: leave it narrow until then
			r.OK = e.settle(j, "") == nil
			if !r.OK {
				r.Error = keyStateStale
			}
		default:
			err := e.undoOne(ctx, s, j)
			var dn *doneWithNote
			switch {
			case err == nil:
				r.OK = e.settle(j, "") == nil
				if !r.OK {
					r.Error = keyStateStale
				}
			case errors.As(err, &dn):
				if dn.copy != "" {
					_ = e.store.Update(func(d *state.Data) {
						for k := range d.Journal {
							if d.Journal[k].ID == j.ID {
								d.Journal[k].Undo["undo_copy"] = dn.copy
							}
						}
					})
				}
				r.OK = e.settle(j, dn.note) == nil
				if !r.OK {
					r.Error = keyStateStale
				}
			case err == errSkipped:
				r.Error = keyUndoSkipped
				_ = e.settle(j, keyUndoSkipped)
			default:
				r.Error = e.fail(err).Key
			}
			if j.Kind == kindBackups && (err == nil || err == errSkipped || dn != nil) {
				backupsUndone = true
			}
		}
		out.Results = append(out.Results, r)
	}
	// the note that an assistant was tried belongs to one connection: undoing the connection ends it
	var gone []string
	for _, r := range out.Results {
		for _, j := range d.Journal {
			if j.ID != r.ID || !(r.OK || r.Error == keyUndoSkipped) {
				continue
			}
			switch {
			case j.Kind == kindConfigFile && j.Undo["assistant"] != "":
				gone = append(gone, j.Undo["assistant"])
			case j.Kind == kindToken && j.Target != shellTarget && r.OK:
				gone = append(gone, j.Target)
			}
		}
	}
	if len(gone) > 0 {
		_ = e.store.Update(func(d *state.Data) { clearTriedIn(d, gone...) })
	}
	e.truthAboutTokens(d, out.Results)
	e.cleanCopies()
	_ = e.store.Update(func(d *state.Data) {
		if d.BaseURL != base {
			return
		}
		active := func(kinds ...string) bool {
			for _, j := range d.Journal {
				if !j.Undone && slices.Contains(kinds, j.Kind) && j.Undo["base_url"] == base {
					return true
				}
			}
			return false
		}
		if !active(kindToken, kindConfigFile, kindMcpEntry, kindMcpScope, kindExpose, kindSSHKey, kindSSHApp, kindProfile) && stepStatus(*d, api.StepConnect) == api.StatusDone {
			setStep(d, api.StepConnect, api.StatusTodo)
			setStep(d, api.StepDone, api.StatusTodo)
		}
		if backupsUndone && !active(kindBackups) && stepStatus(*d, api.StepBackups) == api.StatusDone {
			setStep(d, api.StepBackups, api.StatusTodo)
			setStep(d, api.StepDone, api.StatusTodo)
		}
		// Undo is offered on Done and its result is shown there, with Finish:
		// the user stays on Done. From any other later step, back to Connect.
		if d.Current != string(api.StepDone) && stepIndex(api.StepID(d.Current)) > stepIndex(api.StepConnect) && !finished(stepStatus(*d, api.StepConnect)) {
			d.Current = string(api.StepConnect)
		}
	})
	return *out.Normalize()
}

// truthAboutTokens runs after every entry of this undo was handled. The
// config-file notes and errors say "the access token is cancelled"; that is
// true only if no token entry of that assistant is still active (its own
// undo may have failed, or not run: not signed in, another host). Where one
// is, the note or error is switched to its "token still works" form (I5).
func (e *Engine) truthAboutTokens(before state.Data, results []api.UndoResult) {
	byID := map[string]state.Entry{}
	for _, j := range before.Journal {
		byID[j.ID] = j
	}
	after := e.store.Get()
	live := func(assistant string) bool {
		for _, j := range after.Journal {
			if j.Kind == kindToken && !j.Undone && j.Target == assistant {
				return true
			}
		}
		return false
	}
	var switchNotes []string
	for i := range results {
		j, ok := byID[results[i].ID]
		if !ok || j.Kind != kindConfigFile || !live(j.Undo["assistant"]) {
			continue
		}
		switch results[i].Error {
		case keyUndoConfigMarkers, keyUndoConfigShape, keyUndoConfigFailed:
			results[i].Error += tokenLiveSuffix
		case "":
			switchNotes = append(switchNotes, j.ID)
		}
	}
	_ = e.store.Update(func(d *state.Data) {
		for k := range d.Journal {
			x := &d.Journal[k]
			switch {
			case slices.Contains(switchNotes, x.ID) && x.Params["undo_note"] == noteCopiesKept:
				x.Params["undo_note"] = noteCopiesTokenLive
			case x.Kind == kindConfigFile && x.Params["undo_note"] == noteCopiesTokenLive && !live(x.Undo["assistant"]):
				// a later undo did cancel the token: the normal note is true now (e)
				x.Params["undo_note"] = noteCopiesKept
			}
		}
	})
}

// cleanCopies deletes the dated copies this program made of a settings file
// once undo has put that file back (note copies_kept: our entry removed,
// the user's own entry, if any, restored) AND the assistant's token is
// cancelled (truthAboutTokens leaves copies_kept only then). Only paths this
// program journalled are touched, each re-checked by internal/assistants. A
// copy that fails a check is left alone and named in the note. Sidecars are
// never touched here (restore consumes them).
func (e *Engine) cleanCopies() {
	d := e.store.Get()
	list := e.assistantList()
	type result struct {
		note, kept string
	}
	done := map[string]result{}
	for _, j := range d.Journal {
		if j.Kind != kindConfigFile || !j.Undone || j.Params["undo_note"] != noteCopiesKept || j.Undo["copies_cleaned"] == "true" {
			continue
		}
		path := j.Undo["path"]
		var a assistants.Assistant
		found := false
		for _, x := range list {
			if x.ID == j.Undo["assistant"] && x.ConfigPath == path {
				a, found = x, true
			}
		}
		if !found {
			continue
		}
		var copies []string
		for _, x := range d.Journal {
			if x.Kind == kindConfigFile && x.Undo["path"] == path && x.Undo["assistant"] == a.ID {
				for _, c := range []string{x.Params["backup_file"], x.Undo["undo_copy"]} {
					if c != "" && !slices.Contains(copies, c) {
						copies = append(copies, c)
					}
				}
			}
		}
		res := result{note: noteCopiesRemoved}
		for _, c := range copies {
			if _, err := os.Lstat(c); errors.Is(err, os.ErrNotExist) {
				continue // already gone
			}
			if err := e.files.DeleteCopy(a, c); err != nil && res.kept == "" {
				res = result{note: noteCopiesPartlyKept, kept: c}
			}
		}
		done[j.ID] = res
	}
	if len(done) == 0 {
		return
	}
	_ = e.store.Update(func(d *state.Data) {
		for k := range d.Journal {
			x := &d.Journal[k]
			if r, ok := done[x.ID]; ok {
				x.Undo["copies_cleaned"] = "true"
				x.Params["undo_note"] = r.note
				if r.kept != "" {
					x.Params["kept_copy"] = r.kept
				}
			}
		}
	})
}

// settle marks j undone; for a config write it also settles the earlier
// writes of the same file it superseded, in the same update.
func (e *Engine) settle(j state.Entry, note string) error {
	return e.store.Update(func(d *state.Data) {
		markIn(d, j.ID, note)
		if j.Kind != kindConfigFile {
			return
		}
		for i := range d.Journal {
			x := &d.Journal[i]
			if x.Kind == kindConfigFile && !x.Undone && x.Undo["superseded"] == "true" && x.Undo["path"] == j.Undo["path"] {
				x.Undone = true
			}
		}
	})
}

func (e *Engine) undoOne(ctx context.Context, s homeAssistant, j state.Entry) error {
	switch j.Kind {
	case kindToken:
		return e.undoToken(ctx, s, j)
	case kindConfigFile:
		return e.undoConfig(j)
	case kindMcpEntry:
		ids, err := s.McpEntries(ctx)
		if err != nil {
			return err
		}
		if !slices.Contains(ids, j.Undo["entry_id"]) {
			return nil // already gone
		}
		return s.DeleteMcpEntry(ctx, j.Undo["entry_id"])
	case kindMcpScope:
		return e.undoScope(ctx, s, j)
	case kindExpose:
		return e.undoExpose(ctx, s, j)
	case kindBackups:
		return e.undoBackups(ctx, s, j)
	case kindSSHKey:
		return e.undoSSHKey(j)
	case kindProfile:
		return e.undoProfile(j)
	case kindInstructions:
		return e.undoInstructions(j)
	case kindSSHApp:
		return e.undoSSHApp(ctx, s, j)
	}
	return &Error{Key: keyUndoNotPossible, Status: http.StatusBadRequest}
}

// undoToken always deletes the token if Home Assistant still has it: dated
// copies of config files can still hold it.
func (e *Engine) undoToken(ctx context.Context, s homeAssistant, j state.Entry) error {
	list, err := s.ListTokens(ctx)
	if err != nil {
		return err
	}
	id := j.Undo["refresh_token_id"]
	for _, t := range list {
		if t.ID == id {
			return s.DeleteToken(ctx, id)
		}
	}
	return nil
}

// doneWithNote: undone, but something the user should know is recorded as
// the entry's undo_note (a text key using the entry's params).
type doneWithNote struct {
	note string
	copy string // a dated copy made by this undo (config files), journalled
}

func (d *doneWithNote) Error() string { return d.note }

// Notes and failures of a config-file undo (the entry's params carry file,
// backup_file and previous_file for the texts).
const (
	noteCopiesKept       = "engine.note.copies_kept"
	noteCopiesTokenLive  = "engine.note.copies_kept_token_live"
	noteCopiesRemoved    = "engine.note.copies_removed"
	noteCopiesPartlyKept = "engine.note.copies_partly_kept"
	tokenLiveSuffix      = ".token_live"
	notePreviousNotBack  = "engine.note.previous_not_restored"
	notePreviousMissing  = "engine.note.previous_missing"
	keyUndoConfigMarkers = "engine.undo_config.unexpected_markers"
	keyUndoConfigShape   = "engine.undo_config.unsupported_shape"
	keyUndoConfigFailed  = "engine.undo_config.failed"
)

// previousOK: the journalled sidecar path sits beside the config and has the
// name Write gives a sidecar (the assistants package checks again).
func previousOK(cfg, prev string) bool {
	return filepath.IsAbs(prev) && filepath.Dir(filepath.Clean(prev)) == filepath.Dir(filepath.Clean(cfg)) &&
		strings.HasPrefix(filepath.Base(prev), filepath.Base(cfg)+".plainhome-ai-connector-previous-")
}

// undoConfig removes our entry only if it is still the one we wrote: an entry
// the user has since replaced by hand (another URL) is left alone. Every
// outcome is a true sentence: copies kept (they hold the revoked token), the
// user's saved entry put back or not and where it is.
func (e *Engine) undoConfig(j state.Entry) error {
	path := j.Undo["path"]
	for _, a := range e.assistantList() {
		if a.ID != j.Undo["assistant"] || a.ConfigPath != path {
			continue
		}
		info, err := e.files.Inspect(a)
		if err != nil {
			return undoConfigErr(err)
		}
		prev := j.Undo["previous_path"]
		if !info.Present && prev == "" {
			return nil // already gone, nothing to put back
		}
		if info.Present {
			if u := j.Undo["url"]; u != "" && info.URL != u {
				return errSkipped
			}
			// a token typed into our entry by hand: the entry is the user's
			// now and stays (G2). Entries journalled before the fingerprint
			// existed keep the URL-only check.
			if fp, ok := j.Undo["token_fp"]; ok && fp != "" && info.TokenFingerprint != fp {
				return errSkipped
			}
		}
		note := noteCopiesKept
		if prev != "" && !previousOK(path, prev) {
			prev, note = "", notePreviousMissing
		}
		rr, err := e.files.Remove(a, removeOptions{DropContainer: j.Undo["created_container"] == "true",
			RestoreFrom: prev, Now: e.now()})
		var ae *assistants.Error
		if errors.As(err, &ae) && ae.Key == assistants.KeyPreviousMissing && prev != "" {
			// the saved entry cannot be read: still remove ours (its token is
			// revoked by the same undo) and say the user's entry is not back
			note = notePreviousMissing
			rr, err = e.files.Remove(a, removeOptions{DropContainer: j.Undo["created_container"] == "true", Now: e.now()})
		}
		if err != nil {
			return undoConfigErr(err)
		}
		changed := rr.Changed
		if prev != "" && !changed {
			// ours was already gone: the package did not put the saved entry
			// back, and the sidecar stays (A1)
			note = notePreviousNotBack
		}
		// the copy the removal made is journalled so a clean undo can delete it
		return &doneWithNote{note: note, copy: rr.BackupPath}
	}
	return &Error{Key: keyUndoFileUnknown, Status: http.StatusConflict}
}

// undoConfigErr turns a refusal of the assistants package during undo into a
// sentence that is true in undo's situation (the entry stays; its token is
// revoked by the same undo).
func undoConfigErr(err error) error {
	var ae *assistants.Error
	if !errors.As(err, &ae) {
		return err
	}
	switch ae.Key {
	case assistants.KeyUnexpectedMarkers:
		return &Error{Key: keyUndoConfigMarkers, Status: http.StatusConflict}
	case assistants.KeyUnsupportedShape:
		return &Error{Key: keyUndoConfigShape, Status: http.StatusConflict}
	}
	return &Error{Key: keyUndoConfigFailed, Detail: ae.Key, Status: http.StatusConflict}
}

func (e *Engine) undoScope(ctx context.Context, s homeAssistant, j state.Entry) error {
	id := j.Undo["entry_id"]
	ids, err := s.McpEntries(ctx)
	if err != nil {
		return err
	}
	if !slices.Contains(ids, id) {
		return nil // the entry is gone (deleted by the mcp_entry undo or the user)
	}
	cur, err := s.ReadMcpScope(ctx, id)
	if err != nil {
		return err
	}
	if cur.kind() != "assist" {
		return errSkipped
	}
	prev := mcpScope{AllAPIs: j.Undo["all_llm_apis"] == "true", RequireAdmin: j.Undo["require_admin"] == "true",
		ReadOnly: j.Undo["read_only"] == "true", HasReadOnly: j.Undo["has_read_only"] == "true"}
	if v := j.Undo["llm_hass_api"]; v != "" {
		prev.APIs = strings.Split(v, ",")
	}
	return s.SetMcpScope(ctx, id, prev)
}

// undoExpose un-exposes the entities this entry exposed that are still
// exposed; ones the user has since un-exposed are already as before.
func (e *Engine) undoExpose(ctx context.Context, s homeAssistant, j state.Entry) error {
	ents, err := s.Entities(ctx)
	if err != nil {
		return err
	}
	exposed := map[string]bool{}
	for _, en := range ents {
		exposed[en.ID] = en.Exposed
	}
	var back []string
	for _, id := range splitList(j.Undo["entities"]) {
		if exposed[id] {
			back = append(back, id)
		}
	}
	if len(back) == 0 {
		return nil
	}
	return s.SetExposed(ctx, back, false)
}

// undoBackups restores what enableBackups changed: schedule, agents, the
// "configured" flag and, if the engine set it, retention. The encryption key
// stays (backups made with it need it). If Home Assistant already shows the
// previous values (an attempt that never reached it), there is nothing to
// do; if the user changed the settings since, they are left alone.
func (e *Engine) undoBackups(ctx context.Context, s homeAssistant, j state.Entry) error {
	cfg, err := s.BackupConfig(ctx)
	if err != nil {
		return err
	}
	keyNote := func(err error) error {
		if err == nil && j.Undo["password_set"] == "true" && j.Undo["key_removed"] != "true" && cfg.HasPassword {
			return &doneWithNote{note: noteBackupsKeyKept} // says where the key is (d)
		}
		return err
	}
	if cfg.Recurrence == orNever(j.Undo["prev_recurrence"]) && strings.Join(sorted(cfg.AgentIDs), ",") == strings.Join(sorted(splitList(j.Undo["prev_agents"])), ",") {
		return keyNote(nil)
	}
	if !matchesOurs(cfg, j) {
		return errSkipped
	}
	u := previousUpdate(j, false)
	if u.Retention != nil && !(cfg.RetentionDays == nil && cfg.RetentionCopies != nil && *cfg.RetentionCopies == BackupCopiesKept) {
		u.Retention = nil // the user changed retention since: left as it is (m4)
	}
	return keyNote(s.UpdateBackupConfig(ctx, u))
}

func orNever(r string) string {
	if r == "" {
		return "never"
	}
	return r
}
