package full

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

// The note in an assistant's own global instructions file (Claude's
// ~/.claude/CLAUDE.md, Codex's ~/.codex/AGENTS.md, Antigravity's
// ~/.gemini/GEMINI.md). It sits between two marker lines of this program at
// the END of the file; nothing outside the markers is ever touched, a dated
// copy is made before the first change, and the block is checked by shape
// before it is replaced or removed.
const bom = "\xef\xbb\xbf"

const (
	instrBegin       = "<!-- >>> plainhome-ai-connector (managed, remove with the wizard's undo) -->"
	instrEnd         = "<!-- <<< plainhome-ai-connector -->"
	instrBeginPrefix = "<!-- >>> plainhome-ai-connector"
	instrEndPrefix   = "<!-- <<< plainhome-ai-connector"

	instrMaxLines = 8
	instrMaxBytes = 1500
)

func instrBeginFor(suffix string) string {
	return instrBeginPrefix + suffix + " (managed, remove with the wizard's undo) -->"
}

func instrEndFor(suffix string) string { return instrEndPrefix + suffix + " -->" }

// suffixTag starts a note body that belongs to a Home Assistant with a name of its
// own: the writing functions keep their signatures, the suffix travels in the body.
const suffixTag = "\x00suffix="

// NoteWithSuffix marks body as the note of the block with this name suffix.
func NoteWithSuffix(suffix, body string) string {
	if suffix == "" {
		return body
	}
	return suffixTag + suffix + "\x00" + body
}

// splitNote takes the suffix mark off a note body.
func splitNote(body string) (suffix, rest string, err error) {
	if r, ok := strings.CutPrefix(body, suffixTag); ok {
		i := strings.IndexByte(r, 0)
		if i < 0 {
			return "", "", errors.New("the note's name suffix is not closed")
		}
		suffix, body = r[:i], r[i+1:]
		if suffix == "" || CheckSuffix(suffix) != nil {
			return "", "", errors.New("the name suffix is not allowed")
		}
	}
	return suffix, body, nil
}

// InstructionsInfo is what InstructionsInspect finds.
type InstructionsInfo struct {
	Exists, HasBlock bool
	BlockFingerprint string
	// OwnShape: the text between the markers is one of the program's own
	// texts (for some folder), whoever's notes know it.
	OwnShape bool
}

// InstructionsResult is what InstructionsWrite did.
type InstructionsResult struct {
	Created          bool
	BackupPath       string
	BlockFingerprint string
}

// ErrReadOnly: the file is read-only (a Windows attribute or mode 0444): the
// program does not replace it (a rename would go through the protection).
var ErrReadOnly = errors.New("the file is read-only")

// InstructionsWritable reports whether the file can be written by this
// program: missing, or a regular file whose owner may write it (a folder at that
// path is not a file, so it is not writable).
func InstructionsWritable(path string) bool {
	fi, err := os.Lstat(path)
	if err != nil {
		return true
	}
	return fi.Mode()&os.ModeSymlink == 0 && !fi.IsDir() && fi.Mode().Perm()&0o200 != 0
}

// InstructionsBlock is the exact text of the block for body (the note, one or
// a few lines): LF only, one trailing newline.
func InstructionsBlock(body string) (string, error) {
	suffix, body, err := splitNote(body)
	if err != nil {
		return "", err
	}
	body = strings.TrimRight(strings.ReplaceAll(body, "\r\n", "\n"), "\n")
	if strings.TrimSpace(body) == "" {
		return "", errors.New("the note is empty")
	}
	if len(body) > instrMaxBytes {
		return "", errors.New("the note is too long")
	}
	lines := strings.Split(body, "\n")
	if len(lines) > instrMaxLines {
		return "", errors.New("the note has too many lines")
	}
	for _, l := range lines {
		for _, r := range l {
			if r < 0x20 && r != '\t' || r == 0x7f {
				return "", errors.New("the note holds a control character")
			}
		}
		if strings.Contains(l, "<!--") || strings.Contains(l, "-->") || strings.Contains(l, "plainhome-ai-connector") {
			return "", errors.New("the note holds a marker")
		}
	}
	return instrBeginFor(suffix) + "\n" + body + "\n" + instrEndFor(suffix) + "\n", nil
}

// isInstrBegin: the begin marker of this suffix ("-cabin" is not a block of the plain name).
func isInstrBegin(line, suffix string) bool {
	rest, ok := strings.CutPrefix(line, instrBeginPrefix+suffix)
	return ok && (rest == "" || rest[0] == ' ' || rest[0] == '\t')
}

func findInstrBlock(raw []byte, suffix string) (l loc, found bool, err error) {
	begins, ends := 0, 0
	endAt := -1
	pos := 0
	for pos < len(raw) {
		nl := bytes.IndexByte(raw[pos:], '\n')
		lineEnd, next := len(raw), len(raw)
		if nl >= 0 {
			lineEnd, next = pos+nl, pos+nl+1
		}
		// an editor may have put a byte order mark at the very start of the file:
		// it belongs to the file, not to the block
		from := pos
		if pos == 0 && bytes.HasPrefix(raw, []byte(bom)) {
			from = len(bom)
		}
		line := strings.TrimSuffix(string(raw[from:lineEnd]), "\r")
		switch {
		case isInstrBegin(line, suffix):
			begins++
			if begins == 1 {
				l.start = from
			}
		case strings.TrimRight(line, " \t") == instrEndFor(suffix):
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

// instrOwnShape: block (markers included) is the begin marker, a body that
// equals one of the program's note templates ({folder} stands for any one
// line of text) and the end marker.
func instrOwnShape(block []byte, templates []string, suffix string) bool {
	n := strings.TrimSuffix(strings.ReplaceAll(string(block), "\r\n", "\n"), "\n")
	lines := strings.Split(n, "\n")
	if len(lines) < 3 || lines[0] != instrBeginFor(suffix) || lines[len(lines)-1] != instrEndFor(suffix) {
		return false
	}
	body := strings.Join(lines[1:len(lines)-1], "\n")
	for _, t0 := range templates {
		// a template may hold two notes, the plain one and the one of a Home Assistant
		// with a name of its own, apart by a line "<!--or-->": either is the program's
		for _, t := range strings.Split(t0, "\n<!--or-->\n") {
			t = strings.TrimRight(strings.ReplaceAll(t, "\r\n", "\n"), "\n")
			// {folder}, {rules}, {location} ... stand for any one piece of text on a line
			parts := regexp.MustCompile(`\{[a-z_]+\}`).Split(t, -1)
			for i := range parts {
				parts[i] = regexp.QuoteMeta(parts[i])
			}
			re, err := regexp.Compile(`^` + strings.Join(parts, `[^\n]+`) + `$`)
			if err == nil && re.MatchString(body) {
				return true
			}
		}
	}
	return false
}

// InstructionsInspect reads the file (never through a link). A damaged block
// (a marker alone, or two blocks) is an error.
func InstructionsInspect(path string, templates []string) (InstructionsInfo, error) {
	return InstructionsInspectFor(path, "", templates)
}

// InstructionsInspectFor looks at the block of one name suffix.
func InstructionsInspectFor(path, suffix string, templates []string) (InstructionsInfo, error) {
	raw, fi, err := readProfile(path)
	if err != nil || fi == nil {
		return InstructionsInfo{}, err
	}
	info := InstructionsInfo{Exists: true}
	l, found, err := findInstrBlock(raw, suffix)
	if err != nil {
		return info, err
	}
	if found {
		info.HasBlock = true
		info.BlockFingerprint = blockFingerprint(raw[l.start:l.end])
		info.OwnShape = instrOwnShape(raw[l.start:l.end], templates, suffix)
	}
	return info, nil
}

// InstructionsWrite adds the block at the end of the file (created, with its
// folder, when missing) or replaces the one that is there; the caller has
// decided with InstructionsInspect that this is allowed. An existing file is
// first copied to a dated .bak.
func InstructionsWrite(path, body string, now time.Time) (InstructionsResult, error) {
	suffix, _, err := splitNote(body)
	if err != nil {
		return InstructionsResult{}, err
	}
	block, err := InstructionsBlock(body)
	if err != nil {
		return InstructionsResult{}, err
	}
	res := InstructionsResult{BlockFingerprint: blockFingerprint([]byte(block))}
	raw, fi, err := readProfile(path)
	if err != nil {
		return InstructionsResult{}, err
	}
	l, found, err := findInstrBlock(raw, suffix)
	if err != nil {
		return InstructionsResult{}, err
	}
	// the file's own line endings throughout: CRLF when most of its lines end that way, else LF
	// (always LF for a file this program makes)
	block = withLineEnding(block, raw)
	var out []byte
	switch {
	case found:
		b := block
		if l.noNL {
			b = trimEOL(b)
		}
		out = append(append(append([]byte{}, raw[:l.start]...), b...), raw[l.end:]...)
	case len(raw) == 0:
		out = []byte(block)
	case raw[len(raw)-1] == '\n':
		out = append(append([]byte{}, raw...), block...)
	default:
		sep := "\n"
		if strings.Contains(block, "\r\n") {
			sep = "\r\n"
		}
		out = append(append(append([]byte{}, raw...), sep...), trimEOL(block)...)
	}
	if fi == nil {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			return InstructionsResult{}, err
		}
		if err := createExcl(path, out, 0o644); err != nil {
			return InstructionsResult{}, err
		}
		res.Created = true
		return res, nil
	}
	if bytes.Equal(out, raw) {
		return res, nil
	}
	if fi.Mode().Perm()&0o200 == 0 {
		return InstructionsResult{}, ErrReadOnly
	}
	backup, err := replaceFile(path, fi, raw, out, fi.Mode().Perm(), true, now)
	if err != nil {
		return InstructionsResult{}, err
	}
	res.BackupPath = backup
	return res, nil
}

// trimEOL drops one final line ending, LF or CRLF.
func trimEOL(b string) string {
	b = strings.TrimSuffix(b, "\n")
	return strings.TrimSuffix(b, "\r")
}

// withLineEnding gives block (LF only) the line endings of raw: CRLF when more of raw's
// lines end in CRLF than in a bare LF, otherwise LF.
func withLineEnding(block string, raw []byte) string {
	crlf := bytes.Count(raw, []byte("\r\n"))
	lf := bytes.Count(raw, []byte("\n")) - crlf
	if crlf > lf {
		return strings.ReplaceAll(block, "\n", "\r\n")
	}
	return block
}

// InstructionsRemove takes the block out and leaves every other byte alone;
// with deleteIfEmpty a file that holds nothing else is deleted. The block must
// be the program's: its fingerprint equals expect, or, when expect is empty,
// it has the program's own shape; otherwise nothing changes (ErrChanged).
func InstructionsRemove(path string, deleteIfEmpty bool, expect string, templates []string, now time.Time) (bool, error) {
	return InstructionsRemoveFor(path, "", deleteIfEmpty, expect, templates, now)
}

// InstructionsRemoveFor removes the block of one name suffix and no other.
func InstructionsRemoveFor(path, suffix string, deleteIfEmpty bool, expect string, templates []string, now time.Time) (bool, error) {
	raw, fi, err := readProfile(path)
	if err != nil || fi == nil {
		return false, err
	}
	l, found, err := findInstrBlock(raw, suffix)
	if err != nil || !found {
		return false, err
	}
	blk := raw[l.start:l.end]
	if expect != "" {
		if blockFingerprint(blk) != expect {
			return false, ErrChanged
		}
	} else if !instrOwnShape(blk, templates, suffix) {
		return false, ErrChanged
	}
	start := l.start
	if l.noNL && start > 0 && raw[start-1] == '\n' {
		start--
		if start > 0 && raw[start-1] == '\r' {
			start--
		}
	}
	out := append(append([]byte{}, raw[:start]...), raw[l.end:]...)
	if fi.Mode().Perm()&0o200 == 0 {
		return false, ErrReadOnly
	}
	// a byte order mark alone is as empty as nothing: an editor put it there, not the person's words
	if (len(out) == 0 || string(out) == bom) && deleteIfEmpty {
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

// InstructionsBlockFingerprint is the fingerprint InstructionsInspect and
// InstructionsWrite report for the block text block (markers included).
func InstructionsBlockFingerprint(block string) string { return blockFingerprint([]byte(block)) }
