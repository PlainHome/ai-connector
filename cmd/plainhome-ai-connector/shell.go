package main

import (
	"context"
	"fmt"
	"io"
	neturl "net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/plainhome/ai-connector/internal/window"
)

// The three ways the wizard can be shown.
const (
	shellWindow  = "window"  // a window of the program's own
	shellBrowser = "browser" // the default browser
	shellNone    = "none"    // neither: scripts and tests read the start address
)

// chooseShell decides how the wizard is shown, and says why (for the log).
// --no-browser wins over everything; --browser asks for the old way; without a
// flag a window is tried where there is a backend (Windows, macOS).
func chooseShell(goos string, browser, noBrowser bool) (mode, why string) {
	switch {
	case noBrowser:
		return shellNone, "--no-browser"
	case browser:
		return shellBrowser, "--browser"
	case goos == "windows" || goos == "darwin":
		return shellWindow, "default on " + goos
	}
	return shellBrowser, "no window on " + goos
}

// shellGOOS is the system the choice is made for; tests replace it.
var shellGOOS = runtime.GOOS

// windowAPI is the part of internal/window that serve uses; tests replace it.
type windowAPI struct {
	Run   func(window.Options) error
	Close func()
	Front func()
}

// theWindow is the real one.
var theWindow = windowAPI{Run: window.Run, Close: window.Close, Front: window.Front}

// windowMarker is the file that is there while a window is being tried. A process
// that dies without a word (seen once with the web view in a session without a
// desktop) leaves it behind, and the next start then uses the browser.
const windowMarker = "window-attempt"

// beginWindowAttempt writes the marker before the window is tried. It reports
// whether the window may be tried: false when the marker is already there (the
// last start did not get its window on screen); the marker is then removed so
// that the start after this one tries the window again.
func beginWindowAttempt(stateDir string, logf func(string, ...any)) bool {
	p := filepath.Join(stateDir, windowMarker)
	if _, err := os.Stat(p); err == nil {
		logf("the last start did not get its window on screen; using the browser")
		_ = os.Remove(p)
		return false
	}
	if err := os.WriteFile(p, []byte(time.Now().UTC().Format(time.RFC3339)+"\n"), 0o600); err != nil {
		logf("the window marker could not be written (%v); trying the window anyway", err)
	}
	return true
}

// clearWindowMarker removes the marker. serve defers it for every orderly end
// (including the ones where Run was never called because the server had already
// ended), and calls it before the forced exits: only a process that died leaves
// the marker behind.
func clearWindowMarker(stateDir string) {
	_ = os.Remove(filepath.Join(stateDir, windowMarker))
}

// clearThenRelease is what every forced exit does with the folder lock: the marker goes first,
// then the lock is released, so that a copy that starts once the lock is free keeps its own
// fresh marker.
func clearThenRelease(stateDir string, release func()) func() {
	return func() {
		clearWindowMarker(stateDir)
		release()
	}
}

// devBuild reports whether this is a development build ("dev" only, not "beta"): only those honour the test hooks
// (PLAINHOME_AI_CONNECTOR_TEST_WEBVIEW_ARGS, PLAINHOME_AI_CONNECTOR_TEST_SSH_ADDR). `make release` sets the version
// from VERSION, which release builds do not call "dev".
func devBuild(version string) bool { return strings.Contains(version, "dev") }

// detailedTrail reports whether the detailed trail is written: dev and beta builds. Beta builds
// get the trail but not the test hooks (devBuild stays "dev" only); final and rc builds get neither.
func detailedTrail(version string) bool {
	return strings.Contains(version, "dev") || strings.Contains(version, "beta")
}

// windowMarkerPresent reports whether the marker of a window attempt that did not end is
// there (it does not remove it).
func windowMarkerPresent(stateDir string) bool {
	_, err := os.Stat(filepath.Join(stateDir, windowMarker))
	return err == nil
}

// startDetachedFn and testNoConsole are replaced in tests: the first starts the copy of the
// program on macOS, the second plays "started from Finder" (no console) on any system.
var (
	startDetachedFn = startDetached
	testNoConsole   bool
)

// withAttemptMarker wraps Run so that the marker goes away as soon as the window
// is on screen, and when Run returns for any reason (an error is a clean
// fallback; a return without an error means the person closed it).
func withAttemptMarker(w windowAPI, stateDir string, logf func(string, ...any)) windowAPI {
	inner := w.Run
	remove := func() { clearWindowMarker(stateDir) }
	w.Run = func(o window.Options) error {
		ready := o.OnReady
		o.OnReady = func() {
			remove()
			if ready != nil {
				ready()
			}
		}
		logf("window: starting")
		err := inner(o)
		remove()
		return err
	}
	return w
}

// windowServer is what the window orchestration needs of *server.Server.
type windowServer interface {
	Serve(ctx context.Context) error
	Quit(reason string)
	SetShell(mode string)
	SetIdleStop(on bool)
	SetFront(f func())
	RenewStart() (string, error)
	Busy() bool
}

// runWindowedFn is runWindowed; a test replaces it to play the path where Run is never called.
var runWindowedFn = runWindowed

// windowPoll is how often the closer retries window.Close until Run is over.
var windowPoll = 100 * time.Millisecond

// runWindowed serves and shows the window. It must be called on the main
// goroutine (window.Run needs the main thread). It returns what Serve returned.
//
// Shutdown order, chosen so that nothing can hang and nothing is left behind:
//
//  1. Serve runs in a goroutine; the window runs here. Whichever ends first
//     takes the other with it.
//  2. The person closes the window (Run returns, Serve still running): Quit
//     ("window") runs the orderly quit, which waits (bounded) for a running
//     change, revokes the sign-in and stops the server, and returns when it is
//     done; then we wait for Serve itself to return (bounded: one second of
//     connection grace). The window is already gone, so a change that was
//     confirmed ("close anyway?") finishes without one.
//  3. Serve ends first (Finish, a signal, another version took over): a
//     closer goroutine calls window.Close until Run has returned. Close does
//     nothing before the window exists and Close from the main thread's view
//     is asynchronous, so one call is not enough: the retry covers a Serve that
//     ends before Run has made its window. Run is skipped when Serve has
//     ended before it starts.
//  4. Run fails before the window was shown (OnReady not called): the browser
//     takes over on the same server (shell "browser", idle stop on, a fresh
//     start address), and we wait for Serve. An error after the window was
//     shown is treated as the window being gone (step 2).
//
// fallback receives the fresh start address when the browser takes over.
func runWindowed(ctx context.Context, srv windowServer, win windowAPI, opts window.Options, logf func(string, ...any), fallback func(startURL string)) error {
	srv.SetShell("window") // before the page can load
	srv.SetIdleStop(false) // no tab to forget; closing the window ends the program
	srv.SetFront(func() {
		logf("brought to the front (second start)")
		win.Front()
	})

	var serveErr error
	serveEnded := make(chan struct{})
	go func() {
		serveErr = srv.Serve(ctx)
		close(serveEnded) // serveErr is visible to whoever sees this closed
	}()
	runDone := make(chan struct{})
	go func() {
		<-serveEnded
		for {
			select {
			case <-runDone:
				return
			default:
			}
			win.Close()
			select {
			case <-runDone:
				return
			case <-time.After(windowPoll):
			}
		}
	}()

	var ready atomic.Bool
	opts.OnReady = func() {
		ready.Store(true)
		logf("window: on screen")
	}
	var runErr error
	select {
	case <-serveEnded: // nothing to show
	default:
		runErr = win.Run(opts)
	}
	windowRunReturned.Store(true)
	close(runDone)
	srv.SetFront(nil)

	if runErr != nil && !ready.Load() {
		logf("no window (%v); using the browser", runErr)
		srv.SetShell("browser")
		srv.SetIdleStop(true)
		select {
		case <-serveEnded:
		default:
			if u, err := srv.RenewStart(); err == nil {
				fallback(u)
			} else {
				logf("no fresh start address for the browser: %v", err)
			}
		}
		<-serveEnded
		return serveErr
	}
	if runErr != nil {
		logf("the window failed after it was shown (%v); treating it as closed", runErr)
	}
	select {
	case <-serveEnded:
		logf("window closed because the program stopped")
	default:
		logf("window closed by the person")
		srv.Quit("window")
		<-serveEnded
	}
	return serveErr
}

// makeCanClose builds the window's close check: at once when no change is
// running, else the yes/no question (texts come from the catalogue). While the
// question is open, another close request (a second click on the X, which on Windows
// arrives inside the question's own message loop) returns false at once: the first
// question decides.
func makeCanClose(busy func() bool, ask func(title, text, yes, no string) (answer, ok bool, err error), texts func() map[string]string, logf func(string, ...any)) func() bool {
	return makeCanCloseKind(func() string {
		if busy() {
			return "change"
		}
		return ""
	}, ask, texts, logf)
}

// makeCanCloseKind is makeCanClose for a check that says what is running: ""
// nothing, "change", "backup", "copy" or "change_copy": each has its own question,
// because each ends differently (a change is finished first; a safety backup goes on
// in Home Assistant unrecorded; a copy is stopped and removed).
func makeCanCloseKind(kind func() string, ask func(title, text, yes, no string) (answer, ok bool, err error), texts func() map[string]string, logf func(string, ...any)) func() bool {
	var (
		mu   sync.Mutex
		open bool
	)
	return func() bool {
		k := kind()
		if k == "" {
			return true
		}
		mu.Lock()
		if open {
			mu.Unlock()
			logf("the window was asked to close while the question is open; it stays")
			return false
		}
		open = true
		mu.Unlock()
		defer func() { // also on a panic
			mu.Lock()
			open = false
			mu.Unlock()
		}()
		t := texts()
		logf("the person closes the window while something is running (%s); asking first", k)
		textKey := "server.window.close.text"
		switch k {
		case "copy":
			textKey = "server.window.close.copy_text"
		case "backup":
			textKey = "server.window.close.backup_text"
		case "change_copy":
			textKey = "server.window.close.change_copy_text"
		}
		yes := confirmClose(ask, logf, t["server.window.close.title"], t[textKey], t["server.window.close.yes"], t["server.window.close.no"])
		if !yes {
			logf("the person keeps the window open")
		}
		return yes
	}
}

// externalOpener hands a link that asked for a new window to the browser, but
// only an http or https address with a host.
func externalOpener(open func(string) error, logf func(string, ...any)) func(string) {
	return func(raw string) {
		u, err := neturl.Parse(raw)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			logf("a link that is not http or https was not opened")
			return
		}
		if open(raw) == nil { // open logs its own failure
			// scheme and host only: a link can carry private parts in its path and query
			logf("a link was opened in the browser (%s://%s)", u.Scheme, u.Host)
		}
	}
}

// webViewArgsHook reads the test hook PLAINHOME_AI_CONNECTOR_TEST_WEBVIEW_ARGS: when the variable
// is set (an empty value too: no arguments at all) it replaces the web view's built-in
// browser arguments. nil means the built-in set. It is used to find a working
// set without a rebuild.
func webViewArgsHook(lookup func(string) (string, bool), version string) *string {
	if !devBuild(version) {
		return nil // a release build ignores the test hooks and says nothing
	}
	v, ok := lookup("PLAINHOME_AI_CONNECTOR_TEST_WEBVIEW_ARGS")
	if !ok || strings.Contains(v, "remote-debugging") {
		return nil // a debugging port would hand the window and its session to every local process
	}
	return &v
}

// originOf is scheme://host:port with the default port made explicit and the
// host in lower case; "" for an address that is not http or https.
func originOf(raw string) string {
	u, err := neturl.Parse(raw)
	if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
		return ""
	}
	port := u.Port()
	if port == "" {
		port = "80"
		if u.Scheme == "https" {
			port = "443"
		}
	}
	return u.Scheme + "://" + strings.ToLower(u.Hostname()) + ":" + port
}

// makeAllowNavigate is the window's navigation policy: the wizard's own origin
// and the origin of the Home Assistant the person picked (read at the time of
// the question: it is only known after the Find step); every other page goes to
// the browser. This is how the sign-in page stays in the window.
func makeAllowNavigate(wizardURL string, haBase func() string) func(string) bool {
	wizard := originOf(wizardURL)
	return func(raw string) bool {
		o := originOf(raw)
		if o == "" {
			return false
		}
		if o == wizard {
			return true
		}
		ha := originOf(haBase())
		return ha != "" && o == ha
	}
}

// windowRunReturned is set when window.Run has returned (or was skipped): from
// then on the normal path finishes the program and stuckQuit must not exit.
// One Run per process.
var windowRunReturned atomic.Bool

// stuckQuit is what runs when the window's loop did not stop: the orderly quit
// (which itself revokes the sign-in through the engine, and waits for a running
// change) with a limit, then a bounded grace for a quit that is still under way,
// then the lock and the exit. exit is os.Exit in the program. Once Run has
// returned, at any of the checks, it does nothing more: the normal path
// finishes, with its final log line and its deferred release. The engine's quit
// is not called a second time here: it returns at once when a quit is under way,
// so a second call would revoke nothing and the log would lie.
func stuckQuit(quit func(), release func(), exit func(int), limit, grace time.Duration, runReturned func() bool, logf func(string, ...any)) {
	if runReturned() {
		logf("the window's event loop ended on its own; the normal quit goes on")
		return
	}
	logf("the window's event loop did not stop; quitting without it")
	done := make(chan struct{})
	go func() { quit(); close(done) }()
	select {
	case <-done:
	case <-time.After(limit):
		logf("the orderly quit is still running after %v; waiting up to %v more for it", limit, grace)
		select {
		case <-done:
		case <-time.After(grace):
			logf("the orderly quit did not finish; leaving without it (the sign-in may not be revoked)")
		}
	}
	if runReturned() {
		logf("the window's event loop ended meanwhile; the normal quit goes on")
		return
	}
	release()
	exit(0)
}

// windowText is the catalogue text for the window, else for the browser.
func windowText(texts map[string]string, key string) string {
	if t := texts[key+".window"]; t != "" {
		return t
	}
	return texts[key]
}

// announceWindow prints the start announcement when the wizard is shown in a
// window: the JSON line when stdout is not a terminal (as for the browser; the
// address works once and the window uses it at once), human text with the
// window wording at a terminal, never the start code.
func announceWindow(out io.Writer, isTerminal bool, url, open string, texts map[string]string) {
	if !isTerminal {
		fmt.Fprintf(out, "{\"url\":%q,\"open\":%q}\n", url, open)
		return
	}
	for _, k := range []string{"running", "opening", "keep_open", "close"} {
		fmt.Fprintln(out, windowText(texts, "server.console."+k))
	}
}
