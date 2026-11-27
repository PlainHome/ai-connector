// Package window shows a web page in a native window of its own.
//
// On macOS the window is an NSWindow holding a WKWebView, driven through the
// Objective-C runtime with github.com/ebitengine/purego (no cgo, so
// GOOS=darwin CGO_ENABLED=0 builds work on Linux). On every other platform Run
// returns ErrUnsupported and the caller falls back to the browser.
//
// Threading: Run must be called from the main goroutine (it blocks the main OS
// thread inside AppKit's event loop). Front and Close
// may be called from any goroutine; before Run and after it returned they do
// nothing. Run returns nil when the window was closed (by the person or by
// Close) and an error when no window could be made, in which case nothing is
// left on screen.
package window

import (
	"errors"
	"fmt"
	"net/url"
	"os"
	"strings"
)

// ErrUnsupported is returned by Run on platforms without a window backend.
var ErrUnsupported = errors.New("window: no native window on this platform")

// Options describes the window.
type Options struct {
	Title string // window title bar text
	URL   string // http or https URL to load
	// Width and Height are the initial content size in the system's own units (points on
	// macOS, 96-dpi pixels on Windows). Zero means: use initialContentSize, the rule that fits
	// the wizard's pages to the work area of the screen the window opens on.
	Width, Height int
	// MinWidth and MinHeight are the smallest content size; default 800x600.
	MinWidth, MinHeight int

	// CanClose is asked, on the main thread, when the user closes the window
	// (red button, Cmd-W) or quits (Cmd-Q, Dock > Quit). Returning false keeps
	// the window open. It must be quick, and a refusal should tell the user why
	// (see Confirm), or the window silently refuses to close. nil means yes.
	CanClose func() bool

	// OpenExternal receives the URL of a link that asked for a new window
	// (target=_blank, window.open). It runs on its own goroutine. nil means:
	// hand it to the default browser (NSWorkspace). Only http and https URLs
	// ever reach it.
	OpenExternal func(url string)

	// AllowNavigate is asked for every navigation of the window's main frame.
	// false: do not navigate; the address goes to OpenExternal instead (http and
	// https only). nil allows everything http and https. Only http, https, about:blank and
	// blob: of an allowed address are ever shown; data:, file:, javascript: and custom
	// schemes are cancelled and not handed to the browser (see navPolicy). It runs on the thread of the event loop and
	// must be quick.
	AllowNavigate func(url string) bool

	// OnStuck is called, on its own goroutine, when the event loop did not stop
	// 3 s after the window was told to end. The package never exits the process
	// itself: the caller runs its orderly quit with a short limit and exits.
	OnStuck func()

	// DataDir is where the web view keeps its data (Windows: the WebView2 user
	// data folder). Unused on macOS, where the store is in memory.
	DataDir string
	// OnReady is called once, when the first page has loaded in the window. Before that Run may
	// still fail and the caller may fall back to the browser; after it, not.
	// It must be quick and runs on the thread of the event loop.
	OnReady func()

	// Logf receives diagnostic lines (what the backend decided and why). It may
	// be called from any goroutine and must never be given, and the backends
	// never pass it, the start address: it carries a one-time code. nil: silent.
	Logf func(format string, a ...any)

	// WebViewArgs replaces the web view's built-in browser arguments (Windows only; see
	// defaultWebViewArgs). nil: the built-in set. A pointer to "" means no arguments at
	// all. It is a test hook: the arguments are split on spaces.
	WebViewArgs *string

	// PersistentData keeps cookies and storage on disk between runs. The
	// default (false) is an in-memory store that is gone when the program ends.
	PersistentData bool
	// DevTools turns on the Web Inspector (right click > Inspect Element,
	// Safari > Develop). For testing only.
	DevTools bool
}

func (o *Options) logf(format string, a ...any) {
	if o.Logf != nil {
		o.Logf(format, a...)
	}
}

func (o *Options) setDefaults() {
	if o.MinWidth <= 0 {
		o.MinWidth = 800
	}
	if o.MinHeight <= 0 {
		o.MinHeight = 600
	}
	if o.Title == "" {
		o.Title = "PlainHome AI Connector"
	}
}

// navDecision is what to do with a navigation of the main frame.
type navDecision int

const (
	navAllow    navDecision = iota // let the web view go there
	navExternal                    // cancel, and hand the address to the browser
	navCancel                      // cancel, and drop it
)

// navPolicy is the one policy for a main-frame navigation, shared by the
// macOS and Windows backends so that they cannot drift. allow is
// Options.AllowNavigate (nil allows every http and https address).
//
//   - http and https (with a host): allow asks; yes is navAllow, no is navExternal
//   - about:blank: navAllow
//   - blob: whose inner address is http or https and allowed (a page's own download
//     link: blob:http://127.0.0.1:1234/uuid): navAllow, else navCancel
//   - everything else (data:, file:, javascript:, custom schemes): navCancel, and
//     it is NOT handed to the browser
func navPolicy(raw string, allow func(string) bool) navDecision {
	if strings.EqualFold(raw, "about:blank") {
		return navAllow
	}
	if httpAddress(raw) {
		if allow == nil || allow(raw) {
			return navAllow
		}
		return navExternal
	}
	if len(raw) > 5 && strings.EqualFold(raw[:5], "blob:") && httpAddress(raw[5:]) {
		if allow == nil || allow(raw[5:]) {
			return navAllow
		}
	}
	return navCancel
}

// httpAddress reports whether raw is an http or https address with a host: the only
// kind that is ever handed to the browser.
func httpAddress(raw string) bool {
	u, err := url.Parse(raw)
	return err == nil && (u.Scheme == "http" || u.Scheme == "https") && u.Host != ""
}

// privacyLine is the log line that states which of the web view's calls home were
// switched off, naming only what was really set (Windows: SmartScreen is Microsoft's
// reputation check of pages and downloads).
func privacyLine(smartScreenOff, passwordsOff bool) string {
	var parts []string
	if smartScreenOff {
		parts = append(parts, "page checks by Microsoft (SmartScreen) off")
	}
	if passwordsOff {
		parts = append(parts, "password saving off")
	}
	if len(parts) == 0 {
		return "window: no privacy switch of the web view could be set"
	}
	return "window: " + strings.Join(parts, ", ")
}

// defaultWebViewArgs are the browser arguments the Windows web view is started with, to
// keep it from talking to Microsoft on its own (measured on a fresh data folder: a
// 22.5 MB component download over plain HTTP, a configuration service call at start and
// an Edge service call about once a minute). Microsoft says production apps should not
// rely on browser flags (they "might be removed or altered at any time",
// https://learn.microsoft.com/en-us/microsoft-edge/webview2/concepts/webview-features-flags),
// so every switch here is a Chromium switch that is listed in the Chromium switch
// reference (https://peter.sh/experiments/chromium-command-line-switches/) and is
// harmless if ignored; PLAINHOME_AI_CONNECTOR_TEST_WEBVIEW_ARGS replaces the set without a rebuild.
// Not set, because nothing documented stops it: preconnect to the host of a link that is
// about to go to the browser (the hook can try --host-resolver-rules).
var defaultWebViewArgs = []string{
	// Stops "several subsystems which run network requests in the background" (Chromium's
	// own description; component and safe-browsing lists, field trial and report fetches).
	"--disable-background-networking",
	// Stops the component updater (the 22.5 MB of Widevine, subresource filter, speech and
	// hyphenation data); listed in the Chromium switch reference without a description.
	"--disable-component-update",
	// "Disables Domain Reliability Monitoring" (reports about failed connections).
	"--disable-domain-reliability",
	// "Don't send hyperlink auditing pings" (the ping attribute of links).
	"--no-pings",
	// "Disable fetching of variations seed from the server" (Chromium's experiment
	// configuration). Whether it also covers Edge's own configuration service
	// (config.edge.skype.com) is not known; the capture must tell.
	"--disable-variations-seed-fetch",
}

// webViewArgs picks the argument list: the override when there is one (hook), else the
// built-in set. fromHook says which.
func webViewArgs(override *string) (args []string, fromHook bool) {
	if override != nil {
		return strings.Fields(*override), true
	}
	return append([]string(nil), defaultWebViewArgs...), false
}

// prepareDataDir creates the WebView2 data folder and proves it can be written to.
func prepareDataDir(dir string) error {
	if dir == "" {
		return errors.New("window: no data folder was given")
	}
	if st, err := os.Stat(dir); err == nil && !st.IsDir() {
		return errors.New("window: the web view's data folder path exists as a file, not as a folder")
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("window: the data folder cannot be made (a part of its path may be a file): %w", err)
	}
	f, err := os.CreateTemp(dir, ".write-test-*")
	if err != nil {
		return fmt.Errorf("window: the data folder cannot be written to: %w", err)
	}
	name := f.Name()
	_, werr := f.WriteString("x")
	cerr := f.Close()
	rerr := os.Remove(name)
	if err := errors.Join(werr, cerr, rerr); err != nil {
		return fmt.Errorf("window: the data folder cannot be written to: %w", err)
	}
	return nil
}

// The initial size rule, shared by both backends (units: points on macOS, 96-dpi pixels on
// Windows).
//
// Width, derived from wizard/src/styles/layout.css and tokens.css (16 px root): the page is a
// grid of the rail, at most 18rem (288), and the content column, at most --measure 40rem
// (640) plus 2 x clamp(1rem, 5vw, 4rem) of padding. At a viewport of 1056 the padding is
// 52.8 each side, so the column is at most 745.6 and 1056 - 288 = 768 leaves 22 spare for the
// vertical scroll bar: the rail and the column both reach their maximum and no space is
// wasted (the full 4rem padding would only come at 1280, where the column already stops
// growing at 48rem = 768 and the rest would be empty margin). So 1056 (66rem), not 1280.
// Height: the longest ordinary pages are about 950 high.
const (
	preferredWidth  = 1056
	preferredHeight = 1000
	screenMargin    = 32 // kept free on each side of the work area
)

// initialContentSize returns the content size of a new window. workW and workH are the work
// area of the screen the window opens on (without the taskbar or the Dock and menu bar),
// frameW and frameH the window's non-client size (borders and title bar), minW and minH the
// smallest content size. The result is the preferred size, but at most the work area minus
// screenMargin on each side (frame included), at least the minimum unless the work area is
// smaller than that, and never larger than the work area.
func initialContentSize(workW, workH, minW, minH, frameW, frameH int) (w, h int) {
	fit := func(pref, work, frame, minimum int) int {
		v := min(pref, work-2*screenMargin-frame)
		v = max(v, min(minimum, work-frame))
		return max(v, 1)
	}
	return fit(preferredWidth, workW, frameW, minW), fit(preferredHeight, workH, frameH, minH)
}
