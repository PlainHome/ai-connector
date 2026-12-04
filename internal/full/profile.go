package full

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"time"
)

// ProfileVars are the values of the block.
type ProfileVars struct {
	Host, URL, Token, KeyPath, User string // KeyPath as the shell sees it, e.g. "$HOME/.ssh/ha"
	KnownHostsPath                  string // the same way, e.g. "$HOME/.ssh/ha_known_hosts"
	Port                            int
	// Suffix names this Home Assistant on a computer that has more than one: ""
	// (today's names), "-cabin" or "-2". It ends the block's markers; with "-" turned
	// into "_" (and upper-cased for variables) it ends the function and the variables.
	Suffix string
}

// ProfileInfo is what ProfileInspect finds.
type ProfileInfo struct {
	Exists, HasBlock bool
	TokenFingerprint string // of the token inside the block, "" when none
	BlockFingerprint string
	// OwnShape: the block between the markers has exactly the shape
	// ProfileBlock writes (checked with the same allow-lists), so it is the
	// program's own, whoever's notes know it.
	OwnShape bool
	// URL is the block's HA_URL when the block has the program's own shape.
	URL string
}

// ProfileResult is what ProfileWrite did.
type ProfileResult struct {
	Created          bool
	BackupPath       string // the dated copy of the old file, "" when there was none
	TokenFingerprint string
	BlockFingerprint string
}

// Errors of the profile functions. None of them carries file content.
var (
	ErrProfileDamaged = errors.New("the plainhome-ai-connector block in the profile is damaged")
	ErrProfileLink    = errors.New("the profile is a link or has several names")
	ErrProfileChanged = errors.New("the profile changed while it was being edited")
	ErrChanged        = errors.New("changed since the program made it")
)

const (
	beginPrefix = "# >>> plainhome-ai-connector"
	endMarker   = "# <<< plainhome-ai-connector"
)

var reSuffix = regexp.MustCompile(`^(-[a-z0-9]+)+$`)

// CheckSuffix refuses a suffix that could not be written safely into a marker
// line, a variable or a function name: "" or one or more "-" plus lower-case
// letters and digits.
func CheckSuffix(s string) error {
	if s != "" && !reSuffix.MatchString(s) {
		return errors.New("the name suffix is not allowed")
	}
	return nil
}

// FuncSuffix is the suffix as it ends the function name: "-cabin" gives "_cabin".
func FuncSuffix(s string) string { return strings.ReplaceAll(s, "-", "_") }

// VarSuffix is the suffix as it ends the variable names: "-cabin" gives "_CABIN".
func VarSuffix(s string) string { return strings.ToUpper(FuncSuffix(s)) }

// fingerprint is the first 12 hex characters of the SHA-256 of tok, "" for "":
// the same value internal/assistants reports for a bearer token.
func fingerprint(tok string) string {
	if tok == "" {
		return ""
	}
	s := sha256.Sum256([]byte(tok))
	return hex.EncodeToString(s[:6])
}

var (
	reHost    = regexp.MustCompile(`^[A-Za-z0-9._:][A-Za-z0-9._:-]*$`)
	reUser    = regexp.MustCompile(`^[a-z_][a-z0-9_-]*$`)
	reToken   = regexp.MustCompile(`^[A-Za-z0-9._~+/=-]+$`)
	reURL     = regexp.MustCompile(`^https?://[A-Za-z0-9._~:/\[\]@%-]+$`)
	reKeyPath = regexp.MustCompile(`^\$HOME/[A-Za-z0-9._/-]+$`)
)

func checkValues(v ProfileVars) error {
	if err := CheckSuffix(v.Suffix); err != nil {
		return err
	}
	for _, c := range []struct {
		name, val string
		re        *regexp.Regexp
	}{{"host", v.Host, reHost}, {"url", v.URL, reURL}, {"token", v.Token, reToken}, {"key path", v.KeyPath, reKeyPath}, {"known hosts path", v.KnownHostsPath, reKeyPath}, {"user", v.User, reUser}} {
		if !c.re.MatchString(c.val) {
			return fmt.Errorf("%s is empty or holds a character that is not allowed", c.name)
		}
	}
	for _, p := range []string{v.KeyPath, v.KnownHostsPath} {
		for _, el := range strings.Split(p, "/") {
			if el == ".." {
				return errors.New("a path holds a .. element")
			}
		}
	}
	return nil
}

// ProfileBlock is the exact text of the block, LF only, one trailing newline.
func ProfileBlock(v ProfileVars) (string, error) {
	if err := checkValues(v); err != nil {
		return "", err
	}
	if v.Port < 1 || v.Port > 65535 {
		return "", errors.New("port is out of range")
	}
	var b strings.Builder
	u := VarSuffix(v.Suffix)
	b.WriteString(beginPrefix + v.Suffix + " (managed, remove with the wizard's undo)\n")
	b.WriteString("# Access to Home Assistant. Secret: never in git, never in a chat.\n")
	fmt.Fprintf(&b, "export HA_HOST%s=%q\n", u, v.Host)
	fmt.Fprintf(&b, "export HA_URL%s=%q\n", u, v.URL)
	fmt.Fprintf(&b, "export HA_TOKEN%s=%q\n", u, v.Token)
	// OpenSSH splits the value of UserKnownHostsFile on white space, so the
	// value carries its own quotes (OpenSSH honours them): a home folder
	// with a space in its name still works.
	fmt.Fprintf(&b, "ha_ssh%s() { ssh -i %q -p %d -o IdentitiesOnly=yes -o \"UserKnownHostsFile=\\\"%s\\\"\" -o StrictHostKeyChecking=yes \"%s@$HA_HOST%s\" \"$@\"; }\n", FuncSuffix(v.Suffix), v.KeyPath, v.Port, v.KnownHostsPath, v.User, u)
	b.WriteString(endMarker + v.Suffix + "\n")
	return b.String(), nil
}

// blockFingerprint fingerprints the block as it stands in the file, markers
// included, line endings normalised to LF and the final newline ignored (a block
// at the end of a file may have none).
func blockFingerprint(block []byte) string {
	n := strings.ReplaceAll(string(block), "\r\n", "\n")
	return fingerprint(strings.TrimSuffix(n, "\n"))
}

// loc is the region of the block: [start,end). noNL: the region ends at the end
// of the file without a newline.
type loc struct {
	start, end int
	noNL       bool
}

// isBegin: line opens the block of this suffix (the marker, then the end of the
// line or a space: "-cabin" is not a block of the plain name).
func isBegin(line, suffix string) bool {
	rest, ok := strings.CutPrefix(line, beginPrefix+suffix)
	return ok && (rest == "" || rest[0] == ' ' || rest[0] == '\t')
}

func findBlock(raw []byte, suffix string) (l loc, found bool, err error) {
	begins, ends := 0, 0
	endAt := -1
	pos := 0
	for pos < len(raw) {
		nl := bytes.IndexByte(raw[pos:], '\n')
		lineEnd, next := len(raw), len(raw)
		if nl >= 0 {
			lineEnd, next = pos+nl, pos+nl+1
		}
		line := strings.TrimSuffix(string(raw[pos:lineEnd]), "\r")
		switch {
		case isBegin(line, suffix):
			begins++
			if begins == 1 {
				l.start = pos
			}
		case strings.TrimRight(line, " \t") == endMarker+suffix:
			ends++
			if begins == 1 && endAt < 0 {
				endAt = next
				l.noNL = nl < 0
			} else {
				return loc{}, false, ErrProfileDamaged
			}
		}
		pos = next
	}
	if begins == 0 && ends == 0 {
		return loc{}, false, nil
	}
	if begins != 1 || ends != 1 {
		return loc{}, false, ErrProfileDamaged
	}
	l.end = endAt
	return l, true, nil
}

// readProfile reads the file without following a symlink. fi is nil when it
// does not exist.
func readProfile(path string) (raw []byte, fi os.FileInfo, err error) {
	fi, err = os.Lstat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil, nil
	}
	if err != nil {
		return nil, nil, err
	}
	if fi.Mode()&os.ModeSymlink != 0 || !fi.Mode().IsRegular() || linkCount(fi) > 1 {
		return nil, nil, ErrProfileLink
	}
	raw, err = readRegularNoFollow(path)
	if err != nil {
		return nil, nil, err
	}
	return raw, fi, nil
}

func tokenOf(block []byte, suffix string) string {
	for _, line := range strings.Split(string(block), "\n") {
		line = strings.TrimSuffix(line, "\r")
		if rest, ok := strings.CutPrefix(line, `export HA_TOKEN`+VarSuffix(suffix)+`="`); ok {
			return strings.TrimSuffix(rest, `"`)
		}
	}
	return ""
}

// lineRes are the patterns of the block's lines for one suffix.
func lineRes(suffix string) (host, url, token, ssh *regexp.Regexp) {
	u, f := VarSuffix(suffix), FuncSuffix(suffix)
	val := `="([^"\\$` + "`" + `]*)"$`
	host = regexp.MustCompile(`^export HA_HOST` + u + val)
	url = regexp.MustCompile(`^export HA_URL` + u + val)
	token = regexp.MustCompile(`^export HA_TOKEN` + u + val)
	ssh = regexp.MustCompile(`^ha_ssh` + f + `\(\) \{ ssh -i "([^"]+)" -p ([0-9]+) -o IdentitiesOnly=yes -o "UserKnownHostsFile=\\"([^"]+)\\"" -o StrictHostKeyChecking=yes "([^"@]+)@\$HA_HOST` + u + `" "\$@"; \}$`)
	return
}

// blockHasOwnShape reports whether block (markers included) is what
// ProfileBlock writes for some set of values that pass the allow-lists. The
// first line only has to begin with the marker (earlier builds worded the rest
// differently); every other line must match exactly.
func blockHasOwnShape(block []byte, suffix string) bool {
	_, ok := blockOwnVars(block, suffix)
	return ok
}

// blockOwnVars is blockHasOwnShape that also returns the values read (the token
// cleared).
func blockOwnVars(block []byte, suffix string) (ProfileVars, bool) {
	reHost, reURL, reToken, reSSH := lineRes(suffix)
	n := strings.TrimSuffix(strings.ReplaceAll(string(block), "\r\n", "\n"), "\n")
	lines := strings.Split(n, "\n")
	if len(lines) != 7 {
		return ProfileVars{}, false
	}
	v := ProfileVars{Suffix: suffix}
	m := reHost.FindStringSubmatch(lines[2])
	if m == nil {
		return ProfileVars{}, false
	}
	v.Host = m[1]
	if m = reURL.FindStringSubmatch(lines[3]); m == nil {
		return ProfileVars{}, false
	}
	v.URL = m[1]
	if m = reToken.FindStringSubmatch(lines[4]); m == nil {
		return ProfileVars{}, false
	}
	v.Token = m[1]
	if m = reSSH.FindStringSubmatch(lines[5]); m == nil {
		return ProfileVars{}, false
	}
	v.KeyPath, v.KnownHostsPath, v.User = m[1], m[3], m[4]
	port := 0
	if _, err := fmt.Sscanf(m[2], "%d", &port); err != nil {
		return ProfileVars{}, false
	}
	v.Port = port
	want, err := ProfileBlock(v)
	if err != nil {
		return ProfileVars{}, false
	}
	wl := strings.Split(strings.TrimSuffix(want, "\n"), "\n")
	if !isBegin(lines[0], suffix) {
		return ProfileVars{}, false
	}
	for i := 1; i < 7; i++ {
		if lines[i] != wl[i] {
			return ProfileVars{}, false
		}
	}
	v.Token = ""
	return v, true
}

// ProfileDefines reports whether the file defines the function ha_ssh<suffix> or
// the variable HA_TOKEN<suffix> on a line of its own, outside the block of this
// suffix (a block of the program is looked at separately). A missing file, a link
// or a damaged block defines nothing here: the plan reports those itself.
func ProfileDefines(path, suffix string) bool {
	raw, fi, err := readProfile(path)
	if err != nil || fi == nil {
		return false
	}
	if l, found, err := findBlock(raw, suffix); err != nil {
		return false
	} else if found {
		raw = append(append([]byte{}, raw[:l.start]...), raw[l.end:]...)
	}
	reFunc := regexp.MustCompile(`^\s*(function\s+ha_ssh` + FuncSuffix(suffix) + `\b|ha_ssh` + FuncSuffix(suffix) + `\s*\(\s*\))`)
	reVar := regexp.MustCompile(`^\s*(export\s+)?HA_TOKEN` + VarSuffix(suffix) + `=`)
	for _, line := range strings.Split(string(raw), "\n") {
		if reFunc.MatchString(line) || reVar.MatchString(line) {
			return true
		}
	}
	return false
}

// ProfileInspect reports on the plain block (suffix ""); see ProfileInspectFor.
func ProfileInspect(path string) (ProfileInfo, error) { return ProfileInspectFor(path, "") }

// ProfileInspectFor reports whether the file and the block of this suffix exist
// and the fingerprint of the token in the block. A damaged block is an error.
func ProfileInspectFor(path, suffix string) (ProfileInfo, error) {
	raw, fi, err := readProfile(path)
	if err != nil || fi == nil {
		return ProfileInfo{}, err
	}
	info := ProfileInfo{Exists: true}
	l, found, err := findBlock(raw, suffix)
	if err != nil {
		return info, err
	}
	if found {
		info.HasBlock = true
		info.TokenFingerprint = fingerprint(tokenOf(raw[l.start:l.end], suffix))
		info.BlockFingerprint = blockFingerprint(raw[l.start:l.end])
		if v, ok := blockOwnVars(raw[l.start:l.end], suffix); ok {
			info.OwnShape, info.URL = true, v.URL
		}
	}
	return info, nil
}

// ProfileWrite adds the block at the end of the file, or replaces the one that
// is there, even when the user has edited it: the caller decides beforehand,
// with ProfileInspect, whether that is allowed. Everything outside the block is kept byte for byte. An existing
// file is first copied to a dated .bak next to it.
func ProfileWrite(path string, v ProfileVars, now time.Time) (ProfileResult, error) {
	block, err := ProfileBlock(v)
	if err != nil {
		return ProfileResult{}, err
	}
	res := ProfileResult{TokenFingerprint: fingerprint(v.Token), BlockFingerprint: blockFingerprint([]byte(block))}
	raw, fi, err := readProfile(path)
	if err != nil {
		return ProfileResult{}, err
	}
	l, found, err := findBlock(raw, v.Suffix)
	if err != nil {
		return ProfileResult{}, err
	}
	var out []byte
	switch {
	case found:
		b := block
		if l.noNL {
			b = strings.TrimSuffix(b, "\n")
		}
		out = append(append(append([]byte{}, raw[:l.start]...), b...), raw[l.end:]...)
	case len(raw) == 0:
		out = []byte(block)
	case raw[len(raw)-1] == '\n':
		out = append(append([]byte{}, raw...), block...)
	default:
		// No final newline: the separator newline is added and the block ends
		// without one, so that removing the block restores the file exactly.
		out = append(append(append([]byte{}, raw...), '\n'), strings.TrimSuffix(block, "\n")...)
	}
	if fi == nil {
		if err := createExcl(path, out, 0o600); err != nil {
			return ProfileResult{}, err
		}
		res.Created = true
		return res, nil
	}
	if bytes.Equal(out, raw) {
		return res, nil
	}
	mode := fi.Mode().Perm() &^ 0o077 // a file with a token in it is private
	if runtime.GOOS == "windows" {
		mode = fi.Mode().Perm()
	}
	backup, err := replaceFile(path, fi, raw, out, mode, true, now)
	if err != nil {
		return ProfileResult{}, err
	}
	res.BackupPath = backup
	return res, nil
}

// ProfileRemove takes the block out and leaves every other byte alone. With
// deleteIfEmpty a file that holds nothing else is deleted. No copy is made: the
// block holds a token, and a copy would keep it. When expect is not empty and
// the block in the file has another fingerprint (the user edited it), nothing
// is changed and ErrChanged is returned.
func ProfileRemove(path string, deleteIfEmpty bool, expect string, now time.Time) (bool, error) {
	return ProfileRemoveFor(path, "", deleteIfEmpty, expect, now)
}

// ProfileRemoveFor is ProfileRemove for the block of one suffix; the blocks of
// other Home Assistants are not touched.
func ProfileRemoveFor(path, suffix string, deleteIfEmpty bool, expect string, now time.Time) (bool, error) {
	raw, fi, err := readProfile(path)
	if err != nil || fi == nil {
		return false, err
	}
	l, found, err := findBlock(raw, suffix)
	if err != nil || !found {
		return false, err
	}
	if expect != "" && blockFingerprint(raw[l.start:l.end]) != expect {
		return false, ErrChanged
	}
	start := l.start
	if l.noNL && start > 0 && raw[start-1] == '\n' {
		start--
	}
	out := append(append([]byte{}, raw[:start]...), raw[l.end:]...)
	if len(out) == 0 && deleteIfEmpty {
		if !unchangedFile(path, fi, raw) {
			return false, ErrProfileChanged
		}
		if err := os.Remove(path); err != nil {
			return false, err
		}
		return true, nil
	}
	if _, err := replaceFile(path, fi, raw, out, fi.Mode().Perm(), false, now); err != nil {
		return false, err
	}
	return true, nil
}

func unchangedFile(path string, fi0 os.FileInfo, old []byte) bool {
	fi, err := os.Lstat(path)
	if err != nil || fi.Mode()&os.ModeSymlink != 0 || !fi.Mode().IsRegular() || linkCount(fi) > 1 {
		return false
	}
	if !os.SameFile(fi0, fi) || fi.Mode() != fi0.Mode() || !fi.ModTime().Equal(fi0.ModTime()) {
		return false
	}
	now, err := readRegularNoFollow(path)
	return err == nil && bytes.Equal(now, old)
}

// replaceFile: optional dated copy, temp file in the same folder, re-check that
// nobody touched the target, rename.
func replaceFile(path string, fi0 os.FileInfo, old, out []byte, mode fs.FileMode, backup bool, now time.Time) (string, error) {
	dir := filepath.Dir(path)
	tmp, err := os.CreateTemp(dir, ".plainhome-ai-connector-*.tmp")
	if err != nil {
		return "", err
	}
	tmpName := tmp.Name()
	backupPath := ""
	fail := func(err error) (string, error) {
		tmp.Close()
		os.Remove(tmpName)
		if backupPath != "" {
			os.Remove(backupPath)
		}
		return "", err
	}
	if backup {
		backupPath, err = createCopy(path+".plainhome-ai-connector-", ".bak", old, fi0.Mode().Perm()&^0o077, now)
		if err != nil {
			backupPath = ""
			return fail(err)
		}
	}
	if _, err := tmp.Write(out); err != nil {
		return fail(err)
	}
	if runtime.GOOS != "windows" {
		if err := tmp.Chmod(mode); err != nil {
			return fail(err)
		}
	}
	if err := tmp.Sync(); err != nil {
		return fail(err)
	}
	if err := tmp.Close(); err != nil {
		return fail(err)
	}
	if beforeCommit != nil {
		beforeCommit()
	}
	if !unchangedFile(path, fi0, old) {
		return fail(ErrProfileChanged)
	}
	if err := os.Rename(tmpName, path); err != nil {
		return fail(err)
	}
	return backupPath, nil
}

// beforeCommit is a test hook, called just before the final re-check.
var beforeCommit func()

// createCopy writes prefix+timestamp+ext (with -2, -3, ... when the name is
// taken). The copy may hold a token: it is never read back or logged.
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
