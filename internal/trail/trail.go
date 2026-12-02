// Package trail is the one place a line of the program's log passes through.
// Every line is cleaned by Scrub before it is written, whatever wrote it: an
// access key, a start code, an encryption key, the query string of a web
// address and anything else that looks like a long secret never reach the log
// file, and so never the report a person hands to a helper.
//
// A Trail also knows whether the detailed trail is on (builds whose version
// contains "dev" or "beta"): Detailf lines (every page, every call, every plan and apply
// row) are written only then, Logf lines always.
package trail

import (
	"fmt"
	"regexp"
	"strings"
	"sync"
)

// Removed replaces what Scrub takes out.
const Removed = "[removed]"

var (
	// a question mark inside a word, followed by more of the word: the query
	// string of an address or a request path ("what? yes" is not touched)
	queryRE = regexp.MustCompile(`(\S)\?\S+`)
	// a fragment of a web address
	fragmentRE = regexp.MustCompile(`(://\S*?)#\S+`)
	// a long run of characters a key is made of; it must hold a digit and an
	// upper-case letter so that long lower-case names and paths stay readable
	runRE = regexp.MustCompile(`[A-Za-z0-9_\-.+=]{24,}`)
	// a long hexadecimal number (a key or a hash)
	hexRE = regexp.MustCompile(`\b[0-9a-fA-F]{32,}\b`)
	// what stands after a word that announces a secret
	bearerRE = regexp.MustCompile(`(?i)\b(bearer|basic)\s+\S+`)
	// a secret written as name=value, name: value or JSON/YAML ("name": "value")
	assignRE = regexp.MustCompile(`(?i)(["']?\b(?:password|passwd|secret|token|authorization)["']?\s*=\s*)("[^"]*"|'[^']*'|[^\s,}]+)`)
	// the same with a colon (JSON, YAML): a quoted value, or an unquoted one of 12 characters or
	// more, so that prose such as "sign-in token: expired" stays readable
	colonRE = regexp.MustCompile(`(?i)(["']?\b(?:password|passwd|secret|token|authorization)["']?\s*:\s*)("[^"]*"|'[^']*'|[^\s,}"']{12,})`)
	// a standard base64 secret: '/' is part of it, which cuts runRE's runs short
	slashRunRE = regexp.MustCompile(`[A-Za-z0-9_\-.+=/]{24,}`)
	// a key written in lower case, groups of four joined by dashes
	dashedKeyRE = regexp.MustCompile(`(?i)\b[a-z0-9]{4}(?:-[a-z0-9]{4}){5,}\b`)
	// every kind of line break (and the other characters that end a line)
	breakRE = regexp.MustCompile("[\r\n\v\f\u0085\u2028\u2029]+")
)

// Scrub cleans one line of the log. It is the only cleaning function.
func Scrub(s string) string {
	s = breakRE.ReplaceAllString(s, " ")
	s = bearerRE.ReplaceAllString(s, "$1 "+Removed)
	s = assignRE.ReplaceAllString(s, "${1}"+Removed)
	s = colonRE.ReplaceAllString(s, "${1}"+Removed)
	s = queryRE.ReplaceAllString(s, "${1}?"+Removed)
	s = fragmentRE.ReplaceAllString(s, "${1}#"+Removed)
	s = hexRE.ReplaceAllString(s, Removed)
	s = dashedKeyRE.ReplaceAllString(s, Removed)
	s = slashRunRE.ReplaceAllStringFunc(s, func(m string) string {
		if looksLikeSlashSecret(m) {
			return Removed
		}
		return m
	})
	s = runRE.ReplaceAllStringFunc(s, func(m string) string {
		if looksLikeSecret(m) {
			return Removed
		}
		return m
	})
	return s
}

// looksLikeSlashSecret: a long run with '/' in it is a secret only when at least
// two of its parts, cut at '/', are each a key by themselves (eight characters
// or more, with a digit and an upper-case letter). A path of a person's folders
// has words between its slashes and stays readable.
func looksLikeSlashSecret(m string) bool {
	if !strings.Contains(m, "/") {
		return false
	}
	n := 0
	for _, part := range strings.Split(m, "/") {
		if len(part) >= 8 && looksLikeSecret(part) {
			n++
		}
	}
	return n >= 2
}

func looksLikeSecret(m string) bool {
	var digit, upper bool
	for _, r := range m {
		switch {
		case r >= '0' && r <= '9':
			digit = true
		case r >= 'A' && r <= 'Z':
			upper = true
		}
	}
	return digit && upper
}

// Trail writes scrubbed lines to a sink. The zero value and a nil *Trail
// write nothing.
type Trail struct {
	sink     func(format string, a ...any)
	detailed bool

	mu     sync.Mutex
	hidden []string
}

// New returns a Trail that writes to sink. detailed turns Detailf on.
func New(sink func(format string, a ...any), detailed bool) *Trail {
	return &Trail{sink: sink, detailed: detailed}
}

// Hide registers a value that must never appear in a line, exactly as it is
// (the start code, the session key, an access key the program holds). Short
// values are ignored: they would damage ordinary words.
func (t *Trail) Hide(v string) {
	if t == nil || len(v) < 8 {
		return
	}
	t.mu.Lock()
	t.hidden = append(t.hidden, v)
	t.mu.Unlock()
}

// Detailed reports whether Detailf writes.
func (t *Trail) Detailed() bool { return t != nil && t.detailed }

func (t *Trail) clean(line string) string {
	t.mu.Lock()
	hidden := append([]string(nil), t.hidden...)
	t.mu.Unlock()
	for _, h := range hidden {
		line = strings.ReplaceAll(line, h, Removed)
	}
	return Scrub(line)
}

// Logf writes one line. This is the function every other writer funnels into.
func (t *Trail) Logf(format string, a ...any) {
	if t == nil || t.sink == nil {
		return
	}
	t.sink("%s", t.clean(fmt.Sprintf(format, a...)))
}

// Detailf writes one line of the detailed trail, only when it is on.
func (t *Trail) Detailf(format string, a ...any) {
	if t.Detailed() {
		t.Logf(format, a...)
	}
}
