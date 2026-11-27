package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/cookiejar"
	neturl "net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/plainhome/ai-connector/internal/window"
)

func TestChooseShell(t *testing.T) {
	cases := []struct {
		goos             string
		browser, noBrows bool
		want             string
	}{
		{"windows", false, false, shellWindow},
		{"darwin", false, false, shellWindow},
		{"linux", false, false, shellBrowser},
		{"windows", true, false, shellBrowser},
		{"darwin", true, false, shellBrowser},
		{"linux", true, false, shellBrowser},
		{"windows", false, true, shellNone},
		{"darwin", false, true, shellNone},
		{"linux", false, true, shellNone},
		{"windows", true, true, shellNone}, // --no-browser wins
	}
	for _, c := range cases {
		got, why := chooseShell(c.goos, c.browser, c.noBrows)
		if got != c.want || why == "" {
			t.Errorf("%+v: %q (%q)", c, got, why)
		}
	}
}

// ---- fakes

type fakeSrv struct {
	mu        sync.Mutex
	stop      chan struct{}
	stopOnce  sync.Once
	reason    string
	quits     int
	shells    []string
	idle      []bool
	frontSet  bool
	frontNil  bool
	renewed   int
	serveRets chan struct{} // closed when Serve returned
	busy      bool
}

func newFakeSrv() *fakeSrv {
	return &fakeSrv{stop: make(chan struct{}), serveRets: make(chan struct{})}
}

func (f *fakeSrv) Serve(ctx context.Context) error {
	defer close(f.serveRets)
	select {
	case <-f.stop:
	case <-ctx.Done():
	}
	return nil
}
func (f *fakeSrv) end() { f.stopOnce.Do(func() { close(f.stop) }) }
func (f *fakeSrv) Quit(reason string) {
	f.mu.Lock()
	f.quits++
	if f.reason == "" {
		f.reason = reason
	}
	f.mu.Unlock()
	f.end()
}
func (f *fakeSrv) SetShell(m string) { f.mu.Lock(); f.shells = append(f.shells, m); f.mu.Unlock() }
func (f *fakeSrv) SetIdleStop(on bool) {
	f.mu.Lock()
	f.idle = append(f.idle, on)
	f.mu.Unlock()
}
func (f *fakeSrv) SetFront(fn func()) {
	f.mu.Lock()
	if fn == nil {
		f.frontNil = true
	} else {
		f.frontSet = true
	}
	f.mu.Unlock()
}
func (f *fakeSrv) RenewStart() (string, error) {
	f.mu.Lock()
	f.renewed++
	f.mu.Unlock()
	return "http://127.0.0.1:1/start?code=new", nil
}
func (f *fakeSrv) Busy() bool { return f.busy }

type snapshot struct {
	reason             string
	quits, renewed     int
	shells             []string
	idle               []bool
	frontSet, frontNil bool
}

func (f *fakeSrv) snap() snapshot {
	f.mu.Lock()
	defer f.mu.Unlock()
	return snapshot{f.reason, f.quits, f.renewed, append([]string(nil), f.shells...), append([]bool(nil), f.idle...), f.frontSet, f.frontNil}
}

// fakeWin: Run makes its "window" after `delay`, blocks until the person
// closes it (person) or Close was called after the window exists.
type fakeWin struct {
	mu       sync.Mutex
	runCalls int
	closes   int
	exists   bool
	delay    time.Duration
	runErr   error // returned before any window
	errAfter error // returned after the window was shown
	person   chan struct{}
	closed   chan struct{}
	once     sync.Once
}

func newFakeWin() *fakeWin {
	return &fakeWin{person: make(chan struct{}), closed: make(chan struct{})}
}
func (w *fakeWin) api() windowAPI {
	return windowAPI{Run: w.Run, Close: w.Close, Front: func() {}}
}
func (w *fakeWin) Run(o window.Options) error {
	w.mu.Lock()
	w.runCalls++
	w.mu.Unlock()
	if w.runErr != nil {
		return w.runErr
	}
	time.Sleep(w.delay)
	w.mu.Lock()
	w.exists = true
	w.mu.Unlock()
	o.OnReady()
	select {
	case <-w.person:
		return w.errAfter
	case <-w.closed:
		return nil
	}
}

// Close does nothing before the window exists, like the real one.
func (w *fakeWin) Close() {
	w.mu.Lock()
	w.closes++
	ex := w.exists
	w.mu.Unlock()
	if ex {
		w.once.Do(func() { close(w.closed) })
	}
}

func runW(t *testing.T, srv *fakeSrv, w *fakeWin, fallback func(string)) (chan error, *[]string) {
	t.Helper()
	var mu sync.Mutex
	var lines []string
	logf := func(f string, a ...any) {
		mu.Lock()
		lines = append(lines, sprintf(f, a...))
		mu.Unlock()
	}
	done := make(chan error, 1)
	go func() { done <- runWindowed(context.Background(), srv, w.api(), window.Options{}, logf, fallback) }()
	return done, &lines
}

func within(t *testing.T, done chan error, what string) error {
	t.Helper()
	select {
	case err := <-done:
		return err
	case <-time.After(5 * time.Second):
		t.Fatalf("hung: %s", what)
	}
	return nil
}

func TestWindowClosedByThePersonQuitsTheServer(t *testing.T) {
	srv, w := newFakeSrv(), newFakeWin()
	done, _ := runW(t, srv, w, func(string) { t.Error("fallback used") })
	time.Sleep(30 * time.Millisecond)
	close(w.person)
	if err := within(t, done, "person closes"); err != nil {
		t.Fatal(err)
	}
	if srv.snap().reason != "window" || srv.snap().quits != 1 {
		t.Fatalf("reason %q quits %d", srv.snap().reason, srv.snap().quits)
	}
	if srv.snap().shells[0] != "window" || srv.snap().idle[0] != false || !srv.snap().frontSet || !srv.snap().frontNil {
		t.Fatalf("setup: shells %v idle %v front %v/%v", srv.snap().shells, srv.snap().idle, srv.snap().frontSet, srv.snap().frontNil)
	}
	select {
	case <-srv.serveRets:
	default:
		t.Fatal("returned before Serve ended")
	}
}

func TestServeEndingFirstClosesTheWindow(t *testing.T) {
	srv, w := newFakeSrv(), newFakeWin()
	done, _ := runW(t, srv, w, func(string) { t.Error("fallback used") })
	time.Sleep(30 * time.Millisecond)
	srv.end() // Finish, a signal, another version
	if err := within(t, done, "serve ends first"); err != nil {
		t.Fatal(err)
	}
	if srv.snap().quits != 0 {
		t.Fatal("window.Quit ran although the server had stopped on its own")
	}
	if w.closes < 1 {
		t.Fatal("window was not closed")
	}
}

// Close does nothing until the window exists: a Serve that ends while the
// window is still being made must not leave the window open.
func TestServeEndingBeforeTheWindowExists(t *testing.T) {
	srv, w := newFakeSrv(), newFakeWin()
	w.delay = 200 * time.Millisecond
	done, _ := runW(t, srv, w, func(string) {})
	time.Sleep(20 * time.Millisecond)
	srv.end()
	if err := within(t, done, "serve ends before the window exists"); err != nil {
		t.Fatal(err)
	}
	if w.closes < 2 {
		t.Fatalf("Close tried %d times; the retry is what closes a late window", w.closes)
	}
}

func TestNoWindowFallsBackToTheBrowser(t *testing.T) {
	srv, w := newFakeSrv(), newFakeWin()
	w.runErr = errors.Join(window.ErrUnsupported)
	gotc := make(chan string, 1)
	done, lines := runW(t, srv, w, func(u string) { gotc <- u })
	time.Sleep(50 * time.Millisecond)
	got := <-gotc
	select {
	case <-done:
		t.Fatal("returned while the server should keep serving")
	default:
	}
	if got != "http://127.0.0.1:1/start?code=new" || srv.snap().renewed != 1 {
		t.Fatalf("fallback got %q renewed %d", got, srv.snap().renewed)
	}
	if srv.snap().quits != 0 {
		t.Fatal("the fallback quit the server")
	}
	sn := srv.snap()
	if sn.shells[len(sn.shells)-1] != "browser" || !sn.idle[len(sn.idle)-1] || !sn.frontNil {
		t.Fatalf("after the fallback: shells %v idle %v", sn.shells, sn.idle)
	}
	srv.end()
	if err := within(t, done, "fallback then end"); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(strings.Join(*lines, "\n"), "no window (") || !strings.Contains(strings.Join(*lines, "\n"), "; using the browser") {
		t.Fatalf("log: %v", *lines)
	}
}

func TestWindowFailingAfterItWasShownIsNotAFallback(t *testing.T) {
	srv, w := newFakeSrv(), newFakeWin()
	w.errAfter = errors.New("boom")
	done, _ := runW(t, srv, w, func(string) { t.Error("fallback after the window was shown") })
	time.Sleep(30 * time.Millisecond)
	close(w.person)
	if err := within(t, done, "error after shown"); err != nil {
		t.Fatal(err)
	}
	if srv.snap().reason != "window" {
		t.Fatalf("reason %q", srv.snap().reason)
	}
}

func TestSecondQuitAtTheSameTimeDoesNotHang(t *testing.T) {
	srv, w := newFakeSrv(), newFakeWin()
	done, _ := runW(t, srv, w, func(string) {})
	time.Sleep(30 * time.Millisecond)
	close(w.person) // person closes ...
	srv.end()       // ... and Finish runs at the same moment
	if err := within(t, done, "simultaneous"); err != nil {
		t.Fatal(err)
	}
}

// ---- close question

func TestCanClose(t *testing.T) {
	texts := func() map[string]string {
		return map[string]string{"server.window.close.title": "T", "server.window.close.text": "X", "server.window.close.yes": "Y", "server.window.close.no": "N"}
	}
	var asked []string
	ask := func(answer, ok bool) func(a, b, c, d string) (bool, bool, error) {
		return func(title, text, yes, no string) (bool, bool, error) {
			asked = append(asked, title+text+yes+no)
			return answer, ok, errors.New("dialog failed")
		}
	}
	logf := func(string, ...any) {}
	// not busy: closes at once, no question
	if !makeCanClose(func() bool { return false }, ask(false, true), texts, logf)() || len(asked) != 0 {
		t.Fatal("asked although nothing runs")
	}
	// busy: the answer decides, and the question carries the catalogue texts
	busy := func() bool { return true }
	if makeCanClose(busy, ask(false, true), texts, logf)() {
		t.Fatal("closed on no")
	}
	if !makeCanClose(busy, ask(true, true), texts, logf)() {
		t.Fatal("did not close on yes")
	}
	if asked[0] != "TXYN" {
		t.Fatalf("question %q", asked[0])
	}
	// the dialog itself failed: close
	if !makeCanClose(busy, ask(false, false), texts, logf)() {
		t.Fatal("a failed dialog must close")
	}
}

func TestConfirmCloseFailureLogsAndCloses(t *testing.T) {
	var logged string
	ok := confirmClose(func(a, b, c, d string) (bool, bool, error) { return false, false, errors.New("nope") },
		func(f string, a ...any) { logged = f }, "t", "x", "y", "n")
	if !ok || logged == "" {
		t.Fatalf("ok=%v logged=%q", ok, logged)
	}
}

// ---- small pieces

func TestExternalOpenerOnlyHttp(t *testing.T) {
	var opened []string
	f := externalOpener(func(u string) error { opened = append(opened, u); return nil }, func(string, ...any) {})
	for _, u := range []string{"javascript:alert(1)", "file:///etc/passwd", "ftp://x/", "http://", "::bad", ""} {
		f(u)
	}
	f("https://www.home-assistant.io/x")
	f("http://192.168.1.2:8123/")
	if len(opened) != 2 {
		t.Fatalf("opened %v", opened)
	}
}

func TestAnnounceWindow(t *testing.T) {
	texts := map[string]string{
		"server.console.running": "R", "server.console.opening": "browser", "server.console.opening.window": "own window",
		"server.console.keep_open": "K", "server.console.close": "C",
	}
	var b bytes.Buffer
	announceWindow(&b, false, "http://127.0.0.1:5/", "http://127.0.0.1:5/start?code=c", texts)
	if b.String() != "{\"url\":\"http://127.0.0.1:5/\",\"open\":\"http://127.0.0.1:5/start?code=c\"}\n" {
		t.Fatalf("pipe: %q", b.String())
	}
	b.Reset()
	announceWindow(&b, true, "http://127.0.0.1:5/", "http://127.0.0.1:5/start?code=c", texts)
	if strings.Contains(b.String(), "code=") || !strings.Contains(b.String(), "own window") || strings.Contains(b.String(), "browser") {
		t.Fatalf("terminal: %q", b.String())
	}
}

// ---- serve end to end with a fake window (the system is pretended to be Windows)

func fakeSystem(t *testing.T, w windowAPI) (state, home string, opened *[]string) {
	t.Helper()
	oldGOOS, oldWin, oldOpen := shellGOOS, theWindow, browserOpen
	t.Cleanup(func() { shellGOOS, theWindow, browserOpen = oldGOOS, oldWin, oldOpen })
	shellGOOS, theWindow = "windows", w
	var urls []string
	browserOpen = func(u string) error { urls = append(urls, u); return nil }
	tmp := t.TempDir()
	home = filepath.Join(tmp, "home")
	if err := os.Mkdir(home, 0o700); err != nil {
		t.Fatal(err)
	}
	return filepath.Join(tmp, "st"), home, &urls
}

func readLog(t *testing.T, state string) string {
	b, err := os.ReadFile(filepath.Join(state, logName))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestServeShowsTheWindowAndEndsWhenItIsClosed(t *testing.T) {
	var got window.Options
	w := windowAPI{
		Run:   func(o window.Options) error { got = o; o.OnReady(); return nil }, // the person closes it at once
		Close: func() {}, Front: func() {},
	}
	state, home, opened := fakeSystem(t, w)
	if err := serve([]string{"--no-discovery", "--state-dir", state, "--home", home}, testRep()); err != nil {
		t.Fatal(err)
	}
	if len(*opened) != 0 {
		t.Fatalf("the browser was opened: %v", *opened)
	}
	if got.Title != "PlainHome AI Connector" || !strings.HasPrefix(got.URL, "http://127.0.0.1:") || !strings.Contains(got.URL, "/start?code=") ||
		got.DataDir != filepath.Join(state, "webview") || got.CanClose == nil || got.OpenExternal == nil {
		t.Fatalf("options %+v", got)
	}
	lg := readLog(t, state)
	for _, want := range []string{"shell: window (default on windows)", "window: starting", "window: on screen", "window closed by the person", `stopped (reason: "window"`} {
		if !strings.Contains(lg, want) {
			t.Errorf("log lacks %q:\n%s", want, lg)
		}
	}
	if strings.Contains(lg, "code=") {
		t.Fatalf("a start code in the log:\n%s", lg)
	}
	// the folder lock was released
	l, err := acquireInstance(state)
	if err != nil {
		t.Fatalf("lock still held: %v", err)
	}
	l.Release()
}

func TestServeFallsBackToTheBrowserWhenThereIsNoWindow(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("ends the run with SIGTERM")
	}
	w := windowAPI{
		Run:   func(window.Options) error { return errors.New("window: this machine has no web view") },
		Close: func() {}, Front: func() {},
	}
	state, home, opened := fakeSystem(t, w)
	browserOpen = func(u string) error {
		*opened = append(*opened, u)
		go selfTerm() // serve's own handler ends the run
		return nil
	}
	if err := serve([]string{"--no-discovery", "--state-dir", state, "--home", home}, testRep()); err != nil {
		t.Fatal(err)
	}
	if len(*opened) != 1 || !strings.Contains((*opened)[0], "/start?code=") {
		t.Fatalf("opened %v", *opened)
	}
	lg := readLog(t, state)
	for _, want := range []string{"no window (window: this machine has no web view); using the browser", `stopped (reason: "signal"`} {
		if !strings.Contains(lg, want) {
			t.Errorf("log lacks %q:\n%s", want, lg)
		}
	}
	if strings.Contains(lg, "code=") {
		t.Fatalf("a start code in the log:\n%s", lg)
	}
}

func TestServeBrowserFlagKeepsTheOldWay(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("ends the run with SIGTERM")
	}
	called := false
	w := windowAPI{Run: func(window.Options) error { called = true; return nil }, Close: func() {}, Front: func() {}}
	state, home, opened := fakeSystem(t, w)
	browserOpen = func(u string) error {
		*opened = append(*opened, u)
		go selfTerm()
		return nil
	}
	if err := serve([]string{"--browser", "--no-discovery", "--state-dir", state, "--home", home}, testRep()); err != nil {
		t.Fatal(err)
	}
	if called || len(*opened) != 1 {
		t.Fatalf("window called %v, browser opened %v", called, *opened)
	}
	if !strings.Contains(readLog(t, state), "shell: browser (--browser)") {
		t.Fatal("log lacks the shell line")
	}
}

func sprintf(f string, a ...any) string { return fmt.Sprintf(f, a...) }
func init()                             { windowPoll = 5 * time.Millisecond }

// selfTerm sends this process SIGTERM, which serve's own handler turns into the
// orderly quit (not used on Windows; those tests skip).
func selfTerm() {
	if p, err := os.FindProcess(os.Getpid()); err == nil {
		_ = p.Signal(syscall.SIGTERM)
	}
}

func TestOriginOfAndNavigationPolicy(t *testing.T) {
	ha := "http://homeassistant.local:8123"
	allow := makeAllowNavigate("http://127.0.0.1:4321/start?code=x", func() string { return ha })
	for u, want := range map[string]bool{
		"http://127.0.0.1:4321/":                         true, // the wizard
		"http://127.0.0.1:4321/auth/callback?code=1":     true, // the sign-in comes back
		"http://HomeAssistant.local:8123/auth/authorize": true, // the person's Home Assistant (host case ignored)
		"http://homeassistant.local:8123/":               true,
		"http://127.0.0.1:9999/":                         false, // another local program
		"http://homeassistant.local:8124/":               false,
		"https://homeassistant.local:8123/":              false, // another scheme is another origin
		"https://www.home-assistant.io/":                 false,
		"javascript:alert(1)":                            false,
		"file:///etc/passwd":                             false,
		"":                                               false,
	} {
		if got := allow(u); got != want {
			t.Errorf("%q: %v want %v", u, got, want)
		}
	}
	// the Home Assistant address is read at the time of the question
	cur := ""
	late := makeAllowNavigate("http://127.0.0.1:1/", func() string { return cur })
	if late("http://192.168.1.5:8123/") {
		t.Fatal("allowed before a Home Assistant was picked")
	}
	cur = "http://192.168.1.5:8123"
	if !late("http://192.168.1.5:8123/auth/authorize") {
		t.Fatal("not allowed after it was picked")
	}
	if originOf("http://x") != "http://x:80" || originOf("https://X") != "https://x:443" {
		t.Fatal("default ports")
	}
}

func TestStuckQuit(t *testing.T) {
	var mu sync.Mutex
	var order, logs []string
	add := func(x string) { mu.Lock(); order = append(order, x); mu.Unlock() }
	logf := func(f string, a ...any) { mu.Lock(); logs = append(logs, fmt.Sprintf(f, a...)); mu.Unlock() }
	reset := func() { mu.Lock(); order, logs = nil, nil; mu.Unlock() }
	got := func() (string, string) {
		mu.Lock()
		defer mu.Unlock()
		return strings.Join(order, ","), strings.Join(logs, "\n")
	}
	never := func() bool { return false }
	exits := func(c int) { add("exit") }

	// the quit finishes at once: release, exit, and no waiting
	t0 := time.Now()
	stuckQuit(func() { add("quit") }, func() { add("release") }, exits, 10*time.Second, 10*time.Second, never, logf)
	if o, _ := got(); o != "quit,release,exit" || time.Since(t0) > 2*time.Second {
		t.Fatalf("order %q after %v", o, time.Since(t0))
	}

	// the quit is slow, but ends inside the grace: the exit waits for it
	reset()
	stuckQuit(func() { time.Sleep(150 * time.Millisecond); add("quit-done") }, func() { add("release") }, exits,
		50*time.Millisecond, 2*time.Second, never, logf)
	o, l := got()
	if o != "quit-done,release,exit" || !strings.Contains(l, "waiting up to") || strings.Contains(l, "did not finish") || strings.Contains(l, "revok") {
		t.Fatalf("order %q log %q", o, l)
	}

	// the quit never ends: after limit and grace it leaves, and says so truthfully
	reset()
	stuckQuit(func() { time.Sleep(5 * time.Second) }, func() { add("release") }, exits,
		30*time.Millisecond, 60*time.Millisecond, never, logf)
	o, l = got()
	if o != "release,exit" || !strings.Contains(l, "did not finish; leaving without it") || strings.Contains(l, "revoking") {
		t.Fatalf("order %q log %q", o, l)
	}
}

// Once Run has returned the normal path finishes: stuckQuit must not exit, at
// the first check or while it waits.
func TestStuckQuitDoesNotExitAfterRunReturned(t *testing.T) {
	var exited, released atomic.Bool
	logf := func(string, ...any) {}
	rel, ex := func() { released.Store(true) }, func(int) { exited.Store(true) }

	var quits atomic.Int32
	stuckQuit(func() { quits.Add(1) }, rel, ex, time.Second, time.Second, func() bool { return true }, logf)
	if exited.Load() || released.Load() || quits.Load() != 0 {
		t.Fatalf("acted although Run had returned: exit %v release %v quits %d", exited.Load(), released.Load(), quits.Load())
	}

	// Run returns while the quit is under way
	var returned atomic.Bool
	stuckQuit(func() { time.Sleep(100 * time.Millisecond); returned.Store(true) }, rel, ex, time.Second, time.Second, returned.Load, logf)
	if exited.Load() || released.Load() {
		t.Fatal("exited although Run returned while the quit ran")
	}
}

// A second start with a window up reaches the window's Front through the real
// server, and is logged. The fake window plays the second start itself.
func TestServeSecondStartBringsTheWindowToTheFront(t *testing.T) {
	var fronted atomic.Int32
	var reopenErr error
	var reopenURL string
	var state string
	w := windowAPI{Close: func() {}, Front: func() { fronted.Add(1) }}
	w.Run = func(o window.Options) error {
		o.OnReady()
		in, err := readInstance(state)
		if err != nil {
			reopenErr = err
			return nil
		}
		reopenURL, reopenErr = requestReopen(in, 5*time.Second)
		return nil
	}
	st, home, opened := fakeSystem(t, w)
	state = st
	if err := serve([]string{"--no-discovery", "--state-dir", state, "--home", home}, testRep()); err != nil {
		t.Fatal(err)
	}
	if reopenErr != nil || reopenURL != "" {
		t.Fatalf("second start: url %q err %v (204 means nothing to open)", reopenURL, reopenErr)
	}
	if fronted.Load() != 1 || len(*opened) != 0 {
		t.Fatalf("fronted %d, browser opened %v", fronted.Load(), *opened)
	}
	if !strings.Contains(readLog(t, state), "brought to the front (second start)") {
		t.Fatal("log lacks the front line")
	}
}

// Finish in the wizard (POST /api/quit) in window mode closes the window and
// ends serve with the stop reason "finish".
func TestServeFinishClosesTheWindow(t *testing.T) {
	var closes atomic.Int32
	closed := make(chan struct{})
	var once sync.Once
	var finishErr error
	w := windowAPI{Front: func() {}}
	w.Close = func() { closes.Add(1); once.Do(func() { close(closed) }) }
	w.Run = func(o window.Options) error {
		o.OnReady()
		finishErr = finishThroughTheWizard(o.URL)
		select { // a window stays up until the program closes it
		case <-closed:
		case <-time.After(10 * time.Second):
			finishErr = errors.New("the window was never closed")
		}
		return nil
	}
	state, home, _ := fakeSystem(t, w)
	if err := serve([]string{"--no-discovery", "--state-dir", state, "--home", home}, testRep()); err != nil {
		t.Fatal(err)
	}
	if finishErr != nil {
		t.Fatal(finishErr)
	}
	if closes.Load() < 1 {
		t.Fatal("the window was not closed")
	}
	lg := readLog(t, state)
	for _, want := range []string{`stopped (reason: "finish"`, "window closed because the program stopped"} {
		if !strings.Contains(lg, want) {
			t.Errorf("log lacks %q:\n%s", want, lg)
		}
	}
}

// finishThroughTheWizard does what the wizard does: opens the start address (the
// session cookie), then POSTs /api/quit from its own origin.
func finishThroughTheWizard(startURL string) error {
	jar, _ := cookiejar.New(nil)
	c := &http.Client{Jar: jar, Timeout: 10 * time.Second}
	r, err := c.Get(startURL)
	if err != nil {
		return err
	}
	r.Body.Close()
	u, _ := neturl.Parse(startURL)
	req, _ := http.NewRequest("POST", "http://"+u.Host+"/api/quit", nil)
	req.Header.Set("Origin", "http://"+u.Host)
	req.Header.Set("Sec-Fetch-Site", "same-origin")
	r, err = c.Do(req)
	if err != nil {
		return err
	}
	r.Body.Close()
	if r.StatusCode != 200 {
		return fmt.Errorf("/api/quit answered %d", r.StatusCode)
	}
	return nil
}

// After a fallback the person (or script) has seen exactly one start line.
func TestFallbackPrintsOneStartLine(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("ends the run with SIGTERM")
	}
	w := windowAPI{
		Run:   func(window.Options) error { return errors.New("no web view") },
		Close: func() {}, Front: func() {},
	}
	state, home, opened := fakeSystem(t, w)
	browserOpen = func(u string) error {
		*opened = append(*opened, u)
		go selfTerm()
		return nil
	}
	f, err := os.CreateTemp(t.TempDir(), "stdout")
	if err != nil {
		t.Fatal(err)
	}
	old := os.Stdout
	os.Stdout = f
	err = serve([]string{"--no-discovery", "--state-dir", state, "--home", home}, testRep())
	os.Stdout = old
	if err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(f.Name())
	if n := strings.Count(string(b), "{\"url\""); n != 1 {
		t.Fatalf("%d start lines:\n%s", n, b)
	}
	if len(*opened) != 1 {
		t.Fatalf("browser opened %v", *opened)
	}
}

// ---- the window-attempt marker: a silent death heals itself

func TestBeginWindowAttemptMarker(t *testing.T) {
	dir := t.TempDir()
	var lines []string
	logf := func(f string, a ...any) { lines = append(lines, sprintf(f, a...)) }
	marker := filepath.Join(dir, windowMarker)
	if !beginWindowAttempt(dir, logf) {
		t.Fatal("a first start must try the window")
	}
	if _, err := os.Stat(marker); err != nil {
		t.Fatalf("no marker written: %v", err)
	}
	// the process "died": the next start finds the marker, goes to the browser, clears it
	if beginWindowAttempt(dir, logf) {
		t.Fatal("a start that finds the marker must not try the window")
	}
	if _, err := os.Stat(marker); !os.IsNotExist(err) {
		t.Fatalf("the marker was not removed: %v", err)
	}
	if len(lines) != 1 || lines[0] != "the last start did not get its window on screen; using the browser" {
		t.Fatalf("log: %q", lines)
	}
	// and the start after that tries again
	if !beginWindowAttempt(dir, logf) {
		t.Fatal("the start after the browser start must try the window again")
	}
}

func TestMarkerLivesWhileTheWindowStartsAndGoesWhenItIsOnScreen(t *testing.T) {
	var before, afterReady bool
	var marker string
	w := windowAPI{
		Run: func(o window.Options) error {
			_, err := os.Stat(marker)
			before = err == nil
			o.OnReady()
			_, err = os.Stat(marker)
			afterReady = err == nil
			return nil
		},
		Close: func() {}, Front: func() {},
	}
	state, home, _ := fakeSystem(t, w)
	marker = filepath.Join(state, windowMarker)
	if err := serve([]string{"--no-discovery", "--state-dir", state, "--home", home}, testRep()); err != nil {
		t.Fatal(err)
	}
	if !before || afterReady {
		t.Fatalf("marker before the window %v, after it was on screen %v", before, afterReady)
	}
	if lg := readLog(t, state); !strings.Contains(lg, "window: starting") {
		t.Fatalf("log lacks the start line:\n%s", lg)
	}
}

func TestMarkerGoesWhenTheWindowFailsCleanly(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("ends the run with SIGTERM")
	}
	w := windowAPI{
		Run:   func(window.Options) error { return errors.New("no web view") },
		Close: func() {}, Front: func() {},
	}
	state, home, opened := fakeSystem(t, w)
	browserOpen = func(u string) error { *opened = append(*opened, u); go selfTerm(); return nil }
	if err := serve([]string{"--no-discovery", "--state-dir", state, "--home", home}, testRep()); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(state, windowMarker)); !os.IsNotExist(err) {
		t.Fatalf("a clean failure left the marker: %v", err)
	}
}

func TestStartWithMarkerUsesTheBrowserAndClearsIt(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("ends the run with SIGTERM")
	}
	runs := 0
	w := windowAPI{
		Run:   func(window.Options) error { runs++; return nil },
		Close: func() {}, Front: func() {},
	}
	state, home, opened := fakeSystem(t, w)
	if err := os.MkdirAll(state, 0o700); err != nil {
		t.Fatal(err)
	}
	marker := filepath.Join(state, windowMarker)
	if err := os.WriteFile(marker, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	browserOpen = func(u string) error { *opened = append(*opened, u); go selfTerm(); return nil }
	if err := serve([]string{"--no-discovery", "--state-dir", state, "--home", home}, testRep()); err != nil {
		t.Fatal(err)
	}
	if runs != 0 {
		t.Fatal("the window was tried although the marker was there")
	}
	if len(*opened) != 1 || !strings.Contains((*opened)[0], "/start?code=") {
		t.Fatalf("browser opened %v", *opened)
	}
	if _, err := os.Stat(marker); !os.IsNotExist(err) {
		t.Fatalf("the marker is still there: %v", err)
	}
	lg := readLog(t, state)
	if !strings.Contains(lg, "the last start did not get its window on screen; using the browser") || strings.Contains(lg, "code=") {
		t.Fatalf("log:\n%s", lg)
	}
}

// The browser after a failed window never gets the address the window may have used.
func TestFallbackAddressIsNotTheWindowsAddress(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("ends the run with SIGTERM")
	}
	var windowURL string
	w := windowAPI{
		Run:   func(o window.Options) error { windowURL = o.URL; return errors.New("no web view") },
		Close: func() {}, Front: func() {},
	}
	state, home, opened := fakeSystem(t, w)
	browserOpen = func(u string) error { *opened = append(*opened, u); go selfTerm(); return nil }
	if err := serve([]string{"--no-discovery", "--state-dir", state, "--home", home}, testRep()); err != nil {
		t.Fatal(err)
	}
	if windowURL == "" || len(*opened) != 1 || (*opened)[0] == windowURL {
		t.Fatalf("window got %q, browser got %v", windowURL, *opened)
	}
}

// Run is skipped when the server has already ended: the wrapped Run never runs, so only
// the deferred clearWindowMarker in serve can remove the marker.
func TestMarkerClearedWhenRunIsSkipped(t *testing.T) {
	w := windowAPI{Run: func(window.Options) error { t.Error("Run was called"); return nil }, Close: func() {}, Front: func() {}}
	state, home, _ := fakeSystem(t, w)
	old := runWindowedFn
	t.Cleanup(func() { runWindowedFn = old })
	var during bool
	runWindowedFn = func(ctx context.Context, srv windowServer, win windowAPI, o window.Options, logf func(string, ...any), fb func(string)) error {
		_, err := os.Stat(filepath.Join(state, windowMarker))
		during = err == nil
		return nil // as if the server had ended first and Run was skipped
	}
	if err := serve([]string{"--no-discovery", "--state-dir", state, "--home", home}, testRep()); err != nil {
		t.Fatal(err)
	}
	if !during {
		t.Fatal("the marker was not there while the window was being tried")
	}
	if _, err := os.Stat(filepath.Join(state, windowMarker)); !os.IsNotExist(err) {
		t.Fatalf("marker leaked: %v", err)
	}
}

// An orderly quit through serve (the person closes the window before it is on screen)
// leaves no marker, and the next start tries the window.
func TestOrderlyEndLeavesNoMarker(t *testing.T) {
	w := windowAPI{Run: func(window.Options) error { return nil }, Close: func() {}, Front: func() {}}
	state, home, _ := fakeSystem(t, w)
	if err := serve([]string{"--no-discovery", "--state-dir", state, "--home", home}, testRep()); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(state, windowMarker)); !os.IsNotExist(err) {
		t.Fatalf("marker left: %v", err)
	}
	if !beginWindowAttempt(state, func(string, ...any) {}) {
		t.Fatal("next start must try the window")
	}
}

func TestExternalOpenerLogsSchemeAndHostOnly(t *testing.T) {
	var lines []string
	logf := func(f string, a ...any) { lines = append(lines, sprintf(f, a...)) }
	f := externalOpener(func(string) error { return nil }, logf)
	f("https://www.example.org/private/path?token=SECRET#frag")
	if len(lines) != 1 || lines[0] != "a link was opened in the browser (https://www.example.org)" {
		t.Fatalf("log: %q", lines)
	}
	if strings.Contains(strings.Join(lines, ""), "SECRET") || strings.Contains(strings.Join(lines, ""), "wizard") {
		t.Fatalf("log: %q", lines)
	}
}

func TestWebViewArgsHook(t *testing.T) {
	look := func(m map[string]string) func(string) (string, bool) {
		return func(k string) (string, bool) { v, ok := m[k]; return v, ok }
	}
	if webViewArgsHook(look(nil), "dev") != nil {
		t.Fatal("unset must mean the built-in set")
	}
	if p := webViewArgsHook(look(map[string]string{"PLAINHOME_AI_CONNECTOR_TEST_WEBVIEW_ARGS": ""}), "0.4.0-dev+abc"); p == nil || *p != "" {
		t.Fatalf("an empty value means no arguments: %v", p)
	}
	if p := webViewArgsHook(look(map[string]string{"PLAINHOME_AI_CONNECTOR_TEST_WEBVIEW_ARGS": "--x"}), "dev"); p == nil || *p != "--x" {
		t.Fatalf("%v", p)
	}
}

func TestServePassesTheWebViewArgsHook(t *testing.T) {
	t.Setenv("PLAINHOME_AI_CONNECTOR_TEST_WEBVIEW_ARGS", "--only-this")
	var got window.Options
	w := windowAPI{Run: func(o window.Options) error { got = o; o.OnReady(); return nil }, Close: func() {}, Front: func() {}}
	state, home, _ := fakeSystem(t, w)
	if err := serve([]string{"--no-discovery", "--state-dir", state, "--home", home}, testRep()); err != nil {
		t.Fatal(err)
	}
	if got.WebViewArgs == nil || *got.WebViewArgs != "--only-this" {
		t.Fatalf("WebViewArgs %v", got.WebViewArgs)
	}
}

// ---- macOS from Finder: the browser is never served by the process Finder started

func macFinderSystem(t *testing.T, w windowAPI) (state, home string, opened *[]string, started *[][]string) {
	t.Helper()
	state, home, opened = fakeSystem(t, w)
	oldGOOS, oldNC, oldStart, oldEnv := shellGOOS, testNoConsole, startDetachedFn, getenvDetach
	t.Cleanup(func() { shellGOOS, testNoConsole, startDetachedFn, getenvDetach = oldGOOS, oldNC, oldStart, oldEnv })
	shellGOOS, testNoConsole = "darwin", true
	getenvDetach = func(string) string { return "" }
	var calls [][]string
	startDetachedFn = func(exe string, args, env []string) error { calls = append(calls, args); return nil }
	return state, home, opened, &calls
}

func TestMacMarkerFoundHandsOverAsBrowser(t *testing.T) {
	runs := 0
	w := windowAPI{Run: func(window.Options) error { runs++; return nil }, Close: func() {}, Front: func() {}}
	state, home, opened, started := macFinderSystem(t, w)
	if err := os.MkdirAll(state, 0o700); err != nil {
		t.Fatal(err)
	}
	marker := filepath.Join(state, windowMarker)
	if err := os.WriteFile(marker, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := serve([]string{"--no-discovery", "--state-dir", state, "--home", home}, testRep()); err != nil {
		t.Fatal(err)
	}
	if runs != 0 || len(*opened) != 0 {
		t.Fatalf("window runs %d, browser opened %v: this process must neither show nor serve", runs, *opened)
	}
	if len(*started) != 1 || (*started)[0][len((*started)[0])-1] != "--browser" {
		t.Fatalf("the copy was started %v", *started)
	}
	if _, err := os.Stat(marker); !os.IsNotExist(err) {
		t.Fatalf("the marker was not consumed: %v", err)
	}
	if lg := readLog(t, state); !strings.Contains(lg, "the last start did not get its window on screen; using the browser") {
		t.Fatalf("log:\n%s", lg)
	}
}

func TestMacWindowErrorHandsOverToACopyAfterTheLockIsFree(t *testing.T) {
	var lockFreeAtStart bool
	var state string
	w := windowAPI{Run: func(window.Options) error { return errors.New("no web view") }, Close: func() {}, Front: func() {}}
	state, home, opened, started := macFinderSystem(t, w)
	startDetachedFn = func(exe string, args, env []string) error {
		*started = append(*started, args)
		if l, err := acquireInstance(state); err == nil {
			lockFreeAtStart = true
			l.Release()
		}
		if _, err := os.Stat(filepath.Join(state, windowMarker)); err == nil {
			t.Error("the marker was still there when the copy started")
		}
		return nil
	}
	if err := serve([]string{"--no-discovery", "--state-dir", state, "--home", home}, testRep()); err != nil {
		t.Fatal(err)
	}
	if len(*opened) != 0 {
		t.Fatalf("the browser was opened from this process: %v", *opened)
	}
	if len(*started) != 1 || (*started)[0][len((*started)[0])-1] != "--browser" || !lockFreeAtStart {
		t.Fatalf("started %v, lock free at start %v", *started, lockFreeAtStart)
	}
	if lg := readLog(t, state); strings.Contains(lg, "code=") {
		t.Fatalf("a start code in the log:\n%s", lg)
	}
}

func TestMacWithForegroundKeepsTheBrowserInPlace(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("ends the run with SIGTERM")
	}
	w := windowAPI{Run: func(window.Options) error { return errors.New("no web view") }, Close: func() {}, Front: func() {}}
	state, home, opened, started := macFinderSystem(t, w)
	browserOpen = func(u string) error { *opened = append(*opened, u); go selfTerm(); return nil }
	if err := serve([]string{"--foreground", "--no-discovery", "--state-dir", state, "--home", home}, testRep()); err != nil {
		t.Fatal(err)
	}
	if len(*started) != 0 || len(*opened) != 1 {
		t.Fatalf("started %v opened %v: --foreground means in place", *started, *opened)
	}
}

func TestTestHooksOnlyInDevBuilds(t *testing.T) {
	look := func(string) (string, bool) { return "--x", true }
	for _, v := range []string{"0.4.0", "1.0.0-rc1", "0.4.0+abc1234"} {
		if webViewArgsHook(look, v) != nil {
			t.Errorf("release build %q honours the hook", v)
		}
		if devBuild(v) {
			t.Errorf("%q is not a dev build", v)
		}
	}
	for _, v := range []string{"dev", "0.4.0-dev+b2"} {
		if !devBuild(v) || webViewArgsHook(look, v) == nil {
			t.Errorf("dev build %q ignores the hook", v)
		}
	}
	if webViewArgsHook(func(string) (string, bool) { return "--remote-debugging-port=9222", true }, "dev") != nil {
		t.Error("a remote debugging port was accepted")
	}
}

func TestSSHHookOnlyInDevBuilds(t *testing.T) {
	t.Setenv("PLAINHOME_AI_CONNECTOR_TEST_SSH_ADDR", "127.0.0.1:2222")
	old := version
	defer func() { version = old }()
	version = "0.4.0"
	w := windowAPI{Run: func(o window.Options) error { o.OnReady(); return nil }, Close: func() {}, Front: func() {}}
	state, home, _ := fakeSystem(t, w)
	if err := serve([]string{"--no-discovery", "--state-dir", state, "--home", home}, testRep()); err != nil {
		t.Fatal(err)
	}
	if lg := readLog(t, state); strings.Contains(lg, "SSH address taken from") {
		t.Fatalf("a release build used the SSH test hook:\n%s", lg)
	}
}

func TestForcedExitClearsTheMarkerBeforeReleasingTheLock(t *testing.T) {
	dir := t.TempDir()
	marker := filepath.Join(dir, windowMarker)
	if err := os.WriteFile(marker, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	markerGoneAtRelease := false
	clearThenRelease(dir, func() { _, err := os.Stat(marker); markerGoneAtRelease = os.IsNotExist(err) })()
	if !markerGoneAtRelease {
		t.Fatal("the lock was released while the marker was still there")
	}
}
