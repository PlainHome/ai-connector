package main

import (
	"archive/zip"
	"bytes"
	"fmt"
	"io"
	"io/fs"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"
	"unicode/utf16"
)

const (
	maxDepth    = 6
	maxEntry    = 1 << 30
	minRun      = 4
	excerptSpan = 110
)

// Finding is one reported hit.
type Finding struct {
	Where string // container!/path
	Pos   string // line number, @0xoffset or "path"
	Rule  string
	Text  string
	token string // the matched word up to the next separator: the key for merging
	count int    // how many equal findings were merged (binaries only), 0 or 1 when one
}

func (f Finding) String() string {
	more := ""
	if f.count > 1 {
		more = fmt.Sprintf(" (x%d)", f.count)
	}
	return fmt.Sprintf("%s:%s: [%s] %s%s", f.Where, f.Pos, f.Rule, f.Text, more)
}

// Scanner walks paths and collects findings.
type Scanner struct {
	Words    []privateWord
	Findings []Finding
	Errors   []string
	Files    int
	tree     string // path inside the tree of the file being checked
}

func (s *Scanner) fail(format string, a ...any) {
	s.Errors = append(s.Errors, fmt.Sprintf(format, a...))
}

// ScanPath scans one argument: a zip, a directory or a single file.
func (s *Scanner) ScanPath(p string) {
	st, err := os.Stat(p)
	if err != nil {
		s.fail("cannot read %s: %v", p, err)
		return
	}
	if st.IsDir() {
		before := s.Files
		names := map[string]bool{}
		readmes := map[string][]byte{}
		err := filepath.WalkDir(p, func(fp string, d fs.DirEntry, err error) error {
			if err != nil {
				s.fail("cannot read %s: %v", fp, err)
				return nil
			}
			if d.IsDir() || d.Type()&fs.ModeSymlink != 0 {
				return nil
			}
			rel, _ := filepath.Rel(p, fp)
			rel = filepath.ToSlash(rel)
			data, err := os.ReadFile(fp)
			if err != nil {
				s.fail("cannot read %s: %v", fp, err)
				return nil
			}
			names[rel] = true
			if path.Base(rel) == "README.md" {
				readmes[rel] = data
			}
			s.scanData(strings.TrimRight(p, "/")+"/"+rel, rel, data, 0)
			return nil
		})
		s.checkLinks(strings.TrimRight(p, "/"), names, readmes)
		if err != nil {
			s.fail("cannot walk %s: %v", p, err)
		}
		if s.Files == before {
			s.fail("%s holds no files: nothing was checked", p)
		}
		return
	}
	data, err := os.ReadFile(p)
	if err != nil {
		s.fail("cannot read %s: %v", p, err)
		return
	}
	if !isZip(data) && strings.EqualFold(filepath.Ext(p), ".zip") {
		s.fail("%s is not a readable zip", p)
		return
	}
	before := s.Files
	s.scanData(p, filepath.Base(p), data, 0)
	if s.Files == before {
		s.fail("%s holds no files: nothing was checked", p)
	}
}

func isZip(b []byte) bool { return len(b) > 4 && bytes.HasPrefix(b, []byte("PK\x03\x04")) }

// scanData checks one file's bytes. where is the label shown; rel is the path inside the
// tree being checked (used for the forbidden-path rules).
func (s *Scanner) scanData(where, rel string, data []byte, depth int) {
	if isZip(data) && depth < maxDepth {
		zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
		if err == nil {
			s.scanZip(where, zr, depth)
			return
		}
		if depth == 0 {
			s.fail("%s looks like a zip but cannot be read: %v", where, err)
			return
		}
		// inside an archive, an unreadable zip is checked as bytes below
	}
	s.Files++
	tree := strings.TrimPrefix(rel, "source/")
	if r, bad := pathHit(tree); bad {
		s.add(where, "path", "forbidden-path", "a file of this kind is not published: "+r)
	}
	s.tree = tree
	s.scanContent(where, rel, data)
}

func (s *Scanner) scanZip(where string, zr *zip.Reader, depth int) {
	names := map[string]bool{}
	readmes := map[string][]byte{}
	defer func() { s.checkLinks(where, names, readmes) }()
	for _, f := range zr.File {
		if strings.HasSuffix(f.Name, "/") {
			continue
		}
		if f.UncompressedSize64 > maxEntry {
			s.fail("%s!/%s is too large to check", where, f.Name)
			continue
		}
		rc, err := f.Open()
		if err != nil {
			s.fail("cannot read %s!/%s: %v", where, f.Name, err)
			continue
		}
		data, err := io.ReadAll(io.LimitReader(rc, maxEntry+1))
		rc.Close()
		if err != nil {
			s.fail("cannot read %s!/%s: %v", where, f.Name, err)
			continue
		}
		names[f.Name] = true
		if path.Base(f.Name) == "README.md" {
			readmes[f.Name] = data
		}
		s.scanData(where+"!/"+f.Name, f.Name, data, depth+1)
	}
}

func (s *Scanner) addTok(where, pos, rule, text, tok string) {
	s.Findings = append(s.Findings, Finding{Where: where, Pos: pos, Rule: rule, Text: text, token: tok})
}

// token: the text from a match to the next separator, at most 20 bytes.
func token(s string, idx int) string {
	end := idx
	for end < len(s) && end-idx < 20 && !strings.ContainsRune(" \t\"'`<>()[]{},;", rune(s[end])) {
		end++
	}
	return s[idx:end]
}

func (s *Scanner) add(where, pos, rule, text string) {
	s.Findings = append(s.Findings, Finding{Where: where, Pos: pos, Rule: rule, Text: text})
}

// scanContent: private words and generic rules over the names, and over the content as
// text lines or, for a binary, as byte strings (ASCII/UTF-8 and UTF-16LE).
func (s *Scanner) scanContent(where, rel string, data []byte) {
	// private words also apply to the file's own name
	s.checkString(where, "path", rel, 0, false)
	if len(data) >= 2 && data[0] == 0xFF && data[1] == 0xFE { // UTF-16LE with a byte order mark
		s.scanText(where, decodeUTF16(data[2:]))
		return
	}
	if isBinary(data) {
		s.scanBinary(where, data)
		return
	}
	s.scanText(where, string(data))
}

func isBinary(data []byte) bool {
	n := len(data)
	if n > 8192 {
		n = 8192
	}
	return bytes.IndexByte(data[:n], 0) >= 0
}

func decodeUTF16(b []byte) string {
	u := make([]uint16, len(b)/2)
	for i := range u {
		u[i] = uint16(b[2*i]) | uint16(b[2*i+1])<<8
	}
	return string(utf16.Decode(u))
}

func (s *Scanner) scanText(where, text string) {
	for i, line := range strings.Split(text, "\n") {
		if line == "" {
			continue
		}
		s.checkString(where, fmt.Sprint(i+1), strings.TrimSuffix(line, "\r"), 0, true)
	}
}

func (s *Scanner) scanBinary(where string, data []byte) {
	// A Go program repeats the same string (a module path) thousands of times: report each
	// distinct finding once, with the number of times it was seen.
	first := len(s.Findings)
	defer func() { s.dedupe(first) }()
	// ASCII / UTF-8 runs
	start := -1
	flush := func(end int) {
		if start >= 0 && end-start >= minRun {
			s.checkString(where, fmt.Sprintf("@0x%x", start), string(data[start:end]), start, true)
		}
		start = -1
	}
	for i, b := range data {
		if b >= 0x20 && b != 0x7f || b == '\t' {
			if start < 0 {
				start = i
			}
		} else {
			flush(i)
		}
	}
	flush(len(data))
	// UTF-16LE runs: printable ASCII character, zero byte, repeated. Both byte alignments.
	for align := 0; align < 2; align++ {
		var run []byte
		runStart := 0
		flush16 := func() {
			if len(run) >= minRun {
				s.checkString(where, fmt.Sprintf("@0x%x(utf16)", runStart), string(run), runStart, true)
			}
			run = run[:0]
		}
		for i := align; i+1 < len(data); i += 2 {
			c, hi := data[i], data[i+1]
			if hi == 0 && (c >= 0x20 && c < 0x7f || c == '\t') {
				if len(run) == 0 {
					runStart = i
				}
				run = append(run, c)
			} else {
				flush16()
			}
		}
		flush16()
	}
}

// checkString applies the private words and, when generic is set, the generic rules.
func (s *Scanner) checkString(where, pos, str string, _ int, generic bool) {
	for _, w := range s.Words {
		if w.allowedIn(s.tree) {
			continue
		}
		for _, idx := range w.find(str) {
			s.addTok(where, pos, fmt.Sprintf("private:L%d", w.lineNum), excerpt(str, idx), token(str, idx))
		}
	}
	if !generic {
		return
	}
	for _, r := range genericRules {
		for _, idx := range r.find(str) {
			s.addTok(where, pos, r.name, excerpt(str, idx), token(str, idx))
		}
	}
}

func excerpt(s string, idx int) string {
	lo, hi := idx-excerptSpan/3, idx+excerptSpan
	if lo < 0 {
		lo = 0
	}
	if hi > len(s) {
		hi = len(s)
	}
	for lo > 0 && lo < len(s) && s[lo]&0xC0 == 0x80 {
		lo--
	}
	for hi < len(s) && s[hi]&0xC0 == 0x80 {
		hi++
	}
	out := strings.TrimSpace(s[lo:hi])
	out = strings.Map(func(r rune) rune {
		if r < 0x20 {
			return ' '
		}
		return r
	}, out)
	if lo > 0 {
		out = "…" + out
	}
	if hi < len(s) {
		out += "…"
	}
	return out
}

// dedupe merges equal findings (same file, rule and text) made since index first.
func (s *Scanner) dedupe(first int) {
	seen := map[Finding]int{}
	var kept []Finding
	for _, f := range s.Findings[first:] {
		key := Finding{Where: f.Where, Rule: f.Rule, token: f.token}
		if i, ok := seen[key]; ok {
			kept[i].count++
			continue
		}
		seen[key] = len(kept)
		f.count = 1
		kept = append(kept, f)
	}
	s.Findings = append(s.Findings[:first], kept...)
}

var linkRe = regexp.MustCompile(`!?\[[^\]]*\]\(<?([^)\s>]+)>?(?:\s+"[^"]*")?\)|(?:src|href)="([^"]+)"`)
var schemeRe = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9+.-]*:`)

// checkLinks: a README must not link (or show an image) to a file that is not in the same
// archive, resolved from the README's own folder. A person who opens the zip would meet a
// broken link or picture.
func (s *Scanner) checkLinks(where string, names map[string]bool, readmes map[string][]byte) {
	for name, data := range readmes {
		dir := path.Dir(name)
		for i, line := range strings.Split(string(data), "\n") {
			for _, m := range linkRe.FindAllStringSubmatch(line, -1) {
				target := m[1]
				if target == "" {
					target = m[2]
				}
				if target == "" || strings.HasPrefix(target, "#") || strings.HasPrefix(target, "//") || schemeRe.MatchString(target) {
					continue
				}
				if j := strings.IndexAny(target, "#?"); j >= 0 {
					target = target[:j]
				}
				if u, err := url.PathUnescape(target); err == nil {
					target = u
				}
				full := path.Clean(path.Join(dir, target))
				if names[full] || names[strings.TrimSuffix(full, "/")] {
					continue
				}
				isDir := false
				for n := range names {
					if strings.HasPrefix(n, full+"/") {
						isDir = true
						break
					}
				}
				if !isDir {
					s.add(where+"!/"+name, fmt.Sprint(i+1), "dangling-link", "links to a file that is not in this download: "+target)
				}
			}
		}
	}
}
