package assistants

import (
	"bytes"
	"encoding/json"
	"strings"

	"github.com/tidwall/gjson"
)

// JSON editing. sjson and gjson are not enough on their own: sjson inserts a
// new key compactly right after the last value, which would reformat a pretty
// file, and removal would not mirror it. So the edits are done with a small
// scanner over a document that gjson has already validated: every edit is a
// splice at exact byte offsets, and insertion and removal are exact inverses
// (the inserted text is `,` + the file's own whitespace + member, and removal
// cuts exactly that).

var utf8BOM = []byte{0xEF, 0xBB, 0xBF}

type member struct {
	key                                string
	keyStart, keyEnd, valStart, valEnd int
}

type object struct {
	open, close int
	members     []member
}

func isWS(c byte) bool { return c == ' ' || c == '\t' || c == '\r' || c == '\n' }

func skipWS(b []byte, i int) int {
	for i < len(b) && isWS(b[i]) {
		i++
	}
	return i
}

func wsBefore(b []byte, pos int) string {
	i := pos
	for i > 0 && isWS(b[i-1]) {
		i--
	}
	return string(b[i:pos])
}

func skipString(b []byte, i int) int { // b[i]=='"'; returns index after closing quote
	i++
	for i < len(b) {
		switch b[i] {
		case '\\':
			i += 2
			continue
		case '"':
			return i + 1
		}
		i++
	}
	return i
}

func skipValue(b []byte, i int) int {
	switch b[i] {
	case '"':
		return skipString(b, i)
	case '{', '[':
		depth := 0
		for i < len(b) {
			switch b[i] {
			case '"':
				i = skipString(b, i)
				continue
			case '{', '[':
				depth++
			case '}', ']':
				depth--
				if depth == 0 {
					return i + 1
				}
			}
			i++
		}
		return i
	}
	for i < len(b) && !isWS(b[i]) && b[i] != ',' && b[i] != '}' && b[i] != ']' {
		i++
	}
	return i
}

// parseObject scans an object whose '{' is at b[i]. The document must already
// be valid JSON.
func parseObject(b []byte, i int) (object, bool) {
	o := object{open: i}
	i = skipWS(b, i+1)
	for i < len(b) && b[i] != '}' {
		if b[i] != '"' {
			return o, false
		}
		m := member{keyStart: i}
		i = skipString(b, i)
		m.keyEnd = i
		if err := json.Unmarshal(b[m.keyStart:m.keyEnd], &m.key); err != nil {
			return o, false
		}
		i = skipWS(b, i)
		if i >= len(b) || b[i] != ':' {
			return o, false
		}
		i = skipWS(b, i+1)
		m.valStart = i
		i = skipValue(b, i)
		m.valEnd = i
		o.members = append(o.members, m)
		i = skipWS(b, i)
		if i < len(b) && b[i] == ',' {
			i = skipWS(b, i+1)
		}
	}
	if i >= len(b) {
		return o, false
	}
	o.close = i
	return o, true
}

// find returns the index of key, -1 if absent, -2 if it occurs more than once.
func (o object) find(key string) int {
	idx := -1
	for n, m := range o.members {
		if m.key == key {
			if idx != -1 {
				return -2
			}
			idx = n
		}
	}
	return idx
}

// located is a parsed document: BOM stripped, top-level object, and the
// location of mcpServers and our entry inside it.
type located struct {
	body   []byte
	root   object
	mcp    object
	mcpIdx int // -1 absent
	haIdx  int // -1 absent
}

func locate(raw []byte, path, name string) (located, error) {
	bad := &Error{KeyInvalidJSON, path}
	l := located{body: bytes.TrimPrefix(raw, utf8BOM), mcpIdx: -1, haIdx: -1}
	b := l.body
	if !gjson.ValidBytes(b) {
		return l, bad
	}
	i := skipWS(b, 0)
	if i >= len(b) || b[i] != '{' {
		return l, bad
	}
	root, ok := parseObject(b, i)
	if !ok {
		return l, bad
	}
	l.root = root
	if root.close+1 != len(b) && skipWS(b, root.close+1) != len(b) {
		return l, bad
	}
	if l.mcpIdx = root.find("mcpServers"); l.mcpIdx == -2 {
		return l, bad
	}
	if l.mcpIdx >= 0 {
		m := root.members[l.mcpIdx]
		if b[m.valStart] != '{' {
			return l, bad
		}
		mcp, ok := parseObject(b, m.valStart)
		if !ok {
			return l, bad
		}
		l.mcp = mcp
		if l.haIdx = mcp.find(name); l.haIdx == -2 {
			return l, bad
		}
	}
	return l, nil
}

func isBlank(b []byte) bool { return len(bytes.TrimSpace(bytes.TrimPrefix(b, utf8BOM))) == 0 }

func (l located) haInfo() EntryInfo {
	if l.haIdx < 0 {
		return EntryInfo{}
	}
	m := l.mcp.members[l.haIdx]
	raw := l.body[m.valStart:m.valEnd]
	info := EntryInfo{Present: true}
	for _, k := range []string{"url", "serverUrl"} {
		if v := gjson.GetBytes(raw, k); v.Type == gjson.String {
			info.URL = v.String()
			break
		}
	}
	if v := gjson.GetBytes(raw, "headers.Authorization"); v.Type == gjson.String {
		info.TokenFingerprint = bearerFingerprint(v.String())
	}
	return info
}

func jsonInspect(raw []byte, path, name string) (EntryInfo, error) {
	if isBlank(raw) {
		return EntryInfo{}, nil
	}
	l, err := locate(raw, path, name)
	if err != nil {
		return EntryInfo{}, err
	}
	return l.haInfo(), nil
}

// style describes how the file formats itself, so new text matches.
type style struct {
	pretty bool
	nl     string
	unit   string
	colon  string
}

func jsonStr(s string) string {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(s)
	return strings.TrimSuffix(buf.String(), "\n")
}

type pair struct{ k, v string } // v is raw JSON

func renderObj(pairs []pair, st style, cur string) string {
	var sb strings.Builder
	sb.WriteByte('{')
	for n, p := range pairs {
		if n > 0 {
			sb.WriteByte(',')
		}
		if st.pretty {
			sb.WriteString(st.nl + cur + st.unit)
		}
		sb.WriteString(jsonStr(p.k) + st.colon + p.v)
	}
	if st.pretty {
		sb.WriteString(st.nl + cur)
	}
	sb.WriteByte('}')
	return sb.String()
}

func renderEntry(id string, e Entry, st style, cur string) string {
	hdr := renderObj([]pair{{"Authorization", jsonStr("Bearer " + e.Token)}}, st, cur+st.unit)
	if id == Antigravity {
		return renderObj([]pair{{"serverUrl", jsonStr(e.URL)}, {"headers", hdr}}, st, cur)
	}
	return renderObj([]pair{{"type", jsonStr("http")}, {"url", jsonStr(e.URL)}, {"headers", hdr}}, st, cur)
}

func indentOf(ws string) string { return ws[strings.LastIndexByte(ws, '\n')+1:] }

func nlOf(ws, whole string) string {
	if strings.Contains(ws, "\r\n") || (!strings.Contains(ws, "\n") && strings.Contains(whole, "\r\n")) {
		return "\r\n"
	}
	return "\n"
}

// unitOf finds the file's indentation step: the indentation of the first
// indented line (found=true), else two spaces.
func unitOf(b []byte) (string, bool) {
	for _, line := range strings.Split(string(b), "\n") {
		line = strings.TrimSuffix(line, "\r")
		t := strings.TrimLeft(line, " \t")
		if t != "" && len(t) < len(line) {
			return line[:len(line)-len(t)], true
		}
	}
	return "  ", false
}

func colonOf(b []byte, o object) string {
	if n := len(o.members); n > 0 {
		m := o.members[n-1]
		c := string(b[m.keyEnd:m.valStart])
		if !strings.ContainsAny(c, "\r\n") {
			return c
		}
	}
	return ""
}

// slot works out where and how to insert a new member into o: returns the
// byte position, the text to put before the member (`,`+whitespace, or the
// whitespace of an empty object), and the style and indentation for it. An
// empty compact object inside a pretty-printed file gets a pretty entry.
func slot(b []byte, o object, parentIndent string, parentPretty, filePretty bool, unit string) (pos int, lead string, st style, cur string) {
	whole := string(b)
	if n := len(o.members); n > 0 {
		last := o.members[n-1]
		s := wsBefore(b, last.keyStart)
		st = style{pretty: strings.Contains(s, "\n"), nl: nlOf(s, whole), unit: unit, colon: colonOf(b, o)}
		cur = indentOf(s)
		return last.valEnd, "," + s, st, cur
	}
	w := string(b[o.open+1 : o.close])
	st = style{pretty: strings.Contains(w, "\n"), nl: nlOf(w, whole), unit: unit}
	if st.pretty {
		cur = indentOf(w) + unit
		return o.open + 1, st.nl + cur, st, cur
	}
	if parentPretty && filePretty {
		st.pretty = true
		cur = parentIndent + unit
		return o.open + 1, st.nl + cur, st, cur
	}
	return o.open + 1, "", st, ""
}

func defaultColon(st *style) {
	if st.colon == "" {
		if st.pretty {
			st.colon = ": "
		} else {
			st.colon = ":"
		}
	}
}

func splice(b []byte, from, to int, ins string) []byte {
	out := make([]byte, 0, len(b)-(to-from)+len(ins))
	out = append(out, b[:from]...)
	out = append(out, ins...)
	return append(out, b[to:]...)
}

func freshDoc(id string, e Entry) []byte {
	st := style{pretty: true, nl: "\n", unit: "  ", colon: ": "}
	inner := jsonStr(e.name()) + st.colon + renderEntry(id, e, st, st.unit+st.unit)
	mcp := "{" + st.nl + st.unit + st.unit + inner + st.nl + st.unit + "}"
	return []byte("{" + st.nl + st.unit + `"mcpServers": ` + mcp + st.nl + "}" + st.nl)
}

func jsonApply(raw []byte, exists bool, id string, e Entry, o WriteOptions, path string) (edit, error) {
	bom := []byte(nil)
	if bytes.HasPrefix(raw, utf8BOM) {
		bom = utf8BOM
	}
	if !exists || isBlank(raw) {
		return edit{out: append(append([]byte{}, bom...), freshDoc(id, e)...), changed: true, createdContainer: true}, nil
	}
	l, err := locate(raw, path, e.name())
	if err != nil {
		return edit{}, err
	}
	// An existing entry of that name, plain or named, is overwritten only with
	// Replace: JSON has no marker that says the entry is the program's, and an
	// entry can appear between the plan and the write (the engine sets Replace
	// only for an entry its journal holds for this Home Assistant).
	if l.haIdx >= 0 && !o.Replace {
		return edit{}, &Error{KeyForeignEntry, path}
	}
	b := l.body
	unit, filePretty := unitOf(b)
	ed := edit{changed: true}
	var out []byte
	switch {
	case l.haIdx >= 0: // replace the value in place
		m := l.mcp.members[l.haIdx]
		s := wsBefore(b, m.keyStart)
		st := style{pretty: strings.Contains(s, "\n"), nl: nlOf(s, string(b)), unit: unit, colon: colonOf(b, l.mcp)}
		defaultColon(&st)
		out = splice(b, m.valStart, m.valEnd, renderEntry(id, e, st, indentOf(s)))
		if o.KeepPrevious {
			ed.previous = append([]byte{}, b[m.valStart:m.valEnd]...)
			ed.previousExt = ".json"
		}
	case l.mcpIdx >= 0: // add to the existing mcpServers
		pm := l.root.members[l.mcpIdx]
		ps := wsBefore(b, pm.keyStart)
		pos, lead, st, cur := slot(b, l.mcp, indentOf(ps), strings.Contains(ps, "\n"), filePretty, unit)
		defaultColon(&st)
		out = splice(b, pos, pos, lead+jsonStr(e.name())+st.colon+renderEntry(id, e, st, cur))
	default: // create mcpServers in the top-level object
		pos, lead, st, cur := slot(b, l.root, "", false, false, unit)
		defaultColon(&st)
		inner := jsonStr(e.name()) + st.colon + renderEntry(id, e, st, cur+st.unit)
		var mcp string
		if st.pretty {
			mcp = "{" + st.nl + cur + st.unit + inner + st.nl + cur + "}"
		} else {
			mcp = "{" + inner + "}"
		}
		out = splice(b, pos, pos, lead+jsonStr("mcpServers")+st.colon+mcp)
		ed.createdContainer = true
	}
	ed.out = append(append([]byte{}, bom...), out...)
	return ed, nil
}

// cutMember removes member idx of o and the separator that belongs to it, the
// exact inverse of the insertion in slot.
func cutMember(b []byte, o object, idx int) []byte {
	n := len(o.members)
	m := o.members[idx]
	switch {
	case n == 1:
		return splice(b, o.open+1, m.valEnd, "")
	case idx == n-1:
		return splice(b, o.members[idx-1].valEnd, m.valEnd, "")
	default:
		return splice(b, m.keyStart, o.members[idx+1].keyStart, "")
	}
}

// jsonRemove removes the entry named homeassistant from the top-level
// mcpServers. With previous, that entry is put back instead (byte-exact). With
// drop, an mcpServers left empty is removed too: the caller passes
// WriteResult.CreatedContainer, so an `mcpServers: {}` that existed before is
// otherwise left exactly as it was.
func jsonRemove(raw, previous []byte, drop bool, path, name string) (edit, error) {
	if isBlank(raw) {
		return edit{}, nil
	}
	l, err := locate(raw, path, name)
	if err != nil {
		return edit{}, err
	}
	if l.haIdx < 0 {
		return edit{}, nil
	}
	bom := []byte(nil)
	if bytes.HasPrefix(raw, utf8BOM) {
		bom = utf8BOM
	}
	var out []byte
	if previous != nil {
		m := l.mcp.members[l.haIdx]
		out = splice(l.body, m.valStart, m.valEnd, string(bytes.TrimSpace(previous)))
		if _, err := locate(out, path, name); err != nil {
			return edit{}, &Error{KeyPreviousMissing, path}
		}
	} else {
		out = cutMember(l.body, l.mcp, l.haIdx)
		if drop && len(l.mcp.members) == 1 {
			l2, err := locate(out, path, name)
			if err != nil {
				return edit{}, err
			}
			out = cutMember(l2.body, l2.root, l2.mcpIdx)
		}
	}
	return edit{out: append(append([]byte{}, bom...), out...), changed: true}, nil
}

// jsonNames lists the server names inside the top-level mcpServers.
func jsonNames(raw []byte, path string) ([]string, error) {
	if isBlank(raw) {
		return nil, nil
	}
	l, err := locate(raw, path, ServerName)
	if err != nil {
		return nil, err
	}
	var out []string
	if l.mcpIdx >= 0 {
		for _, m := range l.mcp.members {
			out = append(out, m.key)
		}
	}
	return out, nil
}
