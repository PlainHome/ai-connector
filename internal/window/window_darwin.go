//go:build darwin

package window

// Reading guide: every selector used below is listed next to its call with its
// signature and the Apple documentation page. The documentation pages were read
// on 2026-11-23 through developer.apple.com/tutorials/data/documentation/...
// (the JSON behind the web pages). purego v0.11.3 was read at
// ~/go/pkg/mod/github.com/ebitengine/purego@v0.11.3 (objc/, func.go, struct_*.go).
//
// Argument passing through objc.ID.Send / objc.Send[T] (purego, variadic `...any`):
//   - integers, bool, float64, pointers, objc.ID, objc.SEL: plain register args.
//   - NSRect / NSSize / NSPoint (cgRect / cgSize / cgPoint below) are passed BY
//     VALUE as Go structs. purego implements the System V amd64 and the AAPCS64
//     (Apple) struct rules for calls (README: "struct <=> struct (darwin amd64,
//     arm64)"; structs in *callbacks* are not used by this file).
//       arm64: NSSize (2 doubles) -> d0,d1; NSRect (4 doubles = an HFA) -> d0..d3;
//              NSRect return -> d0..d3 (no stret on arm64).
//       amd64: NSSize -> xmm0,xmm1; NSRect argument (32 bytes, MEMORY class) -> copied
//              to the stack; NSRect RETURN is > 16 bytes, so objc.Send[cgRect]
//              switches to objc_msgSend_stret (hidden first pointer) by itself:
//              purego objc_runtime_darwin.go Send[T]: `GOARCH == "amd64" &&
//              Kind == Struct && Size > 16`. That is exactly the stret rule of
//              the Objective-C runtime. SelfTest() exercises both directions.
//   - CGFloat is float64 on both 64-bit architectures.

import (
	"errors"
	"fmt"
	"net/url"
	"os"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unsafe"

	"github.com/ebitengine/purego"
	"github.com/ebitengine/purego/objc"
)

// firstLoadTimeout is how long the first page gets (Windows: 20 s as well).
const firstLoadTimeout = 20 * time.Second

func init() {
	// Package init runs on the main goroutine, so this pins the main goroutine
	// to the process's main OS thread, the only thread AppKit accepts.
	runtime.LockOSThread()
}

// ---- Geometry (Foundation: NSPoint/NSSize/NSRect == CGPoint/CGSize/CGRect) ----

type cgPoint struct{ X, Y float64 }
type cgSize struct{ Width, Height float64 }
type cgRect struct {
	Origin cgPoint
	Size   cgSize
}

// ---- Constants (values from the AppKit / WebKit headers) ----

const (
	// NSApplicationActivationPolicyRegular: a Dock icon and a menu bar.
	// https://developer.apple.com/documentation/appkit/nsapplication/activationpolicy/regular
	nsApplicationActivationPolicyRegular = 0

	// NSWindowStyleMask bits.
	// https://developer.apple.com/documentation/appkit/nswindow/stylemask-swift.struct
	nsWindowStyleMaskTitled         = 1 << 0
	nsWindowStyleMaskClosable       = 1 << 1
	nsWindowStyleMaskMiniaturizable = 1 << 2
	nsWindowStyleMaskResizable      = 1 << 3

	// NSBackingStoreBuffered (the only one that is not deprecated).
	nsBackingStoreBuffered = 2

	// NSEventModifierFlag bits.
	nsEventModifierFlagShift   = 1 << 17
	nsEventModifierFlagCommand = 1 << 20

	// NSEventTypeApplicationDefined.
	nsEventTypeApplicationDefined = 15

	// NSApplicationTerminateReply (NSUInteger): Cancel = 0, Now = 1, Later = 2.
	// https://developer.apple.com/documentation/appkit/nsapplication/terminatereply
	nsTerminateCancel = 0
	nsTerminateNow    = 1

	// NSViewWidthSizable | NSViewHeightSizable.
	nsViewWidthHeightSizable = 2 | 16

	// NSAlertFirstButtonReturn.
	nsAlertFirstButtonReturn = 1000
)

// ---- Objective-C helpers ----

var selCache sync.Map // string -> objc.SEL

func sel(name string) objc.SEL {
	if v, ok := selCache.Load(name); ok {
		return v.(objc.SEL)
	}
	s := objc.RegisterName(name)
	selCache.Store(name, s)
	return s
}

// class returns the class or 0; callers that need it check ensureInit's list.
func class(name string) objc.ID { return objc.ID(objc.GetClass(name)) }

// nsstr makes an autoreleased NSString: +[NSString stringWithUTF8String:]
// https://developer.apple.com/documentation/foundation/nsstring/1497379-stringwithutf8string
// Signature: + (instancetype)stringWithUTF8String:(const char *)nullTerminatedCString;
func nsstr(s string) objc.ID {
	return class("NSString").Send(sel("stringWithUTF8String:"), s)
}

// goString reads an NSString: - (const char *)UTF8String;
// https://developer.apple.com/documentation/foundation/nsstring/1411189-utf8string
// purego copies the C string into a Go string (nil -> "").
func goString(nsString objc.ID) string {
	if nsString == 0 {
		return ""
	}
	return objc.Send[string](nsString, sel("UTF8String"))
}

func responds(id objc.ID, selector string) bool {
	// - (BOOL)respondsToSelector:(SEL)aSelector;
	return objc.Send[bool](id, sel("respondsToSelector:"), sel(selector))
}

// withPool runs f inside an NSAutoreleasePool on a pinned thread. Needed on
// goroutines that are not AppKit's main thread; the main thread already has
// pools (the run loop's).
// https://developer.apple.com/documentation/foundation/nsautoreleasepool
func withPool(f func()) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	pool := class("NSAutoreleasePool").Send(sel("alloc")).Send(sel("init"))
	defer pool.Send(sel("drain")) // - (void)drain;
	f()
}

// guard runs f and turns a Go panic into a log line. A panic inside a callback
// that Objective-C called would otherwise take the whole process down.
func guard(what string, f func()) {
	defer func() {
		if r := recover(); r != nil {
			callbackPanic(what, r)
		}
	}()
	f()
}

// callbackPanic logs a panic that happened in a callback entered from Objective-C, once, with the
// callback's name, in the program's log (stderr is the null device when Finder started the
// program), and ends Run with an error: a window that is half broken is not left running.
// Only the first panic is reported. The message is cut at 200 characters.
func callbackPanic(what string, r any) {
	msg := fmt.Sprintf("window: panic in %s: %v", what, r)
	if len(msg) > 200 {
		msg = strings.ToValidUTF8(msg[:200], "") // not through the middle of a character
	}
	s := current()
	if s == nil {
		fmt.Fprintln(os.Stderr, msg)
		return
	}
	s.panicOnce.Do(func() {
		s.opts.logf("%s", msg)
		s.cbPanic = errors.New(msg)
		onMain(func() { s.stopLoop() }) // never inside the callback that panicked, and from any thread
	})
}

// ---- Running things on the main thread ----
//
// Chosen: libdispatch's dispatch_async_f on the main queue, not
// performSelectorOnMainThread:withObject:waitUntilDone:.
//   - dispatch_async_f(dispatch_queue_t queue, void *context, dispatch_function_t work)
//     https://developer.apple.com/documentation/dispatch/1452834-dispatch_async_f
//     The main queue is &_dispatch_main_q (what dispatch_get_main_queue() returns;
//     the header defines it as that address).
//   - The main queue is drained by the main run loop in the common modes, so a
//     block still runs while a menu is open or a window is being resized.
//     performSelectorOnMainThread:... without the "modes:" variant runs only in
//     NSDefaultRunLoopMode (Apple: "performSelectorOnMainThread:withObject:
//     waitUntilDone:" uses the default mode) and would wait while a menu is
//     tracked. It also needs an object of our own class and an NSObject
//     argument, so a Go closure would have to be smuggled through anyway.
//   - The Go side needs one callback only: a function pointer made with
//     purego.NewCallback (they are never freed, so we make exactly one) and a
//     map from a small integer (the context) to the closure.

var (
	dispatchAsyncF func(queue, context, work uintptr)
	mainQueue      uintptr
	dispatchWork   uintptr
	pthreadMainNP  func() int32

	jobMu  sync.Mutex
	jobs   = map[uintptr]func(){}
	jobSeq uintptr
)

func onMain(f func()) {
	if dispatchAsyncF == nil {
		return // not initialised: nothing is running
	}
	jobMu.Lock()
	jobSeq++
	id := jobSeq
	jobs[id] = f
	jobMu.Unlock()
	dispatchAsyncF(mainQueue, id, dispatchWork)
}

// ---- One-time initialisation ----

var (
	initOnce      sync.Once
	initErr       error
	delegateClass objc.Class
)

// needClasses are looked up once so that a missing one is an error from Run
// instead of a nil-receiver message that silently does nothing.
var needClasses = []string{
	"NSObject", "NSString", "NSURL", "NSURLRequest", "NSNumber", "NSEvent",
	"NSAutoreleasePool", "NSApplication", "NSMenu", "NSMenuItem", "NSWindow",
	"NSAlert", "NSWorkspace",
	"WKWebView", "WKWebViewConfiguration", "WKWebsiteDataStore", "WKPreferences",
}

func ensureInit() error {
	initOnce.Do(func() { initErr = doInit() })
	return initErr
}

func doInit() (err error) {
	defer func() { // purego panics on missing symbols in some paths
		if r := recover(); r != nil {
			err = fmt.Errorf("window: init: %v", r)
		}
	}()
	// Loading the frameworks registers their classes with the runtime.
	// AppKit pulls in Foundation. WebKit is a separate framework.
	for _, fw := range []string{
		"/System/Library/Frameworks/AppKit.framework/AppKit",
		"/System/Library/Frameworks/WebKit.framework/WebKit",
	} {
		if _, e := purego.Dlopen(fw, purego.RTLD_GLOBAL|purego.RTLD_LAZY); e != nil {
			return fmt.Errorf("window: cannot load %s: %w", fw, e)
		}
	}
	for _, n := range needClasses {
		if objc.GetClass(n) == 0 {
			return fmt.Errorf("window: Objective-C class %s is missing", n)
		}
	}
	// int pthread_main_np(void): 1 on the main thread.
	purego.RegisterLibFunc(&pthreadMainNP, purego.RTLD_DEFAULT, "pthread_main_np")

	q, e := purego.Dlsym(purego.RTLD_DEFAULT, "_dispatch_main_q")
	if e != nil {
		return fmt.Errorf("window: _dispatch_main_q: %w", e)
	}
	mainQueue = q
	purego.RegisterLibFunc(&dispatchAsyncF, purego.RTLD_DEFAULT, "dispatch_async_f")
	dispatchWork = purego.NewCallback(func(ctx uintptr) {
		jobMu.Lock()
		f := jobs[ctx]
		delete(jobs, ctx)
		jobMu.Unlock()
		if f != nil {
			guard("main-thread job", f)
		}
	})

	return registerDelegate()
}

// protocols drops the nil ones: objc.GetProtocol returns nil for a protocol that
// is not in the runtime, and objc.RegisterClass would then fail on it. Adopting
// a protocol is not needed for delegate callbacks to be found (the runtime
// checks respondsToSelector:), it only documents intent and silences nothing
// else; skipping a missing one is harmless.
func protocols(names ...string) []*objc.Protocol {
	var out []*objc.Protocol
	for _, n := range names {
		if p := objc.GetProtocol(n); p != nil {
			out = append(out, p)
		}
	}
	return out
}

// registerDelegate makes ONE class that is the application delegate, the window
// delegate and the WKWebView UI delegate. Each method's Go signature is the
// Objective-C one (id self, SEL _cmd, args...); purego derives the type
// encoding from the Go types (bool -> "B", uint -> "Q", objc.ID -> "@").
func registerDelegate() error {
	var err error
	delegateClass, err = objc.RegisterClass(
		"PlainHomeAIConnectorDelegate", objc.GetClass("NSObject"),
		protocols("NSApplicationDelegate", "NSWindowDelegate", "WKUIDelegate", "WKNavigationDelegate"),
		nil,
		[]objc.MethodDef{
			{
				// NSApplicationDelegate
				// - (BOOL)applicationShouldTerminateAfterLastWindowClosed:(NSApplication *)sender;
				// https://developer.apple.com/documentation/appkit/nsapplicationdelegate/applicationshouldterminateafterlastwindowclosed(_:)
				Cmd: sel("applicationShouldTerminateAfterLastWindowClosed:"),
				// Not while the program is already stopping the loop itself (it closes
				// the window first, which must not start a second terminate:).
				Fn: func(self objc.ID, _cmd objc.SEL, sender objc.ID) bool {
					if s := current(); s != nil && s.stopping {
						return false
					}
					return true
				},
			},
			{
				// NSApplicationDelegate, called after Cmd-Q, Dock > Quit, [NSApp terminate:],
				// and after the last window closed (above). windowShouldClose: is NOT
				// called on a quit (Apple: "not called when a user quits an application"),
				// so a quit has to ask CanClose here.
				// - (NSApplicationTerminateReply)applicationShouldTerminate:(NSApplication *)sender;
				// NSApplicationTerminateReply is an NSUInteger.
				// https://developer.apple.com/documentation/appkit/nsapplicationdelegate/applicationshouldterminate(_:)
				Cmd: sel("applicationShouldTerminate:"),
				Fn: func(self objc.ID, _cmd objc.SEL, sender objc.ID) uint {
					var reply uint = nsTerminateCancel
					guard("applicationShouldTerminate:", func() {
						s := current()
						if s == nil {
							reply = nsTerminateNow
							return
						}
						reply = s.shouldTerminate()
					})
					return reply
				},
			},
			{
				// - (void)applicationDidFinishLaunching:(NSNotification *)notification;
				// https://developer.apple.com/documentation/appkit/nsapplicationdelegate/applicationdidfinishlaunching(_:)
				Cmd: sel("applicationDidFinishLaunching:"),
				Fn: func(self objc.ID, _cmd objc.SEL, note objc.ID) {
					guard("applicationDidFinishLaunching:", func() {
						if s := current(); s != nil {
							s.opts.logf("window: application launched")
							s.front()
						}
					})
				},
			},
			{
				// Second double-click / Dock click on a running app: Launch Services
				// sends a "reopen" Apple event to the running process instead of
				// starting another one. Default behaviour opens a new window when none
				// is visible; we have one window, so bring it to the front (also out of
				// the Dock when miniaturised) and tell AppKit to do nothing more.
				// - (BOOL)applicationShouldHandleReopen:(NSApplication *)sender hasVisibleWindows:(BOOL)flag;
				// https://developer.apple.com/documentation/appkit/nsapplicationdelegate/applicationshouldhandlereopen(_:hasvisiblewindows:)
				Cmd: sel("applicationShouldHandleReopen:hasVisibleWindows:"),
				Fn: func(self objc.ID, _cmd objc.SEL, sender objc.ID, visible bool) bool {
					guard("applicationShouldHandleReopen:", func() {
						if s := current(); s != nil {
							s.front()
						}
					})
					return false
				},
			},
			{
				// NSWindowDelegate. The place to say no to a close.
				// - (BOOL)windowShouldClose:(NSWindow *)sender;
				// https://developer.apple.com/documentation/appkit/nswindowdelegate/windowshouldclose(_:)
				Cmd: sel("windowShouldClose:"),
				Fn: func(self objc.ID, _cmd objc.SEL, sender objc.ID) bool {
					ok := true
					guard("windowShouldClose:", func() {
						if s := current(); s != nil {
							ok = s.askCanClose()
						}
					})
					return ok
				},
			},
			{
				// NSWindowDelegate. Sent just before the window closes, after
				// windowShouldClose: said yes (or after -[NSWindow close]).
				// - (void)windowWillClose:(NSNotification *)notification;
				// https://developer.apple.com/documentation/appkit/nswindowdelegate/windowwillclose(_:)
				Cmd: sel("windowWillClose:"),
				Fn: func(self objc.ID, _cmd objc.SEL, note objc.ID) {
					guard("windowWillClose:", func() {
						if s := current(); s != nil {
							s.windowGone = true
						}
					})
				},
			},
			{
				// WKNavigationDelegate. Asked for every navigation. Only the main frame
				// is judged: Options.AllowNavigate says whether the window may show the
				// address; if not, it goes to OpenExternal (http/https) and the window
				// stays where it is. A request with no target frame is a new window
				// (target=_blank): allowed here, and createWebView below hands it out.
				// - (void)webView:(WKWebView *)webView decidePolicyForNavigationAction:(WKNavigationAction *)navigationAction
				//     decisionHandler:(void (^)(WKNavigationActionPolicy))decisionHandler;
				// https://developer.apple.com/documentation/webkit/wknavigationdelegate/webview(_:decidepolicyfor:decisionhandler:)
				Cmd: sel("webView:decidePolicyForNavigationAction:decisionHandler:"),
				Fn: func(self objc.ID, _cmd objc.SEL, webView, action, handler objc.ID) {
					allow := true // a panic or a surprise must not freeze the page: allow is the old behaviour
					guard("decidePolicy", func() {
						allow = decideNavigation(action)
					})
					callPolicyHandler(handler, allow)
				},
			},
			{
				// - (void)webView:(WKWebView *)webView didFinishNavigation:(WKNavigation *)navigation;
				// The first finished main-frame load is "the window is ready" (OnReady).
				Cmd: sel("webView:didFinishNavigation:"),
				Fn: func(self objc.ID, _cmd objc.SEL, webView, nav objc.ID) {
					guard("didFinishNavigation", func() {
						if s := current(); s != nil {
							s.ready()
						}
					})
				},
			},
			{
				// - (void)webView:(WKWebView *)webView didFailProvisionalNavigation:(WKNavigation *)navigation withError:(NSError *)error;
				// The load never started (nothing listening, blocked by ATS ...).
				Cmd: sel("webView:didFailProvisionalNavigation:withError:"),
				Fn: func(self objc.ID, _cmd objc.SEL, webView, nav, nserr objc.ID) {
					guard("didFailProvisionalNavigation", func() {
						if s := current(); s != nil {
							s.loadFailed(nserr)
						}
					})
				},
			},
			{
				// - (void)webView:(WKWebView *)webView didFailNavigation:(WKNavigation *)navigation withError:(NSError *)error;
				Cmd: sel("webView:didFailNavigation:withError:"),
				Fn: func(self objc.ID, _cmd objc.SEL, webView, nav, nserr objc.ID) {
					guard("didFailNavigation", func() {
						if s := current(); s != nil {
							s.loadFailed(nserr)
						}
					})
				},
			},
			{
				// WKUIDelegate. The file chooser of <input type=file>. Without this method
				// WebKit acts as if the person pressed Cancel, so the emergency-kit proof's
				// "choose the saved file" would do nothing. The completion handler is called
				// exactly once on every path: with the NSArray of URLs, or with nil for Cancel,
				// a failure or a panic (guard recovers, the call comes after it).
				// - (void)webView:(WKWebView *)webView runOpenPanelWithParameters:(WKOpenPanelParameters *)parameters
				//     initiatedByFrame:(WKFrameInfo *)frame completionHandler:(void (^)(NSArray<NSURL *> *URLs))completionHandler;
				Cmd: sel("webView:runOpenPanelWithParameters:initiatedByFrame:completionHandler:"),
				Fn: func(self objc.ID, _cmd objc.SEL, webView, params, frame, handler objc.ID) {
					var urls objc.ID
					guard("runOpenPanel", func() { urls = chooseFiles(params) })
					callBlock1(handler, uintptr(urls))
				},
			},
			{
				// WKUIDelegate. target=_blank and window.open land here. Returning nil
				// creates no web view, so nothing opens inside the program; we open the
				// URL in the default browser instead.
				// - (WKWebView *)webView:(WKWebView *)webView
				//     createWebViewWithConfiguration:(WKWebViewConfiguration *)configuration
				//     forNavigationAction:(WKNavigationAction *)navigationAction
				//     windowFeatures:(WKWindowFeatures *)windowFeatures;
				// https://developer.apple.com/documentation/webkit/wkuidelegate/webview(_:createwebviewwith:for:windowfeatures:)
				// Apple: "WebKit loads the request in the returned web view" and the
				// return is "A new web view or nil" (nil = no new window).
				Cmd: sel("webView:createWebViewWithConfiguration:forNavigationAction:windowFeatures:"),
				Fn: func(self objc.ID, _cmd objc.SEL, webView, config, action, features objc.ID) objc.ID {
					guard("createWebView", func() {
						// WKNavigationAction: @property NSURLRequest *request;
						// NSURLRequest: @property NSURL *URL;  NSURL: absoluteString
						req := action.Send(sel("request"))
						if req == 0 {
							return
						}
						u := req.Send(sel("URL"))
						if u == 0 {
							return // window.open() with no URL yet: nothing to open
						}
						handleNewWindow(goString(u.Send(sel("absoluteString"))))
					})
					return 0
				},
			},
		})
	if err != nil {
		return fmt.Errorf("window: delegate class: %w", err)
	}
	return nil
}

// handleNewWindow gives http and https URLs to the opener and drops the rest
// (javascript:, file:, data:, about:blank, mailto: ...).
func handleNewWindow(raw string) {
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return
	}
	s := current()
	if s != nil && s.opts.OpenExternal != nil {
		go guard("OpenExternal", func() { s.opts.OpenExternal(raw) })
		return
	}
	_ = openURL(raw)
}

// callPolicyHandler calls the decisionHandler block that WebKit passed in:
// policy 1 = WKNavigationActionPolicyAllow, 0 = Cancel. purego can make blocks
// of its own (objc.NewBlock) but not call one it received, so this reads the
// block's invoke pointer from its layout (the public Clang block ABI: isa 8
// bytes, flags 4, reserved 4, then invoke) and calls it with the block as the
// first argument, which is how every block is called. The call happens inside
// the delegate method, while WebKit still holds the (stack) block, so no copy
// is needed.
func callPolicyHandler(handler objc.ID, allow bool) {
	var policy uintptr
	if allow {
		policy = 1
	}
	callBlock1(handler, policy)
}

// callBlock1 calls a block that takes one pointer-sized argument (an enum, or an object).
func callBlock1(handler objc.ID, arg uintptr) {
	if handler == 0 {
		return
	}
	p := *(*unsafe.Pointer)(unsafe.Pointer(&handler)) // the same bits as a pointer, without a uintptr conversion
	invoke := *(*uintptr)(unsafe.Add(p, 16))
	if invoke == 0 {
		return
	}
	purego.SyscallN(invoke, uintptr(handler), arg)
}

// chooseFiles shows an NSOpenPanel for an <input type=file> and returns the chosen NSURLs as an
// NSArray, or 0 for Cancel. Main thread. A single file unless the page allows more.
// WKOpenPanelParameters: allowsMultipleSelection (macOS 10.12), allowsDirectories (10.13.4),
// looked up first so that an older system is skipped without an error.
// NSOpenPanel: + openPanel; setCanChooseFiles:; setCanChooseDirectories:; setAllowsMultipleSelection:;
// - (NSModalResponse)runModal (NSModalResponseOK = 1); - (NSArray<NSURL *> *)URLs.
// https://developer.apple.com/documentation/webkit/wkuidelegate/webview(_:runopenpanelwith:initiatedby:completionhandler:)
func chooseFiles(params objc.ID) objc.ID {
	multi, dirs := false, false
	if params != 0 {
		if responds(params, "allowsMultipleSelection") {
			multi = objc.Send[bool](params, sel("allowsMultipleSelection"))
		}
		if responds(params, "allowsDirectories") {
			dirs = objc.Send[bool](params, sel("allowsDirectories"))
		}
	}
	panel := class("NSOpenPanel").Send(sel("openPanel"))
	if panel == 0 {
		return 0
	}
	panel.Send(sel("setCanChooseFiles:"), true)
	panel.Send(sel("setCanChooseDirectories:"), dirs)
	panel.Send(sel("setAllowsMultipleSelection:"), multi)
	if objc.Send[int](panel, sel("runModal")) != 1 {
		return 0
	}
	return panel.Send(sel("URLs"))
}

// decideNavigation applies Options.AllowNavigate to a WKNavigationAction.
func decideNavigation(action objc.ID) bool {
	s := current()
	if s == nil {
		return true
	}
	// WKNavigationAction.targetFrame is nil for a new window (target=_blank).
	// WKFrameInfo.isMainFrame
	tf := action.Send(sel("targetFrame"))
	if tf == 0 || !objc.Send[bool](tf, sel("isMainFrame")) {
		return true
	}
	req := action.Send(sel("request"))
	if req == 0 {
		return true
	}
	nsurl := req.Send(sel("URL"))
	if nsurl == 0 {
		return true
	}
	raw := goString(nsurl.Send(sel("absoluteString")))
	switch navPolicy(raw, s.opts.AllowNavigate) {
	case navExternal:
		handleNewWindow(raw) // http/https only
		return false
	case navCancel:
		return false
	}
	return true
}

// loadFailed ends Run with an error when the very first load fails, before the
// window was ready, so the caller can fall back to the browser. The window is
// closed first: nothing may stay on screen. Cancelled loads (-999: replaced by
// another, or cancelled by our own policy) and 102 (WebKit's "interrupted by
// policy change") are not failures. Main thread.
func (s *state) loadFailed(nserr objc.ID) {
	if s.stopping || nserr == 0 {
		return
	}
	// - (NSInteger)code;
	code := objc.Send[int](nserr, sel("code"))
	if code == -999 || code == 102 {
		return
	}
	if s.readyDone {
		// WKWebView shows no error page: a page that fails after the first one (Home Assistant
		// not reachable, macOS's Local Network question unanswered or refused) just shows nothing.
		// The code is the only trace (NSURLErrorDomain: -1004 cannot connect, -1009 offline,
		// -1003 host not found; no address is logged).
		s.opts.logf("window: a page failed to load after the first one (error code %d)", code)
		return
	}
	s.loadErr = fmt.Errorf("window: the page could not be loaded (error code %d)", code)
	s.stopLoop()
}

// openURL hands an http or https URL to the default browser.
// +[NSWorkspace sharedWorkspace]; - (BOOL)openURL:(NSURL *)url;
// https://developer.apple.com/documentation/appkit/nsworkspace/open(_:)
// Apple: "You can call this method safely from any thread in macOS 10.6 and later."
func openURL(raw string) error {
	if err := ensureInit(); err != nil {
		return err
	}
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return fmt.Errorf("window: refusing to open %q", raw)
	}
	var ok bool
	withPool(func() {
		// + (instancetype)URLWithString:(NSString *)URLString;  (nil if malformed)
		nsurl := class("NSURL").Send(sel("URLWithString:"), nsstr(raw))
		if nsurl == 0 {
			return
		}
		ws := class("NSWorkspace").Send(sel("sharedWorkspace"))
		ok = objc.Send[bool](ws, sel("openURL:"), nsurl)
	})
	if !ok {
		return fmt.Errorf("window: the system would not open %q", raw)
	}
	return nil
}

// ---- State ----

// state is touched on the main thread only, except opts (read-only after Run
// starts) and the atomic flags.
type state struct {
	opts Options

	app, window, webView, delegate, lastSub objc.ID

	windowGone  bool // windowWillClose: ran
	forceClose  bool // Close() was called: do not ask CanClose
	stopping    bool
	readyDone   bool  // OnReady was called (the first page loaded)
	loadErr     error // the first load failed: Run returns this
	cbPanic     error // a callback panicked: Run returns this, ready or not
	panicOnce   sync.Once
	runReturned atomic.Bool
}

var (
	mu      sync.Mutex
	started bool
	cur     *state
)

func current() *state {
	mu.Lock()
	defer mu.Unlock()
	return cur
}

// askCanClose is the single place that calls the user's CanClose.
func (s *state) askCanClose() bool {
	if s.forceClose || s.opts.CanClose == nil {
		return true
	}
	return s.opts.CanClose()
}

// shouldTerminate is applicationShouldTerminate:. When the window is still open
// (Cmd-Q, Dock > Quit) CanClose is asked; when the window already closed it was
// asked in windowShouldClose: and is not asked again.
//
// On yes, the reply is still Cancel: we do not let AppKit call exit(), we stop
// the run loop instead, so that Run returns and the caller can clean up (lock
// file, log) and exit 0 itself. A watchdog exits anyway if Run does not return.
func (s *state) shouldTerminate() uint {
	if !s.windowGone && !s.askCanClose() {
		return nsTerminateCancel
	}
	s.stopLoop()
	return nsTerminateCancel
}

// stopLoop ends [NSApp run], and first closes the window (forced: whoever got
// here has already asked CanClose or decided), so that no path leaves a window
// on screen once Run is about to return: Cmd-Q, Dock > Quit, Close(), a failed
// first load. Main thread.
// - (void)stop:(id)sender;  https://developer.apple.com/documentation/appkit/nsapplication/stop(_:)
// Apple: it "sets a flag that the app checks only after it finishes dispatching
// an actual event object"; "calling this method from a timer or run-loop observer
// routine wouldn't stop the run loop because they don't result in the posting of
// an NSEvent". A dispatch block is such a case, so an application-defined event
// is posted right after to make the loop wake up and look at the flag.
//
// The package never exits the process. If the loop still does not stop within
// 3 s, Options.OnStuck is called (from its own goroutine): [NSApp run] occupies
// the main thread and cannot be unwound from outside, so Run cannot be made to
// return; the caller runs its orderly quit (sign-in revoked, lock released) with
// a short limit and then exits itself.
func (s *state) stopLoop() {
	if s.stopping {
		return
	}
	s.stopping = true
	s.forceClose = true
	if s.window != 0 && !s.windowGone {
		// - (void)close;  no windowShouldClose:, but windowWillClose: is sent. While
		// stopping, the last window closing does not ask AppKit to terminate again.
		s.window.Send(sel("close"))
	}
	s.app.Send(sel("stop:"), objc.ID(0))
	// + (NSEvent *)otherEventWithType:(NSEventType)type
	//       location:(NSPoint)location modifierFlags:(NSEventModifierFlags)flags
	//       timestamp:(NSTimeInterval)time windowNumber:(NSInteger)wNum
	//       context:(NSGraphicsContext *)context subtype:(short)subtype
	//       data1:(NSInteger)d1 data2:(NSInteger)d2;
	// https://developer.apple.com/documentation/appkit/nsevent/otherevent(with:location:modifierflags:timestamp:windownumber:context:subtype:data1:data2:)
	ev := wakeEvent()
	// - (void)postEvent:(NSEvent *)event atStart:(BOOL)flag;
	s.app.Send(sel("postEvent:atStart:"), ev, true)

	go func() {
		time.Sleep(3 * time.Second)
		if s.runReturned.Load() {
			return
		}
		if s.opts.OnStuck != nil {
			s.opts.OnStuck()
			return
		}
		fmt.Fprintln(os.Stderr, "window: the run loop did not stop")
	}()
}

// wakeEvent builds the application-defined event that wakes the loop after
// stop:. Integer args: self, _cmd, type, flags, windowNumber, context, subtype,
// data1, data2 = 9: on arm64 the 9th goes on the stack (8 bytes, no packing
// problem); on amd64 the last three go on the stack (8 bytes each). The NSPoint
// and the timestamp travel in float registers. SelfTest builds one as well.
func wakeEvent() objc.ID {
	return class("NSEvent").Send(
		sel("otherEventWithType:location:modifierFlags:timestamp:windowNumber:context:subtype:data1:data2:"),
		nsEventTypeApplicationDefined, cgPoint{0, 0}, uint(0), float64(0), 0, objc.ID(0), int16(0), 0, 0)
}

// ready calls OnReady once. Main thread only.
func (s *state) ready() {
	if s.readyDone || s.stopping {
		return
	}
	s.readyDone = true // also without an OnReady: the first-page timer must see a page that loaded
	s.opts.logf("window: page loaded")
	if s.opts.OnReady != nil {
		s.opts.OnReady()
	}
}

// front brings the window to the front. Main thread only.
func (s *state) front() {
	if s.window == 0 || s.windowGone {
		return
	}
	// - (BOOL)isMiniaturized;  - (void)deminiaturize:(id)sender;
	if objc.Send[bool](s.window, sel("isMiniaturized")) {
		s.window.Send(sel("deminiaturize:"), objc.ID(0))
	}
	// - (void)activateIgnoringOtherApps:(BOOL)flag;  (macOS 10.6+, "will be
	// deprecated in a future release" per Apple's metadata for SDK 27.0; still
	// works). With YES the app activates "regardless" of the app in front.
	// https://developer.apple.com/documentation/appkit/nsapplication/activate(ignoringotherapps:)
	// The replacement, -[NSApplication activate] (macOS 14+), is "cooperative":
	// "calling this method doesn't guarantee app activation". For a second
	// double-click Launch Services activates us itself, so the forced variant is
	// only used for our own Front() (the --front-after test).
	s.app.Send(sel("activateIgnoringOtherApps:"), true)
	// - (void)makeKeyAndOrderFront:(id)sender;
	s.window.Send(sel("makeKeyAndOrderFront:"), objc.ID(0))
}

// ---- Public API ----

// Front brings the window (and the application) to the front from any
// goroutine. It does nothing when no window is open.
func Front() {
	s := current()
	if s == nil {
		return
	}
	onMain(func() { s.front() })
}

// Close closes the window and ends Run, from any goroutine, without asking
// CanClose (the program decided to end).
func Close() {
	s := current()
	if s == nil {
		return
	}
	onMain(func() { s.stopLoop() })
}

// Confirm shows a modal two-button alert on the main thread and reports whether
// the yes button was pressed. It is for use inside CanClose, which runs on the
// main thread. The no button is added first: it is the default one (Return), so
// Return alone never takes the step that cannot be taken back.
// NSAlert: alloc/init; setMessageText:; setInformativeText:; addButtonWithTitle:
// (the first added is the default button); runModal returns NSModalResponse
// (NSInteger), NSAlertFirstButtonReturn == 1000, second 1001. The app is
// activated first, or the alert can open behind another program.
// https://developer.apple.com/documentation/appkit/nsalert
func Confirm(message, detail, yes, no string) bool {
	if ensureInit() != nil {
		return true
	}
	if app := class("NSApplication").Send(sel("sharedApplication")); app != 0 {
		app.Send(sel("activateIgnoringOtherApps:"), true)
	}
	alert := class("NSAlert").Send(sel("alloc")).Send(sel("init"))
	defer alert.Send(sel("release"))
	alert.Send(sel("setMessageText:"), nsstr(message))
	alert.Send(sel("setInformativeText:"), nsstr(detail))
	alert.Send(sel("addButtonWithTitle:"), nsstr(no))
	alert.Send(sel("addButtonWithTitle:"), nsstr(yes))
	return objc.Send[int](alert, sel("runModal")) == nsAlertFirstButtonReturn+1
}

// Run creates the window, loads opts.URL and runs AppKit's event loop until the
// window is closed or the application quits. It returns nil after a normal end
// and an error (before any window is shown) when the window cannot be made, so
// that the caller can fall back to the browser. Call it from the main goroutine,
// once per process.
func Run(opts Options) error {
	opts.setDefaults()
	if err := ensureInit(); err != nil {
		return err
	}
	if pthreadMainNP() != 1 {
		return fmt.Errorf("window: Run must be called on the main thread (the main goroutine)")
	}
	u, err := url.Parse(opts.URL)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return fmt.Errorf("window: unusable URL (the address is not logged: it holds a start code)")
	}
	mu.Lock()
	if started {
		mu.Unlock()
		return fmt.Errorf("window: Run was already called in this process")
	}
	started = true
	mu.Unlock()

	// Setup and the run loop share one pool owned by this function.
	pool := class("NSAutoreleasePool").Send(sel("alloc")).Send(sel("init"))
	defer pool.Send(sel("drain"))

	s := &state{opts: opts}
	if err := s.build(); err != nil {
		return err
	}
	mu.Lock()
	cur = s
	mu.Unlock()

	// - (void)run;  https://developer.apple.com/documentation/appkit/nsapplication/run()
	// Sends finishLaunching (-> applicationDidFinishLaunching:) and then loops
	// until stop: or terminate:.
	// The first page must load in time (the same limit as the Windows backend's
	// first-page timer): a load that hangs, or ends with a code loadFailed
	// ignores, would otherwise leave a blank window and no fallback. The timer
	// fires on the main thread; if the window is not ready by then it is closed
	// and Run returns an error, so the browser takes over.
	time.AfterFunc(firstLoadTimeout, func() {
		onMain(func() {
			if !s.runReturned.Load() && !s.readyDone && !s.stopping {
				s.loadErr = fmt.Errorf("window: the first page did not load in time")
				s.stopLoop()
			}
		})
	})
	s.app.Send(sel("run"))
	s.runReturned.Store(true)
	if s.window != 0 && !s.windowGone { // whatever ended the loop: nothing stays on screen
		s.window.Send(sel("close"))
	}

	mu.Lock()
	cur = nil
	mu.Unlock()
	if s.cbPanic != nil {
		return s.cbPanic
	}
	if s.loadErr != nil && !s.readyDone {
		return s.loadErr
	}
	return nil
}

// activationPolicy reads NSApp's current policy. Main thread.
func (s *state) activationPolicy() int {
	// @property(readonly) NSApplicationActivationPolicy activationPolicy;  (NSInteger)
	// https://developer.apple.com/documentation/appkit/nsapplication/activationpolicy()
	return objc.Send[int](s.app, sel("activationPolicy"))
}

// build makes the application, menus, web view and window. Main thread.
func (s *state) build() error {
	o := s.opts

	// + (NSApplication *)sharedApplication;  creates NSApp.
	s.app = class("NSApplication").Send(sel("sharedApplication"))
	if s.app == 0 {
		return fmt.Errorf("window: NSApplication unavailable")
	}
	// Regular = Dock icon + menu bar. A program started from a .app bundle is
	// already regular when sharedApplication returns, and AppKit (seen on
	// macOS 26) answers NO when asked for the policy it already has; a bare
	// binary started from a shell is "prohibited" and must ask. So: ask only
	// when not regular yet, and judge a NO by the policy afterwards. The
	// bundle's Info.plist has no LSUIElement (a test in tools/macapp checks the template).
	if s.activationPolicy() != nsApplicationActivationPolicyRegular {
		// - (BOOL)setActivationPolicy:(NSApplicationActivationPolicy)activationPolicy;
		// https://developer.apple.com/documentation/appkit/nsapplication/setactivationpolicy(_:)
		if !objc.Send[bool](s.app, sel("setActivationPolicy:"), nsApplicationActivationPolicyRegular) &&
			s.activationPolicy() != nsApplicationActivationPolicyRegular {
			return fmt.Errorf("window: could not become a regular application")
		}
	}

	// Delegate. NSApplication.delegate and NSWindow.delegate and WKWebView.UIDelegate
	// are all weak references: s.delegate keeps the (never released) +1 from alloc.
	s.delegate = objc.ID(delegateClass).Send(sel("alloc")).Send(sel("init"))
	if s.delegate == 0 {
		return fmt.Errorf("window: delegate instance")
	}
	s.app.Send(sel("setDelegate:"), s.delegate) // - (void)setDelegate:(id<NSApplicationDelegate>)delegate;

	s.buildMenus(o.Title)

	// WKWebViewConfiguration with the data store chosen by the caller.
	// - (instancetype)init;  @property WKWebsiteDataStore *websiteDataStore;
	// + (WKWebsiteDataStore *)nonPersistentDataStore;  /  + (WKWebsiteDataStore *)defaultDataStore;
	// https://developer.apple.com/documentation/webkit/wkwebsitedatastore/nonpersistent()
	// https://developer.apple.com/documentation/webkit/wkwebviewconfiguration/websitedatastore
	config := class("WKWebViewConfiguration").Send(sel("alloc")).Send(sel("init"))
	if config == 0 {
		return fmt.Errorf("window: WKWebViewConfiguration")
	}
	defer config.Send(sel("release")) // the web view copies the configuration
	store := class("WKWebsiteDataStore")
	if o.PersistentData {
		store = store.Send(sel("defaultDataStore"))
	} else {
		store = store.Send(sel("nonPersistentDataStore"))
	}
	if store == 0 {
		return fmt.Errorf("window: WKWebsiteDataStore")
	}
	config.Send(sel("setWebsiteDataStore:"), store)
	// Safe Browsing: WKPreferences.fraudulentWebsiteWarningEnabled (property
	// isFraudulentWebsiteWarningEnabled, setter below; macOS 10.15+, default
	// YES) makes WebKit check the addresses it loads against a safe-browsing
	// provider's lists (a third party, through Apple). Off: the wizard only
	// loads 127.0.0.1 and the person's own Home Assistant. The selector is
	// looked up first so an older system is skipped without an error.
	// https://developer.apple.com/documentation/webkit/wkpreferences/isfraudulentwebsitewarningenabled
	if prefs := config.Send(sel("preferences")); prefs != 0 && responds(prefs, "setFraudulentWebsiteWarningEnabled:") {
		prefs.Send(sel("setFraudulentWebsiteWarningEnabled:"), false)
		o.logf("window: page checks by a safe-browsing provider off")
	}
	if o.DevTools {
		// KVC key used by wry and others; it raises NSUndefinedKeyException if a
		// future WebKit removes it, which is why it sits behind DevTools only.
		prefs := config.Send(sel("preferences"))
		prefs.Send(sel("setValue:forKey:"),
			class("NSNumber").Send(sel("numberWithBool:"), true), nsstr("developerExtrasEnabled"))
	}

	// WKWebView: - (instancetype)initWithFrame:(CGRect)frame configuration:(WKWebViewConfiguration *)configuration;
	// https://developer.apple.com/documentation/webkit/wkwebview/init(frame:configuration:)
	// Struct argument by value (see the header comment). The frame is
	// irrelevant: as a window's contentView it is resized to the content area.
	mask := uint(nsWindowStyleMaskTitled | nsWindowStyleMaskClosable |
		nsWindowStyleMaskMiniaturizable | nsWindowStyleMaskResizable)
	if o.Width <= 0 || o.Height <= 0 {
		// The work area of the screen (points): visibleFrame leaves out the menu bar and the Dock.
		wa, tb := workArea(mask)
		o.Width, o.Height = initialContentSize(int(wa.Size.Width), int(wa.Size.Height), o.MinWidth, o.MinHeight, 0, tb)
		o.logf("window: opens at %dx%d points on a work area of %.0fx%.0f", o.Width, o.Height, wa.Size.Width, wa.Size.Height)
	}
	frame := cgRect{cgPoint{0, 0}, cgSize{float64(o.Width), float64(o.Height)}}
	s.webView = class("WKWebView").Send(sel("alloc")).Send(sel("initWithFrame:configuration:"), frame, config)
	if s.webView == 0 {
		return fmt.Errorf("window: WKWebView could not be created")
	}
	// - (void)setUIDelegate:(id<WKUIDelegate>)UIDelegate;  (weak)
	s.webView.Send(sel("setUIDelegate:"), s.delegate)
	// - (void)setNavigationDelegate:(id<WKNavigationDelegate>)navigationDelegate;  (weak)
	s.webView.Send(sel("setNavigationDelegate:"), s.delegate)
	// - (void)setAutoresizingMask:(NSAutoresizingMaskOptions)mask;
	s.webView.Send(sel("setAutoresizingMask:"), uint(nsViewWidthHeightSizable))
	if o.DevTools && responds(s.webView, "setInspectable:") {
		// macOS 13.3+: - (void)setInspectable:(BOOL)inspectable;
		s.webView.Send(sel("setInspectable:"), true)
	}

	// NSWindow: - (instancetype)initWithContentRect:(NSRect)contentRect
	//   styleMask:(NSWindowStyleMask)style backing:(NSBackingStoreType)backingStoreType
	//   defer:(BOOL)flag;
	// https://developer.apple.com/documentation/appkit/nswindow/init(contentrect:stylemask:backing:defer:)
	// NSRect by value (arm64: d0-d3; amd64: stack), then two NSUInteger and a BOOL.
	rect := cgRect{cgPoint{0, 0}, cgSize{float64(o.Width), float64(o.Height)}}
	s.window = class("NSWindow").Send(sel("alloc")).Send(
		sel("initWithContentRect:styleMask:backing:defer:"), rect, mask, uint(nsBackingStoreBuffered), false)
	if s.window == 0 {
		return fmt.Errorf("window: NSWindow could not be created")
	}
	// - (void)setReleasedWhenClosed:(BOOL)flag;  Apple: "Swift and ARC clients need
	// to set this property to NO to avoid releasing the window too many times";
	// we are not an ARC client, but we keep our own +1, so the same applies.
	// https://developer.apple.com/documentation/appkit/nswindow/isreleasedwhenclosed
	s.window.Send(sel("setReleasedWhenClosed:"), false)
	s.window.Send(sel("setTitle:"), nsstr(o.Title)) // - (void)setTitle:(NSString *)title;
	s.window.Send(sel("setDelegate:"), s.delegate)  // weak
	// - (void)setContentMinSize:(NSSize)size;  NSSize by value (xmm0/xmm1 or d0/d1).
	// https://developer.apple.com/documentation/appkit/nswindow/contentminsize
	s.window.Send(sel("setContentMinSize:"), cgSize{float64(o.MinWidth), float64(o.MinHeight)})
	s.window.Send(sel("setContentView:"), s.webView) // - (void)setContentView:(NSView *)contentView;
	s.window.Send(sel("center"))                     // - (void)center;  (slightly above middle, as the HIG wants)

	// Load: + (instancetype)requestWithURL:(NSURL *)URL;  - (WKNavigation *)loadRequest:(NSURLRequest *)request;
	// https://developer.apple.com/documentation/webkit/wkwebview/load(_:)
	nsurl := class("NSURL").Send(sel("URLWithString:"), nsstr(o.URL))
	if nsurl == 0 {
		return fmt.Errorf("window: NSURL rejected the address (not logged: it holds a start code)")
	}
	req := class("NSURLRequest").Send(sel("requestWithURL:"), nsurl)
	s.webView.Send(sel("loadRequest:"), req)

	// - (void)makeKeyAndOrderFront:(id)sender;  (activation happens in
	// applicationDidFinishLaunching:, because [NSApp run] has not started yet.)
	s.window.Send(sel("makeKeyAndOrderFront:"), objc.ID(0))
	return nil
}

// buildMenus makes the main menu: application menu, Edit menu, Window menu.
// Without the Edit menu, Cmd-C / Cmd-V / Cmd-A / Cmd-Z have no menu item to
// match, and AppKit only delivers key equivalents through menu items: a
// WKWebView then never sees them.
// NSMenuItem: - (instancetype)initWithTitle:(NSString *)string action:(SEL)selector
//
//	keyEquivalent:(NSString *)charCode;  nil target = first responder chain, so
//	cut:/copy:/paste:/selectAll:/undo:/redo: reach the WKWebView (which implements them).
//
// https://developer.apple.com/documentation/appkit/nsmenuitem/init(title:action:keyequivalent:)
// https://developer.apple.com/documentation/appkit/nsmenuitem/keyequivalentmodifiermask
func (s *state) buildMenus(appName string) {
	mainMenu := class("NSMenu").Send(sel("alloc")).Send(sel("init"))

	// Application menu. The title of the first menu is replaced by the system with
	// the bundle's CFBundleName (bare binary: the process name).
	appMenu := s.submenu(mainMenu, appName)
	addItem(appMenu, "Hide "+appName, "hide:", "h", nsEventModifierFlagCommand)
	appMenu.Send(sel("addItem:"), class("NSMenuItem").Send(sel("separatorItem")))
	addItem(appMenu, "Quit "+appName, "terminate:", "q", nsEventModifierFlagCommand)

	edit := s.submenu(mainMenu, "Edit")
	addItem(edit, "Undo", "undo:", "z", nsEventModifierFlagCommand)
	addItem(edit, "Redo", "redo:", "z", nsEventModifierFlagCommand|nsEventModifierFlagShift)
	edit.Send(sel("addItem:"), class("NSMenuItem").Send(sel("separatorItem")))
	addItem(edit, "Cut", "cut:", "x", nsEventModifierFlagCommand)
	addItem(edit, "Copy", "copy:", "c", nsEventModifierFlagCommand)
	addItem(edit, "Paste", "paste:", "v", nsEventModifierFlagCommand)
	addItem(edit, "Select All", "selectAll:", "a", nsEventModifierFlagCommand)

	win := s.submenu(mainMenu, "Window")
	addItem(win, "Minimize", "performMiniaturize:", "m", nsEventModifierFlagCommand)
	addItem(win, "Close", "performClose:", "w", nsEventModifierFlagCommand)

	// - (void)setMainMenu:(NSMenu *)mainMenu;  https://developer.apple.com/documentation/appkit/nsapplication/mainmenu
	s.app.Send(sel("setMainMenu:"), mainMenu)
	// - (void)setWindowsMenu:(NSMenu *)menu;  lets AppKit list windows in it.
	s.app.Send(sel("setWindowsMenu:"), s.lastSub)
}

// submenu adds a titled top-level menu to mainMenu and returns its NSMenu.
// - (instancetype)initWithTitle:(NSString *)title;  - (void)setSubmenu:(NSMenu *)menu;
func (s *state) submenu(mainMenu objc.ID, title string) objc.ID {
	top := class("NSMenuItem").Send(sel("alloc")).Send(sel("init"))
	mainMenu.Send(sel("addItem:"), top)
	m := class("NSMenu").Send(sel("alloc")).Send(sel("initWithTitle:"), nsstr(title))
	top.Send(sel("setSubmenu:"), m)
	s.lastSub = m
	return m
}

func addItem(menu objc.ID, title, action, key string, mods uint) {
	item := class("NSMenuItem").Send(sel("alloc")).Send(
		sel("initWithTitle:action:keyEquivalent:"), nsstr(title), sel(action), nsstr(key))
	// - (void)setKeyEquivalentModifierMask:(NSEventModifierFlags)mask;
	item.Send(sel("setKeyEquivalentModifierMask:"), mods)
	menu.Send(sel("addItem:"), item) // the menu retains it
	item.Send(sel("release"))
}

// workArea returns the visible frame of the main screen in points (the screen area without
// the menu bar and the Dock) and the height of the title bar for a window with this style.
// - (NSRect)visibleFrame;  returns a 32-byte struct: d0-d3 on arm64, stret on amd64 (as
// -[NSWindow frame] in SelfTest). + (NSScreen *)mainScreen.
// https://developer.apple.com/documentation/appkit/nsscreen/visibleframe
// The title bar height comes from the class method
// + (NSRect)frameRectForContentRect:(NSRect)cRect styleMask:(NSWindowStyleMask)style;
// https://developer.apple.com/documentation/appkit/nswindow/framerect(forcontentrect:stylemask:)
// Falls back to a 1280x720 area and a 28-point title bar if the system gives nothing.
func workArea(mask uint) (cgRect, int) {
	wa := cgRect{cgPoint{0, 0}, cgSize{1280, 720}}
	if scr := class("NSScreen").Send(sel("mainScreen")); scr != 0 {
		if vf := objc.Send[cgRect](scr, sel("visibleFrame")); vf.Size.Width > 0 && vf.Size.Height > 0 {
			wa = vf
		}
	}
	tb := 28
	fr := objc.Send[cgRect](class("NSWindow"), sel("frameRectForContentRect:styleMask:"),
		cgRect{cgPoint{0, 0}, cgSize{100, 100}}, mask)
	if d := int(fr.Size.Height) - 100; d > 0 && d < 200 {
		tb = d
	}
	return wa, tb
}

// ---- SelfTest: the struct paths without a window on screen ----

// SelfTest checks, on the real machine, the most crash-prone part of this
// package: NSRect/NSSize passed by value, and NSRect returned (the stret path
// on amd64). It creates an NSWindow that is never shown. Call it on the main
// thread (from main, before or instead of Run).
func SelfTest() (string, error) {
	if err := ensureInit(); err != nil {
		return "", err
	}
	if pthreadMainNP() != 1 {
		return "", fmt.Errorf("SelfTest must run on the main thread")
	}
	pool := class("NSAutoreleasePool").Send(sel("alloc")).Send(sel("init"))
	defer pool.Send(sel("drain"))
	class("NSApplication").Send(sel("sharedApplication"))

	rect := cgRect{cgPoint{100, 200}, cgSize{640, 480}}
	mask := uint(nsWindowStyleMaskTitled | nsWindowStyleMaskClosable | nsWindowStyleMaskResizable)
	w := class("NSWindow").Send(sel("alloc")).Send(
		sel("initWithContentRect:styleMask:backing:defer:"), rect, mask, uint(nsBackingStoreBuffered), false)
	if w == 0 {
		return "", fmt.Errorf("NSWindow is nil")
	}
	w.Send(sel("setReleasedWhenClosed:"), false)
	w.Send(sel("setContentMinSize:"), cgSize{321, 123})

	// - (NSRect)frame;  returns a 32-byte struct: d0-d3 on arm64, stret on amd64.
	frame := objc.Send[cgRect](w, sel("frame"))
	// - (NSRect)contentRectForFrameRect:(NSRect)frameRect;  struct in AND out.
	content := objc.Send[cgRect](w, sel("contentRectForFrameRect:"), frame)
	// - (NSSize)contentMinSize;  16-byte struct return (registers on both).
	min := objc.Send[cgSize](w, sel("contentMinSize"))
	w.Send(sel("release"))

	// The nine-argument event call that every close depends on (stopLoop): built,
	// never posted. - (NSEventType)type; - (short)subtype;
	ev := wakeEvent()
	if ev == 0 {
		return "", fmt.Errorf("the wake-up event is nil")
	}
	if et := objc.Send[uint](ev, sel("type")); et != nsEventTypeApplicationDefined {
		return "", fmt.Errorf("wake-up event has type %d, want %d", et, nsEventTypeApplicationDefined)
	}

	// The work area and the title bar height: struct returns, and a struct argument with a
	// struct return (the class method), on this architecture.
	wa, tb := workArea(uint(nsWindowStyleMaskTitled | nsWindowStyleMaskClosable |
		nsWindowStyleMaskMiniaturizable | nsWindowStyleMaskResizable))
	if wa.Size.Width < 200 || wa.Size.Height < 200 || tb < 10 || tb > 100 {
		return "", fmt.Errorf("work area %+v title bar %d do not look like a screen", wa, tb)
	}
	// The file chooser: the delegate answers the selector, and an NSOpenPanel takes the settings
	// (never shown).
	if !objc.Send[bool](objc.ID(delegateClass), sel("instancesRespondToSelector:"), sel("webView:runOpenPanelWithParameters:initiatedByFrame:completionHandler:")) {
		return "", fmt.Errorf("the delegate does not answer the open panel selector")
	}
	op := class("NSOpenPanel").Send(sel("openPanel"))
	if op == 0 {
		return "", fmt.Errorf("NSOpenPanel is nil")
	}
	op.Send(sel("setAllowsMultipleSelection:"), true)
	if !objc.Send[bool](op, sel("allowsMultipleSelection")) {
		return "", fmt.Errorf("NSOpenPanel did not keep allowsMultipleSelection")
	}
	msg := fmt.Sprintf("arch=%s frame=%+v content=%+v contentMinSize=%+v workArea=%+v titleBar=%d", runtime.GOARCH, frame, content, min, wa, tb)
	if content.Size != (cgSize{640, 480}) || content.Origin != (cgPoint{100, 200}) {
		return msg, fmt.Errorf("content rect should be {100 200 640 480}")
	}
	if min != (cgSize{321, 123}) {
		return msg, fmt.Errorf("contentMinSize should be {321 123}")
	}
	if frame.Size.Width != 640 || frame.Size.Height <= 480 {
		return msg, fmt.Errorf("frame width should be 640 and height more than 480 (title bar)")
	}
	return msg, nil
}
