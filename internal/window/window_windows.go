//go:build windows

package window

// The Windows backend: a Win32 window of our own holding a WebView2 control, made
// without cgo (golang.org/x/sys/windows for Win32, the vendored binding's pkg/edge
// for the controller, raw COM vtable calls for what pkg/edge does not wrap).
//
// Read third_party/go-webview2/PATCHES.md first.
// The traps this file works around, all met for real in the prototype:
//
//   - pkg/webview2 of the binding panics at program start (a handler with a string
//     parameter); it is never imported (a test enforces it). Event handlers are made
//     by hand (comHandler) and registered with raw vtable calls.
//   - Embed() pumps messages itself until the controller exists and can spin forever
//     when the environment fails: the runtime is looked for first, an error callback
//     and a start-up timer both leave the pump, and a panic becomes an error.
//   - A data folder that cannot be created makes WebView2 itself show a modal dialog
//     that outlives this process: the folder is created and proven writable first.
//   - Every Win32 call and every WebView2 call stays on the one OS thread that runs
//     main (LockOSThread in init). Other goroutines only PostMessage.

import (
	_ "embed"
	"errors"
	"fmt"
	"math"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unsafe"

	"github.com/wailsapp/go-webview2/pkg/edge"
	"github.com/wailsapp/go-webview2/webviewloader"
	"golang.org/x/sys/windows"
)

//go:embed icon.ico
var iconICO []byte

func init() {
	// Pins main() to the main OS thread: init runs on the main goroutine.
	runtime.LockOSThread()
}

// ---- Win32 plumbing ----

var (
	user32   = windows.NewLazySystemDLL("user32.dll")
	shell32  = windows.NewLazySystemDLL("shell32.dll")
	kernel32 = windows.NewLazySystemDLL("kernel32.dll")

	pRegisterClassExW              = user32.NewProc("RegisterClassExW")
	pCreateWindowExW               = user32.NewProc("CreateWindowExW")
	pDefWindowProcW                = user32.NewProc("DefWindowProcW")
	pGetMessageW                   = user32.NewProc("GetMessageW")
	pTranslateMessage              = user32.NewProc("TranslateMessage")
	pDispatchMessageW              = user32.NewProc("DispatchMessageW")
	pPostQuitMessage               = user32.NewProc("PostQuitMessage")
	pPostMessageW                  = user32.NewProc("PostMessageW")
	pPeekMessageW                  = user32.NewProc("PeekMessageW")
	pDestroyWindow                 = user32.NewProc("DestroyWindow")
	pShowWindow                    = user32.NewProc("ShowWindow")
	pSetForegroundWindow           = user32.NewProc("SetForegroundWindow")
	pIsIconic                      = user32.NewProc("IsIconic")
	pSetWindowPos                  = user32.NewProc("SetWindowPos")
	pAdjustWindowRectExForDpi      = user32.NewProc("AdjustWindowRectExForDpi") // Windows 10 1607 and later
	pAdjustWindowRectEx            = user32.NewProc("AdjustWindowRectEx")
	pLoadCursorW                   = user32.NewProc("LoadCursorW")
	pSendMessageW                  = user32.NewProc("SendMessageW")
	pSetTimer                      = user32.NewProc("SetTimer")
	pKillTimer                     = user32.NewProc("KillTimer")
	pGetDpiForSystem               = user32.NewProc("GetDpiForSystem")
	pGetCursorPos                  = user32.NewProc("GetCursorPos")
	pMonitorFromPoint              = user32.NewProc("MonitorFromPoint")
	pGetMonitorInfoW               = user32.NewProc("GetMonitorInfoW")
	pGetDpiForMonitor              = windows.NewLazySystemDLL("shcore.dll").NewProc("GetDpiForMonitor")
	pSetProcessDpiAwarenessContext = user32.NewProc("SetProcessDpiAwarenessContext")
	pSystemParametersInfoW         = user32.NewProc("SystemParametersInfoW")
	pCreateIconFromResourceEx      = user32.NewProc("CreateIconFromResourceEx")
	pKeybdEvent                    = user32.NewProc("keybd_event")
	pFlashWindowEx                 = user32.NewProc("FlashWindowEx")
	pShellExecuteW                 = shell32.NewProc("ShellExecuteW")
	pGetModuleHandleW              = kernel32.NewProc("GetModuleHandleW")
)

const (
	wmDestroy       = 0x0002
	wmMove          = 0x0003
	wmMoving        = 0x0216
	wmDpiChanged    = 0x02E0
	sizeMinimized   = 1 // WM_SIZE wParam SIZE_MINIMIZED; SIZE_RESTORED is 0, SIZE_MAXIMIZED 2
	wmSize          = 0x0005
	wmSetFocus      = 0x0007
	wmClose         = 0x0010
	wmQuit          = 0x0012
	wmGetMinMaxInfo = 0x0024
	wmSetIcon       = 0x0080
	wmTimer         = 0x0113
	wmApp           = 0x8000
	wmFront         = wmApp + 1
	wmForceClose    = wmApp + 2

	wsOverlappedWindow = 0x00CF0000
	swShow             = 5
	swRestore          = 9
	idcArrow           = 32512
	spiGetWorkArea     = 0x0030
	hwndTopmost        = ^uintptr(0) // -1
	hwndNoTopmost      = ^uintptr(1) // -2
	swpNoMove          = 0x2
	swpNoSize          = 0x1
	swpShowWindow      = 0x40
	swpNoZOrder        = 0x4
	swpNoActivate      = 0x10

	timerStart    = 1 // the web view must be up in time
	timerFirstNav = 2 // the first page must load in time
	startTimeout  = 20 * time.Second
	firstTimeout  = 20 * time.Second
	stuckAfter    = 3 * time.Second

	webErrorOperationCanceled = 14 // COREWEBVIEW2_WEB_ERROR_STATUS_OPERATION_CANCELED
)

type wndClassEx struct {
	Size, Style                        uint32
	WndProc                            uintptr
	ClsExtra, WndExtra                 int32
	Instance, Icon, Cursor, Background uintptr
	MenuName, ClassName                *uint16
	IconSm                             uintptr
}
type point struct{ X, Y int32 }
type monitorInfo struct {
	Size          uint32
	Monitor, Work rect
	Flags         uint32
}
type rect struct{ L, T, R, B int32 }
type minMaxInfo struct{ Reserved, MaxSize, MaxPos, MinTrack, MaxTrack point }
type flashInfo struct {
	Size    uint32
	Hwnd    uintptr
	Flags   uint32
	Count   uint32
	Timeout uint32
}
type msg struct {
	Hwnd    uintptr
	Message uint32
	WParam  uintptr
	LParam  uintptr
	Time    uint32
	Pt      point
}

// ptr turns an address that Windows (or COM) handed over into a typed pointer.
// This is the one place `go vet` is quiet on purpose: a direct unsafe.Pointer(uintptr)
// conversion is what its unsafeptr check refuses, and every such address here is
// either memory owned by Windows or a Go object we gave to Windows ourselves
// (handlers: never moved by the collector, kept reachable in win.handlers).
func ptr[T any](addr uintptr) *T {
	return (*T)(*(*unsafe.Pointer)(unsafe.Pointer(&addr)))
}

// vcall calls slot n of the COM object at obj (this pointer first).
func vcall(obj uintptr, slot int, a ...uintptr) uintptr {
	vt := *ptr[uintptr](obj)
	fn := *ptr[uintptr](vt + uintptr(slot)*unsafe.Sizeof(uintptr(0)))
	hr, _, _ := edge.ComProc(fn).Call(append([]uintptr{obj}, a...)...)
	return hr
}

// ---- the window ----

type win struct {
	o Options

	hwnd atomic.Uintptr
	dpi  uint32
	cr   *edge.Chromium
	wv   uintptr // raw ICoreWebView2*

	startErr    error
	timedOut    bool
	failure     error // set when the first page could not be shown
	ready       bool
	closing     atomic.Bool // closed by the person or by Close(): Run returns nil
	ctrlClosed  bool
	c3          *edge.ICoreWebView2Controller3 // kept from after Embed until the controller closes; nil when the runtime lacks it
	scaleFailed bool                           // a failed scale call is logged once

	handlers []*comHandler
}

var (
	cur         atomic.Pointer[win] // one window per process; the wndproc finds it here
	stuckOnce   sync.Once
	runReturned atomic.Bool
	wndProcPtr  = windows.NewCallback(wndProc)
)

// Front brings the window to the front, from any goroutine; nothing happens when no
// window is open.
func Front() {
	if w := cur.Load(); w != nil {
		if h := w.hwnd.Load(); h != 0 {
			pPostMessageW.Call(h, wmFront, 0, 0)
		}
	}
}

// Close ends Run without asking CanClose, from any goroutine. If the loop does not
// stop within 3 s, OnStuck is called (once); the package never exits the process.
func Close() {
	w := cur.Load()
	if w == nil {
		return
	}
	h := w.hwnd.Load()
	if h == 0 {
		return
	}
	pPostMessageW.Call(h, wmForceClose, 0, 0)
	stuckOnce.Do(func() {
		time.AfterFunc(stuckAfter, func() {
			if runReturned.Load() {
				return
			}
			if w.o.OnStuck != nil {
				w.o.OnStuck()
			}
		})
	})
}

// SelfTest is only for macOS.
func SelfTest() (string, error) { return "", ErrUnsupported }

// Run shows the window and blocks until it is closed. See the package comment.
func Run(opts Options) (err error) {
	opts.setDefaults()
	w := &win{o: opts}
	defer func() {
		if r := recover(); r != nil {
			// A panic in our own code (not inside a COM callback, which the guards
			// below catch) becomes an error, and nothing stays on screen.
			w.teardown()
			err = fmt.Errorf("window: internal error: %v", r)
		}
	}()
	if !httpAddress(opts.URL) {
		return errors.New("window: the address to show is not an http or https address")
	}

	// 1. The data folder, before WebView2 is started: if WebView2 cannot make it, it shows a
	//    modal dialog that outlives this process.
	if err := prepareDataDir(opts.DataDir); err != nil {
		return err
	}

	// 2. Is there a runtime at all? (Embed() can spin forever without one.)
	ver, verr := webviewloader.GetAvailableCoreWebView2BrowserVersionString("")
	if verr != nil || ver == "" {
		return fmt.Errorf("%w: the WebView2 runtime is not installed", ErrUnsupported)
	}
	opts.logf("window: WebView2 runtime %s", ver)

	// 3. DPI awareness: the manifest in the .syso declares per-monitor v2 (winres/winres.json);
	//    this call is the same for a build without it and is refused harmlessly otherwise.
	if pSetProcessDpiAwarenessContext.Find() == nil { // Windows 10 1607 and later; missing on older ones
		pSetProcessDpiAwarenessContext.Call(^uintptr(3)) // DPI_AWARENESS_CONTEXT_PER_MONITOR_AWARE_V2 = -4
	}
	// The screen the window opens on: the monitor under the cursor (the person just clicked
	// or started the program there), else the primary one. Pixels and its DPI.
	wa, dpi := workAreaAndDPI()
	w.dpi = dpi
	toPx := func(v int) int32 { return int32(v * int(w.dpi) / 96) }
	toUnits := func(v int32) int { return int(int64(v) * 96 / int64(w.dpi)) }

	// 4. The window, centred in the work area of the primary monitor, clamped to it.
	inst, _, _ := pGetModuleHandleW.Call(0)
	cls, _ := windows.UTF16PtrFromString("PlainHomeAIConnectorWindow")
	cur0, _, _ := pLoadCursorW.Call(0, idcArrow)
	bigIcon, smallIcon := iconFromICO(iconICO, 32*int(w.dpi)/96), iconFromICO(iconICO, 16*int(w.dpi)/96)
	wc := wndClassEx{WndProc: wndProcPtr, Instance: inst, Cursor: cur0, ClassName: cls, Icon: bigIcon, IconSm: smallIcon}
	wc.Size = uint32(unsafe.Sizeof(wc))
	if r, _, e := pRegisterClassExW.Call(uintptr(unsafe.Pointer(&wc))); r == 0 {
		return fmt.Errorf("window: RegisterClassExW: %v", e)
	}
	// the non-client size (borders, title bar) at this DPI, in pixels
	ncW, ncH := nonClient(w.dpi)
	cw, ch := opts.Width, opts.Height
	if cw <= 0 || ch <= 0 {
		cw, ch = initialContentSize(toUnits(wa.R-wa.L), toUnits(wa.B-wa.T), opts.MinWidth, opts.MinHeight, toUnits(ncW), toUnits(ncH))
	}
	ow, oh := toPx(cw)+ncW, toPx(ch)+ncH
	ow, oh = min(ow, wa.R-wa.L), min(oh, wa.B-wa.T)
	opts.logf("window: opens at %dx%d (96-dpi units) on a work area of %dx%d pixels at %d dpi", cw, ch, wa.R-wa.L, wa.B-wa.T, w.dpi)
	x, y := wa.L+(wa.R-wa.L-ow)/2, wa.T+(wa.B-wa.T-oh)/2
	title, _ := windows.UTF16PtrFromString(opts.Title)
	cur.Store(w)
	defer func() { runReturned.Store(true); cur.Store(nil) }()
	hwnd, _, e := pCreateWindowExW.Call(0, uintptr(unsafe.Pointer(cls)), uintptr(unsafe.Pointer(title)),
		wsOverlappedWindow, uintptr(x), uintptr(y), uintptr(ow), uintptr(oh), 0, 0, inst, 0)
	if hwnd == 0 {
		return fmt.Errorf("window: CreateWindowExW: %v", e)
	}
	w.hwnd.Store(hwnd)
	if bigIcon != 0 {
		pSendMessageW.Call(hwnd, wmSetIcon, 1, bigIcon)
		pSendMessageW.Call(hwnd, wmSetIcon, 0, smallIcon)
	}
	pShowWindow.Call(hwnd, swShow)

	// 5. The web view. Embed pumps messages until the controller exists; the timer and the
	//    error callback both end that pump.
	pSetTimer.Call(hwnd, timerStart, uintptr(startTimeout/time.Millisecond), 0)
	cr := edge.NewChromium()
	cr.DataPath = opts.DataDir
	// Crash dumps stay on this computer: ICoreWebView2EnvironmentOptions3
	// IsCustomCrashReportingEnabled = true means "do not send to Microsoft".
	cr.CustomCrashReporting = true
	args, fromHook := webViewArgs(opts.WebViewArgs)
	cr.AdditionalBrowserArgs = args
	if fromHook {
		opts.logf("window: the web view's browser arguments come from the test hook PLAINHOME_AI_CONNECTOR_TEST_WEBVIEW_ARGS")
	}
	opts.logf("window: web view browser arguments requested: %s", argsForLog(args))
	cr.SetErrorCallback(func(err error) {
		if w.closing.Load() || w.ctrlClosed {
			return // calls that arrive after the close began only fail; not worth a line
		}
		opts.logf("window: web view error: %v", err)
		if !w.ready && w.startErr == nil {
			w.startErr = err
		}
		if !w.ready {
			pPostQuitMessage.Call(0) // leave Embed's pump (the binding no longer exits the process)
		}
	})
	// A page copy button uses the clipboard (read as well as write).
	cr.SetPermission(edge.CoreWebView2PermissionKindClipboardRead, edge.CoreWebView2PermissionStateAllow)
	cr.NavigationCompletedCallback = func(_ *edge.ICoreWebView2, args *edge.ICoreWebView2NavigationCompletedEventArgs) {
		w.guard("navigation completed", func() { w.navigationCompleted(uintptr(unsafe.Pointer(args))) })
	}
	w.cr = cr
	embedded := cr.Embed(hwnd) // patched binding: false when the controller never came up
	pKillTimer.Call(hwnd, timerStart)
	if w.closing.Load() {
		// closed (by the person, or by Close) while Embed pumped: its pump swallowed the quit
		w.teardown()
		return nil
	}
	if !embedded || w.startErr != nil || w.timedOut || cr.GetController() == nil {
		ferr := w.startErr
		if ferr == nil {
			ferr = errors.New("it did not start in time")
		}
		w.teardown()
		return fmt.Errorf("window: web view: %w", ferr)
	}
	cr.Resize()

	// 6. Settings, then the event handlers, then the first page.
	// ICoreWebView2Controller3 once (QueryInterface adds a reference); nil if the runtime lacks it.
	w.c3 = cr.GetController().GetICoreWebView2Controller3()
	w.setRasterizationScale()
	w.applySettings()
	edgeWV, gerr := cr.GetController().GetCoreWebView2()
	if gerr != nil {
		w.teardown()
		return fmt.Errorf("window: GetCoreWebView2: %w", gerr)
	}
	w.wv = uintptr(unsafe.Pointer(edgeWV))
	if err := w.addHandlers(); err != nil {
		w.teardown()
		return err
	}
	if w.closing.Load() {
		w.teardown()
		return nil
	}
	pSetTimer.Call(hwnd, timerFirstNav, uintptr(firstTimeout/time.Millisecond), 0)
	cr.Navigate(opts.URL)
	cr.Focus()

	// 7. The message loop; WM_DESTROY quits it.
	var m msg
	for {
		rr, _, _ := pGetMessageW.Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0)
		if int32(rr) <= 0 {
			break
		}
		pTranslateMessage.Call(uintptr(unsafe.Pointer(&m)))
		pDispatchMessageW.Call(uintptr(unsafe.Pointer(&m)))
	}
	// Run returns an error in every case where no page was ever shown and nobody closed the
	// window: the caller then falls back to the browser. Nothing may stay on screen.
	if w.ready || w.closing.Load() {
		return nil
	}
	w.teardown()
	switch {
	case w.failure != nil:
		return w.failure
	case w.startErr != nil:
		return fmt.Errorf("window: web view: %w", w.startErr)
	}
	return errors.New("window: the window ended before a page was shown")
}

// teardown closes the controller and destroys the window, so that after a failed Run
// nothing is left on screen and no WebView2 process lingers while the program goes on
// in the browser.
func (w *win) teardown() {
	defer func() { _ = recover() }()
	w.closeController()
	if h := w.hwnd.Load(); h != 0 {
		pKillTimer.Call(h, timerStart)
		pKillTimer.Call(h, timerFirstNav)
		pDestroyWindow.Call(h)
		w.hwnd.Store(0)
	}
	drainQuit()
}

// drainQuit removes a WM_QUIT that DestroyWindow (through WM_DESTROY) or a timer left in
// this thread's queue, so that it cannot end a later message loop.
func drainQuit() {
	var m msg
	for {
		r, _, _ := pPeekMessageW.Call(uintptr(unsafe.Pointer(&m)), 0, wmQuit, wmQuit, 1) // PM_REMOVE
		if r == 0 {
			return
		}
	}
}

func (w *win) closeController() {
	if w.cr == nil {
		return
	}
	if c := w.cr.GetController(); c != nil && !w.ctrlClosed {
		w.ctrlClosed = true
		if w.c3 != nil { // release our reference before the controller is closed
			vcall(uintptr(unsafe.Pointer(w.c3)), 2)
			w.c3 = nil
		}
		vcall(uintptr(unsafe.Pointer(c)), 24) // ICoreWebView2Controller::Close (once)
	}
}

// guard runs f and logs a panic instead of letting it kill the process inside a
// callback from Windows.
func (w *win) guard(what string, f func()) {
	defer func() {
		if r := recover(); r != nil {
			w.o.logf("window: internal error in %s: %v", what, r)
		}
	}()
	f()
}

// fail ends the window because the first page could not be shown; Run then returns the
// error and the caller falls back to the browser.
func (w *win) fail(err error) {
	if w.failure == nil {
		w.failure = err
	}
	w.teardownFromLoop()
}

// teardownFromLoop is teardown inside the loop: the controller closes, the window is
// destroyed, WM_DESTROY quits the loop.
func (w *win) teardownFromLoop() {
	w.closeController()
	if h := w.hwnd.Load(); h != 0 {
		pDestroyWindow.Call(h)
	}
}

// ---- settings: what the web view may do, and what it may tell its maker ----

const (
	iidSettings8 = "{9e6b0e8f-86ad-4e81-8147-a9b5edb68650}" // ICoreWebView2Settings8
	// ICoreWebView2Settings8: IUnknown 0..2, ICoreWebView2Settings 18 slots, Settings2 UserAgent 2,
	// Settings3 accelerator keys 2, Settings4 autosave and autofill 4, Settings5 pinch zoom 2,
	// Settings6 swipe 2, Settings7 PDF toolbar 2, then Settings8: get at 35, put at 36.
	slotPutReputationChecking = 36
)

// applySettings runs on the window thread after the controller exists and before the
// first navigation (the reputation setting takes effect at the next navigation).
func (w *win) applySettings() {
	s, err := w.cr.GetSettings()
	if err != nil || s == nil {
		w.o.logf("window: web view settings could not be read: %v", err)
		return
	}
	s.PutAreDefaultContextMenusEnabled(w.o.DevTools)
	s.PutAreDevToolsEnabled(w.o.DevTools)
	s.PutAreBrowserAcceleratorKeysEnabled(false) // no F5, Ctrl+R, F12, Ctrl+P, Ctrl+F (Ctrl+C/V/A/X still work)
	s.PutIsStatusBarEnabled(false)
	s.PutIsZoomControlEnabled(false)

	var smartScreenOff, passwordsOff, autofillOff bool
	// Settings4 (runtime 90 and later): no password saving, no form autofill.
	if s4 := s.GetICoreWebView2Settings4(); s4 != nil {
		passwordsOff = s4.PutIsPasswordAutosaveEnabled(false) == nil
		autofillOff = s4.PutIsGeneralAutofillEnabled(false) == nil
	}
	// Settings8 (runtime 98 and later): no SmartScreen check of pages and downloads. The
	// binding does not wrap it, so QueryInterface and call the slot by hand.
	if g, gerr := windows.GUIDFromString(iidSettings8); gerr == nil {
		var s8 uintptr
		hr := vcall(uintptr(unsafe.Pointer(s)), 0, uintptr(unsafe.Pointer(&g)), uintptr(unsafe.Pointer(&s8))) // QueryInterface
		if hr == 0 && s8 != 0 {
			smartScreenOff = vcall(s8, slotPutReputationChecking, 0) == 0 // put_IsReputationCheckingRequired(FALSE)
			vcall(s8, 2)                                                  // Release
		}
	}
	w.o.logf("%s", privacyLine(smartScreenOff, passwordsOff))
	if autofillOff {
		w.o.logf("window: form autofill off")
	}
	w.o.logf("window: crash report upload to Microsoft off (requested when the environment was made)")
}

// ---- COM event handlers made by hand ----

const (
	slotAddNavigationStarting  = 7  // ICoreWebView2::add_NavigationStarting
	slotAddNewWindowRequested  = 44 // ICoreWebView2::add_NewWindowRequested
	slotArgsGetURI             = 3  // both args objects: get_Uri
	slotNewWindowPutHandled    = 6  // ICoreWebView2NewWindowRequestedEventArgs::put_Handled
	slotNavStartPutCancel      = 8  // ICoreWebView2NavigationStartingEventArgs::put_Cancel
	slotNavDoneGetIsSuccess    = 3  // ICoreWebView2NavigationCompletedEventArgs::get_IsSuccess
	slotNavDoneGetWebErrStatus = 4  // ::get_WebErrorStatus
)

type handlerVtbl struct{ QueryInterface, AddRef, Release, Invoke uintptr }

// comHandler is an event handler object: it must start with the vtable pointer.
type comHandler struct {
	vtbl *handlerVtbl
	iid  windows.GUID
	fn   func(sender, args uintptr) uintptr
}

var (
	iidIUnknown = windows.GUID{Data4: [8]byte{0xC0, 0, 0, 0, 0, 0, 0, 0x46}}
	// ICoreWebView2NewWindowRequestedEventHandler, ICoreWebView2NavigationStartingEventHandler
	iidNewWindowHandler = windows.GUID{Data1: 0xd4c185fe, Data2: 0xc81c, Data3: 0x4989, Data4: [8]byte{0x97, 0xaf, 0x2d, 0x3f, 0xa7, 0xab, 0x56, 0x51}}
	iidNavStartHandler  = windows.GUID{Data1: 0x9adbe429, Data2: 0xf36d, Data3: 0x432b, Data4: [8]byte{0x9d, 0xdc, 0xf8, 0x88, 0x1f, 0xbd, 0x76, 0xe3}}

	handlerVtblOnce sync.Once
	theHandlerVtbl  *handlerVtbl
)

func newHandler(iid windows.GUID, fn func(sender, args uintptr) uintptr) *comHandler {
	handlerVtblOnce.Do(func() { // the callbacks are made once: the runtime limits how many there can be
		theHandlerVtbl = &handlerVtbl{
			QueryInterface: windows.NewCallback(func(this, riid, out uintptr) uintptr {
				h := ptr[comHandler](this)
				g := ptr[windows.GUID](riid)
				if *g == iidIUnknown || *g == h.iid {
					*ptr[uintptr](out) = this
					return 0
				}
				*ptr[uintptr](out) = 0
				return 0x80004002 // E_NOINTERFACE
			}),
			AddRef:  windows.NewCallback(func(this uintptr) uintptr { return 1 }),
			Release: windows.NewCallback(func(this uintptr) uintptr { return 1 }),
			Invoke: windows.NewCallback(func(this, sender, args uintptr) uintptr {
				return ptr[comHandler](this).fn(sender, args)
			}),
		}
	})
	return &comHandler{vtbl: theHandlerVtbl, iid: iid, fn: fn}
}

func (w *win) addHandler(slot int, iid windows.GUID, what string, fn func(args uintptr)) error {
	h := newHandler(iid, func(_, args uintptr) uintptr {
		w.guard(what, func() { fn(args) })
		return 0
	})
	w.handlers = append(w.handlers, h) // reachable for as long as the window lives
	var token [8]byte
	if hr := vcall(w.wv, slot, uintptr(unsafe.Pointer(h)), uintptr(unsafe.Pointer(&token[0]))); hr != 0 {
		return fmt.Errorf("window: %s handler: HRESULT 0x%x", what, hr)
	}
	return nil
}

func (w *win) addHandlers() error {
	if err := w.addHandler(slotAddNewWindowRequested, iidNewWindowHandler, "new window", w.newWindowRequested); err != nil {
		return err
	}
	return w.addHandler(slotAddNavigationStarting, iidNavStartHandler, "navigation", w.navigationStarting)
}

// argsURI reads get_Uri of an event args object.
func argsURI(args uintptr) string {
	var p *uint16
	if hr := vcall(args, slotArgsGetURI, uintptr(unsafe.Pointer(&p))); hr != 0 || p == nil {
		return ""
	}
	s := windows.UTF16PtrToString(p)
	windows.CoTaskMemFree(unsafe.Pointer(p))
	return s
}

// external hands an address to OpenExternal on its own goroutine: http and https only.
// Nothing about the address is logged (it may carry a one-time code).
func (w *win) external(raw string) {
	if !httpAddress(raw) {
		return
	}
	open := w.o.OpenExternal
	if open == nil {
		open = shellOpen
	}
	go open(raw)
}

// newWindowRequested: target=_blank and window.open go to the browser; no web view
// window is made.
func (w *win) newWindowRequested(args uintptr) {
	raw := argsURI(args)
	vcall(args, slotNewWindowPutHandled, 1)
	w.external(raw)
}

// navigationStarting is the policy for the main frame (sub-frames have their own event).
// Not allowed: the navigation is cancelled and the address goes to the browser.
func (w *win) navigationStarting(args uintptr) {
	raw := argsURI(args)
	d := navPolicy(raw, w.o.AllowNavigate)
	if d == navAllow {
		return
	}
	vcall(args, slotNavStartPutCancel, 1)
	if d == navExternal {
		w.o.logf("window: a navigation to another address was handed to the browser")
		w.external(raw)
		return
	}
	w.o.logf("window: a navigation to an address of another kind was cancelled")
}

// navigationCompleted: the first successful load is "ready"; a failed first load ends Run.
func (w *win) navigationCompleted(args uintptr) {
	var ok int32
	if vcall(args, slotNavDoneGetIsSuccess, uintptr(unsafe.Pointer(&ok))) == 0 && ok != 0 {
		if w.ready {
			return
		}
		w.ready = true
		if h := w.hwnd.Load(); h != 0 {
			pKillTimer.Call(h, timerFirstNav)
		}
		w.o.logf("window: page loaded")
		if w.o.OnReady != nil {
			w.o.OnReady()
		}
		return
	}
	if w.ready {
		return
	}
	var status int32
	vcall(args, slotNavDoneGetWebErrStatus, uintptr(unsafe.Pointer(&status)))
	if status == webErrorOperationCanceled {
		return // a navigation we cancelled ourselves
	}
	w.fail(fmt.Errorf("window: the first page did not load (web error status %d)", status))
}

// ---- window procedure ----

func wndProc(hwnd, m, wp, lp uintptr) (ret uintptr) {
	w := cur.Load()
	if w == nil || (w.hwnd.Load() == 0 && m != wmGetMinMaxInfo) { // messages during CreateWindowEx
		r, _, _ := pDefWindowProcW.Call(hwnd, m, wp, lp)
		return r
	}
	defer func() {
		if r := recover(); r != nil {
			w.o.logf("window: internal error in the window procedure: %v", r)
			ret, _, _ = pDefWindowProcW.Call(hwnd, m, wp, lp)
		}
	}()
	switch m {
	case wmSize:
		// The web view must be told when it is hidden (minimised) and shown again, and the
		// bounds on every size change; without it a restored window can stay blank.
		if wp == sizeMinimized {
			w.setVisible(false)
		} else {
			w.setVisible(true)
			if w.ctrl() != 0 {
				w.cr.Resize() // put_Bounds, slot 6 (the binding makes the call with the RECT)
			}
		}
		return 0
	case wmMove, wmMoving:
		w.notifyPosition()
	case wmSetFocus:
		w.moveFocus()
		return 0
	case wmDpiChanged:
		// The window moved to a monitor with another scaling (or the scaling was changed):
		// take the rectangle Windows suggests, which keeps the physical size right, and tell
		// the web view the new scale (the binding switches its own detection off).
		w.dpi = uint32(wp >> 16 & 0xFFFF) // HIWORD(wParam) is the new DPI of y
		if w.dpi == 0 {
			w.dpi = 96
		}
		r := ptr[rect](lp)
		pSetWindowPos.Call(hwnd, 0, uintptr(r.L), uintptr(r.T), uintptr(r.R-r.L), uintptr(r.B-r.T), swpNoZOrder|swpNoActivate)
		w.setRasterizationScale()
		return 0
	case wmGetMinMaxInfo:
		mm := ptr[minMaxInfo](lp)
		// MinTrack is the OUTER window size: the content minimum plus the frame at this DPI.
		ncW, ncH := nonClient(w.dpi)
		mm.MinTrack = point{int32(w.o.MinWidth*int(w.dpi)/96) + ncW, int32(w.o.MinHeight*int(w.dpi)/96) + ncH}
		return 0
	case wmTimer:
		switch wp {
		case timerStart:
			w.timedOut = true
			pPostQuitMessage.Call(0) // leaves Embed's pump
		case timerFirstNav:
			pKillTimer.Call(hwnd, timerFirstNav)
			if !w.ready {
				w.fail(errors.New("window: the first page did not load in time"))
			}
		}
		return 0
	case wmClose: // the person: X, Alt+F4, taskbar
		if w.o.CanClose != nil && !w.o.CanClose() {
			return 0
		}
		w.closing.Store(true)
		w.closeController()
		pDestroyWindow.Call(hwnd)
		return 0
	case wmForceClose: // the program decided
		w.closing.Store(true)
		w.closeController()
		pDestroyWindow.Call(hwnd)
		return 0
	case wmFront:
		w.bringToFront()
		return 0
	case wmDestroy:
		w.hwnd.Store(0)
		pPostQuitMessage.Call(0)
		return 0
	}
	r, _, _ := pDefWindowProcW.Call(hwnd, m, wp, lp)
	return r
}

// bringToFront restores a minimised window and raises it. Windows refuses
// SetForegroundWindow from a process that did not get the last input; the Alt key tap
// and the TOPMOST flip are the known workaround (proven on Windows 11 in the prototype),
// and a flashing taskbar button is the last resort.
func (w *win) bringToFront() {
	h := w.hwnd.Load()
	if h == 0 {
		return
	}
	if r, _, _ := pIsIconic.Call(h); r != 0 {
		pShowWindow.Call(h, swRestore)
	}
	pKeybdEvent.Call(0x12, 0, 0, 0) // VK_MENU down
	pKeybdEvent.Call(0x12, 0, 2, 0) // up (KEYEVENTF_KEYUP)
	pSetWindowPos.Call(h, hwndTopmost, 0, 0, 0, 0, swpNoMove|swpNoSize|swpShowWindow)
	pSetWindowPos.Call(h, hwndNoTopmost, 0, 0, 0, 0, swpNoMove|swpNoSize|swpShowWindow)
	ok, _, _ := pSetForegroundWindow.Call(h)
	w.o.logf("window: to the front, SetForegroundWindow=%d", ok)
	if ok == 0 {
		fi := flashInfo{Hwnd: h, Flags: 3 | 0xC, Count: 3} // FLASHW_ALL | FLASHW_TIMERNOFG
		fi.Size = uint32(unsafe.Sizeof(fi))
		pFlashWindowEx.Call(uintptr(unsafe.Pointer(&fi)))
	}
	// A window restored from minimised must be told that it is visible again, where it
	// is and that it has the focus; otherwise its content can stay blank until a click.
	w.setVisible(true)
	if w.ctrl() != 0 {
		w.cr.Resize()
	}
	w.notifyPosition()
	w.moveFocus()
}

// workAreaAndDPI returns the work area (without the taskbar), in pixels, of the monitor under
// the cursor, else the primary monitor, and that monitor's effective DPI.
func workAreaAndDPI() (wa rect, dpi uint32) {
	var pt point
	pGetCursorPos.Call(uintptr(unsafe.Pointer(&pt)))
	// POINT is passed by value: both int32 in one 64-bit register. MONITOR_DEFAULTTOPRIMARY = 1.
	hmon, _, _ := pMonitorFromPoint.Call(uintptr(uint32(pt.X))|uintptr(uint32(pt.Y))<<32, 1)
	dpi = 96
	mi := monitorInfo{}
	mi.Size = uint32(unsafe.Sizeof(mi))
	if hmon != 0 {
		if r, _, _ := pGetMonitorInfoW.Call(hmon, uintptr(unsafe.Pointer(&mi))); r != 0 {
			wa = mi.Work
		}
		if pGetDpiForMonitor.Find() == nil { // shcore, Windows 8.1 and later
			var dx, dy uint32
			// MDT_EFFECTIVE_DPI = 0
			if hr, _, _ := pGetDpiForMonitor.Call(hmon, 0, uintptr(unsafe.Pointer(&dx)), uintptr(unsafe.Pointer(&dy))); hr == 0 && dx != 0 {
				dpi = dx
			}
		}
	}
	if wa.R-wa.L <= 0 || wa.B-wa.T <= 0 {
		pSystemParametersInfoW.Call(spiGetWorkArea, 0, uintptr(unsafe.Pointer(&wa)), 0)
		if pGetDpiForSystem.Find() == nil { // Windows 10 1607 and later
			if d, _, _ := pGetDpiForSystem.Call(); d != 0 {
				dpi = uint32(d)
			}
		}
	}
	return wa, dpi
}

// setRasterizationScale gives the web view the scale of the monitor it is on. The binding puts
// the controller in raw-pixel bounds mode and switches off its own detection of monitor scale
// changes, so the scale is ours to set: at start and on WM_DPICHANGED. Skipped when the
// runtime has no ICoreWebView2Controller3.
func (w *win) setRasterizationScale() {
	if w.ctrl() == 0 || w.c3 == nil {
		return
	}
	// The binding's PutRasterizationScale passes a pointer to the float; the runtime wants the
	// double by value (ICoreWebView2Controller3::put_RasterizationScale(double)), which on
	// Windows x64 is the second argument, in XMM1. Go's syscall path (asmstdcall) loads the
	// first four arguments into RCX, RDX, R8, R9 and, at the same time, into XMM0 to XMM3, so
	// the bits of the double passed as an integer land in XMM1 as well. This is x64 only: on
	// Windows arm64 the double would travel in d1 by the same rule only if the runtime's
	// syscall path did the same, which is not known, and the release is amd64 (the .syso is
	// windows_amd64): an arm64 build needs a real floating-point call (an assembly stub).
	bits := uintptr(math.Float64bits(float64(w.dpi) / 96))
	hr, _, _ := w.c3.Vtbl.PutRasterizationScale.Call(uintptr(unsafe.Pointer(w.c3)), bits)
	if hr != 0 && !w.scaleFailed {
		w.scaleFailed = true
		w.o.logf("window: the web view's scale could not be set (HRESULT 0x%x)", uint32(hr))
	}
}

// nonClient is the size of the window's borders and title bar, in pixels at this DPI.
// AdjustWindowRectExForDpi exists from Windows 10 1607; older systems get the plain call
// (system DPI).
func nonClient(dpi uint32) (int32, int32) {
	nc := rect{}
	if pAdjustWindowRectExForDpi.Find() == nil {
		pAdjustWindowRectExForDpi.Call(uintptr(unsafe.Pointer(&nc)), wsOverlappedWindow, 0, 0, uintptr(dpi))
	} else {
		pAdjustWindowRectEx.Call(uintptr(unsafe.Pointer(&nc)), wsOverlappedWindow, 0, 0)
	}
	return nc.R - nc.L, nc.B - nc.T
}

// ctrl is the raw ICoreWebView2Controller, or 0 when it cannot be used: not made yet,
// closed already, or the window is closing (every call after Close fails with
// "not in the correct state").
func (w *win) ctrl() uintptr {
	if w.cr == nil || w.ctrlClosed || w.closing.Load() {
		return 0
	}
	c := w.cr.GetController()
	if c == nil {
		return 0
	}
	return uintptr(unsafe.Pointer(c))
}

// Slots of ICoreWebView2Controller (IUnknown 0..2, then the IDL order; counted in the
// SDK-generated binding https://github.com/adamdruppe/arsd webview.d and checked against
// Microsoft's reference https://learn.microsoft.com/en-us/microsoft-edge/webview2/reference/win32/icorewebview2controller):
// 3 get_IsVisible, 4 put_IsVisible, 5 get_Bounds, 6 put_Bounds, 12 MoveFocus,
// 23 NotifyParentWindowPositionChanged, 24 Close.
const (
	slotCtrlPutIsVisible = 4
	slotCtrlMoveFocus    = 12 // argument: COREWEBVIEW2_MOVE_FOCUS_REASON_PROGRAMMATIC = 0
	slotCtrlNotifyParent = 23
)

func (w *win) setVisible(v bool) {
	if c := w.ctrl(); c != 0 {
		b := uintptr(0)
		if v {
			b = 1
		}
		vcall(c, slotCtrlPutIsVisible, b)
	}
}

func (w *win) notifyPosition() {
	if c := w.ctrl(); c != 0 {
		vcall(c, slotCtrlNotifyParent)
	}
}

func (w *win) moveFocus() {
	if c := w.ctrl(); c != 0 {
		vcall(c, slotCtrlMoveFocus, 0)
	}
}

// argsForLog lists the requested browser arguments for the log.
func argsForLog(args []string) string {
	if len(args) == 0 {
		return "(none)"
	}
	return strings.Join(args, " ")
}

// shellOpen hands an http(s) address to the default browser.
func shellOpen(raw string) {
	if !httpAddress(raw) || strings.ContainsRune(raw, 0) {
		return
	}
	verb, _ := windows.UTF16PtrFromString("open")
	u, err := windows.UTF16PtrFromString(raw)
	if err != nil {
		return
	}
	pShellExecuteW.Call(0, uintptr(unsafe.Pointer(verb)), uintptr(unsafe.Pointer(u)), 0, 0, 1)
}

// iconFromICO picks the best entry of an .ico (PNG-compressed or BMP) and makes an HICON.
func iconFromICO(ico []byte, size int) uintptr {
	if len(ico) < 22 {
		return 0
	}
	n := int(ico[4]) | int(ico[5])<<8
	best, bestDiff := -1, 1<<30
	for i := 0; i < n && 6+16*(i+1) <= len(ico); i++ {
		e := ico[6+16*i:]
		wd := int(e[0])
		if wd == 0 {
			wd = 256
		}
		d := wd - size
		if d < 0 {
			d = -d * 4
		}
		if d < bestDiff {
			best, bestDiff = i, d
		}
	}
	if best < 0 {
		return 0
	}
	e := ico[6+16*best:]
	sz := int(uint32(e[8]) | uint32(e[9])<<8 | uint32(e[10])<<16 | uint32(e[11])<<24)
	off := int(uint32(e[12]) | uint32(e[13])<<8 | uint32(e[14])<<16 | uint32(e[15])<<24)
	if off+sz > len(ico) {
		return 0
	}
	h, _, _ := pCreateIconFromResourceEx.Call(uintptr(unsafe.Pointer(&ico[off])), uintptr(sz), 1, 0x00030000, uintptr(size), uintptr(size), 0)
	return h
}
