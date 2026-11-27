package full

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"strconv"

	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/knownhosts"
)

// ErrKnownHostsInTheWay: the file at the path is not one this program wrote
// (it is not a single known_hosts line), so it is not replaced.
var ErrKnownHostsInTheWay = errors.New("a file that is not the program's own is in the way")

// ownKnownHosts reports whether raw is exactly one known_hosts line, the shape
// WriteKnownHosts writes: nothing before it, nothing after it.
func ownKnownHosts(raw []byte) bool {
	raw = bytes.TrimSuffix(raw, []byte("\n"))
	if len(raw) == 0 || bytes.ContainsAny(raw, "\n\r") {
		return false
	}
	_, _, _, _, rest, err := ssh.ParseKnownHosts(append(bytes.Clone(raw), '\n'))
	return err == nil && len(bytes.TrimSpace(rest)) == 0
}

// readKnownHosts reads path without following a link. exists is false when the
// file is missing; a link, a non-regular file or a hard-linked file is ErrChanged.
func readKnownHosts(path string) (raw []byte, fi os.FileInfo, err error) {
	fi, err = os.Lstat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil, nil
	}
	if err != nil {
		return nil, nil, err
	}
	if fi.Mode()&os.ModeSymlink != 0 || !fi.Mode().IsRegular() || linkCount(fi) > 1 {
		return nil, nil, ErrChanged
	}
	raw, err = readRegularNoFollow(path)
	if err != nil {
		return nil, nil, ErrChanged
	}
	return raw, fi, nil
}

// WriteKnownHosts writes the one line of the program's own known_hosts file:
// host (port 22) or [host]:port, then the key. The file is made with mode 0644
// and an LF ending, through a temporary file and a rename. An existing file is
// replaced only when it is a single known_hosts line (one the program wrote
// earlier); any other file at path gives an error and no change.
func WriteKnownHosts(path, host string, port int, key ssh.PublicKey) error {
	if host == "" || port < 1 || port > 65535 || key == nil {
		return errors.New("host, port or key is missing")
	}
	line := knownhosts.Line([]string{knownhosts.Normalize(net.JoinHostPort(host, strconv.Itoa(port)))}, key) + "\n"
	raw, fi, err := readKnownHosts(path)
	if err != nil {
		if errors.Is(err, ErrChanged) {
			return fmt.Errorf("%w: %s", ErrKnownHostsInTheWay, filepath.Base(path))
		}
		return err
	}
	if fi == nil {
		return createExcl(path, []byte(line), 0o644)
	}
	if !ownKnownHosts(raw) {
		return fmt.Errorf("%w: %s", ErrKnownHostsInTheWay, filepath.Base(path))
	}
	if bytes.Equal(raw, []byte(line)) {
		return nil
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".plainhome-ai-connector-*.tmp")
	if err != nil {
		return err
	}
	name := tmp.Name()
	fail := func(err error) error { tmp.Close(); os.Remove(name); return err }
	if _, err := tmp.WriteString(line); err != nil {
		return fail(err)
	}
	if runtime.GOOS != "windows" {
		if err := tmp.Chmod(0o644); err != nil {
			return fail(err)
		}
	}
	if err := tmp.Sync(); err != nil {
		return fail(err)
	}
	if err := tmp.Close(); err != nil {
		os.Remove(name)
		return err
	}
	if !unchangedFile(path, fi, raw) {
		os.Remove(name)
		return fmt.Errorf("%w: %s", ErrKnownHostsInTheWay, filepath.Base(path))
	}
	if err := os.Rename(name, path); err != nil {
		os.Remove(name)
		return err
	}
	return nil
}

// RemoveKnownHosts deletes the file while it is still a single known_hosts
// line. A missing file is no error; anything else is ErrChanged and stays.
func RemoveKnownHosts(path string) error {
	raw, fi, err := readKnownHosts(path)
	if err != nil {
		return err
	}
	if fi == nil {
		return nil
	}
	if !ownKnownHosts(raw) {
		return ErrChanged
	}
	if !unchangedFile(path, fi, raw) {
		return ErrChanged
	}
	if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return nil
}
