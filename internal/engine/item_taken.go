package engine

import (
	"path/filepath"

	"github.com/plainhome/ai-connector/internal/assistants"
	"github.com/plainhome/ai-connector/internal/full"
	"github.com/plainhome/ai-connector/internal/state"
)

// entryNameOf is the server name a config_file journal entry wrote. Entries
// from before named entries (no "entry_name") wrote the plain name.
func entryNameOf(undo map[string]string) string {
	if n := undo["entry_name"]; n != "" {
		return n
	}
	return assistants.ServerName
}

// ownedNames: the config file path + entry name pairs a not-undone journal
// entry says the program wrote for base ("" base = any Home Assistant).
func ownedNames(d state.Data, base string) map[string]bool {
	out := map[string]bool{}
	for _, j := range d.Journal {
		if j.Kind != kindConfigFile || j.Undone || (base != "" && j.Undo["base_url"] != base) {
			continue
		}
		out[j.Undo["path"]+"\x00"+entryNameOf(j.Undo)] = true
	}
	return out
}

// itemTaken reports, for a name suffix, whether the program's items for the
// Home Assistant at base would collide with something it did not make for
// that Home Assistant: an assistant entry called "homeassistant" plus the
// suffix in any assistant's settings file, a function ha_ssh<u> or a variable
// HA_TOKEN<U> in ~/.profile (outside a block the program wrote for base), the
// key file ~/.ssh/ha<suffix>, or a non-empty folder ~/ha-config<suffix>. Each
// is a collision unless the journal says the program made it for base.
func (e *Engine) itemTaken(base string) func(suffix string) bool {
	return func(suffix string) bool {
		return e.entryTaken(base, suffix) || e.profileTaken(base, suffix) || e.keyTaken(base, suffix) || e.folderTaken(base, suffix)
	}
}

func (e *Engine) entryTaken(base, suffix string) bool {
	name := assistants.ServerName + suffix
	mine := ownedNames(e.store.Get(), base)
	for _, a := range e.assistantList() {
		if !a.Supported || a.ConfigPath == "" {
			continue
		}
		names, err := e.files.Names(a)
		if err != nil {
			continue // an unreadable file is reported by the plan itself
		}
		for _, n := range names {
			if n == name && !mine[a.ConfigPath+"\x00"+name] {
				return true
			}
		}
	}
	return false
}

func (e *Engine) homeDir() string {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.env.Home
}

// profileTaken: the profile defines the helper's names outside the program's own
// block, or holds a block of the program's markers that is not journaled for base
// and is either not of the shape the program writes or written for another
// address (an older build's block of another Home Assistant).
func (e *Engine) profileTaken(base, suffix string) bool {
	home := e.homeDir()
	if home == "" {
		return false
	}
	path := filepath.Join(home, profileName)
	if full.ProfileDefines(path, suffix) {
		return true
	}
	info, err := e.kit.profileInspect(path, suffix)
	if err != nil || !info.HasBlock {
		return false
	}
	for _, j := range activeEntries(e.store.Get(), kindProfile) {
		if j.Undo["path"] == path && profileSuffixOf(j) == suffix && j.Undo["base_url"] == base {
			return false
		}
	}
	// an own-shape block for this same address is the program's, whoever's notes know it
	return !info.OwnShape || (info.URL != "" && info.URL != base)
}

// keyTaken: ~/.ssh/ha<suffix> (or its .pub) exists and the journal does not say the
// program made it for base.
func (e *Engine) keyTaken(base, suffix string) bool {
	home := e.homeDir()
	if home == "" {
		return false
	}
	p := filepath.Join(home, sshDirName, keyNames[0]+suffix)
	if fileGone(p) && fileGone(p+".pub") {
		return false
	}
	for _, j := range activeEntries(e.store.Get(), kindSSHKey) {
		if j.Undo["private_path"] == p && j.Undo["base_url"] == base {
			return false
		}
	}
	return true
}

// folderTaken: ~/ha-config<suffix> holds something and is not the program's copy for base.
func (e *Engine) folderTaken(base, suffix string) bool {
	home := e.homeDir()
	if home == "" {
		return false
	}
	dir := filepath.Join(home, workdirName+suffix)
	if ws, err := e.kit.workdirState(dir); err == nil && ws != full.DirInUse {
		return false
	}
	_, ours := activeFor2(e.store.Get(), kindWorkdir, dir, base)
	return !ours
}
