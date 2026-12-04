package engine

import (
	"context"
	"errors"
	"net/http"
	"path/filepath"
	"strconv"

	"github.com/plainhome/ai-connector/internal/full"
	"github.com/plainhome/ai-connector/internal/state"
)

// Notes of an ssh_app undo (texts in engine.json).
const (
	noteSSHAppOtherKeys   = "engine.note.ssh_app_other_keys"
	noteSSHAppExisting    = "engine.note.ssh_app_existing"
	noteSSHAppKeyGone     = "engine.note.ssh_app_key_gone"
	noteSSHAppPortRemoved = "engine.note.ssh_app_port_removed"
)

// undoSSHKey deletes the key files while they are still the program's key;
// a key the user replaced or changed is left alone (changed since).
func (e *Engine) undoSSHKey(j state.Entry) error {
	k := full.Key{PrivatePath: j.Undo["private_path"], PublicPath: j.Undo["public_path"], Comment: j.Undo["comment"]}
	if k.PrivatePath == "" || k.PublicPath == "" || k.Comment == "" {
		return &Error{Key: keyUndoNotPossible, Status: http.StatusConflict}
	}
	err := e.kit.removeKey(k)
	if err != nil {
		if errors.Is(err, full.ErrChanged) {
			// the key is left alone, so is the file that goes with it
			return errSkipped
		}
		return &Error{Key: keyUndoSSHKeyFailed, Status: http.StatusConflict}
	}
	// the program's own known_hosts file goes with the key, on the same terms.
	// The key is gone by now: a failure here must not name it.
	if kh := j.Undo["known_hosts_path"]; kh != "" {
		if kerr := e.kit.removeKnownHosts(kh); kerr != nil {
			if errors.Is(kerr, full.ErrChanged) {
				return errSkipped
			}
			return &Error{Key: keyUndoKnownHostsFailed, Status: http.StatusConflict}
		}
	}
	// the program's own ssh settings file goes with the key, on the same terms
	if sc := j.Undo["ssh_config_path"]; sc != "" {
		if cerr := e.kit.removeSSHConfig(sc); cerr != nil {
			if errors.Is(cerr, full.ErrChanged) {
				return errSkipped
			}
			return &Error{Key: keyUndoSSHConfigFailed, Status: http.StatusConflict}
		}
	}
	// the folder the program made for the key goes too, but only while it is empty
	if dir := j.Undo["ssh_dir_created"]; dir != "" && filepath.Dir(k.PrivatePath) == dir {
		_ = full.RemoveEmptyDir(dir)
	}
	return nil
}

// undoProfile takes the block out of ~/.profile, or deletes a file the
// program created that holds nothing else. A block the user edited since (a
// different fingerprint), a damaged block or a profile that became a link is
// left alone (changed since).
func (e *Engine) undoProfile(j state.Entry) error {
	path := j.Undo["path"]
	if path == "" {
		return &Error{Key: keyUndoNotPossible, Status: http.StatusConflict}
	}
	_, err := e.kit.profileRemove(path, profileSuffixOf(j), j.Undo["created"] == "true", j.Undo["block_fp"], e.now())
	switch {
	case err == nil:
		return nil // removed, or already gone
	case errors.Is(err, full.ErrChanged), errors.Is(err, full.ErrProfileDamaged), errors.Is(err, full.ErrProfileLink):
		return errSkipped
	}
	return &Error{Key: keyUndoProfileFailed, Status: http.StatusConflict}
}

// undoSSHApp removes exactly our key line (found by its comment). An app the
// program installed is uninstalled when nobody added a key or a password
// since; any other app is never uninstalled, only restarted when running so
// it drops the key.
func (e *Engine) undoSSHApp(ctx context.Context, s homeAssistant, j state.Entry) error {
	slug := j.Undo["slug"]
	if slug == "" {
		slug = sshAppSlug
	}
	info, err := s.AddonInfo(ctx, slug)
	if err != nil {
		if keyOfErr(err) == keyFullNeedsSupervisor {
			// this Home Assistant has no Supervisor: the app cannot be reached here
			return &Error{Key: keyUndoNoSupervisor, Status: http.StatusConflict}
		}
		return err
	}
	if !info.Installed {
		return nil // already gone
	}
	comment := j.Undo["comment"]
	lines, listOK := appKeysStrict(info.Options)
	if !listOK {
		// authorized_keys is not a list of strings: not ours to rewrite
		return &doneWithNote{note: noteSSHAppKeyGone}
	}
	var rest []string
	ours := false
	for _, l := range lines {
		switch {
		case comment != "" && lineComment(l) == comment:
			ours = true
		case len(l) > 0:
			rest = append(rest, l)
		}
	}
	installedByUs := j.Undo["installed"] == "true"
	if !installedByUs && j.Undo["key_added"] == "false" {
		// a row that only started the app or gave it a port: undo does not
		// stop an app or take a port back, and the key line belongs to an
		// earlier entry
		return &doneWithNote{note: noteSSHAppExisting}
	}
	if installedByUs && j.Undo["configured"] != "true" && !ours {
		// installed by this program, but its options were never set: still a
		// fresh install unless someone added a key or a password
		if len(rest) == 0 && appPassword(info.Options) == "" {
			return s.AddonUninstall(ctx, slug)
		}
		return &doneWithNote{note: noteSSHAppOtherKeys}
	}
	if !ours {
		// our line is not in the app (the user removed it, or uninstalled
		// and installed the app again): the app is the user's, left alone
		return &doneWithNote{note: noteSSHAppKeyGone}
	}
	if installedByUs && len(rest) == 0 && appPassword(info.Options) == "" {
		return s.AddonUninstall(ctx, slug)
	}
	note := noteSSHAppExisting
	if installedByUs {
		note = noteSSHAppOtherKeys
	}
	// The app's own start script refuses to start with a port and neither a
	// key nor a password. When this program gave the app its port and the app
	// would be left with neither, the port goes back in the same request.
	port, _ := strconv.Atoi(j.Undo["port"])
	removePort := !installedByUs && j.Undo["port_added"] == "true" && port > 0 &&
		len(rest) == 0 && appPassword(info.Options) == "" && appPort(info.Network) == port
	if removePort {
		note = noteSSHAppPortRemoved
	}
	if err := s.AddonConfigure(ctx, slug, undoAppBody(info.Options, rest, removePort)); err != nil {
		return err
	}
	if info.State == "started" {
		if err := s.AddonRestart(ctx, slug); err != nil {
			return err
		}
	}
	return &doneWithNote{note: note}
}

func keyOfErr(err error) string {
	var ee *Error
	if errors.As(err, &ee) {
		return ee.Key
	}
	return ""
}

// undoAppBody is the request of an undo that takes our key line out of the
// app: the options without it and, with removePort, the network without the
// port this program gave it (a null value, as the Supervisor's own API takes
// it to remove a mapping).
func undoAppBody(opts map[string]any, rest []string, removePort bool) map[string]any {
	body := map[string]any{"options": withKeys(opts, rest)}
	if removePort {
		body["network"] = map[string]any{"22/tcp": nil}
	}
	return body
}
