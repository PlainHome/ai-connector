package catalog

import (
	"github.com/plainhome/ai-connector/internal/state"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strconv"
	"strings"
	"testing"
)

func mustPromise(t *testing.T) *Promise {
	t.Helper()
	p := mustLoad(t).Promise()
	if len(p.Destinations) == 0 || len(p.Files) == 0 {
		t.Fatal("the embedded catalogue has no promise lists")
	}
	return p
}

func TestPromiseHasTextsInEveryLanguage(t *testing.T) {
	c := mustLoad(t)
	p := c.Promise()
	for _, l := range c.Languages() {
		texts := c.Texts(l.Code)
		own := map[string]bool{}
		for _, k := range c.Keys(l.Code) {
			own[k] = true
		}
		for _, k := range p.TextKeys() {
			if !own[k] || strings.TrimSpace(texts[k]) == "" {
				t.Errorf("language %s has no own text for %s", l.Code, k)
			}
		}
	}
}

// The wizard needs more than the keys the data derives: the page's own labels.
func TestPromisePageKeysExist(t *testing.T) {
	c := mustLoad(t)
	for _, l := range c.Languages() {
		texts := c.Texts(l.Code)
		for _, k := range []string{
			"ui.promise.link", "ui.promise.rail_link", "ui.promise.title", "ui.promise.close", "ui.promise.l1", "ui.promise.l2",
			"ui.promise.l3", "ui.promise.l4", "ui.promise.connects.heading", "ui.promise.saves.heading", "ui.promise.window.heading",
			"ui.promise.window.windows", "ui.promise.window.darwin", "ui.promise.window.linux", "ui.promise.check.heading",
			"ui.promise.check.3", "ui.promise.check.3_nolog", "ui.promise.check.2b", "ui.promise.top.heading", "ui.promise.top.1", "ui.promise.top.2", "ui.promise.top.3",
			"ui.promise.asks.heading", "ui.promise.asks.intro", "ui.promise.asks.level_full", "ui.promise.kept.heading", "ui.promise.kept.intro", "ui.promise.label.goes", "ui.promise.label.keys",
		} {
			if texts[k] == "" {
				t.Errorf("%s: %s missing", l.Code, k)
			}
		}
	}
}

func TestPromiseWindowTextsHaveTheirPlaceholders(t *testing.T) {
	c := mustLoad(t)
	for _, l := range c.Languages() {
		texts := c.Texts(l.Code)
		if got := placeholders(texts["ui.promise.window.windows"]); strings.Join(got, ",") != "date" {
			t.Errorf("%s: window.windows placeholders %v", l.Code, got)
		}
		if got := placeholders(texts["ui.promise.check.3"]); strings.Join(got, ",") != "log" {
			t.Errorf("%s: check.3 placeholders %v", l.Code, got)
		}
	}
}

// (b) Every http(s) host written in the program's code is in the data, and the
// two kinds stay apart: a host the program contacts is not a page opened in the
// browser.
func TestPromiseEveryHostInTheCodeIsListed(t *testing.T) {
	p := mustPromise(t)
	connects, links := p.KnownHosts()
	for _, rel := range goSources(t) {
		f := parseSource(t, rel)
		for host, lit := range hostLiterals(f) {
			switch {
			case connects[host]:
				// a destination the program contacts: listed
			case links[host]:
				// a page the browser opens after a click: the program must not dial it
				if hasAny(callNames(f), networkCalls) && !strings.HasPrefix(rel, "internal/imager/") {
					t.Errorf("%s: %q is listed as a page that opens in the browser, but the file also opens connections", rel, host)
				}
			default:
				t.Errorf("%s writes the address %q, but %s is in neither list in catalog/promise.json (destinations or links). Add it there, with its texts, or remove it.", rel, lit, host)
			}
		}
	}
}

// What the data says about the fixed hosts is really in the code.
func TestPromiseFixedHostsAreInTheCode(t *testing.T) {
	p := mustPromise(t)
	var all []string
	for _, rel := range goSources(t) {
		for lit := range stringLiterals(parseSource(t, rel)) {
			all = append(all, strings.ToLower(lit))
		}
	}
	has := func(host string) bool {
		for _, l := range all {
			if strings.Contains(l, host) {
				return true
			}
		}
		return false
	}
	for _, d := range p.Destinations {
		if d.Kind == DestFixed || d.Kind == DestLocalSearch {
			for _, h := range d.Hosts {
				host := hostOf(h)
				if d.Kind == DestLocalSearch {
					// the multicast group is written as numbers: net.IPv4(224, 0, 0, 251)
					port := h[strings.LastIndex(h, ":")+1:]
					if !hasSource(t, "IPv4("+strings.ReplaceAll(host, ".", ", ")+")") || !hasSource(t, "Port: "+port) {
						t.Errorf("destination %s lists %s, which the code does not contain", d.ID, h)
					}
					continue
				}
				if !has(host) {
					t.Errorf("destination %s lists %s, which the code does not contain", d.ID, host)
				}
			}
		}
		for _, n := range d.Names {
			if !has(n) {
				t.Errorf("destination %s asks for the name %s, which the code does not contain", d.ID, n)
			}
		}
	}
	for _, l := range p.Links {
		if l.ID == "raspberry_pi" {
			for _, h := range l.Hosts {
				if !has(h) {
					t.Errorf("link group %s lists %s, which the code does not contain", l.ID, h)
				}
			}
		}
	}
	for _, h := range p.HandedOver {
		for _, host := range h.Hosts {
			if !has(host) {
				t.Errorf("handed-over program %s lists %s, which the code does not contain", h.ID, host)
			}
		}
	}
}

// hasSource reports whether any non-test Go file contains the text (comments
// included: used only for numbers written as code).
func hasSource(t *testing.T, text string) bool {
	t.Helper()
	for _, rel := range goSources(t) {
		b, err := os.ReadFile(filepath.Join(repoRoot, filepath.FromSlash(rel)))
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(b), text) {
			return true
		}
	}
	return false
}

func idSet(ids []string) map[string]bool {
	out := map[string]bool{}
	for _, id := range ids {
		out[id] = true
	}
	return out
}

func compareFiles(t *testing.T, what string, scanned []string, listed []PromiseCode) {
	t.Helper()
	have := map[string]bool{}
	for _, c := range listed {
		if have[c.Go] {
			t.Errorf("%s lists %s twice", what, c.Go)
		}
		have[c.Go] = true
		if _, err := os.Stat(filepath.Join(repoRoot, filepath.FromSlash(c.Go))); err != nil {
			t.Errorf("%s lists %s, which does not exist", what, c.Go)
		}
	}
	for _, s := range scanned {
		if !have[s] {
			t.Errorf("%s now does something that %s in catalog/promise.json does not list: add it, with the destinations, files or programs it reaches, and the texts that go with them", s, what)
		}
	}
	found := idSet(scanned)
	for _, c := range listed {
		if !found[c.Go] {
			t.Errorf("%s in catalog/promise.json lists %s, but the scan finds nothing of that kind there any more: remove the line", what, c.Go)
		}
	}
}

// The code and the data agree on which source files open connections, change
// the file system or start another program, and every id they name exists.
func TestPromiseCodeMatchesTheLists(t *testing.T) {
	p := mustPromise(t)
	connect, write, start := scanSources(t)
	compareFiles(t, "connections", connect, p.Code.Connections)
	compareFiles(t, "writes", write, p.Code.Writes)
	compareFiles(t, "starts", start, p.Code.Starts)

	dest := map[string]bool{}
	for _, d := range p.Destinations {
		dest[d.ID] = true
	}
	files := map[string]bool{}
	for _, f := range p.Files {
		files[f.ID] = true
	}
	handed := map[string]bool{}
	for _, h := range p.HandedOver {
		handed[h.ID] = true
	}
	usedDest, usedFile, usedHanded := map[string]bool{}, map[string]bool{}, map[string]bool{}
	for _, c := range p.Code.Connections {
		if len(c.Destinations) == 0 {
			t.Errorf("connections: %s names no destination", c.Go)
		}
		for _, id := range c.Destinations {
			usedDest[id] = true
			if !dest[id] {
				t.Errorf("connections: %s names the unknown destination %s", c.Go, id)
			}
		}
	}
	for _, c := range p.Code.Writes {
		if len(c.Files) == 0 && c.Note == "" {
			t.Errorf("writes: %s names no file and gives no note", c.Go)
		}
		for _, id := range c.Files {
			usedFile[id] = true
			if !files[id] {
				t.Errorf("writes: %s names the unknown file %s", c.Go, id)
			}
		}
	}
	for _, c := range p.Code.Starts {
		if len(c.HandedOver) == 0 {
			t.Errorf("starts: %s names no program", c.Go)
		}
		for _, id := range c.HandedOver {
			usedHanded[id] = true
			if !handed[id] {
				t.Errorf("starts: %s names the unknown program %s", c.Go, id)
			}
		}
	}
	// nothing is listed that no code reaches
	for id := range dest {
		if !usedDest[id] {
			t.Errorf("destination %s is listed but no source file is tied to it", id)
		}
	}
	for id := range files {
		if !usedFile[id] {
			t.Errorf("file %s is listed but no source file is tied to it", id)
		}
	}
	for id := range handed {
		// the Imager's own connection and Windows' helper programs are started by other code paths
		if !usedHanded[id] {
			t.Errorf("handed-over program %s is listed but no source file starts it", id)
		}
	}
}

// (c) The engine has no registry of the paths it writes, so the journal's change
// kinds are the registry: every kind the code can journal or plan is a key of
// change_kinds, and every key is a kind the code has.
func TestPromiseEveryChangeKindIsCovered(t *testing.T) {
	p := mustPromise(t)
	kinds := map[string]bool{}
	fset := token.NewFileSet()
	engineFiles, _ := filepath.Glob(filepath.Join(repoRoot, "internal", "engine", "*.go"))
	for _, path := range engineFiles {
		if strings.HasSuffix(path, "_test.go") {
			continue
		}
		f, err := parser.ParseFile(fset, path, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		for _, d := range f.Decls {
			gd, ok := d.(*ast.GenDecl)
			if !ok || gd.Tok != token.CONST {
				continue
			}
			for _, sp := range gd.Specs {
				vs := sp.(*ast.ValueSpec)
				for i, n := range vs.Names {
					if !strings.HasPrefix(n.Name, "kind") || i >= len(vs.Values) {
						continue
					}
					if lit, ok := vs.Values[i].(*ast.BasicLit); ok && lit.Kind == token.STRING {
						v, _ := strconv.Unquote(lit.Value)
						if v != "" && !strings.Contains(v, ".") { // texts are keyed "engine.x"; kinds are plain
							kinds[v] = true
						}
					}
				}
			}
		}
	}
	apiFile, err := parser.ParseFile(fset, filepath.Join(repoRoot, "internal", "api", "types.go"), nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	for _, d := range apiFile.Decls {
		gd, ok := d.(*ast.GenDecl)
		if !ok || gd.Tok != token.CONST {
			continue
		}
		for _, sp := range gd.Specs {
			vs := sp.(*ast.ValueSpec)
			if id, ok := vs.Type.(*ast.Ident); ok && id.Name == "ChangeKind" {
				for _, v := range vs.Values {
					if lit, ok := v.(*ast.BasicLit); ok {
						s, _ := strconv.Unquote(lit.Value)
						kinds[s] = true
					}
				}
			}
		}
	}
	if len(kinds) < 10 {
		t.Fatalf("the scan found only %d change kinds: %v; the scan itself is broken", len(kinds), kinds)
	}
	for k := range kinds {
		if _, ok := p.ChangeKinds[k]; !ok {
			t.Errorf("the code has the change kind %q, but change_kinds in catalog/promise.json has no entry for it: say which file it writes, or give it an empty list when it only changes Home Assistant", k)
		}
	}
	for _, k := range p.SortedKinds() {
		if !kinds[k] {
			t.Errorf("change_kinds lists %q, which the code does not have any more", k)
		}
	}
}

// The names the data gives to files inside the state folder are the names the
// code uses.
func TestPromiseStateNamesAreInTheCode(t *testing.T) {
	p := mustPromise(t)
	all := map[string]bool{}
	for _, rel := range goSources(t) {
		for lit := range stringLiterals(parseSource(t, rel)) {
			all[lit] = true
		}
	}
	for _, f := range p.Files {
		if f.StateName != "" && !all[f.StateName] {
			t.Errorf("file %s says it is called %q in the state folder, but no string in the code is that name", f.ID, f.StateName)
		}
	}
	// the other fixed names too
	for _, name := range []string{"ha-config", "Downloads", ".ssh", ".profile", "home-assistant-safety-backup-", "plainhome-ai-connector-report-", "plainhome-ai-connector-nohooks-", "AGENTS.md", "CLAUDE.md", ".gitignore"} {
		if !all[name] {
			t.Errorf("the data relies on the name %q, which no string in the code is any more", name)
		}
	}
}

func TestPromiseAllowedDial(t *testing.T) {
	p := mustPromise(t)
	ha := "192.168.1.20:8123"
	for _, ok := range []string{ha, "version.home-assistant.io:443", "10.1.2.3:8123", "10.1.2.3:80", "[fe80::1]:80", "100.64.1.2:8123", "127.0.0.1:8123"} {
		if !p.AllowedDial(ok, ha) {
			t.Errorf("%s should be allowed", ok)
		}
	}
	// SSH: the same computer, any port; nothing else
	for _, ok := range []string{"192.168.1.20:22", "192.168.1.20:2222"} {
		if !p.AllowedSSHDial(ok, ha) || p.AllowedDial(ok, ha) {
			t.Errorf("%s: ssh allowed, http dial refused expected", ok)
		}
	}
	for _, bad := range []string{"192.168.1.21:22", "example.com:22", "nonsense"} {
		if p.AllowedSSHDial(bad, ha) {
			t.Errorf("ssh %s should be refused", bad)
		}
	}
	for name, want := range map[string]bool{"homeassistant.local": true, "homeassistant": true, "version.home-assistant.io": true, "example.com": false} {
		if p.AllowedName(name) != want {
			t.Errorf("name %s allowed=%v want %v", name, !want, want)
		}
	}
	for _, bad := range []string{"example.com:443", "8.8.8.8:8123", "8.8.8.8:80", "10.1.2.3:443", "version.home-assistant.io:80", "192.168.1.21:22", "github.com:443", "nonsense", "127.0.0.1:443", "100.128.0.1:8123"} {
		if p.AllowedDial(bad, ha) {
			t.Errorf("%s should be refused", bad)
		}
	}
}

func TestPromiseWebViewFacts(t *testing.T) {
	p := mustPromise(t)
	w := p.WebView["windows"]
	if w.Status != "measured" || w.Date != "2026-11-23" || len(w.Items) < 6 {
		t.Errorf("windows facts: %+v", w)
	}
	if d := p.WebView["darwin"]; d.Status != "not_measured" || len(d.Items) != 0 {
		t.Errorf("darwin must say it is not measured: %+v", d)
	}
	for _, id := range []string{"config_service", "edge_service", "components", "usage_statistics", "page_checks", "crash_reports"} {
		found := false
		for _, it := range w.Items {
			found = found || it.ID == id
		}
		if !found {
			t.Errorf("windows facts lack %s", id)
		}
	}
}

func TestPromiseRejectsBrokenData(t *testing.T) {
	good := `{"destinations":[{"id":"a","kind":"fixed","hosts":["x.test:443"],"steps":["find"]}],"links":[],"handed_over":[],"files":[],"change_kinds":{},"outside_control":[],"code":{"connections":[],"writes":[],"starts":[]},"webview":{"windows":{"status":"not_applicable"},"darwin":{"status":"not_applicable"},"linux":{"status":"not_applicable"}}}`
	texts := `{"zz":"A"`
	for _, f := range []string{"name", "who", "when", "sent", "never"} {
		texts += `,"ui.promise.dest.a.` + f + `":"x"`
	}
	for _, s := range SecretKinds {
		texts += `,"ui.promise.secret.` + s + `":"x"`
	}
	texts += `}`
	load := func(promise string) error {
		_, err := loadFS(testFS(map[string]string{"promise.json": promise, "locales/en/p.json": texts, "locales/da/p.json": texts}))
		return err
	}
	if err := load(good); err != nil {
		t.Fatalf("the control data should load: %v", err)
	}
	for name, bad := range map[string]string{
		"no port":           strings.Replace(good, `x.test:443`, `x.test`, 1),
		"bad kind":          strings.Replace(good, `"fixed"`, `"other"`, 1),
		"no step":           strings.Replace(good, `["find"]`, `[]`, 1),
		"missing text":      strings.Replace(good, `"id":"a"`, `"id":"b"`, 1),
		"no webview":        strings.Replace(good, `"linux":{"status":"not_applicable"}`, `"x":{}`, 1),
		"measured, undated": strings.Replace(good, `"windows":{"status":"not_applicable"}`, `"windows":{"status":"measured"}`, 1),
	} {
		if err := load(bad); err == nil {
			t.Errorf("%s: loaded without an error", name)
		}
	}
}

// The pinned list of what the program may contact is small enough to read in
// one glance; a change of it is a change a person has to approve.
func TestPromiseDestinationsArePinned(t *testing.T) {
	p := mustPromise(t)
	var ids []string
	for _, d := range p.Destinations {
		ids = append(ids, d.ID)
	}
	sort.Strings(ids)
	want := "ha_image_list,home_assistant,home_assistant_found,home_assistant_ssh,home_network_search,name_lookup,this_computer,window_web_view"
	if got := strings.Join(ids, ","); got != want {
		t.Fatalf("destinations changed: %s\nA new place the program connects to is a design change: it needs the maintainer's approval, texts in every language and a line in the README.", got)
	}
	var fixed []string
	for _, d := range p.Destinations {
		if d.Kind == DestFixed {
			fixed = append(fixed, d.Hosts...)
		}
	}
	if strings.Join(fixed, ",") != "version.home-assistant.io:443" {
		t.Fatalf("fixed hosts changed: %v", fixed)
	}
}

const (
	readmeBegin = "<!-- promise:begin"
	readmeEnd   = "<!-- promise:end -->"
)

// The README's promise section is generated from the data. Run
//
//	UPDATE_README=1 go test ./catalog -run TestReadmePromise
//
// to rewrite it after the data or its texts change.
func TestReadmePromise(t *testing.T) {
	path := filepath.Join(repoRoot, "README.md")
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	text := string(raw)
	bi := strings.Index(text, readmeBegin)
	ei := strings.Index(text, readmeEnd)
	if bi < 0 || ei < bi {
		t.Fatalf("README.md has no %q ... %q block", readmeBegin, readmeEnd)
	}
	lineEnd := bi + strings.Index(text[bi:], "\n") + 1
	want := mustLoad(t).PromiseMarkdown()
	if os.Getenv("UPDATE_README") == "1" {
		out := text[:lineEnd] + "\n" + want + "\n" + text[ei:]
		if err := os.WriteFile(path, []byte(out), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	got := strings.TrimSpace(text[lineEnd:ei])
	if got != strings.TrimSpace(want) {
		t.Fatal("README.md's promise section differs from catalog/promise.json and its English texts. Run: UPDATE_README=1 go test ./catalog -run TestReadmePromise")
	}
	if strings.Contains(text[:bi], "talks only to the Home Assistant") || strings.Contains(text[ei:], "talks only to the Home Assistant") {
		t.Error("README.md still says the program talks only to the Home Assistant you pick, which is not literally true")
	}
}

// What the program asks Home Assistant to do: the requests in the code are
// exactly the requests the data lists under the asks.
func TestPromiseAsksMatchTheRequestsInTheCode(t *testing.T) {
	p := mustPromise(t)
	listed := map[string]string{}
	for _, a := range p.Asks {
		for _, c := range a.Calls {
			if prev, dup := listed[c]; dup {
				t.Errorf("request %s is listed under both %s and %s", c, prev, a.ID)
			}
			listed[c] = a.ID
		}
	}
	found := requestTokens(t)
	if len(found) < 30 {
		t.Fatalf("the scan found only %d requests: %v; the scan is broken", len(found), found)
	}
	for c := range found {
		if _, ok := listed[c]; !ok {
			t.Errorf("the code makes the request %s, which no entry under asks in catalog/promise.json lists: add it to the entry that says what it does, with its texts", c)
		}
	}
	for c, id := range listed {
		if !found[c] {
			t.Errorf("asks %s lists %s, which the code does not make", id, c)
		}
	}
}

// The wizard's own page: nothing in its source connects anywhere but to the
// program (relative addresses), embeds anything from outside, or keeps anything
// in the browser that the data does not list.
func TestPromiseWizardSourceIsListed(t *testing.T) {
	p := mustPromise(t)
	src := wizardSources(t)
	if len(src) < 20 {
		t.Fatalf("found only %d wizard files", len(src))
	}
	storeFiles := map[string]map[string]bool{} // file -> kinds of storage it uses
	for _, k := range p.BrowserKeeps {
		files := append([]string{k.TS}, k.TSMore...)
		for _, f := range files {
			if f == "" {
				continue
			}
			if storeFiles[f] == nil {
				storeFiles[f] = map[string]bool{}
			}
			storeFiles[f][k.Store] = true
		}
	}
	for file, text := range src {
		if m := wizardNetwork.FindAllString(text, -1); len(m) > 0 && file != "wizard/src/api/client.ts" {
			t.Errorf("%s uses %v: only wizard/src/api/client.ts may make a connection, and only to the program's own /api/ addresses", file, m)
		}
		for _, m := range wizardURL.FindAllStringSubmatch(text, -1) {
			t.Errorf("%s writes the address %q: the wizard's code holds no address outside the program", file, m[1])
		}
		for _, problem := range wizardEmbedProblems(file, text) {
			t.Errorf("%s %s", file, problem)
		}
		used := map[string]bool{}
		for _, m := range wizardStorage.FindAllStringSubmatch(text, -1) {
			switch m[1] {
			case "localStorage":
				used["local_storage"] = true
			case "sessionStorage":
				used["session_storage"] = true
			case "clipboard":
				used["clipboard"] = true
			default:
				t.Errorf("%s uses %s, which the data does not describe at all", file, m[1])
			}
		}
		for kind := range used {
			if !storeFiles[file][kind] {
				t.Errorf("%s uses %s but browser_keeps in catalog/promise.json has no entry for it in that file", file, kind)
			}
		}
	}
	// the other direction: every entry's file really uses it, with its names
	for _, k := range p.BrowserKeeps {
		if k.Store == "cookie" {
			continue
		}
		for _, f := range append([]string{k.TS}, k.TSMore...) {
			if f == "" {
				continue
			}
			text, ok := src[f]
			if !ok {
				t.Errorf("browser_keeps %s names %s, which is not a wizard source file", k.ID, f)
				continue
			}
			if !strings.Contains(text, map[string]string{"local_storage": "localStorage", "session_storage": "sessionStorage", "clipboard": "clipboard"}[k.Store]) {
				t.Errorf("browser_keeps %s: %s does not use %s", k.ID, f, k.Store)
			}
			for _, n := range k.Names {
				if !strings.Contains(text, n) {
					t.Errorf("browser_keeps %s: %s does not contain the name %s", k.ID, f, n)
				}
			}
		}
	}
}

// The cookie: only the file the data names sets one, with the name the data gives.
func TestPromiseCookieIsListed(t *testing.T) {
	p := mustPromise(t)
	want := ""
	for _, k := range p.BrowserKeeps {
		if k.Store == "cookie" {
			want = k.Go
		}
	}
	if want == "" {
		t.Fatal("no cookie in browser_keeps")
	}
	var got []string
	for _, rel := range goSources(t) {
		if hasIdent(parseSource(t, rel), "SetCookie") {
			got = append(got, rel)
		}
	}
	if len(got) != 1 || got[0] != want {
		t.Errorf("files that set a cookie: %v, the data says only %s", got, want)
	}
	b, err := os.ReadFile(filepath.Join(repoRoot, filepath.FromSlash(want)))
	if err != nil || !strings.Contains(string(b), `"has_session_"`) {
		t.Errorf("the cookie's name in the data (has_session_<port>) is not what %s uses", want)
	}
}

// Sentences that were true once and are not: the README and every language
// must not claim them again. (A claim like these was found three times.)
func TestNoFalseClaimsOfSendingNothing(t *testing.T) {
	banned := []string{
		"sends nothing about you", "sends nothing anywhere", "sends nothing to its author",
		"sender intet om dig", "sender intet nogen steder", "sender intet til sin udvikler",
		"talks only to the home assistant", "taler kun med den home assistant",
		"nothing is saved anywhere", "no telemetry what so ever", "the author has no place where",
		"the program has no place where it could arrive", "it does not send anything",
		// German and Polish: the same claims
		"sendet nichts über dich", "sendet nichts irgendwohin", "sendet nichts an seinen entwickler", "nichts wird irgendwo gespeichert",
		"nie wysyła niczego o tobie", "nie wysyła niczego nigdzie", "nie wysyła niczego do swojego autora", "nic nie jest nigdzie zapisywane",
	}
	files := []string{filepath.Join(repoRoot, "README.md")}
	for _, l := range mustLoad(t).Languages() {
		m, _ := filepath.Glob(filepath.Join("locales", l.Code, "*.json"))
		files = append(files, m...)
	}
	rules, _ := filepath.Glob(filepath.Join("rules", "*", "*.md"))
	files = append(files, rules...)
	if len(files) < 8 {
		t.Fatalf("only %d files to read: %v", len(files), files)
	}
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		low := strings.ToLower(string(b))
		for _, bad := range banned {
			if strings.Contains(low, bad) {
				t.Errorf("%s contains the claim %q, which is not literally true: say what the page lists instead", f, bad)
			}
		}
	}
}

// Everything the state file keeps is named in the entry for it, and the entry's English text says
// each one in words. The fields come from state.Data itself by reflection, so a new field cannot
// slip past the written promise, with or without omitempty.
func TestPromiseNamesEveryFieldOfTheStateFile(t *testing.T) {
	p := mustPromise(t)
	var entry *PromiseFile
	for i := range p.Files {
		if p.Files[i].ID == "state" {
			entry = &p.Files[i]
		}
	}
	if entry == nil || len(entry.Fields) == 0 {
		t.Fatal("the state file's entry lists no fields")
	}
	var onDisk []string
	typ := reflect.TypeOf(state.Data{})
	for i := 0; i < typ.NumField(); i++ {
		tag := strings.Split(typ.Field(i).Tag.Get("json"), ",")[0]
		if tag == "-" || !typ.Field(i).IsExported() {
			continue
		}
		if tag == "" {
			tag = typ.Field(i).Name
		}
		onDisk = append(onDisk, tag)
	}
	sort.Strings(onDisk)
	listed := append([]string(nil), entry.Fields...)
	sort.Strings(listed)
	if strings.Join(onDisk, ",") != strings.Join(listed, ",") {
		t.Fatalf("state.Data writes the fields %v, but the state file's entry in catalog/promise.json lists %v: name the new field there, and say it in the English text", onDisk, listed)
	}
	// the words the English text must use for each field
	words := map[string][]string{
		"lang": {"the language"}, "theme": {"colour setting"}, "base_url": {"address of your Home Assistant"},
		"base_how": {"found or typed"}, "install_id": {"names this installation"}, "user": {"fingerprint"},
		"current": {"Where you are in the wizard"}, "steps": {"Where you are in the wizard"}, "journal": {"list of changes"},
		"install_way": {"which way you chose"}, "install_page": {"which way you chose"},
		"suffixes":        {"short ending of the names"},
		"install_seen":    {"Home Assistants it could see when the install began"},
		"install_seen_ok": {"Home Assistants it could see when the install began"},
		"install_new":     {"or saw being set up"},
	}
	text := mustLoad(t).Texts("en")["ui.promise.file.state.what"]
	for _, f := range onDisk {
		w, ok := words[f]
		if !ok {
			t.Errorf("the test knows no words for the state field %q: add them, and make the English text say them", f)
		}
		for _, x := range w {
			if !strings.Contains(text, x) {
				t.Errorf("the English text of the state file does not say %q (field %s)", x, f)
			}
		}
	}
}
