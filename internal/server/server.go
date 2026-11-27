// Package server is the local HTTP server that serves the wizard on 127.0.0.1.
//
// Cross-origin rule, enforced in Handler for every route:
//
//  1. No state change ever happens on GET (or HEAD).
//  2. Every request whose path starts with /api/, GET included, is refused
//     with 403 unless it carries "Sec-Fetch-Site: same-origin" or, when that
//     header is absent, an Origin equal to http://127.0.0.1:<port>.
//  3. Every request that is not GET or HEAD must carry an Origin equal to
//     http://127.0.0.1:<port>.
//
// The session cookie is named has_session_<port>, so two instances on one
// machine (cookies ignore ports) do not overwrite or accept each other's.
// Every response carries nosniff, no-referrer and a restrictive CSP. /start
// accepts GET only, and a directory without an index.html is a 404.
package server

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"html"
	"io"
	"io/fs"
	"log"
	"net"
	"net/http"
	"path"
	"strings"
	"sync"
	"time"

	"github.com/plainhome/ai-connector/catalog"
	"github.com/plainhome/ai-connector/internal/api"
	"github.com/plainhome/ai-connector/internal/trail"
)

const codeTTL = 120 * time.Second

// cookieName is instance-scoped: cookies ignore ports, so the port is part of the name.
func (s *Server) cookieName() string {
	_, port, err := net.SplitHostPort(s.host)
	if err != nil {
		port = "0"
	}
	return "has_session_" + port
}

const csp = "default-src 'self'; frame-ancestors 'none'; base-uri 'none'; form-action 'self'"

// noDirFS hides directories that have no index.html, so the file server
// cannot produce a listing.
type noDirFS struct{ fs.FS }

func (n noDirFS) Open(name string) (fs.File, error) {
	f, err := n.FS.Open(name)
	if err != nil {
		return nil, err
	}
	st, err := f.Stat()
	if err != nil {
		f.Close()
		return nil, err
	}
	if st.IsDir() {
		idx, err := n.FS.Open(path.Join(name, "index.html"))
		if err != nil {
			f.Close()
			return nil, fs.ErrNotExist
		}
		idx.Close()
	}
	return f, nil
}

// Server serves the embedded wizard to the local browser only.
type Server struct {
	assets fs.FS
	now    func() time.Time

	eng API
	cat *catalog.Catalog
	// version and shell are shown by the wizard; set before Listen.
	vmu     sync.RWMutex
	version string
	shell   string
	logf    func(string, ...any)
	trail   *trail.Trail
	logFile string
	hub     *Hub
	mux     *http.ServeMux
	life    context.Context // cancelled when the server stops listening: ends event streams
	stop    context.CancelFunc
	// hard is what engine calls derive from. stop() does NOT cancel it: a
	// running apply must reach its recorded end. Only the final shutdown does.
	hard     context.Context
	hardStop context.CancelFunc

	qmu      sync.Mutex // guards quitting and the inflight Add
	quitting bool
	quitCh   chan struct{}
	inflight sync.WaitGroup

	// idle shutdown (all under qmu)
	idleOpened time.Duration // no event subscriber for this long after the page was open: quit
	idleNever  time.Duration // the page was never opened: quit after this long
	idleTick   time.Duration
	last       time.Time // last activity
	everOpened bool
	stopWhy    string
	signingIn  bool // between a successful signin/begin and the callback or a returning subscriber
	subs       int
	active     int
	changing   int  // running calls that change something (long()); Busy
	idleOff    bool // SetIdleStop(false): a window is up, so nobody "leaves" a tab

	quitOnce  sync.Once
	pingEvery time.Duration
	quitWait  time.Duration

	reopenKey  string    // set by SetInstanceKey; empty: the internal endpoints refuse everything
	front      func()    // set by SetFront; guarded by mu
	lastReopen time.Time // guarded by mu

	mu      sync.Mutex
	code    string
	issued  time.Time
	used    bool
	session string

	shutdownTimeout time.Duration

	host string // expected Host header, "127.0.0.1:P"
	ln   net.Listener
	srv  *http.Server
}

func token() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

// New creates a server with a fresh start code. eng is the engine; every
// /api/ route calls it.
func New(assets fs.FS, eng API) (*Server, error) {
	code, err := token()
	if err != nil {
		return nil, err
	}
	sess, err := token()
	if err != nil {
		return nil, err
	}
	cat, err := catalog.Load()
	if err != nil {
		return nil, err
	}
	s := &Server{assets: assets, now: time.Now, code: code, session: sess,
		eng: eng, cat: cat, hub: NewHub(), pingEvery: 15 * time.Second}
	s.shell = "browser"
	s.life, s.stop = context.WithCancel(context.Background())
	s.hard, s.hardStop = context.WithCancel(context.Background())
	s.quitCh = make(chan struct{})
	s.quitWait = 90 * time.Second
	s.idleOpened, s.idleNever, s.idleTick = 10*time.Minute, 30*time.Minute, 5*time.Second
	s.last = time.Now()
	s.issued = s.now()
	s.mux = s.routes()
	return s, nil
}

// SetVersion sets the program's version, which the wizard shows.
func (s *Server) SetVersion(v string) {
	s.vmu.Lock()
	s.version = v
	s.vmu.Unlock()
}

// SetLog gives the server the program's log. Every error the server returns
// to the wizard is written there as one line (key, status, route and a
// scrubbed detail), because the wizard shows the person no technical text.
// Without it nothing is logged.
func (s *Server) SetLog(f func(format string, a ...any)) {
	s.vmu.Lock()
	s.logf = f
	s.vmu.Unlock()
}

// SetTrail gives the server the program's trail: every error answer is logged
// as with SetLog, and in a build with the detailed trail on every call to the
// engine too (method, route, status, error key, time taken). The server's own
// start code and session key are registered as values that never appear.
func (s *Server) SetTrail(t *trail.Trail) {
	s.mu.Lock()
	code, sess := s.code, s.session
	s.mu.Unlock()
	t.Hide(code)
	t.Hide(sess)
	s.vmu.Lock()
	s.trail = t
	s.logf = t.Logf
	s.vmu.Unlock()
}

// SetLogFile tells the wizard where the program's log file is (a full path),
// so the details a person copies for a helper can name it.
func (s *Server) SetLogFile(path string) {
	s.vmu.Lock()
	s.logFile = path
	s.vmu.Unlock()
}

// SetShell says how the wizard is shown: "window" (the program's own window)
// or "browser" (a tab, the default). Anything else counts as "browser".
func (s *Server) SetShell(mode string) {
	if mode != "window" {
		mode = "browser"
	}
	s.vmu.Lock()
	s.shell = mode
	s.vmu.Unlock()
}

// SetIdleStop turns the idle stop (no page open for ten minutes) on or off. It
// is on by default. It is off while the program's own window is up: a window
// has no tab that can be forgotten, and closing it ends the program.
func (s *Server) SetIdleStop(on bool) {
	s.qmu.Lock()
	s.idleOff = !on
	s.last = time.Now()
	s.qmu.Unlock()
}

// SetFront sets what a second start of the same version does when a window is
// up: bring it to the front instead of opening a tab. nil: no window.
func (s *Server) SetFront(f func()) {
	s.mu.Lock()
	s.front = f
	s.mu.Unlock()
}

// Busy reports whether something that changes Home Assistant or this computer
// is running right now: an apply or an undo (the routes that use change()), the
// safety backup, or the copy of it being saved to this computer. The last two
// run on engine goroutines past their requests; the engine's own backup state is
// what the wizard polls to show them as running.
func (s *Server) Busy() bool { return s.BusyKind() != "" }

// BusyKind says what is running: "" nothing, "change" (an apply or an undo),
// "change_copy" (a change and the copy together), "backup" (the safety backup) or
// "copy" (the copy being saved to this computer, which stops and is removed if the
// program ends).
func (s *Server) BusyKind() string {
	s.qmu.Lock()
	n := s.changing
	s.qmu.Unlock()
	// the safety backup, and the copy of it that is being saved to this computer,
	// both run on engine goroutines past their requests
	bs := s.eng.BackupStatus()
	copying := bs.Copy != nil && bs.Copy.State == api.BackupRunning
	switch {
	case n > 0 && copying:
		return "change_copy"
	case n > 0:
		return "change"
	case bs.State == api.BackupRunning:
		return "backup"
	case copying:
		return "copy"
	}
	return ""
}

// Quit runs the orderly quit with the given reason (the first reason wins) and
// returns when it is done: a running change has finished (bounded), the engine
// has revoked the sign-in, and the server has been told to stop listening.
// Serve returns shortly after. Safe to call more than once and from any goroutine.
func (s *Server) Quit(reason string) { s.quitFor(reason) }

// RenewStart replaces the one-time start code and returns the new start URL.
// Used when the window could not be shown and the browser takes over.
func (s *Server) RenewStart() (string, error) { return s.freshStartURL() }

// Listen binds 127.0.0.1 on a free port and returns the base URL and the
// one-time URL to open in the browser.
func (s *Server) Listen() (url string, openURL string, err error) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return "", "", err
	}
	s.ln = ln
	s.host = ln.Addr().String()
	url = "http://" + s.host + "/"
	openURL = url + "start?code=" + s.code
	// A second start in the next moments must not replace this code before
	// the first tab has used it.
	s.mu.Lock()
	s.lastReopen = s.now()
	s.mu.Unlock()
	s.eng.SetOrigin("http://" + s.host)
	return url, openURL, nil
}

// Serve serves until ctx is cancelled (a signal) or /api/quit is called, then
// runs the quit sequence and shuts down gracefully.
func (s *Server) Serve(ctx context.Context) error {
	if s.ln == nil {
		return errors.New("not listening")
	}
	s.srv = &http.Server{
		Handler:           s.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second, // bodies; no WriteTimeout: it would cut event streams and long calls
		ErrorLog:          log.New(io.Discard, "", 0),
	}
	done := make(chan error, 1)
	defer s.stop()
	defer s.hardStop()
	go s.idleWatch()
	go func() {
		select {
		case <-ctx.Done():
			s.quitFor("signal")
		case <-s.life.Done():
		}
		s.stop() // ends event streams
		s.mu.Lock()
		d := s.shutdownTimeout
		s.mu.Unlock()
		if d <= 0 {
			d = 5 * time.Second
		}
		sctx, cancel := context.WithTimeout(context.Background(), d)
		defer cancel()
		err := s.srv.Shutdown(sctx)
		if errors.Is(err, context.DeadlineExceeded) {
			// Grace period over: drop remaining connections; still a clean exit.
			_ = s.srv.Close()
			err = nil
		}
		done <- err
	}()
	err := s.srv.Serve(s.ln)
	if errors.Is(err, http.ErrServerClosed) {
		return <-done
	}
	return err
}

// quitFor notes why the program stops (the first reason wins) and runs the
// quit sequence.
func (s *Server) quitFor(reason string) {
	s.qmu.Lock()
	if s.stopWhy == "" {
		s.stopWhy = reason
	}
	s.qmu.Unlock()
	s.quitSequence()
}

// StopReason says why the server stopped: "finish" (the Finish button),
// "idle", "signal", "replaced" (another start of the program asked), or "".
func (s *Server) StopReason() string {
	s.qmu.Lock()
	defer s.qmu.Unlock()
	return s.stopWhy
}

// quitSequence runs once, whoever asks first (signal or /api/quit): refuse new
// work, wait (bounded) for running calls to finish, let the engine revoke and
// close, then stop listening.
func (s *Server) quitSequence() {
	s.quitOnce.Do(func() {
		s.qmu.Lock()
		s.quitting = true
		close(s.quitCh)
		s.qmu.Unlock()
		idle := make(chan struct{})
		go func() { s.inflight.Wait(); close(idle) }()
		select {
		case <-idle:
		case <-time.After(s.quitWait):
		}
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		_ = s.eng.Quit(ctx)
		cancel()
		// The answer is out: a connection that never sent a request (a
		// browser pre-connect) must not hold the exit for 5 s.
		s.mu.Lock()
		s.shutdownTimeout = time.Second
		s.mu.Unlock()
		s.stop()
	})
}

// enter registers a running call; false once quitting.
func (s *Server) enter() bool {
	s.qmu.Lock()
	defer s.qmu.Unlock()
	if s.quitting {
		return false
	}
	s.inflight.Add(1)
	s.active++
	s.last = time.Now()
	return true
}

// leave ends a call registered by enter.
func (s *Server) leave() {
	s.qmu.Lock()
	s.active--
	s.last = time.Now()
	s.qmu.Unlock()
	s.inflight.Done()
}

// subscriberJoined and subscriberLeft track the open pages (event streams).
func (s *Server) subscriberJoined() {
	s.qmu.Lock()
	s.subs++
	s.everOpened = true
	s.signingIn = false
	s.last = time.Now()
	s.qmu.Unlock()
}

func (s *Server) subscriberLeft() {
	s.qmu.Lock()
	s.subs--
	s.last = time.Now()
	s.qmu.Unlock()
}

// idleWatch runs the quit sequence when nobody is using the wizard: no event
// subscriber and no running call for idleOpened after the page was open, or
// for idleNever when it never was. Any new subscriber or API request resets
// the clock, so a reload or a network blip does not trigger it.
func (s *Server) idleWatch() {
	for {
		s.qmu.Lock()
		tick := s.idleTick
		s.qmu.Unlock()
		if tick > 200*time.Millisecond { // cheap, and lets setIdle take effect quickly
			tick = 200 * time.Millisecond
		}
		select {
		case <-s.life.Done():
			return
		case <-time.After(tick):
		}
		s.qmu.Lock()
		limit := s.idleNever
		if s.everOpened && !s.signingIn {
			limit = s.idleOpened
		}
		idle := !s.idleOff && !s.quitting && s.subs == 0 && s.active == 0 && time.Since(s.last) >= limit
		s.qmu.Unlock()
		if idle {
			s.quitFor("idle")
			return
		}
	}
}

// sessionEnded answers an HTML page request that has no valid session with a
// small self-contained page (no script, style or external resource).
func (s *Server) sessionEnded(w http.ResponseWriter, r *http.Request) {
	texts := s.cat.Texts(s.eng.State().Lang)
	h := w.Header()
	h.Set("Content-Type", "text/html; charset=utf-8")
	h.Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusForbidden)
	if r.Method == http.MethodHead {
		return
	}
	_, _ = io.WriteString(w, "<!doctype html>\n<html><head><meta charset=\"utf-8\"><title>"+
		html.EscapeString(texts["server.nosession.title"])+"</title></head><body><p>"+
		html.EscapeString(s.shellText(texts, "server.nosession.text"))+"</p></body></html>\n")
}

// shellText picks the text for the way the wizard is shown: key + ".window"
// inside the program's own window, when the catalogue has one.
func (s *Server) shellText(texts map[string]string, key string) string {
	s.vmu.RLock()
	shell := s.shell
	s.vmu.RUnlock()
	if shell == "window" {
		if t := texts[key+".window"]; t != "" {
			return t
		}
	}
	return texts[key]
}

// refuse is the answer to a request without a valid session.
func (s *Server) refuse(w http.ResponseWriter, r *http.Request) {
	if (r.Method == http.MethodGet || r.Method == http.MethodHead) && !strings.HasPrefix(r.URL.Path, "/api/") {
		s.sessionEnded(w, r)
		return
	}
	http.Error(w, "forbidden", http.StatusForbidden)
}

func (s *Server) isQuitting() bool {
	s.qmu.Lock()
	defer s.qmu.Unlock()
	return s.quitting
}

// Handler returns the guarded handler.
func (s *Server) Handler() http.Handler {
	files := http.FileServer(http.FS(noDirFS{s.assets}))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if rec := recover(); rec != nil {
				if rec == http.ErrAbortHandler {
					panic(rec)
				}
				// Nothing from the panic value is logged or sent.
				s.writeError(w, http.StatusInternalServerError, "error.internal", "")
			}
		}()
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("Content-Security-Policy", csp)
		if r.Host != s.host {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		if r.URL.Path == "/internal/reopen" {
			s.reopen(w, r)
			return
		}
		if r.URL.Path == "/internal/quit" {
			s.internalQuit(w, r)
			return
		}
		if r.URL.Path == "/auth/callback" {
			// The browser arrives from Home Assistant's origin, so the
			// SameSite=Strict cookie is not sent: this exact path is exempt
			// from the cookie rule. The Host check above still applies.
			s.callback(w, r)
			return
		}
		if r.URL.Path == "/start" {
			if r.Method != http.MethodGet {
				w.Header().Set("Allow", "GET")
				http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
				return
			}
			s.start(w, r)
			return
		}
		originOK := r.Header.Get("Origin") == "http://"+s.host
		if r.Method != http.MethodGet && r.Method != http.MethodHead && !originOK {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		if strings.HasPrefix(r.URL.Path, "/api/") {
			sfs := r.Header.Get("Sec-Fetch-Site")
			if sfs != "same-origin" && (sfs != "" || !originOK) {
				http.Error(w, "forbidden", http.StatusForbidden)
				return
			}
		}
		c, err := r.Cookie(s.cookieName())
		if err != nil || subtle.ConstantTimeCompare([]byte(c.Value), []byte(s.session)) != 1 {
			s.refuse(w, r)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		if strings.HasPrefix(r.URL.Path, "/api/") {
			s.serveAPI(w, r)
			return
		}
		if r.URL.Path == "/" && (r.Method == http.MethodGet || r.Method == http.MethodHead) && s.serveIndex(w, r) {
			return
		}
		files.ServeHTTP(w, r)
	})
}

// serveIndex serves index.html with the stored colour theme on <html>, so the
// first paint (the spinner included) is already in the chosen theme. Only
// "light" and "dark" are written; "system" leaves the page to the computer.
// It reports false when it did nothing and the file server should answer.
func (s *Server) serveIndex(w http.ResponseWriter, r *http.Request) bool {
	theme := s.eng.State().Theme
	if theme != "light" && theme != "dark" {
		return false
	}
	b, err := fs.ReadFile(s.assets, "index.html")
	if err != nil || !strings.Contains(string(b), "<html") {
		return false
	}
	out := strings.Replace(string(b), "<html", `<html data-theme="`+theme+`"`, 1)
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if r.Method == http.MethodGet {
		_, _ = io.WriteString(w, out)
	}
	return true
}

func (s *Server) start(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	ok := !s.used &&
		subtle.ConstantTimeCompare([]byte(r.URL.Query().Get("code")), []byte(s.code)) == 1 &&
		s.now().Sub(s.issued) <= codeTTL
	if ok {
		s.used = true
	}
	s.mu.Unlock()
	if !ok {
		s.sessionEnded(w, r)
		return
	}
	http.SetCookie(w, &http.Cookie{
		Name: s.cookieName(), Value: s.session, Path: "/",
		HttpOnly: true, SameSite: http.SameSiteStrictMode,
	})
	http.Redirect(w, r, "/", http.StatusFound)
}

// setIdle changes the idle durations (tests).
func (s *Server) setIdle(opened, never, tick time.Duration) {
	s.qmu.Lock()
	s.idleOpened, s.idleNever, s.idleTick = opened, never, tick
	s.last = time.Now()
	s.qmu.Unlock()
}

// signInStarted gives the wizard tab the long idle limit while it is away on
// Home Assistant's login page (two-factor codes, password managers).
func (s *Server) signInStarted() {
	s.qmu.Lock()
	s.signingIn = true
	s.last = time.Now()
	s.qmu.Unlock()
}

func (s *Server) signInArrived() {
	s.qmu.Lock()
	s.signingIn = false
	s.last = time.Now()
	s.qmu.Unlock()
}

const reopenPause = 5 * time.Second

// SetInstanceKey enables the two endpoints a later start of the program uses
// on the same state folder: POST /internal/reopen (hand over a fresh start
// address, so that start can open the wizard's tab) and POST /internal/quit
// (stop in an orderly way, so a newer version can take over). key is the
// per-run secret from instance.json.
func (s *Server) SetInstanceKey(key string) {
	s.mu.Lock()
	s.reopenKey = key
	s.mu.Unlock()
}

// freshStartURL replaces the one-time start code and returns the new start
// URL (the same mechanism as at start).
func (s *Server) freshStartURL() (string, error) {
	code, err := token()
	if err != nil {
		return "", err
	}
	s.mu.Lock()
	s.code, s.used, s.issued = code, false, s.now()
	s.mu.Unlock()
	s.vmu.RLock()
	t := s.trail
	s.vmu.RUnlock()
	t.Hide(code)
	return "http://" + s.host + "/start?code=" + code, nil
}

// internalGate lets only the program itself through: POST, the right key, and
// none of the headers a browser adds (Origin, Referer, Sec-Fetch-Site), so no
// web page can reach these endpoints.
func (s *Server) internalGate(w http.ResponseWriter, r *http.Request) bool {
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", "POST")
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return false
	}
	for _, h := range []string{"Origin", "Referer", "Sec-Fetch-Site"} {
		if _, present := r.Header[http.CanonicalHeaderKey(h)]; present {
			http.Error(w, "forbidden", http.StatusForbidden)
			return false
		}
	}
	s.mu.Lock()
	key := s.reopenKey
	s.mu.Unlock()
	got := r.Header.Get("X-Reopen-Key")
	if key == "" || subtle.ConstantTimeCompare([]byte(got), []byte(key)) != 1 {
		http.Error(w, "forbidden", http.StatusForbidden)
		return false
	}
	return true
}

// reopen answers a second start of the same version: 200 with a fresh start
// address, which the caller opens in the browser itself (the program the
// person just started may bring a window to the front; this one, running in
// the background, may not). Within the pause after one hand-over it answers
// 204 with nothing, so a burst of double-clicks opens one tab.
func (s *Server) reopen(w http.ResponseWriter, r *http.Request) {
	if !s.internalGate(w, r) {
		return
	}
	if s.isQuitting() {
		s.writeError(w, http.StatusServiceUnavailable, "error.quitting", "")
		return
	}
	s.touch()
	s.mu.Lock()
	front := s.front
	s.mu.Unlock()
	if front != nil {
		// A window is up: it comes to the front and there is nothing for the
		// caller to open (204 is "nothing to open" to it).
		front()
		w.WriteHeader(http.StatusNoContent)
		return
	}
	s.mu.Lock()
	recent := !s.lastReopen.IsZero() && s.now().Sub(s.lastReopen) < reopenPause
	if !recent {
		s.lastReopen = s.now()
	}
	s.mu.Unlock()
	if recent {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	u, err := s.freshStartURL()
	if err != nil {
		s.mu.Lock()
		s.lastReopen = time.Time{}
		s.mu.Unlock()
		s.writeError(w, http.StatusInternalServerError, "error.internal", "")
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	_ = json.NewEncoder(w).Encode(map[string]string{"open": u})
}

// internalQuit answers a start of another version: 204, then the same orderly
// quit as Finish (a running change is finished first, the sign-in is ended).
func (s *Server) internalQuit(w http.ResponseWriter, r *http.Request) {
	if !s.internalGate(w, r) {
		return
	}
	if k := s.BusyKind(); k == "copy" || k == "change_copy" {
		// ending now would stop the copy and remove it without a word
		http.Error(w, "a copy is being saved", http.StatusConflict)
		return
	}
	w.WriteHeader(http.StatusNoContent)
	if f, ok := w.(http.Flusher); ok {
		f.Flush()
	}
	go s.quitFor("replaced")
}

// touch counts as activity for the idle timer.
func (s *Server) touch() {
	s.qmu.Lock()
	s.last = time.Now()
	s.qmu.Unlock()
}
