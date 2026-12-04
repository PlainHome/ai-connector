// Package state holds the wizard's state file and the journal of changes.
// The file is state.json in a 0700 directory, mode 0600, always written
// atomically. No secret is ever stored here; see ContainsSecretShape.
package state

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"
)

// Data is the whole persisted state.
type Data struct {
	Lang string `json:"lang"`
	// Theme is "system", "light" or "dark"; empty in an older file means "system".
	Theme   string `json:"theme,omitempty"`
	BaseURL string `json:"base_url,omitempty"`
	// BaseHow says how the address was chosen: "found" (the program found the
	// instance by search or by the standard names) or "typed" (the person typed
	// it, or an older state file that does not say). A found instance's name is
	// never followed to an address outside the home network.
	BaseHow string `json:"base_how,omitempty"`
	// InstallWay and InstallPage are the place in the install step: which way
	// ("pi", "minipc", "vm"; empty for none) and which of its pages. Nothing else.
	InstallWay  string `json:"install_way,omitempty"`
	InstallPage int    `json:"install_page,omitempty"`
	// InstallID is six random characters made once, not secret. It is part of the
	// name of the Full level's access key, so that two computers with the same
	// name never take each other's key.
	InstallID string `json:"install_id,omitempty"`
	// User is a short fingerprint (a hash) of the Home Assistant user whose check last
	// passed: the id Home Assistant gives, or the name when there is no id. Never the name.
	User    string            `json:"user,omitempty"`
	Current string            `json:"current"`
	Steps   map[string]string `json:"steps"`
	Journal []Entry           `json:"journal"`
	// Suffixes maps a Home Assistant's address to the name suffix its per-machine
	// items carry ("", "-cabin", "-2"). Stored by the first apply for that address;
	// chosen again only while no item of the program carries it and it is taken.
	Suffixes map[string]string `json:"suffixes,omitempty"`
	// InstallSeen are the keys of the Home Assistants the program could see when an
	// install way began; InstallSeenOK is false when that search failed (then nothing
	// is marked "old" and nothing is "new" just for being absent from it).
	InstallSeen   []string `json:"install_seen,omitempty"`
	InstallSeenOK bool     `json:"install_seen_ok,omitempty"`
	// InstallNew are the keys of the Home Assistants the program saw being set up
	// (the first-time steps open) during this way: evidence that they are new.
	InstallNew []string `json:"install_new,omitempty"`
}

// Entry is one journalled change. Undo holds what undoing needs (ids, previous
// values), never a secret.
type Entry struct {
	ID     string            `json:"id"`
	Time   string            `json:"time"`
	Kind   string            `json:"kind"`
	Target string            `json:"target"`
	Text   string            `json:"text"`
	Params map[string]string `json:"params,omitempty"`
	Undo   map[string]string `json:"undo,omitempty"`
	Undone bool              `json:"undone"`
}

// CorruptWarning says an unreadable state.json was moved aside and the store
// started fresh. The caller should show it to the user.
type CorruptWarning struct {
	MovedTo string // path of the preserved file
	Cause   string
}

func (w *CorruptWarning) Error() string {
	return fmt.Sprintf("state file was unreadable (%s); kept as %s and started fresh", w.Cause, w.MovedTo)
}

// Store is safe for concurrent use.
type Store struct {
	mu      sync.Mutex
	path    string
	data    Data
	warning *CorruptWarning
	write   func(path string, b []byte) error // replaced in tests
}

const fileName = "state.json"

// Open creates dir (0700) if needed and loads dir/state.json. A corrupt file is
// renamed to state.json.corrupt-<timestamp> and Warning() reports it.
func Open(dir string) (*Store, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, fmt.Errorf("state: create dir: %w", err)
	}
	_ = os.Chmod(dir, 0o700)
	if stale, _ := filepath.Glob(filepath.Join(dir, ".state-*.tmp")); stale != nil {
		for _, f := range stale {
			_ = os.Remove(f)
		}
	}
	s := &Store{path: filepath.Join(dir, fileName), write: writeAtomic}
	s.data = fresh()
	b, err := os.ReadFile(s.path)
	switch {
	case errors.Is(err, os.ErrNotExist):
		return s, nil
	case err != nil:
		return nil, fmt.Errorf("state: read: %w", err)
	}
	var d Data
	if err := json.Unmarshal(b, &d); err != nil {
		aside := fmt.Sprintf("%s.corrupt-%s", s.path, time.Now().UTC().Format("20060102T150405.000000000Z"))
		if rerr := os.Rename(s.path, aside); rerr != nil {
			return nil, fmt.Errorf("state: corrupt file could not be set aside: %w", rerr)
		}
		s.warning = &CorruptWarning{MovedTo: aside, Cause: "invalid JSON"}
		return s, nil
	}
	normalize(&d)
	s.data = d
	return s, nil
}

func fresh() Data {
	return Data{Lang: "en", Theme: "system", Current: "welcome", Steps: map[string]string{}, Journal: []Entry{}}
}

func normalize(d *Data) {
	if d.Lang == "" {
		d.Lang = "en"
	}
	if d.Theme != "light" && d.Theme != "dark" {
		d.Theme = "system" // empty (older file), or a value nobody can choose
	}
	if d.Current == "" {
		d.Current = "welcome"
	}
	if d.Steps == nil {
		d.Steps = map[string]string{}
	}
	if d.Journal == nil {
		d.Journal = []Entry{}
	}
}

// Warning returns the corrupt-file warning from Open, or nil.
func (s *Store) Warning() *CorruptWarning { return s.warning }

// Get returns a deep copy of the current data.
func (s *Store) Get() Data {
	s.mu.Lock()
	defer s.mu.Unlock()
	return clone(s.data)
}

// Update applies fn to a copy, persists it atomically, and only then makes it
// current. On any error the old file and the in-memory data are unchanged.
// Journal entries added through fn are checked like Append checks them.
func (s *Store) Update(fn func(*Data)) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.updateLocked(fn)
}

func (s *Store) updateLocked(fn func(*Data)) error {
	d := clone(s.data)
	fn(&d)
	normalize(&d)
	if err := checkData(d); err != nil {
		return err
	}
	for _, e := range d.Journal {
		if err := checkEntry(e); err != nil {
			return err
		}
	}
	b, err := json.MarshalIndent(d, "", "  ")
	if err != nil {
		return fmt.Errorf("state: encode: %w", err)
	}
	if err := s.write(s.path, b); err != nil {
		return fmt.Errorf("state: write: %w", err)
	}
	s.data = d
	return nil
}

func clone(d Data) Data {
	out := Data{Lang: d.Lang, Theme: d.Theme, BaseURL: d.BaseURL, BaseHow: d.BaseHow, InstallWay: d.InstallWay, InstallPage: d.InstallPage, InstallID: d.InstallID, User: d.User, Current: d.Current,
		Steps: make(map[string]string, len(d.Steps)), Journal: make([]Entry, len(d.Journal))}
	for k, v := range d.Steps {
		out.Steps[k] = v
	}
	out.Suffixes = copyMap(d.Suffixes)
	out.InstallSeen = append([]string(nil), d.InstallSeen...)
	out.InstallSeenOK = d.InstallSeenOK
	out.InstallNew = append([]string(nil), d.InstallNew...)
	for i, e := range d.Journal {
		e.Params = copyMap(e.Params)
		e.Undo = copyMap(e.Undo)
		out.Journal[i] = e
	}
	return out
}

func copyMap(m map[string]string) map[string]string {
	if m == nil {
		return nil
	}
	o := make(map[string]string, len(m))
	for k, v := range m {
		o[k] = v
	}
	return o
}

// writeAtomic writes b to a temp file in the same directory (0600), syncs, and renames.
func writeAtomic(path string, b []byte) error {
	dir := filepath.Dir(path)
	f, err := os.CreateTemp(dir, ".state-*.tmp")
	if err != nil {
		return err
	}
	tmp := f.Name()
	cleanup := func(e error) error { f.Close(); os.Remove(tmp); return e }
	if err := f.Chmod(0o600); err != nil {
		return cleanup(err)
	}
	if _, err := f.Write(b); err != nil {
		return cleanup(err)
	}
	if err := f.Sync(); err != nil {
		return cleanup(err)
	}
	if err := f.Close(); err != nil {
		os.Remove(tmp)
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		os.Remove(tmp)
		return err
	}
	return nil
}
