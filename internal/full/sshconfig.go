package full

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
)

// The program's own ssh settings file, next to the login key (Windows only,
// for ha_ssh.ps1). Windows PowerShell 5.1 passes a command line to a program as
// one string, and quotes inside an argument (needed for a user folder with a
// space or an apostrophe) do not survive that. A settings file read with
// `ssh -F` has no such problem: ssh's own file syntax does the quoting.

// Permissions: on Unix the file is made with mode 0600 (owner only), also when it is written
// again. On Windows nothing more is done: the file lies in the user's own .ssh folder and has that
// folder's permissions (inherited, as the login key's own files have). Go's file modes do not map
// to Windows ACLs, and changing ACLs would be a change of the person's computer that this program
// does not make. The file holds no password and no key (only an address, a user name and the places
// of two files), so what another program running as the same user can read there it can read in
// the login key's folder anyway.

// SSHConfigAlias is the host name the helper asks ssh for.
const SSHConfigAlias = "plainhome-ai-connector-helper"

const sshConfigMarker = "# plainhome-ai-connector: the settings ha_ssh.ps1 gives ssh (managed, removed by the wizard's undo)"

// ErrSSHConfigInTheWay: the file at the path is not one this program wrote.
var ErrSSHConfigInTheWay = errors.New("a file that is not the program's own is in the way")

// SSHConfigVars are the values of the settings file. KeyPath and
// KnownHostsPath are absolute paths.
type SSHConfigVars struct {
	Host, User, KeyPath, KnownHostsPath string
	Port                                int
}

var reCfgPath = regexp.MustCompile(`^"([^"\n]+)"$`)

// cfgPath makes a path a value of ssh's file syntax: a drive path gets forward
// slashes (Windows' OpenSSH reads them), the value is double-quoted (a space or an
// apostrophe is then plain text), and a percent sign is doubled (ssh reads %-tokens
// in these two options). A double quote or a control character is refused.
func cfgPath(p string) (string, error) {
	if p == "" || !filepath.IsAbs(p) && !reWinPath.MatchString(p) {
		return "", errors.New("a path is not absolute")
	}
	for _, r := range p {
		if r < 0x20 || r == 0x7f || r == '"' || r == ' ' || r == ' ' || r == '\u0085' {
			return "", errors.New("a path holds a character that is not allowed")
		}
	}
	if reWinPath.MatchString(p) {
		p = strings.ReplaceAll(p, `\`, "/")
	}
	return `"` + strings.ReplaceAll(p, "%", "%%") + `"`, nil
}

// SSHConfigText is the exact text of the settings file, LF only.
func SSHConfigText(v SSHConfigVars) (string, error) {
	if !reHost.MatchString(v.Host) {
		return "", errors.New("host is empty or holds a character that is not allowed")
	}
	if !reUser.MatchString(v.User) {
		return "", errors.New("user is empty or holds a character that is not allowed")
	}
	if v.Port < 1 || v.Port > 65535 {
		return "", errors.New("port is out of range")
	}
	key, err := cfgPath(v.KeyPath)
	if err != nil {
		return "", err
	}
	known, err := cfgPath(v.KnownHostsPath)
	if err != nil {
		return "", err
	}
	var b strings.Builder
	b.WriteString(sshConfigMarker + "\n")
	b.WriteString("Host " + SSHConfigAlias + "\n")
	b.WriteString("  HostName " + v.Host + "\n")
	b.WriteString("  Port " + strconv.Itoa(v.Port) + "\n")
	b.WriteString("  User " + v.User + "\n")
	b.WriteString("  IdentityFile " + key + "\n")
	b.WriteString("  UserKnownHostsFile " + known + "\n")
	b.WriteString("  StrictHostKeyChecking yes\n")
	b.WriteString("  IdentitiesOnly yes\n")
	b.WriteString("  BatchMode yes\n")
	b.WriteString("  Ciphers aes256-gcm@openssh.com\n")
	return b.String(), nil
}

// ownSSHConfig: raw has exactly the shape SSHConfigText writes, with values
// that pass the same allow-lists.
func ownSSHConfig(raw []byte) bool {
	lines := strings.Split(strings.TrimSuffix(strings.ReplaceAll(string(raw), "\r\n", "\n"), "\n"), "\n")
	if len(lines) != 11 || lines[0] != sshConfigMarker || lines[1] != "Host "+SSHConfigAlias {
		return false
	}
	val := func(i int, key string) (string, bool) {
		rest, ok := strings.CutPrefix(lines[i], "  "+key+" ")
		return rest, ok
	}
	host, ok1 := val(2, "HostName")
	port, ok2 := val(3, "Port")
	user, ok3 := val(4, "User")
	key, ok4 := val(5, "IdentityFile")
	known, ok5 := val(6, "UserKnownHostsFile")
	if !(ok1 && ok2 && ok3 && ok4 && ok5) || !reHost.MatchString(host) || !reUser.MatchString(user) ||
		!reCfgPath.MatchString(key) || !reCfgPath.MatchString(known) {
		return false
	}
	if n, err := strconv.Atoi(port); err != nil || n < 1 || n > 65535 {
		return false
	}
	for i, want := range []string{"  StrictHostKeyChecking yes", "  IdentitiesOnly yes", "  BatchMode yes", "  Ciphers aes256-gcm@openssh.com"} {
		if lines[7+i] != want {
			return false
		}
	}
	return true
}

func readOwnFile(path string) (raw []byte, fi os.FileInfo, err error) {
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

// WriteSSHConfig writes the settings file (owner only) through a temporary
// file and a rename. An existing file is replaced only when it has the shape
// the program writes; any other file gives ErrSSHConfigInTheWay and no change.
func WriteSSHConfig(path string, v SSHConfigVars) error {
	text, err := SSHConfigText(v)
	if err != nil {
		return err
	}
	raw, fi, err := readOwnFile(path)
	if err != nil {
		if errors.Is(err, ErrChanged) {
			return fmt.Errorf("%w: %s", ErrSSHConfigInTheWay, filepath.Base(path))
		}
		return err
	}
	if fi == nil {
		return createExcl(path, []byte(text), 0o600)
	}
	if !ownSSHConfig(raw) {
		return fmt.Errorf("%w: %s", ErrSSHConfigInTheWay, filepath.Base(path))
	}
	if bytes.Equal(raw, []byte(text)) {
		return nil
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".plainhome-ai-connector-*.tmp")
	if err != nil {
		return err
	}
	name := tmp.Name()
	fail := func(err error) error { tmp.Close(); os.Remove(name); return err }
	if _, err := tmp.WriteString(text); err != nil {
		return fail(err)
	}
	if runtime.GOOS != "windows" {
		if err := tmp.Chmod(0o600); err != nil {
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
		return fmt.Errorf("%w: %s", ErrSSHConfigInTheWay, filepath.Base(path))
	}
	if err := os.Rename(name, path); err != nil {
		os.Remove(name)
		return err
	}
	return nil
}

// RemoveSSHConfig deletes the file while it still has the program's shape. A
// missing file is no error; anything else is ErrChanged and stays.
func RemoveSSHConfig(path string) error {
	raw, fi, err := readOwnFile(path)
	if err != nil {
		return err
	}
	if fi == nil {
		return nil
	}
	if !ownSSHConfig(raw) || !unchangedFile(path, fi, raw) {
		return ErrChanged
	}
	if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return nil
}
