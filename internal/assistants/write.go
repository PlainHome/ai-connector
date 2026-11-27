package assistants

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"time"
)

// beforeCommit is a test hook, called just before the final re-check that
// precedes the rename.
var beforeCommit func()

// edit is what a transform decides.
type edit struct {
	out              []byte
	changed          bool
	previous         []byte // exact bytes of the entry being replaced, saved to a sidecar
	previousExt      string // ".json" or ".toml"
	createdContainer bool
}

func trimSpace(b []byte) []byte { return bytes.TrimSpace(bytes.TrimPrefix(b, utf8BOM)) }

// readConfig reads the config file. A symlink is refused (never followed). fi
// is nil when the file does not exist.
func readConfig(path string) (raw []byte, fi os.FileInfo, err error) {
	fi, err = os.Lstat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil, nil
	}
	if err != nil {
		return nil, nil, &Error{KeyReadFailed, path}
	}
	if fi.Mode()&os.ModeSymlink != 0 {
		return nil, nil, &Error{KeyIsSymlink, path}
	}
	if !fi.Mode().IsRegular() {
		return nil, nil, &Error{KeyNotWritable, path}
	}
	raw, err = os.ReadFile(path)
	if err != nil {
		return nil, nil, &Error{KeyReadFailed, path}
	}
	return raw, fi, nil
}

// unchanged re-checks, right before the rename, that the file is exactly what
// the edit was based on.
func unchanged(path string, fi0 os.FileInfo, old []byte) bool {
	fi, err := os.Lstat(path)
	if fi0 == nil {
		return errors.Is(err, fs.ErrNotExist)
	}
	if err != nil || fi.Mode()&os.ModeSymlink != 0 || !fi.Mode().IsRegular() {
		return false
	}
	if !os.SameFile(fi0, fi) || fi.Mode() != fi0.Mode() || !fi.ModTime().Equal(fi0.ModTime()) {
		return false
	}
	now, err := os.ReadFile(path)
	return err == nil && bytes.Equal(now, old)
}

// editFile is the one place that changes a file on the computer. Order:
// read, compute the new bytes (all refusals happen here), check that the write
// can proceed, make the dated copy (and the sidecar), write the temp file,
// re-check that nobody else changed the target, and only then rename. A refused
// edit therefore leaves the directory exactly as it was.
func editFile(a Assistant, now time.Time, creating bool, transform func(old []byte, exists bool) (edit, error)) (WriteResult, bool, error) {
	path := a.ConfigPath
	res := WriteResult{Path: path}
	if !usable(path) {
		return res, false, &Error{KeyNotWritable, path}
	}
	old, fi0, err := readConfig(path)
	if err != nil {
		return res, false, err
	}
	exists := fi0 != nil
	if exists && linkCount(fi0) > 1 {
		return res, false, &Error{KeyNotWritable, path}
	}
	ed, err := transform(old, exists)
	if err != nil {
		return res, false, err
	}
	if !ed.changed || (exists && bytes.Equal(old, ed.out)) {
		return res, false, nil
	}

	dir := filepath.Dir(path)
	if _, err := os.Stat(dir); err != nil {
		if !errors.Is(err, fs.ErrNotExist) {
			return res, false, &Error{KeyNotWritable, path}
		}
		if !creating {
			return res, false, nil
		}
		if !a.Installed {
			return res, false, &Error{KeyNotInstalled, path}
		}
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return res, false, &Error{KeyNotWritable, path}
		}
	}

	// Writability: a temp file in the directory proves the directory, an
	// open-for-write (no truncate) proves the file.
	tmp, err := os.CreateTemp(dir, ".plainhome-ai-connector-*.tmp")
	if err != nil {
		return res, false, &Error{KeyNotWritable, path}
	}
	tmpName := tmp.Name()
	var made []string
	fail := func(key string) (WriteResult, bool, error) {
		tmp.Close()
		os.Remove(tmpName)
		for _, m := range made {
			os.Remove(m)
		}
		return WriteResult{Path: path}, false, &Error{key, path}
	}

	mode := fs.FileMode(0o600)
	if exists {
		mode = fi0.Mode().Perm()
		f, err := os.OpenFile(path, os.O_WRONLY, 0)
		if err != nil {
			return fail(KeyNotWritable)
		}
		f.Close()
	}

	if ed.previous != nil {
		p, err := createCopy(path+".plainhome-ai-connector-previous-", ed.previousExt, ed.previous, 0o600, now)
		if err != nil {
			return fail(KeyNotWritable)
		}
		made = append(made, p)
		res.PreviousPath = p
	}
	if exists {
		p, err := createCopy(path+".plainhome-ai-connector-", ".bak", old, mode, now)
		if err != nil {
			return fail(KeyNotWritable)
		}
		made = append(made, p)
		res.BackupPath = p
	}

	if _, err := tmp.Write(ed.out); err != nil {
		return fail(KeyNotWritable)
	}
	if runtime.GOOS != "windows" {
		if err := tmp.Chmod(mode); err != nil {
			return fail(KeyNotWritable)
		}
	}
	if err := tmp.Sync(); err != nil {
		return fail(KeyNotWritable)
	}
	if err := tmp.Close(); err != nil {
		return fail(KeyNotWritable)
	}
	if beforeCommit != nil {
		beforeCommit()
	}
	if !unchanged(path, fi0, old) {
		return fail(KeyChangedDuringWrite)
	}
	if err := os.Rename(tmpName, path); err != nil {
		return fail(KeyNotWritable)
	}
	if runtime.GOOS != "windows" {
		if d, err := os.Open(dir); err == nil {
			d.Sync()
			d.Close()
		}
	}
	res.Created = !exists
	res.CreatedContainer = ed.createdContainer
	return res, true, nil
}

// createCopy writes prefix+timestamp+ext (with -2, -3, ... if the name is
// taken) from bytes already in memory. It is never read back or logged: it may
// hold credentials.
func createCopy(prefix, ext string, data []byte, mode fs.FileMode, now time.Time) (string, error) {
	base := prefix + now.Local().Format("20060102-150405")
	for n := 1; ; n++ {
		name := base + ext
		if n > 1 {
			name = fmt.Sprintf("%s-%d%s", base, n, ext)
		}
		f, err := os.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
		if errors.Is(err, fs.ErrExist) {
			continue
		}
		if err != nil {
			return "", err
		}
		fail := func(err error) (string, error) { f.Close(); os.Remove(name); return "", err }
		if runtime.GOOS != "windows" {
			if err := f.Chmod(mode); err != nil {
				return fail(err)
			}
		}
		if _, err := f.Write(data); err != nil {
			return fail(err)
		}
		if err := f.Sync(); err != nil {
			return fail(err)
		}
		if err := f.Close(); err != nil {
			os.Remove(name)
			return "", err
		}
		return name, nil
	}
}
