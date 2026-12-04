package assistants

import (
	"fmt"
	"strconv"
	"strings"
	"unicode/utf8"
)

// TOML (Codex). The file is never parsed and rewritten. A small lexer walks
// it statement by statement, tracking multi-line strings and bracket depth, so
// that markers and table headers are recognised only at the start of a
// statement and never inside a string or an array. Our block, sitting between
// two marker lines, is the only thing ever replaced or removed (plus the one
// blank line we added before it). Whatever the lexer or the analysis cannot be
// sure about is refused with config.unsupported_shape: appending to a file we
// misread would make it invalid, and Codex hangs on invalid TOML.

const (
	BeginMarker = "# >>> plainhome-ai-connector (managed, remove with the wizard's undo)"
	EndMarker   = "# <<< plainhome-ai-connector"
)

// MarkersFor returns the marker lines of the block named name. The plain name
// keeps the original markers; any other name gets its own, so several blocks of
// ours can sit in one file.
func MarkersFor(name string) (string, string) {
	if name == ServerName {
		return BeginMarker, EndMarker
	}
	return BeginMarker + " [" + name + "]", EndMarker + " [" + name + "]"
}

type tline struct {
	text string // without terminator
	eol  string // "\n", "\r\n" or "" (last line without terminator)
}

func splitLines(s string) []tline {
	var out []tline
	for len(s) > 0 {
		i := strings.IndexByte(s, '\n')
		if i < 0 {
			out = append(out, tline{s, ""})
			break
		}
		t, eol := s[:i], "\n"
		if strings.HasSuffix(t, "\r") {
			t, eol = t[:len(t)-1], "\r\n"
		}
		out = append(out, tline{t, eol})
		s = s[i+1:]
	}
	return out
}

func joinLines(ls []tline) []byte {
	var sb strings.Builder
	for _, l := range ls {
		sb.WriteString(l.text)
		sb.WriteString(l.eol)
	}
	return []byte(sb.String())
}

func detectEOL(ls []tline) string {
	for _, l := range ls {
		if l.eol != "" {
			return l.eol
		}
	}
	return "\n"
}

// ---- lexer ----

type stmtKind int

const (
	kBlank stmtKind = iota
	kComment
	kHeader
	kKV
)

type stmt struct {
	kind       stmtKind
	start, end int      // line range, inclusive
	path       []string // header: the table path; kv: the key segments
	array      bool
	valLine    string // kv: text after the first '=' on the first line
}

func isSp(c byte) bool { return c == ' ' || c == '\t' }

func skipSp(t string, q int) int {
	for q < len(t) && isSp(t[q]) {
		q++
	}
	return q
}

func isBareKey(c byte) bool {
	return c == '_' || c == '-' || (c >= '0' && c <= '9') || (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z')
}

// decodeBasic decodes a single-line basic string whose opening quote is t[q].
func decodeBasic(t string, q int) (string, int, bool) {
	var sb strings.Builder
	q++
	for q < len(t) {
		c := t[q]
		switch {
		case c == '"':
			return sb.String(), q + 1, true
		case c == '\\':
			if q+1 >= len(t) {
				return "", q, false
			}
			q++
			switch t[q] {
			case 'b':
				sb.WriteByte('\b')
			case 't':
				sb.WriteByte('\t')
			case 'n':
				sb.WriteByte('\n')
			case 'f':
				sb.WriteByte('\f')
			case 'r':
				sb.WriteByte('\r')
			case '"':
				sb.WriteByte('"')
			case '\\':
				sb.WriteByte('\\')
			case 'u', 'U':
				n := 4
				if t[q] == 'U' {
					n = 8
				}
				if q+1+n > len(t) {
					return "", q, false
				}
				v, err := strconv.ParseUint(t[q+1:q+1+n], 16, 32)
				if err != nil || !utf8.ValidRune(rune(v)) {
					return "", q, false
				}
				sb.WriteRune(rune(v))
				q += n
			default:
				return "", q, false
			}
			q++
		default:
			sb.WriteByte(c)
			q++
		}
	}
	return "", q, false
}

// parseKey reads dotted key segments starting at t[q].
func parseKey(t string, q int) ([]string, int, bool) {
	var segs []string
	for {
		q = skipSp(t, q)
		if q >= len(t) {
			return nil, q, false
		}
		switch {
		case t[q] == '"':
			s, nq, ok := decodeBasic(t, q)
			if !ok {
				return nil, q, false
			}
			segs, q = append(segs, s), nq
		case t[q] == '\'':
			e := strings.IndexByte(t[q+1:], '\'')
			if e < 0 {
				return nil, q, false
			}
			segs, q = append(segs, t[q+1:q+1+e]), q+e+2
		case isBareKey(t[q]):
			s := q
			for q < len(t) && isBareKey(t[q]) {
				q++
			}
			segs = append(segs, t[s:q])
		default:
			return nil, q, false
		}
		q = skipSp(t, q)
		if q < len(t) && t[q] == '.' {
			q++
			continue
		}
		return segs, q, true
	}
}

type lexer struct{ ls []tline }

// ml scans a multi-line string whose opening delimiter has been consumed.
func (x *lexer) ml(i, q int, quote byte, escapes bool) (int, int, bool) {
	delim := strings.Repeat(string(quote), 3)
	for {
		t := x.ls[i].text
		for q < len(t) {
			c := t[q]
			if escapes && c == '\\' {
				q += 2
				continue
			}
			if c == quote && strings.HasPrefix(t[q:], delim) {
				q += 3
				for k := 0; k < 2 && q < len(t) && t[q] == quote; k++ {
					q++
				}
				return i, q, true
			}
			q++
		}
		i++
		if i >= len(x.ls) {
			return i, 0, false
		}
		q = 0
	}
}

func singleString(t string, q int, quote byte) (int, bool) {
	q++
	for q < len(t) {
		if quote == '"' && t[q] == '\\' {
			q += 2
			continue
		}
		if t[q] == quote {
			return q + 1, true
		}
		q++
	}
	return q, false
}

// value scans a value from line i, column q; it returns the last line of the
// statement.
func (x *lexer) value(i, q int) (int, bool) {
	depth, saw := 0, false
	for {
		t := x.ls[i].text
		for q < len(t) {
			c := t[q]
			switch {
			case isSp(c):
				q++
			case c == '#':
				q = len(t)
			case c == '"' || c == '\'':
				saw = true
				if strings.HasPrefix(t[q:], strings.Repeat(string(c), 3)) {
					var ok bool
					if i, q, ok = x.ml(i, q+3, c, c == '"'); !ok {
						return i, false
					}
					t = x.ls[i].text
				} else {
					nq, ok := singleString(t, q, c)
					if !ok {
						return i, false
					}
					q = nq
				}
			case c == '[' || c == '{':
				depth++
				saw = true
				q++
			case c == ']' || c == '}':
				if depth--; depth < 0 {
					return i, false
				}
				q++
			default:
				saw = true
				q++
			}
		}
		if depth == 0 {
			return i, saw
		}
		if i++; i >= len(x.ls) {
			return i, false
		}
		q = 0
	}
}

func lex(ls []tline) ([]stmt, bool) {
	x := &lexer{ls}
	var out []stmt
	for i := 0; i < len(ls); {
		t := ls[i].text
		p := skipSp(t, 0)
		switch {
		case p == len(t):
			out = append(out, stmt{kind: kBlank, start: i, end: i})
			i++
		case t[p] == '#':
			out = append(out, stmt{kind: kComment, start: i, end: i})
			i++
		case t[p] == '[':
			array := p+1 < len(t) && t[p+1] == '['
			q := p + 1
			if array {
				q++
			}
			segs, q, ok := parseKey(t, q)
			if !ok || q >= len(t) || t[q] != ']' {
				return nil, false
			}
			q++
			if array {
				if q >= len(t) || t[q] != ']' {
					return nil, false
				}
				q++
			}
			if q = skipSp(t, q); q < len(t) && t[q] != '#' {
				return nil, false
			}
			out = append(out, stmt{kind: kHeader, start: i, end: i, path: segs, array: array})
			i++
		default:
			segs, q, ok := parseKey(t, p)
			if !ok || q >= len(t) || t[q] != '=' {
				return nil, false
			}
			end, ok := x.value(i, q+1)
			if !ok {
				return nil, false
			}
			out = append(out, stmt{kind: kKV, start: i, end: end, path: segs, valLine: t[q+1:]})
			i = end + 1
		}
	}
	return out, true
}

// ---- analysis ----

type tscan struct {
	ls       []tline
	bs, be   int // our block, -1 if none
	rs, re   int // foreign table region [rs,re), rs=-1 if none
	inline   bool
	stray    bool // key/value lines that belong to our table sit outside our block, or before its header
	blockURL string
	foreURL  string
	// Authorization header values ("Bearer …") of our block / the foreign table
	blockAuth string
	foreAuth  string
}

func (c tscan) info() EntryInfo {
	switch {
	case c.rs >= 0:
		return EntryInfo{Present: true, URL: c.foreURL, TokenFingerprint: bearerFingerprint(c.foreAuth)}
	case c.bs >= 0:
		return EntryInfo{Present: true, URL: c.blockURL, TokenFingerprint: bearerFingerprint(c.blockAuth)}
	case c.inline:
		return EntryInfo{Present: true}
	}
	return EntryInfo{}
}

func eqPath(a []string, b ...string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func hasPrefix(a []string, p ...string) bool { return len(a) >= len(p) && eqPath(a[:len(p)], p...) }

func stringValue(v string) string {
	v = strings.TrimSpace(v)
	switch {
	case strings.HasPrefix(v, `"""`), strings.HasPrefix(v, `'''`):
	case strings.HasPrefix(v, `"`):
		if s, _, ok := decodeBasic(v, 0); ok {
			return s
		}
	case strings.HasPrefix(v, `'`):
		if e := strings.IndexByte(v[1:], '\''); e >= 0 {
			return v[1 : 1+e]
		}
	}
	return ""
}

// authValue reads the Authorization header of the homeassistant table in
// the forms this package writes or a person typically writes:
// http_headers = { Authorization = "…" }, http_headers.Authorization = "…",
// or Authorization = "…" under [mcp_servers.homeassistant.http_headers].
func authValue(table []string, st stmt, name string) (string, bool) {
	switch {
	case eqPath(table, "mcp_servers", name) && eqPath(st.path, "http_headers"):
		v := st.valLine
		i := strings.Index(v, "Authorization")
		if i < 0 {
			return "", false
		}
		rest := strings.TrimLeft(v[i+len("Authorization"):], " \t")
		if !strings.HasPrefix(rest, "=") {
			return "", false
		}
		return stringValue(rest[1:]), true
	case eqPath(table, "mcp_servers", name) && eqPath(st.path, "http_headers", "Authorization"),
		eqPath(table, "mcp_servers", name, "http_headers") && eqPath(st.path, "Authorization"):
		return stringValue(st.valLine), true
	}
	return "", false
}

func scanTOML(s, path, name string) (*tscan, error) {
	beginMarker, endMarker := MarkersFor(name)
	bad := &Error{KeyUnsupportedShape, path}
	if strings.Contains(strings.ReplaceAll(s, "\r\n", ""), "\r") {
		return nil, bad
	}
	ls := splitLines(s)
	stmts, ok := lex(ls)
	if !ok {
		return nil, bad
	}
	c := &tscan{ls: ls, bs: -1, be: -1, rs: -1, re: -1}
	nb, ne := 0, 0
	for _, st := range stmts {
		if st.kind != kComment {
			continue
		}
		switch strings.TrimRight(ls[st.start].text, " \t") {
		case beginMarker:
			nb++
			c.bs = st.start
		case endMarker:
			ne++
			c.be = st.start
		}
	}
	if nb != 0 || ne != 0 {
		if nb != 1 || ne != 1 || c.be < c.bs {
			return nil, &Error{KeyUnexpectedMarkers, path}
		}
	}
	inBlock := func(st stmt) bool { return c.bs >= 0 && st.start >= c.bs && st.start <= c.be }

	var table []string
	sawBlockHeader, tableIsBlock := false, false
	var foreignHdr []int // indexes into stmts
	for i, st := range stmts {
		switch st.kind {
		case kHeader:
			table = st.path
			tableIsBlock = inBlock(st)
			if tableIsBlock {
				if st.array || !eqPath(st.path, "mcp_servers", name) {
					return nil, bad
				}
				sawBlockHeader = true
				continue
			}
			if st.array && eqPath(st.path, "mcp_servers") {
				return nil, bad
			}
			if hasPrefix(st.path, "mcp_servers", name) {
				if st.array {
					return nil, bad
				}
				foreignHdr = append(foreignHdr, i)
			}
		case kKV:
			if auth, ok := authValue(table, st, name); ok {
				if inBlock(st) {
					c.blockAuth = auth
				} else if c.foreAuth == "" {
					c.foreAuth = auth
				}
			}
			if eqPath(table, "mcp_servers", name) && eqPath(st.path, "url") {
				u := stringValue(st.valLine)
				if inBlock(st) {
					c.blockURL = u
				} else if c.foreURL == "" {
					c.foreURL = u
				}
			}
			if inBlock(st) {
				if !sawBlockHeader {
					c.stray = true
				}
				continue
			}
			if tableIsBlock {
				c.stray = true
			}
			if len(table) == 0 && st.path[0] == "mcp_servers" {
				return nil, bad // any root-level form: inline, dotted, quoted
			}
			if eqPath(table, "mcp_servers") && st.path[0] == name {
				c.inline = true
			}
		}
	}
	if len(foreignHdr) > 0 {
		first, last := foreignHdr[0], foreignHdr[len(foreignHdr)-1]
		for i := first; i <= last; i++ {
			if stmts[i].kind == kHeader && !hasPrefix(stmts[i].path, "mcp_servers", name) {
				return nil, bad // our region would not be contiguous
			}
		}
		end := stmts[last].end
		for i := last + 1; i < len(stmts) && stmts[i].kind != kHeader; i++ {
			if stmts[i].kind == kKV {
				end = stmts[i].end
			}
		}
		c.rs, c.re = stmts[first].start, end+1
		if c.bs >= 0 && c.bs >= c.rs && c.bs < c.re {
			return nil, bad
		}
	}
	return c, nil
}

func splitBOM(raw []byte) (string, string) {
	s := string(raw)
	if strings.HasPrefix(s, string(utf8BOM)) {
		return string(utf8BOM), s[len(utf8BOM):]
	}
	return "", s
}

func tomlInspect(raw []byte, path, name string) (EntryInfo, error) {
	_, s := splitBOM(raw)
	c, err := scanTOML(s, path, name)
	if err != nil {
		return EntryInfo{}, err
	}
	return c.info(), nil
}

func tomlStr(s string) string {
	var sb strings.Builder
	sb.WriteByte('"')
	for _, r := range s {
		switch {
		case r == '"':
			sb.WriteString(`\"`)
		case r == '\\':
			sb.WriteString(`\\`)
		case r == '\n':
			sb.WriteString(`\n`)
		case r == '\r':
			sb.WriteString(`\r`)
		case r == '\t':
			sb.WriteString(`\t`)
		case r == '\b':
			sb.WriteString(`\b`)
		case r == '\f':
			sb.WriteString(`\f`)
		case r < 0x20 || r == 0x7f:
			fmt.Fprintf(&sb, `\u%04X`, r)
		default:
			sb.WriteRune(r)
		}
	}
	sb.WriteByte('"')
	return sb.String()
}

func blockText(e Entry) []string {
	begin, end := MarkersFor(e.name())
	return []string{
		begin,
		"[mcp_servers." + e.name() + "]",
		"url = " + tomlStr(e.URL),
		"http_headers = { Authorization = " + tomlStr("Bearer "+e.Token) + " }",
		end,
	}
}

func tomlApply(raw []byte, e Entry, o WriteOptions, path string) (edit, error) {
	bom, s := splitBOM(raw)
	c, err := scanTOML(s, path, e.name())
	if err != nil {
		return edit{}, err
	}
	ls := c.ls
	if c.stray {
		return edit{}, &Error{KeyUnexpectedMarkers, path}
	}
	present := c.bs >= 0 || c.rs >= 0 || c.inline
	// a named block of ours is the program's own to update; a foreign table
	// of that name is not
	if present && !o.Replace && !(e.Name != "" && c.bs >= 0 && c.rs < 0 && !c.inline) {
		return edit{}, &Error{KeyForeignEntry, path}
	}
	if c.inline || (c.rs >= 0 && c.bs >= 0) {
		return edit{}, &Error{KeyUnsupportedShape, path}
	}
	eol := detectEOL(ls)
	text := blockText(e)
	nb := make([]tline, len(text))
	for i, t := range text {
		nb[i] = tline{t, eol}
	}
	ed := edit{changed: true}
	switch {
	case c.rs >= 0: // the user's own table: replaced in place, kept for the undo
		nb[len(nb)-1].eol = ls[c.re-1].eol
		if o.KeepPrevious {
			ed.previous = joinLines(ls[c.rs:c.re])
			ed.previousExt = ".toml"
		}
		ls = append(append(append([]tline{}, ls[:c.rs]...), nb...), ls[c.re:]...)
	case c.bs >= 0: // our block: replaced in place, keeping its last terminator
		nb[len(nb)-1].eol = ls[c.be].eol
		ls = append(append(append([]tline{}, ls[:c.bs]...), nb...), ls[c.be+1:]...)
	case len(ls) == 0:
		ls = nb
	default:
		// A file without a final newline gets a block without one, so that
		// removal can restore the original bytes exactly.
		ls = append([]tline{}, ls...)
		last := &ls[len(ls)-1]
		if last.eol == "" {
			last.eol = eol
			nb[len(nb)-1].eol = ""
		}
		ls = append(ls, tline{"", eol})
		ls = append(ls, nb...)
	}
	ed.out = append([]byte(bom), joinLines(ls)...)
	return ed, nil
}

func tomlRemove(raw, previous []byte, path, name string) (edit, error) {
	bom, s := splitBOM(raw)
	c, err := scanTOML(s, path, name)
	if err != nil {
		return edit{}, err
	}
	ls := c.ls
	if c.stray {
		return edit{}, &Error{KeyUnexpectedMarkers, path}
	}
	if c.bs < 0 {
		return edit{}, nil
	}
	if c.rs >= 0 { // a homeassistant sub-table elsewhere would be orphaned
		return edit{}, &Error{KeyUnsupportedShape, path}
	}
	if previous != nil {
		bad := &Error{KeyPreviousMissing, path}
		if !validPreviousTOML(string(previous)) {
			return edit{}, bad
		}
		pl := splitLines(string(previous))
		pl[len(pl)-1].eol = ls[c.be].eol
		ls = append(append(append([]tline{}, ls[:c.bs]...), pl...), ls[c.be+1:]...)
		out := joinLines(ls)
		// the spliced file must be accepted by the lexer and hold exactly one
		// contiguous homeassistant table run and no block
		r, err := scanTOML(string(out), path, name)
		if err != nil || r.bs >= 0 || r.rs < 0 || r.stray || r.inline {
			return edit{}, bad
		}
		return edit{out: append([]byte(bom), out...), changed: true}, nil
	}
	noFinal := c.be == len(ls)-1 && ls[c.be].eol == ""
	from := c.bs
	if c.bs > 0 && strings.TrimSpace(ls[c.bs-1].text) == "" {
		from = c.bs - 1
	}
	ls = append(ls[:from:from], ls[c.be+1:]...)
	if noFinal && len(ls) > 0 {
		ls[len(ls)-1].eol = ""
	}
	return edit{out: append([]byte(bom), joinLines(ls)...), changed: true}, nil
}

// validPreviousTOML checks a sidecar: it must lex, start with a
// [mcp_servers.homeassistant...] header (comments and blanks aside), contain
// only such tables with their keys, and no marker lines.
func validPreviousTOML(s string) bool {
	if strings.Contains(strings.ReplaceAll(s, "\r\n", ""), "\r") {
		return false
	}
	ls := splitLines(s)
	stmts, ok := lex(ls)
	if !ok {
		return false
	}
	seenHeader := false
	for _, st := range stmts {
		switch st.kind {
		case kComment:
			switch strings.TrimRight(ls[st.start].text, " \t") {
			case BeginMarker, EndMarker:
				return false
			}
		case kHeader:
			if st.array || !hasPrefix(st.path, "mcp_servers", ServerName) {
				return false
			}
			seenHeader = true
		case kKV:
			if !seenHeader {
				return false
			}
		}
	}
	return seenHeader
}

// tomlNames lists the server names under [mcp_servers...], from headers and
// from inline keys inside the [mcp_servers] table.
func tomlNames(raw []byte, path string) ([]string, error) {
	_, str := splitBOM(raw)
	ls := splitLines(str)
	stmts, ok := lex(ls)
	if !ok {
		return nil, &Error{KeyUnsupportedShape, path}
	}
	seen := map[string]bool{}
	var out []string
	add := func(n string) {
		if !seen[n] {
			seen[n] = true
			out = append(out, n)
		}
	}
	var table []string
	for _, st := range stmts {
		switch st.kind {
		case kHeader:
			table = st.path
			if len(st.path) >= 2 && st.path[0] == "mcp_servers" {
				add(st.path[1])
			}
		case kKV:
			if len(table) == 0 && len(st.path) >= 2 && st.path[0] == "mcp_servers" {
				add(st.path[1])
			}
			if eqPath(table, "mcp_servers") && len(st.path) >= 1 {
				add(st.path[0])
			}
		}
	}
	return out, nil
}
