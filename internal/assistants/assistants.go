// Package assistants detects the AI assistants installed on the user's
// computer and edits their configuration files. These files belong to other
// programs and hold their other settings, so every edit is surgical: bytes
// outside our entry are never touched, and anything uncertain is refused with
// a typed error instead of guessed at.
//
// Things the caller must know:
//
//   - The file alone cannot tell our entry from a Home Assistant entry the
//     user made by hand. Ownership lives in the caller's journal: Write
//     refuses to touch an existing entry unless told to (Replace), and
//     Remove removes whatever entry is named "homeassistant".
//   - Dated copies (.bak) and "previous entry" sidecar files hold whatever
//     the config held: other programs' credentials, the user's own Home
//     Assistant token and, in copies made by Remove, ours. They are never
//     read back or logged. The caller must revoke our token on undo.
//   - The assistant may rewrite its file at any moment. The caller should ask
//     the user to quit the assistant before writing. As a second line of
//     defence a change made by another program between our read and our
//     rename aborts the write (config.changed_during_write).
//   - Remove returns (false, nil) when the entry is absent, even with
//     RestoreFrom set; the sidecar is then left in place (it is deleted only
//     after the config was successfully replaced). A file that Write created
//     is not deleted by Remove: JSON is left as `{}`-style, TOML as an empty
//     file. Remove also makes a dated .bak, which may hold credentials.
//   - RestoreFrom comes from the caller's journal and is not trusted: it must
//     be the exact sidecar name beside the config, a plain single-link file,
//     with content that passes validation, else config.previous_missing.
//   - The home directory and CODEX_HOME must be absolute; otherwise the
//     assistant gets an empty ConfigPath and is reported as not installed.
package assistants

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/tidwall/gjson"
)

// Assistant IDs.
const (
	ClaudeCode  = "claude_code"
	Antigravity = "antigravity"
	Codex       = "codex"
)

// How an assistant was found on this computer (Assistant.Found). The desktop
// app counts most: it is what the person uses. A command-line tool or a
// settings folder alone still lets us write the connection, so those count
// too, but the page tells the person the app itself is missing.
const (
	FoundApp      = "app"
	FoundCLI      = "cli"
	FoundSettings = "settings"
)

// Retired: the "Claude desktop" assistant (id claude_desktop) that wrote
// claude_desktop_config.json is gone. No build could ever have written that
// file: the entry was always reported Supported=false, Write, Remove and
// Inspect refuse an unsupported assistant, and the engine refused to plan it.
// So no journal can hold an entry for it. Should an unknown id turn up in an
// old journal anyway, undo does not find the assistant and leaves the file
// alone, as for any file it cannot find.

// ServerName is the name of the MCP server entry we manage.
const ServerName = "homeassistant"

// Error keys (text keys in the locale files).
const (
	KeyInvalidJSON        = "config.invalid_json"
	KeyForeignEntry       = "config.foreign_entry"
	KeyNotWritable        = "config.not_writable"
	KeyIsSymlink          = "config.is_symlink"
	KeyNotSupported       = "config.not_supported"
	KeyUnexpectedMarkers  = "config.unexpected_markers"
	KeyNotInstalled       = "config.not_installed"
	KeyInvalidEntry       = "config.invalid_entry"
	KeyReadFailed         = "config.read_failed"
	KeyUnsupportedShape   = "config.unsupported_shape"
	KeyChangedDuringWrite = "config.changed_during_write"
	KeyPreviousMissing    = "config.previous_missing"
	KeyNotOwnCopy         = "config.not_own_copy"
)

// Error is the typed error of this package. It carries a text key and the
// path of the file, never file contents, the URL or the token.
type Error struct {
	Key  string
	Path string
}

func (e *Error) Error() string { return e.Key + " " + e.Path }

// Env is everything the package needs from the machine, injectable for tests.
type Env struct {
	GOOS     string
	Home     string
	Getenv   func(string) string
	LookPath func(string) (string, error)
	// Glob lists the paths that match a pattern (filepath.Glob when nil). Only
	// detection of the desktop apps uses it; tests give it a fake file system.
	Glob func(pattern string) ([]string, error)
}

// Assistant describes one assistant on this computer.
type Assistant struct {
	ID         string
	Installed  bool
	Found      string // FoundApp, FoundCLI or FoundSettings; "" when not installed
	Supported  bool
	ConfigPath string
}

// Entry is the Home Assistant server entry to write.
type Entry struct {
	URL   string
	Token string
	// Name is the server name to write; empty means ServerName.
	Name string
}

func (e Entry) name() string {
	if e.Name == "" {
		return ServerName
	}
	return e.Name
}

// validName: lowercase letters, digits and "-", starting with a letter. The
// engine only makes names of this shape; anything else is refused so a name can
// never break out of a key or a TOML header.
func validName(n string) bool {
	if n == "" || n[0] < 'a' || n[0] > 'z' {
		return false
	}
	for i := 0; i < len(n); i++ {
		c := n[i]
		if !(c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '-') {
			return false
		}
	}
	return true
}

// EntryInfo says whether a homeassistant entry exists in the config.
type EntryInfo struct {
	Present bool
	URL     string // the entry's url/serverUrl if present; never the token
	// TokenFingerprint is the first 12 hex characters of the SHA-256 of the
	// entry's bearer token as written in the file ("" if it has none in the
	// form this package writes). Not a secret; never more of the token.
	TokenFingerprint string
}

// WriteOptions control Write.
type WriteOptions struct {
	Replace      bool // an existing homeassistant entry may be overwritten
	KeepPrevious bool // when overwriting, first save the existing entry so Remove can put it back
	Now          time.Time
}

// WriteResult describes what Write did.
type WriteResult struct {
	Path, BackupPath string
	Created          bool   // the file did not exist
	CreatedContainer bool   // JSON: mcpServers did not exist and was created by this write (always false for TOML)
	PreviousPath     string // sidecar file holding the replaced entry, "" if none
	TokenFingerprint string // fingerprint of the token just written (see EntryInfo)
}

// RemoveOptions control Remove.
type RemoveOptions struct {
	DropContainer bool   // JSON: also remove mcpServers if it is empty after removing our entry (pass WriteResult.CreatedContainer)
	Name          string // the server name to remove; empty means ServerName
	RestoreFrom   string // sidecar path from WriteResult.PreviousPath: put that entry back instead of leaving none
	Now           time.Time
}

// All returns the three known assistants in a fixed order.
func All(env Env) []Assistant {
	out := make([]Assistant, 0, 3)
	for _, id := range []string{ClaudeCode, Antigravity, Codex} {
		out = append(out, detect(env, id))
	}
	return out
}

func detect(env Env, id string) Assistant {
	a := Assistant{ID: id, Supported: true, ConfigPath: configPath(env, id)}
	if a.ConfigPath == "" {
		a.Supported = false
		return a
	}
	if anyExists(env, appPaths(env, id)) {
		a.Installed, a.Found = true, FoundApp
		return a
	}
	if env.LookPath != nil {
		for _, c := range commandNames(id) {
			if _, err := env.LookPath(c); err == nil {
				a.Installed, a.Found = true, FoundCLI
				return a
			}
		}
	}
	for _, p := range markerPaths(env, id) {
		if _, err := os.Stat(p); err == nil {
			a.Installed, a.Found = true, FoundSettings
			return a
		}
	}
	return a
}

func isTOML(a Assistant) bool { return a.ID == Codex }

// usable reports whether the config path may be touched at all.
func usable(path string) bool { return path != "" && filepath.IsAbs(path) }

// Inspect reports whether a homeassistant entry exists. A missing file, or a
// path that is not usable, means "not present".
func Inspect(a Assistant) (EntryInfo, error) { return InspectNamed(a, ServerName) }

// InspectNamed is Inspect for the server entry called name.
func InspectNamed(a Assistant, name string) (EntryInfo, error) {
	if name == "" {
		name = ServerName
	}
	if !a.Supported {
		return EntryInfo{}, &Error{KeyNotSupported, a.ConfigPath}
	}
	if !usable(a.ConfigPath) {
		return EntryInfo{}, nil
	}
	raw, fi, err := readConfig(a.ConfigPath)
	if err != nil {
		return EntryInfo{}, err
	}
	if fi == nil {
		return EntryInfo{}, nil
	}
	if isTOML(a) {
		return tomlInspect(raw, a.ConfigPath, name)
	}
	return jsonInspect(raw, a.ConfigPath, name)
}

// Names lists the server names present in the assistant's settings file. A
// missing file or no server table gives none.
func Names(a Assistant) ([]string, error) {
	if !a.Supported {
		return nil, &Error{KeyNotSupported, a.ConfigPath}
	}
	if !usable(a.ConfigPath) {
		return nil, nil
	}
	raw, fi, err := readConfig(a.ConfigPath)
	if err != nil {
		return nil, err
	}
	if fi == nil {
		return nil, nil
	}
	if isTOML(a) {
		return tomlNames(raw, a.ConfigPath)
	}
	return jsonNames(raw, a.ConfigPath)
}

// Write adds or updates our entry. An existing entry is refused unless
// o.Replace; an existing file is copied to a dated .bak beside it first, and
// the new content is written atomically.
func Write(a Assistant, e Entry, o WriteOptions) (WriteResult, error) {
	if !a.Supported {
		return WriteResult{}, &Error{KeyNotSupported, a.ConfigPath}
	}
	if e.URL == "" || (e.Name != "" && !validName(e.Name)) {
		return WriteResult{}, &Error{KeyInvalidEntry, a.ConfigPath}
	}
	res, _, err := editFile(a, o.Now, true, func(old []byte, exists bool) (edit, error) {
		if isTOML(a) {
			return tomlApply(old, e, o, a.ConfigPath)
		}
		return jsonApply(old, exists, a.ID, e, o, a.ConfigPath)
	})
	if err == nil {
		res.TokenFingerprint = fingerprint(e.Token)
	}
	return res, err
}

// fingerprint: the first 12 hex characters of SHA-256 of tok, "" for "".
func fingerprint(tok string) string {
	if tok == "" {
		return ""
	}
	s := sha256.Sum256([]byte(tok))
	return hex.EncodeToString(s[:6])
}

// bearerFingerprint fingerprints an Authorization header value of the form
// "Bearer <token>"; anything else has no fingerprint.
func bearerFingerprint(auth string) string {
	tok, ok := strings.CutPrefix(auth, "Bearer ")
	if !ok {
		return ""
	}
	return fingerprint(tok)
}

// Remove removes the entry named homeassistant and leaves every other byte
// alone. It reports whether the file changed. A dated copy is made first,
// like for Write. With o.RestoreFrom the entry saved by Write is put back.
func Remove(a Assistant, o RemoveOptions) (bool, error) {
	r, err := RemoveWithResult(a, o)
	return r.Changed, err
}

// RemoveResult is what RemoveWithResult did.
type RemoveResult struct {
	Changed    bool
	BackupPath string // the dated copy made before the removal, "" if none
}

// RemoveWithResult is Remove that also reports the dated copy it made.
func RemoveWithResult(a Assistant, o RemoveOptions) (RemoveResult, error) {
	if !a.Supported {
		return RemoveResult{}, &Error{KeyNotSupported, a.ConfigPath}
	}
	if o.Name != "" && !validName(o.Name) {
		return RemoveResult{}, &Error{KeyInvalidEntry, a.ConfigPath}
	}
	name := o.Name
	if name == "" {
		name = ServerName
	}
	var previous []byte
	if o.RestoreFrom != "" && usable(a.ConfigPath) {
		b, ok := readSidecar(a, o.RestoreFrom)
		if !ok {
			return RemoveResult{}, &Error{KeyPreviousMissing, a.ConfigPath}
		}
		previous = b
	}
	res, changed, err := editFile(a, o.Now, false, func(old []byte, exists bool) (edit, error) {
		if !exists {
			return edit{}, nil
		}
		if isTOML(a) {
			return tomlRemove(old, previous, a.ConfigPath, name)
		}
		return jsonRemove(old, previous, o.DropContainer, a.ConfigPath, name)
	})
	if err == nil && changed && previous != nil {
		os.Remove(o.RestoreFrom)
	}
	out := RemoveResult{Changed: changed}
	if err == nil && changed {
		out.BackupPath = res.BackupPath
	}
	return out, err
}

// ownCopyName is the exact name of the dated copies this package makes
// (createCopy with prefix "<config>.plainhome-ai-connector-" and ".bak"). The sidecar
// ("…plainhome-ai-connector-previous-…") does not match.
func ownCopyName(cfgBase, name string) bool {
	rest, ok := strings.CutPrefix(name, cfgBase+".plainhome-ai-connector-")
	if !ok {
		return false
	}
	rest, ok = strings.CutSuffix(rest, ".bak")
	if !ok || len(rest) < 15 {
		return false
	}
	stamp, extra := rest[:15], rest[15:]
	for i, c := range stamp {
		if i == 8 {
			if c != '-' {
				return false
			}
		} else if c < '0' || c > '9' {
			return false
		}
	}
	if extra == "" {
		return true
	}
	n, ok := strings.CutPrefix(extra, "-")
	if !ok || n == "" {
		return false
	}
	for _, c := range n {
		if c < '0' || c > '9' {
			return false
		}
	}
	return true
}

// DeleteOwnCopy deletes one dated copy this program made of a's settings
// file. The path comes from the caller's journal and is not trusted: it must
// sit beside the config, carry the exact copy name, and be a plain
// single-link regular file (no symlink is followed). Anything else is
// refused with config.not_own_copy and left alone.
func DeleteOwnCopy(a Assistant, path string) error {
	refuse := &Error{KeyNotOwnCopy, a.ConfigPath}
	if !usable(a.ConfigPath) {
		return refuse
	}
	cfg, p := filepath.Clean(a.ConfigPath), filepath.Clean(path)
	if !filepath.IsAbs(p) || p == cfg || filepath.Dir(p) != filepath.Dir(cfg) || !ownCopyName(filepath.Base(cfg), filepath.Base(p)) {
		return refuse
	}
	fi, err := os.Lstat(p)
	if err != nil || !fi.Mode().IsRegular() || linkCount(fi) > 1 {
		return refuse
	}
	f, err := openNoFollow(p)
	if err != nil {
		return refuse
	}
	fi2, err := f.Stat()
	f.Close()
	if err != nil || !os.SameFile(fi, fi2) {
		return refuse
	}
	if err := os.Remove(p); err != nil {
		return refuse
	}
	return nil
}

// readSidecar reads the "previous entry" file named by the caller's journal.
// The journal is not trusted: the file must sit beside the config, carry the
// exact name Write gives a sidecar, and be a plain single-link regular file.
func readSidecar(a Assistant, path string) ([]byte, bool) {
	ext := ".json"
	if isTOML(a) {
		ext = ".toml"
	}
	cfg, p := filepath.Clean(a.ConfigPath), filepath.Clean(path)
	prefix := filepath.Base(cfg) + ".plainhome-ai-connector-previous-"
	if !filepath.IsAbs(p) || p == cfg || filepath.Dir(p) != filepath.Dir(cfg) ||
		!strings.HasPrefix(filepath.Base(p), prefix) || !strings.HasSuffix(filepath.Base(p), ext) {
		return nil, false
	}
	// One open, no symlink followed, no blocking: the checks and the read all
	// use the same handle, so a swap in between cannot be followed.
	f, err := openNoFollow(p)
	if err != nil {
		return nil, false
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil || !fi.Mode().IsRegular() || linkCount(fi) > 1 || fi.Size() > 16<<20 {
		return nil, false
	}
	b, err := io.ReadAll(io.LimitReader(f, 16<<20))
	if err != nil || len(trimSpace(b)) == 0 {
		return nil, false
	}
	// JSON: exactly one value (any type: Write may have replaced a non-object)
	if !isTOML(a) && !gjson.ValidBytes(bytes.TrimSpace(b)) {
		return nil, false
	}
	return b, true
}
