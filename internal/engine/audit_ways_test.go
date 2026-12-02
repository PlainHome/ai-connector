package engine

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/plainhome/ai-connector/catalog"
	"github.com/plainhome/ai-connector/internal/api"
	"github.com/plainhome/ai-connector/internal/state"
)

// Task 3 of the install-ways plan: the person's place in the install step is
// kept in the state file, so a restart in the middle of the mini PC way lands
// on the same page. Written from the plan's Interfaces block; no
// implementation was seen.

// stateFileBytes is the state file as it lies on disk.
func stateFileBytes(t *testing.T, dir string) []byte {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(dir, "state.json"))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// stateKeys is the top-level keys of the state file.
func stateKeys(t *testing.T, dir string) map[string]json.RawMessage {
	t.Helper()
	var m map[string]json.RawMessage
	if err := json.Unmarshal(stateFileBytes(t, dir), &m); err != nil {
		t.Fatal(err)
	}
	return m
}

func wantError(t *testing.T, err error, key string, status int) {
	t.Helper()
	var ee *Error
	if err == nil {
		t.Fatalf("no error, wanted %s", key)
	}
	var ok bool
	ee, ok = err.(*Error)
	if !ok {
		t.Fatalf("error is %T (%v), wanted *Error %s", err, err, key)
	}
	if ee.Key != key || ee.Status != status {
		t.Fatalf("error = key %q status %d, wanted %q %d", ee.Key, ee.Status, key, status)
	}
}

// restart closes the engine and opens a fresh one on the same state folder:
// the program stopped in the middle and was started again.
func (r *installRig) restart() *Engine {
	r.t.Helper()
	if err := r.e.Quit(context.Background()); err != nil {
		r.t.Fatal(err)
	}
	e, err := New(Options{StateDir: r.dir, HomeDir: shortTemp(r.t)})
	if err != nil {
		r.t.Fatal(err)
	}
	e.SetEnv(testEnv(shortTemp(r.t)))
	e.imager = r.im
	r.t.Cleanup(func() { _ = e.Quit(context.Background()) })
	return e
}

func TestInstallPlaceKeptAcrossRestart(t *testing.T) {
	r := newInstallRig(t, "windows")
	ctx := context.Background()
	v, err := r.e.InstallPlace(ctx, "minipc", 10)
	if err != nil {
		t.Fatal(err)
	}
	if v.Way != "minipc" || v.Page != 10 {
		t.Fatalf("the reply does not carry the place: way %q page %d", v.Way, v.Page)
	}
	// it is on disk before anything closes (a crash is a restart too)
	if got := string(stateKeys(t, r.dir)["install_way"]); got != `"minipc"` {
		t.Fatalf("install_way in the file = %s", got)
	}
	if got := string(stateKeys(t, r.dir)["install_page"]); got != "10" {
		t.Fatalf("install_page in the file = %s", got)
	}

	e2 := r.restart()
	// the same state file: the store of a fresh open says the same
	d, err := state.Open(r.dir)
	if err != nil {
		t.Fatal(err)
	}
	if g := d.Get(); g.InstallWay != "minipc" || g.InstallPage != 10 || g.Current != string(api.StepInstall) {
		t.Fatalf("fresh load: way %q page %d current %q", g.InstallWay, g.InstallPage, g.Current)
	}
	v2, err := e2.InstallView(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if v2.Way != "minipc" || v2.Page != 10 {
		t.Fatalf("after the restart the view says way %q page %d", v2.Way, v2.Page)
	}
}

func TestInstallPlaceKeepsEveryValidPlaceAcrossRestart(t *testing.T) {
	// the first and the last page of every way come back as they were left
	ways := mustCatalog(t).InstallWays()
	for _, w := range ways {
		for _, page := range []int{0, len(w.Pages) - 1} {
			r := newInstallRig(t, "linux")
			if _, err := r.e.InstallPlace(context.Background(), w.ID, page); err != nil {
				t.Fatalf("%s/%d: %v", w.ID, page, err)
			}
			v, err := r.restart().InstallView(context.Background())
			if err != nil {
				t.Fatal(err)
			}
			if v.Way != w.ID || v.Page != page {
				t.Errorf("%s/%d came back as %q/%d", w.ID, page, v.Way, v.Page)
			}
		}
	}
}

func mustCatalog(t *testing.T) *catalog.Catalog {
	t.Helper()
	c, err := catalog.Load()
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestInstallPlaceOutsideInstallRefused(t *testing.T) {
	r := newInstallRig(t, "windows")
	if _, err := r.e.Goto(api.StepFind); err != nil {
		t.Fatal(err)
	}
	before := stateFileBytes(t, r.dir)
	beforeData := r.e.store.Get()
	_, err := r.e.InstallPlace(context.Background(), "minipc", 3)
	wantError(t, err, "engine.step_not_reachable", http.StatusConflict)
	if !reflect.DeepEqual(beforeData, r.e.store.Get()) || string(before) != string(stateFileBytes(t, r.dir)) {
		t.Fatal("a refused place changed the state")
	}
	// the step is checked before the place: a bad place outside the step is
	// still "not reachable", and still changes nothing
	_, err = r.e.InstallPlace(context.Background(), "usb", 99)
	wantError(t, err, "engine.step_not_reachable", http.StatusConflict)
	if string(before) != string(stateFileBytes(t, r.dir)) {
		t.Fatal("a refused place changed the file")
	}
}

func TestInstallPlaceInvalid(t *testing.T) {
	r := newInstallRig(t, "windows")
	ctx := context.Background()
	// start from a real place, so "no change" means "the old place stays"
	if _, err := r.e.InstallPlace(ctx, "vm", 1); err != nil {
		t.Fatal(err)
	}
	before := stateFileBytes(t, r.dir)
	beforeData := r.e.store.Get()
	bad := []struct {
		way  string
		page int
	}{
		{"usb", 0},          // not a way
		{"minipc", 13},      // one past the last page of 13
		{"minipc", -1},      // below the first
		{"pi", 4},           // pi has four pages, 0 to 3
		{"vm", 2},           // vm has two pages
		{"PI", 0},           // ids are exact
		{"minipc ", 0},      // no trimming
		{"", 1},             // "no way" has no page but 0
		{"minipc", 1 << 40}, // far out
		{"../minipc", 0},    // not a path either
	}
	for _, c := range bad {
		v, err := r.e.InstallPlace(ctx, c.way, c.page)
		wantError(t, err, "engine.install_place_invalid", http.StatusBadRequest)
		if v.Way != "" || v.Page != 0 || v.Found != nil && len(v.Found) != 0 {
			t.Errorf("%q/%d: a refused call returned a view: %+v", c.way, c.page, v)
		}
		if string(stateFileBytes(t, r.dir)) != string(before) || !reflect.DeepEqual(beforeData, r.e.store.Get()) {
			t.Fatalf("%q/%d: the refused place changed the state", c.way, c.page)
		}
	}
	if v, err := r.e.InstallView(ctx); err != nil || v.Way != "vm" || v.Page != 1 {
		t.Fatalf("the old place did not stay: %+v %v", v, err)
	}
}

// The refusal carries a key the English text has, so a page can show it.
func TestInstallPlaceInvalidHasAText(t *testing.T) {
	txt := mustCatalog(t).Texts("en")["engine.install_place_invalid"]
	if strings.TrimSpace(txt) == "" {
		t.Fatal("engine.install_place_invalid has no English text")
	}
	for _, bad := range []string{"{way}", "{page}", "install_way", "install_page", "400"} {
		if strings.Contains(txt, bad) {
			t.Errorf("the text shows %q to the person: %s", bad, txt)
		}
	}
}

func TestInstallPlaceResets(t *testing.T) {
	r := newInstallRig(t, "windows")
	ctx := context.Background()
	if _, err := r.e.InstallPlace(ctx, "vm", 1); err != nil {
		t.Fatal(err)
	}
	if _, ok := stateKeys(t, r.dir)["install_way"]; !ok {
		t.Fatal("the place was not written")
	}
	v, err := r.e.InstallPlace(ctx, "", 0)
	if err != nil {
		t.Fatal(err)
	}
	if v.Way != "" || v.Page != 0 {
		t.Fatalf("reset view: %q %d", v.Way, v.Page)
	}
	keys := stateKeys(t, r.dir)
	if _, ok := keys["install_way"]; ok {
		t.Fatal(`state.json still has "install_way" after the reset`)
	}
	if _, ok := keys["install_page"]; ok {
		t.Fatal(`state.json still has "install_page" after the reset`)
	}
	// and the reset is also what a restart sees
	if v, err := r.restart().InstallView(ctx); err != nil || v.Way != "" || v.Page != 0 {
		t.Fatalf("after a restart: %+v %v", v, err)
	}
}

// A state file written by the version before this one has neither field: it
// loads, and it means "no way chosen".
func TestInstallPlaceOldStateFileMeansNoWay(t *testing.T) {
	dir := shortTemp(t)
	old := `{"lang":"en","current":"install","steps":{"welcome":"done","install":"active"},"journal":[]}`
	if err := os.WriteFile(filepath.Join(dir, "state.json"), []byte(old), 0o600); err != nil {
		t.Fatal(err)
	}
	e, err := New(Options{StateDir: dir, HomeDir: shortTemp(t)})
	if err != nil {
		t.Fatal(err)
	}
	e.SetEnv(testEnv(shortTemp(t)))
	t.Cleanup(func() { _ = e.Quit(context.Background()) })
	v, err := e.InstallView(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if v.Way != "" || v.Page != 0 {
		t.Fatalf("an old state file means no way, got %q/%d", v.Way, v.Page)
	}
	// nothing was moved aside as unreadable
	ms, _ := filepath.Glob(filepath.Join(dir, "state.json.*"))
	if len(ms) != 0 {
		t.Fatalf("the old file was treated as corrupt: %v", ms)
	}
}

func TestInstallViewLinksPerSystem(t *testing.T) {
	links := mustCatalog(t).InstallLinks()
	cases := []struct{ goos, want string }{
		{"windows", links.InstallerDownload["windows"]},
		{"darwin", links.InstallerDownload["darwin"]},
		{"linux", links.InstallerReleases},
		{"freebsd", links.InstallerReleases}, // anything else: the releases page
	}
	for _, c := range cases {
		r := newInstallRig(t, c.goos)
		v, err := r.e.InstallView(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		if c.want == "" || v.Links.InstallerDownload != c.want {
			t.Errorf("GOOS %s: InstallerDownload = %q, want %q", c.goos, v.Links.InstallerDownload, c.want)
		}
		if v.Links.InstallerReleases != links.InstallerReleases || v.Links.HAInstallGuide != links.HAInstallGuide {
			t.Errorf("GOOS %s: releases/guide %q %q", c.goos, v.Links.InstallerReleases, v.Links.HAInstallGuide)
		}
		if !strings.HasPrefix(v.Links.InstallerDownload, "https://") || !strings.HasPrefix(v.Links.SecureBootGuide, "https://") {
			t.Errorf("GOOS %s: a link is not https: %+v", c.goos, v.Links)
		}
	}
}

func TestInstallViewLinksPerLanguage(t *testing.T) {
	links := mustCatalog(t).InstallLinks()
	r := newInstallRig(t, "windows")
	for _, lang := range []string{"en", "da", "de"} {
		if _, err := r.e.SetLang(lang); err != nil {
			t.Fatal(err)
		}
		want := links.SecureBootGuide["en"]
		if u, ok := links.SecureBootGuide[lang]; ok && u != "" {
			want = u // a language with its own guide gets it
		}
		v, err := r.e.InstallView(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		if v.Links.SecureBootGuide != want {
			t.Errorf("lang %s: SecureBootGuide = %q, want %q", lang, v.Links.SecureBootGuide, want)
		}
	}
}

func TestInstallPlaceLeavesTheStepAlone(t *testing.T) {
	r := newInstallRig(t, "windows")
	before := r.e.State()
	for _, c := range []struct {
		way  string
		page int
	}{{"minipc", 4}, {"vm", 1}, {"", 0}} {
		if _, err := r.e.InstallPlace(context.Background(), c.way, c.page); err != nil {
			t.Fatal(err)
		}
		st := r.e.State()
		if st.Current != before.Current || !reflect.DeepEqual(st.Steps, before.Steps) {
			t.Fatalf("%s/%d moved the step: %+v -> %+v", c.way, c.page, before, st)
		}
	}
	// no journal entry either: choosing a page changes nothing on the computer
	if n := len(r.e.store.Get().Journal); n != 0 {
		t.Fatalf("the place wrote %d journal entries", n)
	}
}

// The new fields hold a way id and a page number, nothing else: no address, no
// secret, no free text can be put there.
func TestInstallPlaceStoresNothingButTheTwoFields(t *testing.T) {
	r := newInstallRig(t, "windows")
	if _, err := r.e.InstallPlace(context.Background(), "minipc", 7); err != nil {
		t.Fatal(err)
	}
	keys := stateKeys(t, r.dir)
	for k := range keys {
		switch k {
		case "lang", "theme", "install_id", "current", "steps", "journal", "install_way", "install_page":
		default:
			t.Errorf("an unexpected key in the state file: %q", k)
		}
	}
	file := string(stateFileBytes(t, r.dir))
	for _, bad := range []string{"http://", "https://", "192.168.", "plainhome.fyi", "token", "secret"} {
		if strings.Contains(file, bad) {
			t.Errorf("the state file holds %q after a place was set: %s", bad, file)
		}
	}
	// the fields of the type: exactly a string and an int
	for name, kind := range map[string]reflect.Kind{"InstallWay": reflect.String, "InstallPage": reflect.Int} {
		f, ok := reflect.TypeOf(state.Data{}).FieldByName(name)
		if !ok || f.Type.Kind() != kind {
			t.Errorf("state.Data.%s is missing or not a %s", name, kind)
		}
	}
}

// A bad way string never reaches the file, even one that looks like an address
// or a secret.
func TestInstallPlaceRefusedTextNeverStored(t *testing.T) {
	r := newInstallRig(t, "windows")
	for _, bad := range []string{"http://192.168.1.50:8123", "eyJabcdefghijklmnopqrstuvwxyz0123456789ABCDEF", "minipc\n"} {
		if _, err := r.e.InstallPlace(context.Background(), bad, 0); err == nil {
			t.Fatalf("%q was accepted", bad)
		}
		if strings.Contains(string(stateFileBytes(t, r.dir)), strings.TrimSpace(bad)) {
			t.Fatalf("%q reached the state file", bad)
		}
	}
}

// Round 3, I-1: a saved place the catalogue no longer has (a version change, a
// damaged or edited file) is reported as "no way chosen", and a valid
// InstallPlace afterwards works.
func TestInstallViewStalePlaceMeansNoWay(t *testing.T) {
	good := mustCatalog(t).InstallWays()[0]
	cases := []struct {
		name string
		way  string
		page int
	}{
		{"unknown way", "gone", 7},
		{"page beyond the pages", good.ID, len(good.Pages)},
		{"page far beyond", good.ID, 99},
		{"negative page", good.ID, -3},
		{"page without a way", "", 4},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			dir := shortTemp(t)
			body, _ := json.Marshal(map[string]any{
				"lang": "en", "current": "install",
				"steps":   map[string]string{"welcome": "done", "install": "active"},
				"journal": []any{}, "install_way": c.way, "install_page": c.page,
			})
			if err := os.WriteFile(filepath.Join(dir, "state.json"), body, 0o600); err != nil {
				t.Fatal(err)
			}
			e, err := New(Options{StateDir: dir, HomeDir: shortTemp(t)})
			if err != nil {
				t.Fatal(err)
			}
			e.SetEnv(testEnv(shortTemp(t)))
			t.Cleanup(func() { _ = e.Quit(context.Background()) })
			ctx := context.Background()
			v, err := e.InstallView(ctx)
			if err != nil {
				t.Fatal(err)
			}
			if v.Way != "" || v.Page != 0 {
				t.Fatalf("the impossible place %q/%d was reported as %q/%d", c.way, c.page, v.Way, v.Page)
			}
			v, err = e.InstallPlace(ctx, good.ID, 0)
			if err != nil {
				t.Fatalf("a valid place after a stale one: %v", err)
			}
			if v.Way != good.ID || v.Page != 0 {
				t.Fatalf("valid place reply = %q/%d", v.Way, v.Page)
			}
		})
	}
}

// I-3: the view tells the wizard which system the program runs on, from the same system the links use.
func TestInstallViewReportsTheSystem(t *testing.T) {
	for _, goos := range []string{"windows", "darwin", "linux"} {
		r := newInstallRig(t, goos)
		v, err := r.e.InstallView(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		if v.System != goos {
			t.Errorf("GOOS %s: InstallView.System = %q", goos, v.System)
		}
		// the answer to a saved place carries it too, so the wizard never loses it
		p, err := r.e.InstallPlace(context.Background(), "minipc", 2)
		if err != nil {
			t.Fatal(err)
		}
		if p.System != goos {
			t.Errorf("GOOS %s: InstallPlace answer System = %q", goos, p.System)
		}
	}
}
