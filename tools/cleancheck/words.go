package main

import (
	"fmt"
	"os"
	"strings"
)

// A private word list is a text file, one entry per line:
//
//	# a comment (whole line)
//	word                        matched case-insensitively, as a substring
//	=word                       the same, but only as a whole word (no letter or digit on either side)
//	word !! context !! context  the entry does NOT count where it sits inside one of the contexts
//	word @@ folder/ @@ file.txt the entry does NOT count in a file whose path (inside the tree,
//	                            without a leading "source/") starts with that text
//
// Both kinds of allowance can be combined on one line: contexts first, then the paths.
//
// A context is an ordinary string that contains the word, for example the entry
// "abc !! zabcz" lets "zabcz" pass but still catches "abc" anywhere else, even on the same
// line. Contexts are case-insensitive. Blank lines are ignored.
type privateWord struct {
	word    string // lower-cased
	whole   bool
	allow   []string // lower-cased contexts
	paths   []string // path prefixes where the word is allowed
	lineNum int
}

func parseWords(data string) ([]privateWord, error) {
	var out []privateWord
	for i, raw := range strings.Split(data, "\n") {
		line := strings.TrimSpace(strings.TrimSuffix(raw, "\r"))
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		segs := strings.Split(line, "@@")
		w := privateWord{lineNum: i + 1}
		for _, p := range segs[1:] {
			p = strings.TrimSpace(p)
			if p == "" {
				return nil, fmt.Errorf("line %d: an empty allowed path", i+1)
			}
			w.paths = append(w.paths, p)
		}
		parts := strings.Split(segs[0], "!!")
		word := strings.TrimSpace(parts[0])
		if strings.HasPrefix(word, "=") {
			w.whole = true
			word = strings.TrimSpace(word[1:])
		}
		w.word = strings.ToLower(word)
		if w.word == "" {
			return nil, fmt.Errorf("line %d: an entry without a word", i+1)
		}
		for _, c := range parts[1:] {
			c = strings.ToLower(strings.TrimSpace(c))
			if c == "" {
				return nil, fmt.Errorf("line %d: an empty allow context", i+1)
			}
			if !strings.Contains(c, w.word) {
				return nil, fmt.Errorf("line %d: an allow context must contain the word it allows", i+1)
			}
			w.allow = append(w.allow, c)
		}
		out = append(out, w)
	}
	return out, nil
}

func loadWords(path string) ([]privateWord, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("the private word list %s cannot be read: %v", path, err)
	}
	w, err := parseWords(string(data))
	if err != nil {
		return nil, fmt.Errorf("%s: %v", path, err)
	}
	return w, nil
}

// allowedIn: the word is excused in the file at tree path p.
func (w privateWord) allowedIn(p string) bool {
	for _, pre := range w.paths {
		if strings.HasPrefix(p, pre) {
			return true
		}
	}
	return false
}

func isWordByte(b byte) bool {
	return b >= '0' && b <= '9' || b >= 'a' && b <= 'z' || b >= 'A' && b <= 'Z' || b == '_' || b >= 0x80
}

// find returns the byte indexes (in s) of every occurrence that is not excused.
func (w privateWord) find(s string) []int {
	low := strings.ToLower(s)
	if len(low) != len(s) { // a letter whose lower case has another length: match on the original
		low = s
	}
	var out []int
	for from := 0; ; {
		j := strings.Index(low[from:], w.word)
		if j < 0 {
			break
		}
		idx := from + j
		from = idx + 1
		end := idx + len(w.word)
		if w.whole {
			if idx > 0 && isWordByte(low[idx-1]) || end < len(low) && isWordByte(low[end]) {
				continue
			}
		}
		if w.excused(low, idx) {
			continue
		}
		out = append(out, idx)
	}
	return out
}

func (w privateWord) excused(low string, idx int) bool {
	for _, c := range w.allow {
		for off := 0; ; {
			k := strings.Index(c[off:], w.word)
			if k < 0 {
				break
			}
			inCtx := off + k // where the word sits inside the context
			off = off + k + 1
			start := idx - inCtx
			if start >= 0 && start+len(c) <= len(low) && low[start:start+len(c)] == c {
				return true
			}
		}
	}
	return false
}
