package full

import (
	"archive/tar"
	"compress/gzip"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
)

// UntarStats says what Untar did. Skipped counts entries that were refused
// (unsafe names, links, device files, a parent that is a link).
type UntarStats struct {
	Files, Skipped int
	Bytes          int64
	// Own lists the top-level names that were not unpacked because the program
	// writes a file of that name into the folder itself (see ownName).
	Own []string
}

// ErrTooBig is returned when the stream holds more than the allowed bytes.
var ErrTooBig = errors.New("the archive is larger than allowed")

// limitReader fails with ErrTooBig once more than n bytes have been read.
type limitReader struct {
	r io.Reader
	n int64
}

func (l *limitReader) Read(p []byte) (int, error) {
	if l.n < 0 {
		return 0, ErrTooBig
	}
	if int64(len(p)) > l.n+1 {
		p = p[:l.n+1]
	}
	n, err := l.r.Read(p)
	l.n -= int64(n)
	if l.n < 0 {
		return n, ErrTooBig
	}
	return n, err
}

var winReserved = map[string]bool{"CON": true, "PRN": true, "AUX": true, "NUL": true, "CONIN$": true, "CONOUT$": true, "CLOCK$": true}

// validName reports whether a tar entry name can be written under a folder on
// the given OS. The name must be relative, hold no NUL and no ".." element; on
// Windows also no character or element Windows would treat specially.
func validName(goos, name string) bool {
	if name == "" || strings.ContainsRune(name, 0) || strings.HasPrefix(name, "/") {
		return false
	}
	for _, el := range strings.Split(name, "/") {
		if el == ".." {
			return false
		}
		if goos != "windows" {
			continue
		}
		if strings.ContainsAny(el, `\:<>"|?*`) || strings.ContainsFunc(el, func(r rune) bool { return r < 32 }) {
			return false
		}
		if el == "" || el == "." {
			continue
		}
		if strings.HasSuffix(el, ".") || strings.HasSuffix(el, " ") {
			return false
		}
		stem := strings.ToUpper(el)
		if i := strings.IndexByte(stem, '.'); i >= 0 {
			stem = stem[:i]
		}
		stem = strings.TrimRight(stem, " ")
		if winReserved[stem] ||
			(len(stem) == 4 && (strings.HasPrefix(stem, "COM") || strings.HasPrefix(stem, "LPT")) && stem[3] >= '0' && stem[3] <= '9') {
			return false
		}
	}
	return true
}

// hasDotGit: a .git element anywhere in the path (any case) is refused, because
// a repository's config and hooks run programs when git is used in the folder.
func hasDotGit(els []string) bool {
	for _, el := range els {
		if strings.EqualFold(el, ".git") {
			return true
		}
	}
	return false
}

// skippedName: path elements that are never unpacked, at any depth and in any case. .ssh and
// .cloud hold keys and cloud tokens. Everything else here would configure an assistant on this
// computer from the Home Assistant side when it opens the working folder: the folders of the
// assistants (.claude, .codex, .gemini, .agents, .agent, _agents, _agent), their server and hook
// settings (.mcp.json, mcp_config.json, hooks.json) and instruction files (AGENTS.md, CLAUDE.md,
// GEMINI.md, also their ".new" side names), which the assistants also read from subfolders.
// Home Assistant itself uses none of these names; a custom component that ships one loses only
// that file in the working copy, and the live /config is untouched. A top-level AGENTS.md or
// CLAUDE.md is not handled here but by ownName, which reports it.
func skippedName(els []string) bool {
	for i, el := range els {
		l := strings.ToLower(el)
		switch l {
		case ".ssh", ".cloud", ".claude", ".mcp.json", ".gemini", ".codex", ".agents", ".agent",
			"_agents", "_agent", "mcp_config.json", "hooks.json":
			return true
		}
		if reInstruction.MatchString(l) && (i > 0 || strings.HasPrefix(l, "gemini") || strings.Contains(l, ".override") || strings.Contains(l, ".local")) {
			return true
		}
	}
	return false
}

var reInstruction = regexp.MustCompile(`^(agents|claude|gemini)(\.override|\.local)?(\.new(-[0-9]+)?)?\.md$`)

var reOwnSide = regexp.MustCompile(`^(agents|claude)\.new(-[0-9]+)?\.md$|^ha_ssh\.new(-[0-9]+)?\.ps1$|^ws\.new(-[0-9]+)?\.py$`)

// ownName: a top-level name that the program itself writes into the working
// folder (the helper scripts, the house rules, and their ".new" side names),
// compared without regard to case on every system. A script that comes from
// Home Assistant must never be run on this computer, and the house rules and
// the note in the assistants' files must only ever point at what the program
// wrote, so such a name is never unpacked.
func ownName(el string) bool {
	switch l := strings.ToLower(el); l {
	case "ha_ssh.ps1", "ws.py", "agents.md", "claude.md":
		return true
	default:
		return reOwnSide.MatchString(l)
	}
}

// splitName cleans a valid name into its elements ("./a//b/" gives a, b).
func splitName(name string) []string {
	var out []string
	for _, el := range strings.Split(name, "/") {
		if el != "" && el != "." {
			out = append(out, el)
		}
	}
	return out
}

// Untar unpacks a gzip-compressed tar stream into dest. Only regular files and
// directories are written; everything else is skipped and counted. Nothing is
// written outside dest, and a link that is already inside dest is never
// followed. A stream that expands to more than maxBytes (tar headers and
// padding included) is an error.
func Untar(r io.Reader, dest string, maxBytes int64) (UntarStats, error) {
	var st UntarStats
	if maxBytes <= 0 {
		return st, errors.New("a size limit is required")
	}
	if err := os.MkdirAll(dest, 0o700); err != nil {
		return st, err
	}
	if fi, err := os.Lstat(dest); err != nil || !fi.IsDir() {
		return st, errors.New("the destination is not a folder")
	}
	gz, err := gzip.NewReader(r)
	if err != nil {
		return st, wrapStream(err)
	}
	defer gz.Close()
	tr := tar.NewReader(&limitReader{r: gz, n: maxBytes})
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			return st, nil
		}
		if err != nil {
			return st, wrapStream(err)
		}
		if hdr.Typeflag == tar.TypeXGlobalHeader {
			continue
		}
		if hdr.Typeflag != tar.TypeReg && hdr.Typeflag != tar.TypeDir {
			st.Skipped++
			continue
		}
		if !validName(runtime.GOOS, hdr.Name) {
			st.Skipped++
			continue
		}
		els := splitName(hdr.Name)
		if hasDotGit(els) || skippedName(els) {
			st.Skipped++
			continue
		}
		if len(els) == 0 { // the root entry "./"
			continue
		}
		if ownName(els[0]) {
			st.Skipped++
			if !slices.Contains(st.Own, els[0]) {
				st.Own = append(st.Own, els[0])
			}
			continue
		}
		if hdr.Typeflag == tar.TypeDir {
			if !ensureDirs(dest, els) {
				st.Skipped++
			}
			continue
		}
		if hdr.Size < 0 || hdr.Size > maxBytes-st.Bytes {
			return st, ErrTooBig
		}
		if !ensureDirs(dest, els[:len(els)-1]) {
			st.Skipped++
			continue
		}
		n, ok, err := writeFile(filepath.Join(append([]string{dest}, els...)...), tr, hdr)
		st.Bytes += n
		if err != nil {
			return st, err
		}
		if ok {
			st.Files++
		} else {
			st.Skipped++
		}
	}
}

func wrapStream(err error) error {
	if errors.Is(err, ErrTooBig) {
		return ErrTooBig
	}
	return fmt.Errorf("reading the archive failed: %w", err)
}

// ensureDirs creates the folders els below dest one at a time. It refuses (false)
// when any existing element is not a real folder, so a symlink is never followed.
func ensureDirs(dest string, els []string) bool {
	cur := dest
	for _, el := range els {
		cur = filepath.Join(cur, el)
		fi, err := os.Lstat(cur)
		switch {
		case err == nil:
			if !fi.IsDir() { // a symlink (even to a folder) or a file
				return false
			}
		case errors.Is(err, fs.ErrNotExist):
			if err := os.Mkdir(cur, 0o700); err != nil {
				return false
			}
		default:
			return false
		}
	}
	return true
}

// errReader remembers an error of the stream, to tell it from a write error.
type errReader struct {
	r   io.Reader
	err error
}

func (e *errReader) Read(p []byte) (int, error) {
	n, err := e.r.Read(p)
	if err != nil && err != io.EOF {
		e.err = err
	}
	return n, err
}

// writeFile creates path exclusively. ok is false only when the file is already
// there (it is never overwritten); any other error is returned.
func writeFile(path string, r io.Reader, hdr *tar.Header) (n int64, ok bool, err error) {
	mode := fs.FileMode(0o600)
	if hdr.Mode&0o100 != 0 {
		mode = 0o700
	}
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, mode)
	if errors.Is(err, fs.ErrExist) {
		return 0, false, nil
	}
	if err != nil {
		return 0, false, fmt.Errorf("creating a file failed: %w", err)
	}
	er := &errReader{r: r}
	n, err = io.Copy(f, er)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		os.Remove(path)
		if er.err != nil {
			return n, false, wrapStream(er.err)
		}
		return n, false, fmt.Errorf("writing a file failed: %w", err)
	}
	return n, true, nil
}
