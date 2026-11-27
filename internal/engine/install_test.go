package engine

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/plainhome/ai-connector/catalog"
	"github.com/plainhome/ai-connector/internal/api"
	"github.com/plainhome/ai-connector/internal/ha"
	"github.com/plainhome/ai-connector/internal/imager"
	"github.com/plainhome/ai-connector/internal/state"
)

// ---- Step 1: the install step in the step machinery

func TestStepOrderHasInstallSecond(t *testing.T) {
	if len(api.StepOrder) != 11 || api.StepOrder[1] != api.StepInstall {
		t.Fatalf("order = %v", api.StepOrder)
	}
}

func TestGotoFindFromWelcomeSkipsInstall(t *testing.T) {
	r := newRig(t)
	st, err := r.e.Goto(api.StepFind)
	if err != nil {
		t.Fatal(err)
	}
	if st.Current != api.StepFind || st.Steps[api.StepWelcome] != api.StatusDone || st.Steps[api.StepInstall] != api.StatusSkipped {
		t.Fatalf("state = %+v", st)
	}
}

func TestGotoInstallFromWelcome(t *testing.T) {
	r := newRig(t)
	st, err := r.e.Goto(api.StepInstall)
	if err != nil {
		t.Fatal(err)
	}
	if st.Current != api.StepInstall || st.Steps[api.StepWelcome] != api.StatusDone || st.Steps[api.StepInstall] != api.StatusActive {
		t.Fatalf("state = %+v", st)
	}
}

// E5 (decision changes the old TestGotoFindFromInstallMarksItDone): leaving
// install for find without a Home Assistant connected from that page is
// "I already have one": skipped, not done.
func TestE5GotoFindFromInstallWithoutConnectMarksItSkipped(t *testing.T) {
	r := newRig(t)
	must(r.e.Goto(api.StepInstall))
	st, err := r.e.Goto(api.StepFind)
	if err != nil {
		t.Fatal(err)
	}
	if st.Steps[api.StepInstall] != api.StatusSkipped || st.Current != api.StepFind {
		t.Fatalf("state = %+v", st)
	}
}

// E5: a Find connect made while the install page was current makes it done,
// both when the address is new (the connect itself moves on) and when the
// person then presses Continue.
func TestE5ConnectFromInstallMarksItDone(t *testing.T) {
	for _, name := range []string{"connect moves on", "continue afterwards"} {
		r := newRig(t)
		if name == "continue afterwards" {
			// an address that is already stored: the connect does not move the step
			must(r.e.Goto(api.StepFind))
			must(r.e.Connect(context.Background(), "http://192.168.1.50:8123"))
			must(r.e.Goto(api.StepInstall))
		} else {
			must(r.e.Goto(api.StepInstall))
		}
		must(r.e.Connect(context.Background(), "http://192.168.1.50:8123"))
		st := r.e.State()
		if name == "continue afterwards" {
			if st.Current != api.StepInstall {
				t.Fatalf("%s: current = %s", name, st.Current)
			}
			st = must(r.e.Goto(api.StepFind))
		}
		if st.Steps[api.StepInstall] != api.StatusDone {
			t.Fatalf("%s: install = %s", name, st.Steps[api.StepInstall])
		}
	}
}

func TestInstallDoesNotOpenLaterSteps(t *testing.T) {
	r := newRig(t)
	must(r.e.Goto(api.StepInstall))
	for _, s := range []api.StepID{api.StepSignin, api.StepCheck, api.StepBackup, api.StepConnect, api.StepDone} {
		if _, err := r.e.Goto(s); err == nil {
			t.Errorf("goto %s from install worked", s)
		}
	}
}

// A state file written before the install step existed has no entry for it.
func TestOldStateFileBehavesAsSkipped(t *testing.T) {
	r := newRig(t)
	old := `{"lang":"en","base_url":"http://192.168.1.20","current":"find","steps":{"welcome":"done","find":"done","signin":"todo"},"journal":[]}`
	if err := os.WriteFile(filepath.Join(r.state, "state.json"), []byte(old), 0o600); err != nil {
		t.Fatal(err)
	}
	e := r.open()
	st := e.State()
	if st.Steps[api.StepInstall] != api.StatusSkipped {
		t.Fatalf("install = %s", st.Steps[api.StepInstall])
	}
	if _, err := e.Goto(api.StepSignin); err != nil {
		t.Fatalf("goto signin on an old file: %v", err)
	}
}

func TestOldStateFileBeforeWelcomeStillStartsAtWelcome(t *testing.T) {
	r := newRig(t)
	old := `{"lang":"en","current":"welcome","steps":{},"journal":[]}`
	if err := os.WriteFile(filepath.Join(r.state, "state.json"), []byte(old), 0o600); err != nil {
		t.Fatal(err)
	}
	e := r.open()
	if st, err := e.Goto(api.StepFind); err != nil || st.Steps[api.StepInstall] != api.StatusSkipped {
		t.Fatalf("goto find: %v %+v", err, st)
	}
}

func TestConnectSkipsInstall(t *testing.T) {
	r := newRig(t)
	must(r.e.Goto(api.StepFind))
	if _, err := r.e.Connect(t.Context(), "192.168.1.20"); err != nil {
		t.Fatal(err)
	}
	if got := r.e.State().Steps[api.StepInstall]; got != api.StatusSkipped {
		t.Fatalf("install = %s", got)
	}
}

// ---- Step 4: the engine calls

type fakeImager struct {
	found      imager.Found
	ok         bool
	running    bool
	startErr   error
	body       []byte
	fetchErr   error
	starts     []string // the list path of each start
	fetches    int
	envs       []imager.Env
	listAtOpen []byte // the file's content when Start was called
}

func (f *fakeImager) Find(env imager.Env) (imager.Found, bool) {
	f.envs = append(f.envs, env)
	return f.found, f.ok
}
func (f *fakeImager) Running(env imager.Env) bool { return f.running }
func (f *fakeImager) Start(env imager.Env, fd imager.Found, list string) error {
	f.starts = append(f.starts, list)
	f.listAtOpen, _ = os.ReadFile(list)
	return f.startErr
}
func (f *fakeImager) FetchList(ctx context.Context, c *http.Client, url string) ([]byte, error) {
	f.fetches++
	if url != imager.ListURL {
		panic("the list was asked from " + url)
	}
	return f.body, f.fetchErr
}

const sampleSource = `{"os_list":[{"name":"Home Assistant OS 18.5 (RPi 4/400)","url":"https://github.com/home-assistant/operating-system/releases/download/18.5/haos_rpi4-64-18.5.img.xz","extract_sha256":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa","devices":["pi4-64bit"]}]}`

type installRig struct {
	t     *testing.T
	e     *Engine
	im    *fakeImager
	dir   string
	found []api.Instance
	derr  error
	mu    sync.Mutex
	calls []string // base URLs asked for their onboarding state
	state map[string]ha.OnboardingState
}

func newInstallRig(t *testing.T, goos string) *installRig {
	t.Helper()
	r := &installRig{t: t, dir: shortTemp(t), im: &fakeImager{ok: true, found: imager.Found{Path: "/opt/imager"}, body: []byte(sampleSource)}, state: map[string]ha.OnboardingState{}}
	e, err := New(Options{StateDir: r.dir, HomeDir: shortTemp(t),
		Discover: func(ctx context.Context) ([]api.Instance, error) { return r.found, r.derr }})
	if err != nil {
		t.Fatal(err)
	}
	env := testEnv(shortTemp(t))
	env.GOOS = goos
	e.SetEnv(env)
	e.imager = r.im
	e.onboarding = func(ctx context.Context, base string) (ha.OnboardingState, error) {
		r.mu.Lock()
		r.calls = append(r.calls, base)
		r.mu.Unlock()
		st, ok := r.state[base]
		if !ok {
			return ha.OnboardingNone, errors.New("nothing answers")
		}
		return st, nil
	}
	// No test may dial a real address: the second question (the Find probe)
	// answers "not Home Assistant" unless a test says otherwise.
	e.probe = func(context.Context, string) (ha.ProbeResult, error) { return ha.ProbeResult{}, ha.ErrNotHomeAssistant }
	t.Cleanup(func() { _ = e.Quit(context.Background()) })
	r.e = e
	if _, err := e.Goto(api.StepInstall); err != nil {
		t.Fatal(err)
	}
	return r
}

func (r *installRig) listPath() string { return filepath.Join(r.dir, "haos-imager-list.json") }

func TestInstallViewPerSystem(t *testing.T) {
	cases := []struct {
		goos, download string
	}{
		{"windows", "https://downloads.raspberrypi.com/imager/imager_latest.exe"},
		{"darwin", "https://downloads.raspberrypi.com/imager/imager_latest.dmg"},
		{"linux", ""},
	}
	for _, c := range cases {
		for _, installed := range []bool{true, false} {
			r := newInstallRig(t, c.goos)
			r.im.ok, r.im.running = installed, installed
			v, err := r.e.InstallView(context.Background())
			if err != nil {
				t.Fatal(err)
			}
			want := api.ImagerInfo{Installed: installed, Running: installed, DownloadURL: c.download, PageURL: "https://www.raspberrypi.com/software/"}
			if v.Imager != want {
				t.Errorf("%s installed=%v: %+v", c.goos, installed, v.Imager)
			}
			if v.Found == nil || len(v.Found) != 0 {
				t.Errorf("found before a watch = %#v", v.Found)
			}
			if got := r.im.envs[len(r.im.envs)-1].GOOS; got != c.goos {
				t.Errorf("the imager package was asked as %q, want %q", got, c.goos)
			}
		}
	}
}

func TestInstallCallsOnlyInTheInstallStep(t *testing.T) {
	r := newInstallRig(t, "linux")
	must(r.e.Goto(api.StepFind))
	ctx := context.Background()
	for name, call := range map[string]func() error{
		"view":  func() error { _, err := r.e.InstallView(ctx); return err },
		"open":  func() error { _, err := r.e.InstallOpen(ctx); return err },
		"watch": func() error { _, err := r.e.InstallWatch(ctx); return err },
	} {
		if got := keyOf(call()); got != keyNotReachable {
			t.Errorf("%s: %q", name, got)
		}
	}
	if r.im.fetches != 0 || len(r.im.starts) != 0 || len(r.im.envs) != 0 {
		t.Errorf("something was touched: fetches=%d starts=%d", r.im.fetches, len(r.im.starts))
	}
	// and a fresh engine at Welcome
	f := newRig(t)
	if _, err := f.e.InstallView(ctx); keyOf(err) != keyNotReachable {
		t.Errorf("at welcome: %v", err)
	}
}

func TestInstallOpenRefusesWhenMissingOrRunning(t *testing.T) {
	r := newInstallRig(t, "windows")
	r.im.ok = false
	if _, err := r.e.InstallOpen(context.Background()); keyOf(err) != "engine.imager_missing" {
		t.Fatalf("missing: %v", err)
	}
	r.im.ok, r.im.running = true, true
	if _, err := r.e.InstallOpen(context.Background()); keyOf(err) != "engine.imager_running" {
		t.Fatalf("running: %v", err)
	}
	if r.im.fetches != 0 || len(r.im.starts) != 0 {
		t.Fatalf("fetched %d, started %d", r.im.fetches, len(r.im.starts))
	}
	if _, err := os.Stat(r.listPath()); err == nil {
		t.Fatal("a list was written")
	}
}

func TestInstallOpenWritesTheListAndStarts(t *testing.T) {
	r := newInstallRig(t, "windows")
	v, err := r.e.InstallOpen(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(r.im.starts) != 1 || r.im.starts[0] != r.listPath() || !filepath.IsAbs(r.im.starts[0]) {
		t.Fatalf("starts = %v, want [%s]", r.im.starts, r.listPath())
	}
	// the file was complete and closed when the Imager was started
	var got struct {
		Imager struct {
			Devices []struct{ Name string } `json:"devices"`
		} `json:"imager"`
		OSList []struct {
			Name       string `json:"name"`
			InitFormat string `json:"init_format"`
		} `json:"os_list"`
	}
	if err := json.Unmarshal(r.im.listAtOpen, &got); err != nil {
		t.Fatalf("list at start does not parse: %v", err)
	}
	if len(got.Imager.Devices) != 3 || len(got.OSList) != 1 || got.OSList[0].InitFormat != "none" {
		t.Fatalf("list = %s", r.im.listAtOpen)
	}
	if v.Imager.Installed != true {
		t.Fatalf("view = %+v", v)
	}
	if fi, err := os.Stat(r.listPath()); err != nil || !fi.Mode().IsRegular() {
		t.Fatalf("stat: %v", err)
	}
}

func TestInstallOpenReplacesTheListEachTime(t *testing.T) {
	r := newInstallRig(t, "darwin")
	ctx := context.Background()
	must(r.e.InstallOpen(ctx))
	first, _ := os.ReadFile(r.listPath())
	r.im.body = []byte(strings.ReplaceAll(sampleSource, "18.5", "18.6"))
	must(r.e.InstallOpen(ctx))
	second, _ := os.ReadFile(r.listPath())
	if bytes.Equal(first, second) || !bytes.Contains(second, []byte("18.6")) {
		t.Fatalf("the list was not replaced: %s", second)
	}
	entries, _ := os.ReadDir(r.dir)
	for _, en := range entries {
		if strings.Contains(en.Name(), "tmp") {
			t.Errorf("temp file left behind: %s", en.Name())
		}
	}
	if len(r.im.starts) != 2 || r.im.fetches != 2 {
		t.Fatalf("starts=%d fetches=%d", len(r.im.starts), r.im.fetches)
	}
}

func TestInstallOpenErrorKeys(t *testing.T) {
	cases := []struct {
		name  string
		setup func(*fakeImager)
		key   string
		start int
	}{
		{"declined", func(f *fakeImager) { f.startErr = imager.ErrDeclined }, "engine.imager_declined", 1},
		{"wrapped declined", func(f *fakeImager) { f.startErr = fmt.Errorf("x: %w", imager.ErrDeclined) }, "engine.imager_declined", 1},
		{"start failed", func(f *fakeImager) { f.startErr = errors.New("boom") }, "engine.imager_start_failed", 1},
		{"fetch failed", func(f *fakeImager) { f.fetchErr = errors.New("offline") }, "engine.imager_list_failed", 0},
		{"garbage list", func(f *fakeImager) { f.body = []byte("<html>") }, "engine.imager_list_failed", 0},
		{"no Pi image in the list", func(f *fakeImager) { f.body = []byte(`{"os_list":[]}`) }, "engine.imager_list_empty", 0},
	}
	for _, c := range cases {
		r := newInstallRig(t, "windows")
		c.setup(r.im)
		_, err := r.e.InstallOpen(context.Background())
		if got := keyOf(err); got != c.key {
			t.Errorf("%s: key %q, want %q", c.name, got, c.key)
		}
		if len(r.im.starts) != c.start {
			t.Errorf("%s: starts = %d", c.name, len(r.im.starts))
		}
		if c.start == 0 {
			if _, err := os.Stat(r.listPath()); err == nil {
				t.Errorf("%s: a list file was written", c.name)
			}
		}
	}
}

func TestInstallOpenKeepsTheOldListWhenTheNewOneFails(t *testing.T) {
	r := newInstallRig(t, "windows")
	must(r.e.InstallOpen(context.Background()))
	old, _ := os.ReadFile(r.listPath())
	r.im.fetchErr = errors.New("offline")
	if _, err := r.e.InstallOpen(context.Background()); err == nil {
		t.Fatal("expected an error")
	}
	if now, _ := os.ReadFile(r.listPath()); !bytes.Equal(old, now) {
		t.Fatal("the old list changed")
	}
}

func TestInstallCallsNeedNoSignIn(t *testing.T) {
	r := newInstallRig(t, "windows")
	if r.e.State().SignedIn {
		t.Fatal("rig is signed in")
	}
	ctx := context.Background()
	r.found = []api.Instance{{Name: "ha", BaseURL: "http://192.168.1.50"}}
	r.state["http://192.168.1.50"] = ha.OnboardingOpen
	for _, err := range []error{
		func() error { _, err := r.e.InstallView(ctx); return err }(),
		func() error { _, err := r.e.InstallOpen(ctx); return err }(),
		func() error { _, err := r.e.InstallWatch(ctx); return err }(),
	} {
		if err != nil {
			t.Errorf("%v", err)
		}
	}
}

func TestInstallWatchClassifies(t *testing.T) {
	const (
		landingURL = "http://192.168.1.51"
		sentinel   = "http://192.168.1.52"
		noOnb      = "http://192.168.1.53"
		userOpen   = "http://192.168.1.54"
		userDone   = "http://192.168.1.55"
		silent     = "http://192.168.1.56"
	)
	r := newInstallRig(t, "linux")
	r.found = []api.Instance{
		{Name: "Home (preparing setup)", BaseURL: landingURL, Version: "2026.11.2", Landing: true},
		{Name: "Sentinel", BaseURL: sentinel, Version: "0000.0.0"},
		{Name: "NoOnboarding", BaseURL: noOnb, Version: "2026.11.2"},
		{Name: "UserOpen", BaseURL: userOpen, Version: "2026.11.2"},
		{Name: "UserDone", BaseURL: userDone, Version: "2026.11.2"},
		{Name: "Silent", BaseURL: silent, Version: "2026.11.2"},
	}
	r.state[noOnb] = ha.OnboardingNone
	r.state[userOpen] = ha.OnboardingOpen
	r.state[userDone] = ha.OnboardingDone
	v, err := r.e.InstallWatch(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]api.InstallInstance{}
	for _, f := range v.Found {
		got[f.URL] = f
	}
	want := map[string]api.InstallState{
		landingURL: api.InstallPreparing, sentinel: api.InstallPreparing, noOnb: api.InstallPreparing,
		userOpen: api.InstallOnboarding, userDone: api.InstallReady,
	}
	for u, st := range want {
		if got[u].State != st {
			t.Errorf("%s: %q, want %q", u, got[u].State, st)
		}
	}
	if _, listed := got[silent]; listed {
		t.Error("an address that answers nothing was listed")
	}
	if len(v.Found) != len(want) {
		t.Errorf("found = %+v", v.Found)
	}
	// the sentinel is not shown as a version
	if got[sentinel].Version != "" || got[userDone].Version != "2026.11.2" || got[userDone].Name != "UserDone" {
		t.Errorf("fields: %+v %+v", got[sentinel], got[userDone])
	}
	// announcements that say "preparing" by themselves are not probed
	for _, c := range r.calls {
		if c == landingURL || c == sentinel {
			t.Errorf("%s was probed although it announced itself as preparing", c)
		}
	}
}

func TestInstallWatchNeverAsksAnAddressTheSearchDidNotReturn(t *testing.T) {
	r := newInstallRig(t, "linux")
	r.found = []api.Instance{{Name: "a", BaseURL: "http://192.168.1.60"}, {Name: "b", BaseURL: "http://192.168.1.61:8123"}}
	r.state["http://192.168.1.60"] = ha.OnboardingOpen
	r.state["http://192.168.1.61:8123"] = ha.OnboardingDone
	must(r.e.InstallWatch(context.Background()))
	allowed := map[string]bool{"http://192.168.1.60": true, "http://192.168.1.61:8123": true}
	if len(r.calls) == 0 {
		t.Fatal("nothing was asked")
	}
	for _, c := range r.calls {
		if !allowed[c] {
			t.Errorf("asked %s", c)
		}
	}
	// nothing found, nothing asked
	r.calls, r.found = nil, nil
	must(r.e.InstallWatch(context.Background()))
	if len(r.calls) != 0 {
		t.Errorf("asked %v with an empty search", r.calls)
	}
}

func TestInstallWatchDropsDuplicates(t *testing.T) {
	r := newInstallRig(t, "linux")
	r.found = []api.Instance{
		{Name: "a", BaseURL: "http://192.168.1.60"},
		{Name: "a again", BaseURL: "http://192.168.1.60:80"},
		{Name: "b", BaseURL: "http://192.168.1.60:8123"},
	}
	r.state["http://192.168.1.60"] = ha.OnboardingOpen
	r.state["http://192.168.1.60:80"] = ha.OnboardingOpen
	r.state["http://192.168.1.60:8123"] = ha.OnboardingOpen
	v := must(r.e.InstallWatch(context.Background()))
	if len(v.Found) != 2 {
		t.Fatalf("found = %+v", v.Found)
	}
}

func TestInstallWatchKeepsTheLastResult(t *testing.T) {
	r := newInstallRig(t, "linux")
	r.found = []api.Instance{{Name: "a", BaseURL: "http://192.168.1.60"}}
	r.state["http://192.168.1.60"] = ha.OnboardingDone
	must(r.e.InstallWatch(context.Background()))
	v := must(r.e.InstallView(context.Background()))
	if len(v.Found) != 1 || v.Found[0].State != api.InstallReady {
		t.Fatalf("view = %+v", v.Found)
	}
	// a failed round keeps what was there
	r.derr = errors.New("search failed")
	if _, err := r.e.InstallWatch(context.Background()); err == nil {
		t.Fatal("a failed search was not reported")
	}
	if v := must(r.e.InstallView(context.Background())); len(v.Found) != 1 {
		t.Fatalf("view after a failed round = %+v", v.Found)
	}
	// an empty round replaces it (the Home Assistant is gone)
	r.derr, r.found = nil, nil
	if v := must(r.e.InstallWatch(context.Background())); len(v.Found) != 0 {
		t.Fatalf("empty round: %+v", v.Found)
	}
	if v := must(r.e.InstallView(context.Background())); len(v.Found) != 0 {
		t.Fatalf("view after an empty round = %+v", v.Found)
	}
}

func TestInstallWatchWithoutSearchIsEmptyNotAnError(t *testing.T) {
	r := newInstallRig(t, "linux")
	r.e.opts.Discover = nil
	v, err := r.e.InstallWatch(context.Background())
	if err != nil || v.Found == nil || len(v.Found) != 0 {
		t.Fatalf("%+v %v", v, err)
	}
}

// With the real onboarding question, against local servers: only the
// addresses the search returned are dialled, and the landing page's 404 reads
// as preparing.
func TestInstallWatchRealQuestionAgainstLocalServers(t *testing.T) {
	landing := httptest.NewServer(http.NotFoundHandler())
	defer landing.Close()
	fresh := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`[{"step":"user","done":false}]`))
	}))
	defer fresh.Close()
	bystander := httptest.NewServer(http.NotFoundHandler())
	defer bystander.Close()
	r := newInstallRig(t, "linux")
	r.e.onboarding = func(ctx context.Context, base string) (ha.OnboardingState, error) {
		return ha.OnboardingStateWith(ctx, r.e.client, base)
	}
	r.found = []api.Instance{{Name: "web", BaseURL: landing.URL}, {Name: "fresh", BaseURL: fresh.URL}}
	v := must(r.e.InstallWatch(context.Background()))
	states := map[string]api.InstallState{}
	for _, f := range v.Found {
		states[f.Name] = f.State
	}
	if states["web"] != api.InstallPreparing || states["fresh"] != api.InstallOnboarding {
		t.Fatalf("states = %v", states)
	}
	// The rule is the documented list (catalog/promise.json) and nothing else:
	// the test keeps no list of its own. The two Home Assistants of this test are
	// the picked ones; the bystander server is not allowed by any rule.
	cat, err := catalog.Load()
	if err != nil {
		t.Fatal(err)
	}
	landingAddr, freshAddr := strings.TrimPrefix(landing.URL, "http://"), strings.TrimPrefix(fresh.URL, "http://")
	for _, a := range r.e.dials.list() {
		if !cat.Promise().AllowedDial(a, landingAddr) && !cat.Promise().AllowedDial(a, freshAddr) {
			t.Errorf("dialled %s: the documented list in catalog/promise.json does not allow it", a)
		}
	}
	if len(r.e.dials.list()) == 0 {
		t.Error("nothing was dialled")
	}
}

func TestInstallErrorKeysHaveTexts(t *testing.T) {
	c, err := catalog.Load()
	if err != nil {
		t.Fatal(err)
	}
	for _, l := range c.Languages() {
		lang := l.Code
		texts := c.Texts(lang)
		for _, k := range []string{keyImagerMissing, keyImagerRunning, keyImagerListFailed, keyImagerListEmpty, keyImagerDeclined, keyImagerStartFailed, "step.install.title"} {
			if texts[k] == "" {
				t.Errorf("%s: no text for %s", lang, k)
			}
			if strings.Contains(texts[k], "!") {
				t.Errorf("%s: %s has an exclamation mark", lang, k)
			}
		}
	}
}

func TestInstallWatchRoundsDoNotOverlapAndTheNewerResultWins(t *testing.T) {
	r := newInstallRig(t, "linux")
	var mu sync.Mutex
	active, maxActive, n := 0, 0, 0
	release := make(chan struct{})
	entered := make(chan int, 4)
	r.e.opts.Discover = func(ctx context.Context) ([]api.Instance, error) {
		mu.Lock()
		n++
		me := n
		active++
		if active > maxActive {
			maxActive = active
		}
		mu.Unlock()
		entered <- me
		if me == 1 {
			<-release // the slow first round
		}
		mu.Lock()
		active--
		mu.Unlock()
		if me == 1 {
			return []api.Instance{{Name: "old", BaseURL: "http://192.168.1.61"}}, nil
		}
		return []api.Instance{{Name: "new", BaseURL: "http://192.168.1.62"}}, nil
	}
	r.state["http://192.168.1.61"] = ha.OnboardingOpen
	r.state["http://192.168.1.62"] = ha.OnboardingDone
	var wg sync.WaitGroup
	wg.Add(2)
	go func() { defer wg.Done(); _, _ = r.e.InstallWatch(context.Background()) }()
	if <-entered != 1 {
		t.Fatal("round order")
	}
	go func() { defer wg.Done(); _, _ = r.e.InstallWatch(context.Background()) }()
	select {
	case <-entered:
		t.Fatal("a second search started while the first was still running")
	case <-time.After(150 * time.Millisecond):
	}
	close(release)
	wg.Wait()
	if maxActive != 1 {
		t.Fatalf("searches at once: %d", maxActive)
	}
	v := must(r.e.InstallView(context.Background()))
	if len(v.Found) != 1 || v.Found[0].Name != "new" {
		t.Fatalf("the older round overwrote the newer: %+v", v.Found)
	}
}

func TestInstallWatchCancelledRoundLeavesTheResultAlone(t *testing.T) {
	r := newInstallRig(t, "linux")
	r.found = []api.Instance{{Name: "a", BaseURL: "http://192.168.1.60"}}
	r.state["http://192.168.1.60"] = ha.OnboardingDone
	must(r.e.InstallWatch(context.Background()))
	// cancelled before it starts
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := r.e.InstallWatch(ctx); err == nil {
		t.Fatal("a cancelled round reported success")
	}
	// cancelled while the search runs, which then finds nothing
	ctx2, cancel2 := context.WithCancel(context.Background())
	r.e.opts.Discover = func(ctx context.Context) ([]api.Instance, error) {
		cancel2()
		return nil, nil
	}
	if _, err := r.e.InstallWatch(ctx2); err == nil {
		t.Fatal("a round cancelled midway reported success")
	}
	if v := must(r.e.InstallView(context.Background())); len(v.Found) != 1 {
		t.Fatalf("a cancelled round changed the result: %+v", v.Found)
	}
}

func TestInstallOpenRemovesOldTempListsOnly(t *testing.T) {
	r := newInstallRig(t, "linux")
	old := time.Now().Add(-2 * time.Hour)
	fresh := time.Now().Add(-5 * time.Minute)
	mk := func(name string, mt time.Time) string {
		p := filepath.Join(r.dir, name)
		if err := os.WriteFile(p, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(p, mt, mt); err != nil {
			t.Fatal(err)
		}
		return p
	}
	oldTmp := mk(".list-123.tmp", old)
	freshTmp := mk(".list-456.tmp", fresh)
	oldOther := mk("list-789.tmp", old)    // no leading dot
	oldOther2 := mk(".list-789.json", old) // other suffix
	oldOther3 := mk("state.json.tmp", old) // unrelated
	oldOther4 := mk(".other-1.tmp", old)   // other prefix
	must(r.e.InstallOpen(context.Background()))
	if _, err := os.Stat(oldTmp); !os.IsNotExist(err) {
		t.Error("an old temp list was left")
	}
	for _, p := range []string{freshTmp, oldOther, oldOther2, oldOther3, oldOther4} {
		if _, err := os.Stat(p); err != nil {
			t.Errorf("%s was removed: %v", filepath.Base(p), err)
		}
	}
}

// A Home Assistant that was set up long ago no longer serves /api/onboarding
// at all (after a restart the first-time pages are not registered), so the one
// question answers 404. It is still a working Home Assistant and must be
// listed as ready, not as "starting up for the first time".
func TestInstallWatchAnOldSetUpInstanceIsReady(t *testing.T) {
	const old, landing = "http://192.168.1.60", "http://192.168.1.61"
	r := newInstallRig(t, "linux")
	r.found = []api.Instance{{Name: "Old", BaseURL: old, Version: "2026.11.2"}, {Name: "Page", BaseURL: landing, Version: "2026.11.2"}}
	r.state[old] = ha.OnboardingNone
	r.state[landing] = ha.OnboardingNone
	r.e.probe = func(_ context.Context, base string) (ha.ProbeResult, error) {
		if base == old {
			return ha.ProbeResult{BaseURL: base, Onboarded: true}, nil
		}
		return ha.ProbeResult{}, ha.ErrNotHomeAssistant
	}
	v, err := r.e.InstallWatch(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]api.InstallState{}
	for _, f := range v.Found {
		got[f.URL] = f.State
	}
	if got[old] != api.InstallReady || got[landing] != api.InstallPreparing {
		t.Fatalf("%+v", got)
	}
}

func TestLeavingInstallNeverTurnsDoneIntoSkipped(t *testing.T) {
	r := newInstallRig(t, "linux")
	if err := r.e.store.Update(func(d *state.Data) { setStep(d, api.StepInstall, api.StatusDone) }); err != nil {
		t.Fatal(err)
	}
	st, err := r.e.Goto(api.StepFind) // nothing connected from the page in this run
	if err != nil {
		t.Fatal(err)
	}
	if st.Steps[api.StepInstall] != api.StatusDone {
		t.Fatalf("install is %q", st.Steps[api.StepInstall])
	}
}

// A visit to the install step that changes nothing leaves the step as it was: skipped stays
// skipped, done stays done, and the wizard's "I have all of this" is not a call to the engine at all.
func TestAVisitToInstallThatChangesNothingKeepsItsState(t *testing.T) {
	for _, was := range []api.StepStatus{api.StatusSkipped, api.StatusDone} {
		r := newInstallRig(t, "linux")
		if err := r.e.store.Update(func(d *state.Data) {
			setStep(d, api.StepWelcome, api.StatusDone)
			setStep(d, api.StepInstall, was)
		}); err != nil {
			t.Fatal(err)
		}
		if _, err := r.e.Goto(api.StepFind); err != nil {
			t.Fatal(err)
		}
		if _, err := r.e.Goto(api.StepInstall); err != nil {
			t.Fatal(err)
		}
		if _, err := r.e.InstallView(context.Background()); err != nil { // what the page reads when it opens
			t.Fatal(err)
		}
		st, err := r.e.Goto(api.StepFind)
		if err != nil {
			t.Fatal(err)
		}
		if st.Steps[api.StepInstall] != was {
			t.Fatalf("install was %q and is %q after an empty visit", was, st.Steps[api.StepInstall])
		}
	}
}

// ---- The install step as a side trip: reachable from any step, and the way
// back loses nothing.

func stepsOf(st api.State) map[api.StepID]api.StepStatus {
	m := map[api.StepID]api.StepStatus{}
	for k, v := range st.Steps {
		m[k] = v
	}
	return m
}

func TestInstallSideTripFromSigninAndBack(t *testing.T) {
	r := newRig(t)
	ctx := context.Background()
	must(r.e.Goto(api.StepFind))
	must(r.e.Connect(ctx, "192.168.1.20"))
	must(r.e.Goto(api.StepSignin))
	before := r.e.State()
	if before.Current != api.StepSignin || before.SignedIn {
		t.Fatalf("setup: %+v", before)
	}
	st, err := r.e.Goto(api.StepInstall)
	if err != nil {
		t.Fatal(err)
	}
	if st.Current != api.StepInstall {
		t.Fatalf("current = %s", st.Current)
	}
	if st.Steps[api.StepSignin] == api.StatusDone || st.Steps[api.StepSignin] == api.StatusSkipped {
		t.Fatalf("signin wrongly finished on the way out: %+v", st.Steps)
	}
	st, err = r.e.Goto(api.StepSignin)
	if err != nil {
		t.Fatal(err)
	}
	if st.Current != api.StepSignin {
		t.Fatalf("current = %s", st.Current)
	}
	for _, s := range []api.StepID{api.StepWelcome, api.StepFind} {
		if st.Steps[s] != api.StatusDone {
			t.Fatalf("%s = %s after the side trip", s, st.Steps[s])
		}
	}
	if st.Steps[api.StepSignin] != api.StatusActive {
		t.Fatalf("signin = %s", st.Steps[api.StepSignin])
	}
	if st.Steps[api.StepInstall] != api.StatusSkipped {
		t.Fatalf("install = %s, want skipped", st.Steps[api.StepInstall])
	}
	for _, s := range []api.StepID{api.StepCheck, api.StepBackup, api.StepAssistants, api.StepAccess, api.StepConnect, api.StepBackups, api.StepDone} {
		if f := st.Steps[s]; f == api.StatusDone || f == api.StatusSkipped {
			t.Fatalf("%s wrongly %s", s, f)
		}
	}
}

func TestInstallSideTripFromConnectAndBack(t *testing.T) {
	r := newRig(t)
	r.toConnect()
	before := stepsOf(r.e.State())
	st, err := r.e.Goto(api.StepInstall)
	if err != nil {
		t.Fatal(err)
	}
	if st.Current != api.StepInstall {
		t.Fatalf("current = %s", st.Current)
	}
	if !st.SignedIn {
		t.Fatal("the side trip signed the person out")
	}
	st, err = r.e.Goto(api.StepConnect)
	if err != nil {
		t.Fatal(err)
	}
	if st.Current != api.StepConnect || !st.SignedIn {
		t.Fatalf("state = %+v", st)
	}
	for _, s := range api.StepOrder {
		want := before[s]
		if s == api.StepInstall {
			want = api.StatusSkipped
		}
		if s == api.StepConnect {
			want = api.StatusActive
		}
		if st.Steps[s] != want && !(s == api.StepConnect && before[s] == api.StatusActive) {
			t.Fatalf("%s = %s, was %s", s, st.Steps[s], before[s])
		}
	}
	// A done install stays done through a second side trip.
	must(r.e.Goto(api.StepInstall))
	st = must(r.e.Goto(api.StepConnect))
	if st.Steps[api.StepInstall] != api.StatusSkipped {
		t.Fatalf("install = %s", st.Steps[api.StepInstall])
	}
}

func TestInstallSideTripFromWelcomeUnaffected(t *testing.T) {
	r := newRig(t)
	st := must(r.e.Goto(api.StepInstall))
	if st.Steps[api.StepWelcome] != api.StatusDone {
		t.Fatalf("%+v", st.Steps)
	}
	st = must(r.e.Goto(api.StepWelcome))
	if st.Current != api.StepWelcome {
		t.Fatalf("current = %s", st.Current)
	}
}
