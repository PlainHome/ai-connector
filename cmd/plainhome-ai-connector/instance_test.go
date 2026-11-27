package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/plainhome/ai-connector/internal/engine"
	"github.com/plainhome/ai-connector/internal/server"
)

func TestOneInstancePerStateFolder(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "state")
	a, err := acquireInstance(dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := acquireInstance(dir); !errors.Is(err, errLocked) {
		t.Fatalf("second acquire: %v", err)
	}
	other, err := acquireInstance(filepath.Join(t.TempDir(), "other"))
	if err != nil {
		t.Fatalf("another folder must be independent: %v", err)
	}
	other.Release()
	a.Release()
	b, err := acquireInstance(dir)
	if err != nil {
		t.Fatalf("after release: %v", err)
	}
	b.Release()
}

func TestInstanceFileHoldsNoCredential(t *testing.T) {
	dir := t.TempDir()
	l, err := acquireInstance(dir)
	if err != nil {
		t.Fatal(err)
	}
	key, err := l.Publish(4711, "1.2.3")
	if err != nil {
		t.Fatal(err)
	}
	if !regexp.MustCompile(`^[0-9a-f]{64}$`).MatchString(key) {
		t.Fatalf("key %q is not 32 random bytes in hex", key)
	}
	b, err := os.ReadFile(filepath.Join(dir, "instance.json"))
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err := json.Unmarshal(b, &m); err != nil || len(m) != 4 || m["port"] != float64(4711) || m["key"] != key ||
		m["version"] != "1.2.3" || m["pid"] != float64(os.Getpid()) {
		t.Fatalf("instance.json: %s", b)
	}
	if runtime.GOOS != "windows" {
		if st, _ := os.Stat(filepath.Join(dir, "instance.json")); st.Mode().Perm() != 0o600 {
			t.Fatalf("mode %v", st.Mode().Perm())
		}
	}
	l.Release()
	if _, err := os.Stat(filepath.Join(dir, "instance.json")); !os.IsNotExist(err) {
		t.Fatal("instance.json left after a clean exit")
	}
}

func TestCrashLeavesNothingThatBlocks(t *testing.T) {
	dir := t.TempDir()
	l, _ := acquireInstance(dir)
	l.Publish(1111, "v")
	l.f.Close() // a crash: the OS drops the lock, the files stay
	n, err := acquireInstance(dir)
	if err != nil {
		t.Fatalf("a crashed instance blocked the next start: %v", err)
	}
	if _, err := readInstance(dir); err == nil {
		t.Fatal("the dead program's instance.json is still readable after the next one took the lock")
	}
	key, err := n.Publish(2222, "v")
	if err != nil {
		t.Fatal(err)
	}
	in, err := readInstance(dir)
	if err != nil || in.Port != 2222 || in.Key != key {
		t.Fatalf("%+v %v", in, err)
	}
	n.Release()
}

func instOf(t *testing.T, srv *httptest.Server, key string) instanceInfo {
	t.Helper()
	u, _ := url.Parse(srv.URL)
	port, _ := strconv.Atoi(u.Port())
	return instanceInfo{Port: port, Key: key}
}

func TestRequestReopen(t *testing.T) {
	var gotKey, gotMethod, gotPath string
	var extra []string
	var answer func(w http.ResponseWriter, port string)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotKey, gotMethod, gotPath = r.Header.Get("X-Reopen-Key"), r.Method, r.URL.Path
		for _, h := range []string{"Origin", "Referer", "Sec-Fetch-Site"} {
			if r.Header.Get(h) != "" {
				extra = append(extra, h)
			}
		}
		_, port, _ := strings.Cut(r.Host, ":")
		answer(w, port)
	}))
	defer srv.Close()
	in := instOf(t, srv, "abc")
	answer = func(w http.ResponseWriter, port string) {
		w.Write([]byte(`{"open":"http://127.0.0.1:` + port + `/start?code=fresh-code-0123456789abcdef"}`))
	}
	u, err := requestReopen(in, 2*time.Second)
	if err != nil || u != "http://127.0.0.1:"+strconv.Itoa(in.Port)+"/start?code=fresh-code-0123456789abcdef" {
		t.Fatalf("%q %v", u, err)
	}
	if gotKey != "abc" || gotMethod != "POST" || gotPath != "/internal/reopen" || len(extra) != 0 {
		t.Fatalf("%q %q %q %v", gotKey, gotMethod, gotPath, extra)
	}
	// a tab was opened a moment ago: nothing to open, no error
	answer = func(w http.ResponseWriter, _ string) { w.WriteHeader(204) }
	if u, err := requestReopen(in, 2*time.Second); err != nil || u != "" {
		t.Fatalf("204: %q %v", u, err)
	}
	// only a start address of that very program is ever accepted
	for _, bad := range []string{
		`{"open":"http://evil.example/start?code=x"}`, `{"open":"http://127.0.0.1:1/start?code=x"}`,
		`{"open":"file:///c:/windows/system32/calc.exe"}`, `{"open":""}`, `{}`, `not json`,
		`{"open":"http://127.0.0.1:PORT/start?code="}`, `{"open":"http://127.0.0.1:PORT/other"}`,
		`{"open":"http://127.0.0.1:PORT/start?code=short"}`, `{"open":"http://127.0.0.1:PORT/start?code=aaaaaaaaaaaaaaaaaaaa&x=%20y"}`,
		`{"open":"http://127.0.0.1:PORT/start?code=aaaaaaaaaaaaaaaaaaaa#frag"}`, `{"open":"http://127.0.0.1:PORT/start?code=aaaaaaaaaaaaaaaa aaaa"}`,
	} {
		answer = func(w http.ResponseWriter, port string) { w.Write([]byte(strings.ReplaceAll(bad, "PORT", port))) }
		if u, err := requestReopen(in, 2*time.Second); err == nil {
			t.Fatalf("accepted %s as %q", bad, u)
		}
	}
	answer = func(w http.ResponseWriter, _ string) { w.WriteHeader(403) }
	if _, err := requestReopen(in, 2*time.Second); err == nil {
		t.Fatal("a 403 counted as success")
	}
	answer = func(w http.ResponseWriter, _ string) { time.Sleep(time.Second) }
	t0 := time.Now()
	if _, err := requestReopen(in, 150*time.Millisecond); err == nil || time.Since(t0) > 900*time.Millisecond {
		t.Fatalf("hung instance: %v after %v", err, time.Since(t0))
	}
}

// running is a stand-in for the program that already holds the state folder.
type running struct {
	t       *testing.T
	dir     string
	lock    *instanceLock
	srv     *httptest.Server
	key     string
	reopens int
	quits   int
	reopen  func(w http.ResponseWriter, port string) // nil: 200 with a start address
	quit    func(w http.ResponseWriter)              // nil: 204 and the folder is released
}

func startRunning(t *testing.T, version string, pid int) *running {
	t.Helper()
	r := &running{t: t, dir: t.TempDir(), key: "k"}
	l, err := acquireInstance(r.dir)
	if err != nil {
		t.Fatal(err)
	}
	r.lock = l
	r.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
		if q.Header.Get("X-Reopen-Key") != r.key || q.Method != "POST" {
			w.WriteHeader(403)
			return
		}
		_, port, _ := strings.Cut(q.Host, ":")
		switch q.URL.Path {
		case "/internal/reopen":
			r.reopens++
			if r.reopen != nil {
				r.reopen(w, port)
				return
			}
			w.Write([]byte(`{"open":"http://127.0.0.1:` + port + `/start?code=fresh-code-0123456789abcdef"}`))
		case "/internal/quit":
			r.quits++
			if r.quit != nil {
				r.quit(w)
				return
			}
			w.WriteHeader(204)
			r.stop()
		default:
			w.WriteHeader(403)
		}
	}))
	t.Cleanup(func() { r.srv.Close(); r.lock.Release() })
	if version != "-" { // "-": the holder has not written instance.json (yet)
		r.publish(version, pid)
	}
	return r
}

func (r *running) publish(version string, pid int) {
	in := instOf(r.t, r.srv, r.key)
	in.Version, in.PID = version, pid
	b, _ := json.Marshal(in)
	if err := os.WriteFile(filepath.Join(r.dir, "instance.json"), b, 0o600); err != nil {
		r.t.Fatal(err)
	}
}

// stop: the program ends; the OS drops its lock.
func (r *running) stop() { r.lock.Release() }

type handoverRec struct {
	opened     []string
	terminated []int
	byName     int
	log        []string
}

func testHandover(r *running, version string) (*handover, *handoverRec) {
	rec := &handoverRec{}
	h := &handover{
		dir: r.dir, version: version,
		open:       func(u string) error { rec.opened = append(rec.opened, u); return nil },
		terminate:  func(pid int) bool { rec.terminated = append(rec.terminated, pid); return false },
		endOthers:  func() int { rec.byName++; return 0 },
		logf:       func(f string, a ...any) { rec.log = append(rec.log, f) },
		answerWait: 300 * time.Millisecond, startWait: 3 * time.Second, quitWait: 300 * time.Millisecond, busyWait: 5 * time.Second,
		killWait: 300 * time.Millisecond, step: 20 * time.Millisecond, reqTimeout: 300 * time.Millisecond,
	}
	return h, rec
}

func TestHandoverSameVersionOpensTheTabHere(t *testing.T) {
	r := startRunning(t, "1.0", 4242)
	h, rec := testHandover(r, "1.0")
	lock, manual, err := h.run()
	if err != nil || lock != nil || manual != "" {
		t.Fatalf("%v %v %q", lock, err, manual)
	}
	if len(rec.opened) != 1 || !strings.Contains(rec.opened[0], "/start?code=fresh-code-0123456789abcdef") || r.quits != 0 || len(rec.terminated) != 0 || rec.byName != 0 {
		t.Fatalf("opened %v quits %d terminated %v byName %d", rec.opened, r.quits, rec.terminated, rec.byName)
	}
	for _, l := range rec.log {
		if strings.Contains(l, "code=") {
			t.Fatalf("a start address in the log: %q", l)
		}
	}
	// a burst: the running program says a tab was opened a moment ago
	r.reopen = func(w http.ResponseWriter, _ string) { w.WriteHeader(204) }
	if lock, _, err := h.run(); err != nil || lock != nil || len(rec.opened) != 1 {
		t.Fatalf("burst: %v %v opened %v", lock, err, rec.opened)
	}
	// the browser cannot be started: the address comes back to be shown
	r.reopen = nil
	h.open = func(string) error { return errors.New("no browser") }
	if lock, manual, err := h.run(); err != nil || lock != nil || !strings.Contains(manual, "/start?code=fresh-code-0123456789abcdef") {
		t.Fatalf("no browser: %v %v %q", lock, err, manual)
	}
}

func TestHandoverAnotherVersionTakesOver(t *testing.T) {
	for _, running := range []string{"0.9", ""} { // "": a build that wrote no version
		r := startRunning(t, running, 4242)
		h, rec := testHandover(r, "1.0")
		lock, _, err := h.run()
		if err != nil || lock == nil {
			t.Fatalf("running %q: %v %v", running, lock, err)
		}
		lock.Release()
		if r.reopens != 0 || r.quits != 1 || len(rec.opened) != 0 || len(rec.terminated) != 0 || rec.byName != 0 {
			t.Fatalf("running %q: reopens %d quits %d opened %v terminated %v byName %d", running, r.reopens, r.quits, rec.opened, rec.terminated, rec.byName)
		}
	}
}

func TestHandoverWaitsForARunningChange(t *testing.T) {
	r := startRunning(t, "0.9", 4242)
	r.quit = func(w http.ResponseWriter) { // acknowledges, and needs a while to finish
		w.WriteHeader(204)
		go func() { time.Sleep(1200 * time.Millisecond); r.stop() }()
	}
	h, rec := testHandover(r, "1.0") // quitWait is 300 ms: only the long wait covers 1.2 s
	lock, _, err := h.run()
	if err != nil || lock == nil || len(rec.terminated) != 0 || rec.byName != 0 {
		t.Fatalf("%v %v terminated %v byName %d", lock, err, rec.terminated, rec.byName)
	}
	lock.Release()
}

func TestHandoverEndsAProgramThatCannotBeAsked(t *testing.T) {
	// an early build: no version, no pid, and it does not know /internal/quit
	r := startRunning(t, "", 0)
	r.quit = func(w http.ResponseWriter) { w.WriteHeader(403) }
	h, rec := testHandover(r, "1.0")
	h.endOthers = func() int { rec.byName++; r.stop(); return 1 }
	t0 := time.Now()
	lock, _, err := h.run()
	if err != nil || lock == nil || rec.byName != 1 || len(rec.terminated) != 0 {
		t.Fatalf("%v %v byName %d terminated %v", lock, err, rec.byName, rec.terminated)
	}
	lock.Release()
	if time.Since(t0) > 280*time.Millisecond { // quitWait alone is 300 ms
		t.Fatalf("waited %v for a program that had already said it cannot stop on request", time.Since(t0))
	}

	// the same version, hung: it answers nothing; its pid is known
	r2 := startRunning(t, "1.0", 4242)
	r2.reopen = func(http.ResponseWriter, string) { time.Sleep(time.Second) }
	r2.quit = func(http.ResponseWriter) { time.Sleep(time.Second) }
	h2, rec2 := testHandover(r2, "1.0")
	h2.terminate = func(pid int) bool { rec2.terminated = append(rec2.terminated, pid); r2.stop(); return true }
	lock, _, err = h2.run()
	if err != nil || lock == nil || len(rec2.terminated) != 1 || rec2.terminated[0] != 4242 || rec2.byName != 0 || len(rec2.opened) != 0 {
		t.Fatalf("%v %v terminated %v byName %d opened %v", lock, err, rec2.terminated, rec2.byName, rec2.opened)
	}
	lock.Release()
}

func TestHandoverGivesUpWithAnError(t *testing.T) {
	r := startRunning(t, "0.9", 4242)
	r.quit = func(w http.ResponseWriter) { w.WriteHeader(403) }
	h, rec := testHandover(r, "1.0")
	lock, _, err := h.run()
	if !errors.Is(err, errNotAnswering) || lock != nil || len(rec.terminated) != 1 {
		t.Fatalf("%v %v terminated %v", lock, err, rec.terminated)
	}
}

func TestHandoverDoesNotEndAProgramThatIsStillStarting(t *testing.T) {
	// two quick double-clicks: the first holds the folder and has not written
	// instance.json yet
	r := startRunning(t, "-", 0)
	go func() { time.Sleep(120 * time.Millisecond); r.publish("1.0", 4242) }()
	h, rec := testHandover(r, "1.0")
	lock, _, err := h.run()
	if err != nil || lock != nil || len(rec.opened) != 1 || r.quits != 0 || len(rec.terminated) != 0 || rec.byName != 0 {
		t.Fatalf("%v %v opened %v quits %d terminated %v byName %d", lock, err, rec.opened, r.quits, rec.terminated, rec.byName)
	}
}

func TestHandoverNeverEndsAProgramThatHasNotFinishedStarting(t *testing.T) {
	// a slow start (a virus scanner, a slow disk): longer than every wait
	// that leads to ending a program
	r := startRunning(t, "-", 0)
	go func() { time.Sleep(900 * time.Millisecond); r.publish("1.0", 4242) }()
	h, rec := testHandover(r, "1.0")
	lock, _, err := h.run()
	if err != nil || lock != nil || len(rec.opened) != 1 || r.quits != 0 || len(rec.terminated) != 0 || rec.byName != 0 {
		t.Fatalf("%v %v opened %v quits %d terminated %v byName %d", lock, err, rec.opened, r.quits, rec.terminated, rec.byName)
	}
	// it never finishes starting: a message, and still nothing is ended
	r2 := startRunning(t, "-", 0)
	h2, rec2 := testHandover(r2, "1.0")
	h2.startWait = 400 * time.Millisecond
	lock, _, err = h2.run()
	if !errors.Is(err, errNotAnswering) || lock != nil || len(rec2.terminated) != 0 || rec2.byName != 0 || len(rec2.opened) != 0 {
		t.Fatalf("%v %v terminated %v byName %d", lock, err, rec2.terminated, rec2.byName)
	}
}

func TestHandoverEndsOnlyTheProgramItSpokeTo(t *testing.T) {
	// While this start waits for an old program, another start replaces it:
	// the folder now belongs to a program with another key. That one must be
	// asked, never ended.
	r := startRunning(t, "0.9", 4242)
	r.quit = func(w http.ResponseWriter) {
		w.WriteHeader(403)
		r.key = "k2"
		r.publish("1.0", 777)
	}
	h, rec := testHandover(r, "1.0")
	lock, _, err := h.run()
	if err != nil || lock != nil || len(rec.terminated) != 0 || rec.byName != 0 || len(rec.opened) != 1 {
		t.Fatalf("%v %v terminated %v byName %d opened %v", lock, err, rec.terminated, rec.byName, rec.opened)
	}
}

// The real server and the real requests together: the headers the program
// sends pass the server's gate, and the address it gets is a working one.
func TestHandoverAgainstTheRealServer(t *testing.T) {
	dir := t.TempDir()
	lock, err := acquireInstance(dir)
	if err != nil {
		t.Fatal(err)
	}
	eng, err := engine.New(engine.Options{StateDir: dir, HomeDir: t.TempDir(), Now: time.Now, Hostname: "test"})
	if err != nil {
		t.Fatal(err)
	}
	srv, err := server.New(fstest.MapFS{"index.html": {Data: []byte("<!doctype html>")}}, eng)
	if err != nil {
		t.Fatal(err)
	}
	base, _, err := srv.Listen()
	if err != nil {
		t.Fatal(err)
	}
	u, _ := url.Parse(base)
	port, _ := strconv.Atoi(u.Port())
	key, err := lock.Publish(port, "1.0")
	if err != nil {
		t.Fatal(err)
	}
	srv.SetInstanceKey(key)
	stopped := make(chan error, 1)
	go func() {
		err := srv.Serve(context.Background())
		lock.Release() // as serve() does when the server has stopped
		stopped <- err
	}()

	var opened []string
	h := newHandover(dir, "1.0", func(u string) error { opened = append(opened, u); return nil }, func(string, ...any) {})
	h.terminate = func(int) bool { t.Error("a healthy program was ended"); return false }
	h.endOthers = func() int { t.Error("programs were ended by name"); return 0 }

	// the same version, just started: the first tab's code must stay valid
	if l, manual, err := h.run(); err != nil || l != nil || manual != "" || len(opened) != 0 {
		t.Fatalf("right after the start: %v %v %q opened %d", l, err, manual, len(opened))
	}
	// later: a fresh, working start address
	time.Sleep(5200 * time.Millisecond)
	if l, _, err := h.run(); err != nil || l != nil || len(opened) != 1 {
		t.Fatalf("second start: %v %v opened %d", l, err, len(opened))
	}
	c := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := c.Get(opened[0])
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if len(resp.Cookies()) == 0 {
		t.Fatalf("the start address gave no session: %d", resp.StatusCode)
	}

	// another version: the running one stops in an orderly way, this one gets the folder
	h.version = "2.0"
	l, _, err := h.run()
	if err != nil || l == nil {
		t.Fatalf("take-over: %v %v", l, err)
	}
	l.Release()
	select {
	case <-stopped:
	case <-time.After(5 * time.Second):
		t.Fatal("the old server did not stop")
	}
	if srv.StopReason() != "replaced" {
		t.Fatalf("stop reason %q", srv.StopReason())
	}
}

func TestHandoverStartsWhenTheOtherHasJustGone(t *testing.T) {
	r := startRunning(t, "1.0", 4242)
	r.reopen = func(w http.ResponseWriter, _ string) { w.WriteHeader(503); go r.stop() } // it is quitting
	h, rec := testHandover(r, "1.0")
	lock, _, err := h.run()
	if err != nil || lock == nil || len(rec.terminated) != 0 || rec.byName != 0 {
		t.Fatalf("%v %v terminated %v byName %d", lock, err, rec.terminated, rec.byName)
	}
	lock.Release()
}

func TestIsOurName(t *testing.T) {
	for name, want := range map[string]bool{
		"plainhome-ai-connector.exe": true, "PlainHome-AI-Connector (1).EXE": true, "plainhome-ai-connector-windows-amd64.exe": true,
		"renamed.exe": true, "chrome.exe": false, "": false, "setup.exe": false,
	} {
		if got := isOurName(name, "Renamed.exe"); got != want {
			t.Errorf("isOurName(%q) = %v", name, got)
		}
	}
	if isOurName("anything.exe", "") {
		t.Error("an unknown own name matched everything")
	}
}

func TestRunLog(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "state")
	l := openLog(dir, "1.2.3")
	if l == nil {
		t.Fatal("no log")
	}
	l.Printf("listening on port %d", 4711)
	l.f.Close()
	b, _ := os.ReadFile(filepath.Join(dir, "plainhome-ai-connector.log"))
	if !regexp.MustCompile(`^\d{4}-\d\d-\d\dT\d\d:\d\d:\d\dZ pid=\d+ 1\.2\.3  listening on port 4711\n$`).Match(b) {
		t.Fatalf("log line %q", b)
	}
	// a log that has grown large starts afresh
	if err := os.WriteFile(filepath.Join(dir, "plainhome-ai-connector.log"), bytes.Repeat([]byte("x"), logMaxSize+1), 0o600); err != nil {
		t.Fatal(err)
	}
	l = openLog(dir, "1.2.3")
	if st, _ := os.Stat(filepath.Join(dir, "plainhome-ai-connector.log")); st.Size() <= logMaxSize {
		t.Fatalf("opening the log must not shorten it: %d bytes", st.Size())
	}
	l.Trim() // done by the program that holds the folder
	l.Printf("again")
	l.f.Close()
	if st, _ := os.Stat(filepath.Join(dir, "plainhome-ai-connector.log")); st.Size() > logKeep+200 {
		t.Fatalf("the log was not trimmed: %d bytes", st.Size())
	}
	// no log is not a problem
	var none *runLog
	none.Printf("nothing happens")
}

func TestConsoleDecisions(t *testing.T) {
	for _, c := range []struct{ out, errOK, attach bool }{
		{true, true, false}, {false, true, true}, {true, false, true}, {false, false, true},
	} {
		if got := needsAttach(c.out, c.errOK); got != c.attach {
			t.Errorf("needsAttach(%v,%v)=%v", c.out, c.errOK, got)
		}
	}
	for _, c := range []struct {
		goos       string
		hasConsole bool
		want       bool
	}{
		{"windows", false, true}, {"windows", true, false}, {"linux", false, false}, {"darwin", false, true}, {"darwin", true, false},
	} {
		if got := useMessageBox(c.goos, c.hasConsole); got != c.want {
			t.Errorf("useMessageBox(%s,%v)=%v", c.goos, c.hasConsole, got)
		}
	}
}

func TestReporterMessageBoxOrStderr(t *testing.T) {
	texts := map[string]string{
		"server.error.title": "Setup", "server.error.start_failed": "The program could not start.",
		"server.error.not_answering": "It seems to be running already but does not answer.",
	}
	var title, text string
	var errw bytes.Buffer
	boxed := &reporter{box: true, texts: texts, errw: &errw, msg: func(t, x string) { title, text = t, x }}
	boxed.fail("server.error.start_failed", "cannot listen")
	if title != "Setup" || !strings.Contains(text, "The program could not start.") || !strings.Contains(text, "cannot listen") || errw.Len() != 0 {
		t.Fatalf("box: %q %q stderr %q", title, text, errw.String())
	}
	title, text = "", ""
	plain := &reporter{box: false, texts: texts, errw: &errw, msg: func(t, x string) { title = "called" }}
	plain.fail("server.error.not_answering", "")
	if title != "" || !strings.Contains(errw.String(), "does not answer") {
		t.Fatalf("plain: %q stderr %q", title, errw.String())
	}
}

func TestAnnounceBrowserFailureUsesMessageBox(t *testing.T) {
	var title, text string
	var out bytes.Buffer
	announceStart(&out, false, false, tURL, tOpen, testTexts, func(string) error { return errors.New("x") },
		func(ti, tx string) { title, text = ti, tx })
	if !strings.Contains(text, tOpen) || !strings.Contains(text, testTexts["server.console.manual_note"]) {
		t.Fatalf("box text %q (title %q)", text, title)
	}
	// with a box nothing is shown for a successful open
	text = ""
	announceStart(&out, false, false, tURL, tOpen, testTexts, func(string) error { return nil }, func(ti, tx string) { text = tx })
	if text != "" {
		t.Fatal("box shown although the browser opened")
	}
}
