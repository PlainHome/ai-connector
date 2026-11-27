package server

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/plainhome/ai-connector/catalog"
	"github.com/plainhome/ai-connector/internal/api"
	"github.com/plainhome/ai-connector/internal/engine"
)

// fakeEngine implements API. Every method returns zero values (so nil slices
// and maps) unless a hook is set.
type fakeEngine struct {
	mu       sync.Mutex
	calls    []string
	err      error
	lang     string
	applyCtx chan context.Context
	applyGo  chan struct{}
	callback struct{ state, code string }
	quit     chan struct{}
	origin   string

	applyDelay    time.Duration // ConnectApply takes this long (ignores nothing: reports a cancelled ctx)
	applyStarted  chan struct{}
	applyCtxErr   error
	applyFinished bool
	quitCalls     int
	quitSawApply  bool // an apply had finished when Quit was called
	panicLang     bool
	theme         string // the theme State reports
	panicState    bool
	backupState   api.BackupState // what BackupStatus reports
	copyState     api.BackupState // the state of the copy in BackupStatus; empty: no copy
}

func newFake() *fakeEngine {
	return &fakeEngine{quit: make(chan struct{}, 1)}
}

func (f *fakeEngine) rec(name string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, name)
	return f.err
}

func (f *fakeEngine) called(name string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, c := range f.calls {
		if c == name {
			return true
		}
	}
	return false
}

func (f *fakeEngine) SetOrigin(o string) { f.origin = o }
func (f *fakeEngine) State() api.State {
	f.mu.Lock()
	p := f.panicState
	f.mu.Unlock()
	if p {
		panic("state boom password=hunter2")
	}
	f.rec("State")
	return api.State{Lang: f.lang, Theme: f.theme, Current: api.StepWelcome}
}
func (f *fakeEngine) SetLang(string) (api.State, error) {
	if f.panicLang {
		panic("boom password=hunter2")
	}
	return api.State{}, f.rec("SetLang")
}
func (f *fakeEngine) SetTheme(string) (api.State, error) { return api.State{}, f.rec("SetTheme") }
func (f *fakeEngine) Goto(api.StepID) (api.State, error) { return api.State{}, f.rec("Goto") }
func (f *fakeEngine) Discover(context.Context) (api.DiscoverResponse, error) {
	return api.DiscoverResponse{}, f.rec("Discover")
}
func (f *fakeEngine) PromiseView(c *catalog.Catalog, lang string) api.PromiseView {
	_ = f.rec("PromiseView")
	return api.PromiseView{System: "linux", Window: api.PromiseWindow{Backend: "none", Status: "not_applicable"}}
}
func (f *fakeEngine) InstallView(context.Context) (api.InstallView, error) {
	return api.InstallView{}, f.rec("InstallView")
}
func (f *fakeEngine) InstallOpen(context.Context) (api.InstallView, error) {
	return api.InstallView{}, f.rec("InstallOpen")
}
func (f *fakeEngine) InstallWatch(context.Context) (api.InstallView, error) {
	return api.InstallView{}, f.rec("InstallWatch")
}
func (f *fakeEngine) Connect(context.Context, string) (api.FindConnectResponse, error) {
	return api.FindConnectResponse{}, f.rec("Connect")
}
func (f *fakeEngine) SignInBegin() (api.SignInBeginResponse, error) {
	return api.SignInBeginResponse{}, f.rec("SignInBegin")
}
func (f *fakeEngine) SignInComplete(_ context.Context, st, code string) (api.State, error) {
	f.callback.state, f.callback.code = st, code
	return api.State{}, f.rec("SignInComplete")
}
func (f *fakeEngine) Check(context.Context) (api.CheckResult, error) {
	return api.CheckResult{}, f.rec("Check")
}
func (f *fakeEngine) BackupStart(context.Context) (api.BackupStatus, error) {
	return api.BackupStatus{State: api.BackupIdle}, f.rec("BackupStart")
}
func (f *fakeEngine) BackupStatus() api.BackupStatus {
	f.rec("BackupStatus")
	f.mu.Lock()
	defer f.mu.Unlock()
	st := api.BackupStatus{State: f.backupState}
	if f.copyState != "" {
		st.Copy = &api.BackupCopy{State: f.copyState}
	}
	return st
}
func (f *fakeEngine) Assistants() (api.AssistantsResponse, error) {
	return api.AssistantsResponse{}, f.rec("Assistants")
}
func (f *fakeEngine) AssistantOpen(api.AssistantID) (api.AssistantsResponse, error) {
	return api.AssistantsResponse{}, f.rec("AssistantOpen")
}
func (f *fakeEngine) AssistantTried(api.AssistantID) (api.JournalResponse, error) {
	return api.JournalResponse{}, f.rec("AssistantTried")
}
func (f *fakeEngine) FolderOpen() (api.OKResponse, error) {
	return api.OKResponse{}, f.rec("FolderOpen")
}
func (f *fakeEngine) ReportSave(context.Context) (api.ReportResult, error) {
	return api.ReportResult{}, f.rec("ReportSave")
}
func (f *fakeEngine) ReportShow() (api.OKResponse, error) {
	return api.OKResponse{}, f.rec("ReportShow")
}
func (f *fakeEngine) FolderDelete() (api.OKResponse, error) {
	return api.OKResponse{}, f.rec("FolderDelete")
}
func (f *fakeEngine) ExposeView(context.Context) (api.ExposeView, error) {
	return api.ExposeView{}, f.rec("ExposeView")
}
func (f *fakeEngine) McpView(context.Context) (api.McpView, error) {
	return api.McpView{}, f.rec("McpView")
}
func (f *fakeEngine) ConnectPlan(context.Context, api.ConnectRequest) (api.PlanResponse, error) {
	return api.PlanResponse{}, f.rec("ConnectPlan")
}
func (f *fakeEngine) ConnectApply(ctx context.Context, _ api.ConnectRequest) (api.ConnectResult, error) {
	if f.applyCtx != nil {
		f.applyCtx <- ctx
		<-f.applyGo
	}
	if f.applyDelay > 0 {
		if f.applyStarted != nil {
			close(f.applyStarted)
		}
		select {
		case <-time.After(f.applyDelay):
		case <-ctx.Done():
			f.mu.Lock()
			f.applyCtxErr = ctx.Err()
			f.mu.Unlock()
			return api.ConnectResult{}, ctx.Err()
		}
		f.mu.Lock()
		f.applyFinished = true
		f.mu.Unlock()
	}
	return api.ConnectResult{}, f.rec("ConnectApply")
}
func (f *fakeEngine) BackupsView(context.Context) (api.BackupsView, error) {
	return api.BackupsView{}, f.rec("BackupsView")
}
func (f *fakeEngine) BackupsApply(context.Context, bool, []string) (api.BackupsView, error) {
	return api.BackupsView{}, f.rec("BackupsApply")
}
func (f *fakeEngine) KitWaive(context.Context, api.KitWaiveRequest) (api.KitVerifyResult, error) {
	return api.KitVerifyResult{OK: true}, f.rec("KitWaive")
}
func (f *fakeEngine) BackupCopy(context.Context) (api.BackupStatus, error) {
	return api.BackupStatus{}, f.rec("BackupCopy")
}
func (f *fakeEngine) VerifyKit(context.Context, api.KitVerifyRequest) (api.KitVerifyResult, error) {
	return api.KitVerifyResult{OK: true}, f.rec("VerifyKit")
}
func (f *fakeEngine) Journal() api.JournalResponse { f.rec("Journal"); return api.JournalResponse{} }
func (f *fakeEngine) Undo(context.Context, []string) (api.UndoResponse, error) {
	return api.UndoResponse{}, f.rec("Undo")
}
func (f *fakeEngine) Quit(context.Context) error {
	f.rec("Quit")
	f.mu.Lock()
	f.quitCalls++
	f.quitSawApply = f.applyFinished
	f.mu.Unlock()
	select {
	case f.quit <- struct{}{}:
	default:
	}
	return nil
}

func newFakeServer(t *testing.T) (*Server, *fakeEngine, *http.Cookie) {
	t.Helper()
	s, code := newTest(t)
	f := s.eng.(*fakeEngine)
	return s, f, login(t, s, code)
}

var sameOrigin = map[string]string{"Sec-Fetch-Site": "same-origin", "Origin": "http://" + testHost}

func post(s *Server, path, body string, ck *http.Cookie, hdr map[string]string) *httptest.ResponseRecorder {
	r := httptest.NewRequest("POST", "http://"+testHost+path, strings.NewReader(body))
	r.Host = testHost
	for k, v := range sameOrigin {
		r.Header.Set(k, v)
	}
	r.Header.Set("Content-Type", "application/json")
	for k, v := range hdr {
		r.Header.Set(k, v)
	}
	if ck != nil {
		r.AddCookie(ck)
	}
	w := httptest.NewRecorder()
	s.Handler().ServeHTTP(w, r)
	return w
}

type contractRoute struct{ method, path, body string }

var contract = []contractRoute{
	{"GET", "/api/catalog?lang=en", ""},
	{"GET", "/api/promise?lang=en", ""},
	{"GET", "/api/state", ""},
	{"POST", "/api/lang", `{"lang":"en"}`},
	{"POST", "/api/theme", `{"theme":"dark"}`},
	{"POST", "/api/goto", `{"step":"find"}`},
	{"GET", "/api/install", ""},
	{"POST", "/api/install/open", ""},
	{"POST", "/api/install/watch", ""},
	{"POST", "/api/find/discover", ""},
	{"POST", "/api/find/connect", `{"url":"x"}`},
	{"POST", "/api/signin/begin", ""},
	{"POST", "/api/check", ""},
	{"POST", "/api/backup/start", ""},
	{"POST", "/api/backup/copy", ""},
	{"GET", "/api/backup/status", ""},
	{"GET", "/api/assistants", ""},
	{"POST", "/api/assistants/open", `{"id":"codex"}`},
	{"POST", "/api/assistants/tried", `{"id":"codex"}`},
	{"POST", "/api/report", ""},
	{"POST", "/api/report/show", ""},
	{"POST", "/api/trail", `{"page":"guide"}`},
	{"POST", "/api/folder/open", ""},
	{"POST", "/api/folder/delete", ""},
	{"GET", "/api/expose", ""},
	{"GET", "/api/mcp", ""},
	{"POST", "/api/connect/plan", `{"assistants":[],"expose":[],"confirm_risky":[],"replace_foreign":[]}`},
	{"POST", "/api/connect/apply", `{"assistants":[],"expose":[],"confirm_risky":[],"replace_foreign":[]}`},
	{"GET", "/api/backups", ""},
	{"POST", "/api/backups/apply", `{"automatic":true,"agents":[]}`},
	{"POST", "/api/backups/kit/verify", `{"last4":"1234"}`},
	{"POST", "/api/backups/kit/waive", `{"understood":true}`},
	{"GET", "/api/journal", ""},
	{"POST", "/api/undo", `{"ids":[]}`},
	{"POST", "/api/quit", ""},
}

// request issues a contract route with the cookie and same-origin headers.
func request(s *Server, rt contractRoute, method string, ck *http.Cookie, hdr map[string]string) *httptest.ResponseRecorder {
	h := map[string]string{}
	for k, v := range sameOrigin {
		h[k] = v
	}
	for k, v := range hdr {
		h[k] = v
	}
	if method == "POST" {
		h["Content-Type"] = "application/json"
	}
	r := httptest.NewRequest(method, "http://"+testHost+rt.path, strings.NewReader(rt.body))
	r.Host = testHost
	for k, v := range h {
		if v == "" {
			r.Header.Del(k)
		} else {
			r.Header.Set(k, v)
		}
	}
	if ck != nil {
		r.AddCookie(ck)
	}
	w := httptest.NewRecorder()
	s.Handler().ServeHTTP(w, r)
	return w
}

func TestEveryContractRouteExists(t *testing.T) {
	for _, rt := range contract {
		s, _, ck := newFakeServer(t)
		w := request(s, rt, rt.method, ck, nil)
		if w.Code != 200 {
			t.Errorf("%s %s: status %d", rt.method, rt.path, w.Code)
		}
		wrong := "POST"
		if rt.method == "POST" {
			wrong = "GET"
		}
		if rt.path == "/api/quit" { // the first call started the quit: use a fresh server
			s, _, ck = newFakeServer(t)
		}
		w = request(s, rt, wrong, ck, nil)
		if w.Code != http.StatusMethodNotAllowed || w.Header().Get("Allow") == "" {
			t.Errorf("%s %s: wrong method %s gave %d", rt.method, rt.path, wrong, w.Code)
		}
		if !strings.Contains(w.Body.String(), "error.method") {
			t.Errorf("%s: 405 body is not the error shape: %s", rt.path, w.Body.String())
		}
	}
	s, _, ck := newFakeServer(t)
	w := request(s, contractRoute{"GET", "/api/nope", ""}, "GET", ck, nil)
	if w.Code != 404 || !strings.Contains(w.Body.String(), `"error":"error.not_found"`) {
		t.Errorf("unknown api path: %d %s", w.Code, w.Body.String())
	}
	w = request(s, contractRoute{"GET", "/api/state/", ""}, "GET", ck, nil)
	if w.Code != 404 {
		t.Errorf("trailing slash: %d", w.Code)
	}
}

func TestEventsRouteExists(t *testing.T) {
	s, _, ck := newFakeServer(t)
	s.pingEvery = time.Hour
	w := request(s, contractRoute{"POST", "/api/events", ""}, "POST", ck, nil)
	if w.Code != 405 {
		t.Fatalf("POST /api/events: %d", w.Code)
	}
}

func TestAPINeedsCookieAndSameOrigin(t *testing.T) {
	for _, rt := range contract {
		s, f, ck := newFakeServer(t)
		w := request(s, rt, rt.method, nil, nil)
		if w.Code != 403 {
			t.Errorf("%s %s without cookie: %d", rt.method, rt.path, w.Code)
		}
		w = request(s, rt, rt.method, ck, map[string]string{"Sec-Fetch-Site": "cross-site"})
		if w.Code != 403 {
			t.Errorf("%s %s cross-site: %d", rt.method, rt.path, w.Code)
		}
		w = request(s, rt, rt.method, ck, map[string]string{"Sec-Fetch-Site": "", "Origin": "http://evil.example"})
		if w.Code != 403 {
			t.Errorf("%s %s foreign origin: %d", rt.method, rt.path, w.Code)
		}
		f.mu.Lock()
		n := len(f.calls)
		f.mu.Unlock()
		if n != 0 {
			t.Errorf("%s %s: the engine was called before the checks passed (%v)", rt.method, rt.path, f.calls)
		}
		w = request(s, rt, rt.method, ck, nil)
		if w.Code != 200 {
			t.Errorf("%s %s with cookie and same-origin: %d", rt.method, rt.path, w.Code)
		}
		if rt.method == "GET" && rt.path != "/api/catalog?lang=en" && len(f.calls) == 0 {
			t.Errorf("%s: handler not reached", rt.path)
		}
	}
}

func TestCallbackWorksWithoutCookie(t *testing.T) {
	s, f, _ := newFakeServer(t)
	f.lang = "en"
	w := do(s, "GET", "/auth/callback?code=SECRETCODE123&state=SECRETSTATE456", nil, nil)
	body := w.Body.String()
	if w.Code != 200 {
		t.Fatalf("status %d", w.Code)
	}
	if !strings.Contains(body, `<meta http-equiv="refresh" content="0;url=/">`) || !strings.Contains(body, "<title>") || !strings.Contains(body, `<a href="/">`) {
		t.Fatalf("page: %s", body)
	}
	for _, bad := range []string{"SECRETCODE123", "SECRETSTATE456", "<script", "style="} {
		if strings.Contains(body, bad) {
			t.Fatalf("page contains %q", bad)
		}
	}
	if f.callback.code != "SECRETCODE123" || f.callback.state != "SECRETSTATE456" {
		t.Fatal("engine did not get code and state")
	}
	if w.Header().Get("Cache-Control") != "no-store" || w.Header().Get("Referrer-Policy") != "no-referrer" ||
		!strings.Contains(w.Header().Get("Content-Security-Policy"), "default-src 'self'") {
		t.Fatalf("headers: %v", w.Header())
	}
	// a bad Host is still refused
	w = do(s, "GET", "/auth/callback?code=a&state=b", map[string]string{"Host": "evil.example"}, nil)
	if w.Code != 403 {
		t.Fatalf("bad host: %d", w.Code)
	}
	// neither code nor error
	w = do(s, "GET", "/auth/callback?state=b", nil, nil)
	if w.Code != 400 {
		t.Fatalf("no code: %d", w.Code)
	}
	// POST is refused
	w = do(s, "POST", "/auth/callback?code=a&state=b", map[string]string{"Origin": "http://" + testHost}, nil)
	if w.Code != 405 {
		t.Fatalf("POST: %d", w.Code)
	}
	// the exemption is for this exact path only
	if w = do(s, "GET", "/auth/callback/x?code=a&state=b", nil, nil); w.Code != 403 {
		t.Fatalf("sub path: %d", w.Code)
	}
	if w = do(s, "GET", "/api/state", sameOrigin, nil); w.Code != 403 {
		t.Fatalf("api without cookie: %d", w.Code)
	}
}

func TestCallbackFailurePage(t *testing.T) {
	s, f, _ := newFakeServer(t)
	f.err = &engine.Error{Key: "engine.signin_bad_state", Status: 400, Detail: "SECRETDETAIL"}
	w := do(s, "GET", "/auth/callback?code=c0de&state=st4te", nil, nil)
	b := w.Body.String()
	if w.Code != 200 || !strings.Contains(b, `content="0;url=/?signin=failed"`) || strings.Contains(b, "SECRETDETAIL") || strings.Contains(b, "c0de") {
		t.Fatalf("%d %s", w.Code, b)
	}
	f2 := newFake()
	s.eng = f2
	w = do(s, "GET", "/auth/callback?error=access_denied&state=x", nil, nil)
	if w.Code != 200 || !strings.Contains(w.Body.String(), "signin=failed") || f2.called("SignInComplete") {
		t.Fatalf("error param: %d %s", w.Code, w.Body.String())
	}
	long := strings.Repeat("a", 5000)
	w = do(s, "GET", "/auth/callback?code="+long+"&state=x", nil, nil)
	if !strings.Contains(w.Body.String(), "signin=failed") || f2.called("SignInComplete") {
		t.Fatal("over-long code was passed on")
	}
}

func TestBadBodies(t *testing.T) {
	cases := []struct {
		name, body string
		hdr        map[string]string
		want       int
	}{
		{"wrong content type", `{"lang":"en"}`, map[string]string{"Content-Type": "text/plain"}, 415},
		{"no content type", `{"lang":"en"}`, map[string]string{"Content-Type": ""}, 415},
		{"oversized", `{"lang":"` + strings.Repeat("a", 2<<20) + `"}`, nil, 400},
		{"unknown field", `{"lang":"en","extra":1}`, nil, 400},
		{"trailing data", `{"lang":"en"} {"lang":"de"}`, nil, 400},
		{"trailing garbage", `{"lang":"en"}x`, nil, 400},
		{"empty", ``, nil, 400},
		{"wrong type", `{"lang":5}`, nil, 400},
		{"not an object", `[]`, nil, 400},
	}
	for _, c := range cases {
		s, f, ck := newFakeServer(t)
		w := post(s, "/api/lang", c.body, ck, c.hdr)
		if w.Code != c.want || !strings.Contains(w.Body.String(), `"error":"error.bad_request"`) {
			t.Errorf("%s: %d %s", c.name, w.Code, w.Body.String())
		}
		if f.called("SetLang") {
			t.Errorf("%s: reached the engine", c.name)
		}
	}
	s, _, ck := newFakeServer(t)
	if w := post(s, "/api/lang", `{"lang":"en"}`, ck, map[string]string{"Content-Type": "application/json; charset=utf-8"}); w.Code != 200 {
		t.Errorf("charset content type: %d", w.Code)
	}
}

func TestEngineErrorMapping(t *testing.T) {
	s, f, ck := newFakeServer(t)
	f.err = &engine.Error{Key: "engine.busy", Detail: "check", Status: 409}
	w := post(s, "/api/goto", `{"step":"find"}`, ck, nil)
	if w.Code != 409 || strings.TrimSpace(w.Body.String()) != `{"error":"engine.busy","detail":"check"}` {
		t.Fatalf("%d %s", w.Code, w.Body.String())
	}
	if ct := w.Header().Get("Content-Type"); ct != "application/json; charset=utf-8" || w.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("headers %v", w.Header())
	}
	// wrapped errors still map
	f.err = errors.Join(errors.New("x"), &engine.Error{Key: "engine.not_signed_in", Status: 401})
	w = post(s, "/api/goto", `{"step":"find"}`, ck, nil)
	if w.Code != 401 || !strings.Contains(w.Body.String(), "engine.not_signed_in") {
		t.Fatalf("%d %s", w.Code, w.Body.String())
	}
	// a nonsense status becomes 500
	f.err = &engine.Error{Key: "engine.x", Status: 0}
	if w = post(s, "/api/goto", `{"step":"find"}`, ck, nil); w.Code != 500 {
		t.Fatalf("status 0: %d", w.Code)
	}
}

func TestUnknownErrorHasNoDetail(t *testing.T) {
	s, f, ck := newFakeServer(t)
	f.err = errors.New("password=hunter2 at /home/anne")
	w := post(s, "/api/goto", `{"step":"find"}`, ck, nil)
	if w.Code != 500 || strings.TrimSpace(w.Body.String()) != `{"error":"error.internal"}` {
		t.Fatalf("%d %s", w.Code, w.Body.String())
	}
}

func TestResponsesNeverNull(t *testing.T) {
	for _, rt := range contract {
		if rt.path == "/api/quit" {
			continue
		}
		s, _, ck := newFakeServer(t)
		w := request(s, rt, rt.method, ck, nil)
		if strings.Contains(w.Body.String(), "null") {
			t.Errorf("%s %s: %s", rt.method, rt.path, w.Body.String())
		}
		if ct := w.Header().Get("Content-Type"); ct != "application/json; charset=utf-8" || w.Header().Get("Cache-Control") != "no-store" {
			t.Errorf("%s: headers %v", rt.path, w.Header())
		}
	}
	// the undo request with ids omitted means "everything": nil becomes []
	s, _, ck := newFakeServer(t)
	if w := post(s, "/api/undo", `{}`, ck, nil); w.Code != 200 {
		t.Errorf("undo {}: %d", w.Code)
	}
}

func TestCatalogEndpoint(t *testing.T) {
	s, _, ck := newFakeServer(t)
	for _, q := range []string{"?lang=en", "?lang=zz", "", "?lang=../x"} {
		w := request(s, contractRoute{"GET", "/api/catalog" + q, ""}, "GET", ck, nil)
		var c api.Catalog
		if err := json.Unmarshal(w.Body.Bytes(), &c); err != nil {
			t.Fatal(err)
		}
		if c.Lang != "en" || len(c.Steps) != 11 || len(c.Languages) == 0 || c.Texts["error.not_found"] == "" || c.Texts["server.callback.title"] == "" {
			t.Errorf("%q: lang %q steps %d texts %d", q, c.Lang, len(c.Steps), len(c.Texts))
		}
	}
}

func TestLongCallSurvivesClientDisconnect(t *testing.T) {
	s, f, ck := newFakeServer(t)
	f.applyCtx = make(chan context.Context, 1)
	f.applyGo = make(chan struct{})
	reqCtx, cancel := context.WithCancel(context.Background())
	r := httptest.NewRequest("POST", "http://"+testHost+"/api/connect/apply",
		strings.NewReader(`{"assistants":[],"expose":[],"confirm_risky":[],"replace_foreign":[]}`)).WithContext(reqCtx)
	r.Host = testHost
	for k, v := range sameOrigin {
		r.Header.Set(k, v)
	}
	r.Header.Set("Content-Type", "application/json")
	r.AddCookie(ck)
	done := make(chan struct{})
	go func() { s.Handler().ServeHTTP(httptest.NewRecorder(), r); close(done) }()
	engCtx := <-f.applyCtx
	cancel() // the browser tab closes
	time.Sleep(50 * time.Millisecond)
	if err := engCtx.Err(); err != nil {
		t.Fatalf("the engine's context was cancelled with the request: %v", err)
	}
	if dl, ok := engCtx.Deadline(); !ok || time.Until(dl) < 5*time.Minute {
		t.Fatal("no generous deadline on the long call")
	}
	close(f.applyGo)
	<-done
	s.stop()
	if engCtx.Err() == nil {
		// the call's own cancel ran on return, so it is finished either way
		t.Fatal("context should be released after the call")
	}
}

func readFrames(t *testing.T, sc *bufio.Scanner, n int) []string {
	t.Helper()
	var out []string
	var cur []string
	for len(out) < n && sc.Scan() {
		l := sc.Text()
		if l == "" {
			if len(cur) > 0 {
				out = append(out, strings.Join(cur, "\n"))
				cur = nil
			}
			continue
		}
		cur = append(cur, l)
	}
	return out
}

func startLive(t *testing.T) (*Server, *fakeEngine, string, *http.Cookie, context.CancelFunc, chan error) {
	t.Helper()
	s, _ := newTest(t)
	f := s.eng.(*fakeEngine)
	_, open, err := s.Listen()
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	errc := make(chan error, 1)
	go func() { errc <- s.Serve(ctx) }()
	t.Cleanup(cancel)
	// start code
	req, _ := http.NewRequest("GET", open, nil)
	cl := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := cl.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	var ck *http.Cookie
	for _, c := range resp.Cookies() {
		ck = c
	}
	if ck == nil {
		t.Fatal("no cookie")
	}
	return s, f, "http://" + s.host, ck, cancel, errc
}

func openStream(t *testing.T, base string, ck *http.Cookie) (*http.Response, *bufio.Scanner) {
	t.Helper()
	req, _ := http.NewRequest("GET", base+"/api/events", nil)
	req.AddCookie(ck)
	req.Header.Set("Sec-Fetch-Site", "same-origin")
	resp, err := (&http.Client{}).Do(req)
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != 200 || !strings.HasPrefix(resp.Header.Get("Content-Type"), "text/event-stream") ||
		resp.Header.Get("Cache-Control") != "no-store" || resp.Header.Get("Content-Encoding") != "" {
		t.Fatalf("stream headers: %d %v", resp.StatusCode, resp.Header)
	}
	return resp, bufio.NewScanner(resp.Body)
}

func TestEventsStream(t *testing.T) {
	s, f, base, ck, cancel, errc := startLive(t)
	s.pingEvery = 100 * time.Millisecond
	f.lang = "en"
	resp, sc := openStream(t, base, ck)
	defer resp.Body.Close()
	fr := readFrames(t, sc, 1)
	if len(fr) != 1 || !strings.HasPrefix(fr[0], "event: state\ndata: {") || !strings.Contains(fr[0], `"links":{}`) {
		t.Fatalf("first frame: %v", fr)
	}
	s.hub.Publish("backup", api.BackupStatus{State: api.BackupRunning, Stage: "x"})
	s.hub.Publish("connect", api.ConnectEvent{Index: 2})
	got := readFrames(t, sc, 2)
	if len(got) < 2 || !strings.HasPrefix(got[0], "event: backup\ndata: {") ||
		!strings.Contains(got[1], `"params":{}`) {
		t.Fatalf("frames: %v", got)
	}
	// a ping comment arrives while idle
	sawPing := false
	for i := 0; i < 20 && sc.Scan(); i++ {
		if sc.Text() == ": ping" {
			sawPing = true
			break
		}
	}
	if !sawPing {
		t.Fatal("no ping")
	}
	cancel() // shutdown ends the stream
	deadline := time.After(5 * time.Second)
	ended := make(chan struct{})
	go func() {
		for sc.Scan() {
		}
		close(ended)
	}()
	select {
	case <-ended:
	case <-deadline:
		t.Fatal("stream did not end on shutdown")
	}
	select {
	case err := <-errc:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Serve did not return")
	}
}

func TestSlowClientIsDroppedWithoutBlocking(t *testing.T) {
	h := NewHub()
	slow := h.subscribe() // never read
	fast := h.subscribe()
	done := make(chan struct{})
	go func() {
		for i := 0; i < clientBuffer*3; i++ {
			h.Publish("state", api.State{})
			select {
			case <-fast.ch:
			default:
			}
		}
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("Publish blocked on a slow client")
	}
	if h.clientCount() != 1 {
		t.Fatalf("clients left: %d", h.clientCount())
	}
	n := 0
	for range slow.ch { // closed after the drop: the buffered frames drain, then it ends
		n++
	}
	if n != clientBuffer {
		t.Fatalf("slow client had %d frames", n)
	}
	h.unsubscribe(slow) // second removal is harmless
}

func TestQuitAnswersThenStops(t *testing.T) {
	s, f, base, ck, _, errc := startLive(t)
	req, _ := http.NewRequest("POST", base+"/api/quit", bytes.NewReader(nil))
	req.AddCookie(ck)
	req.Header.Set("Sec-Fetch-Site", "same-origin")
	req.Header.Set("Origin", base)
	resp, err := (&http.Client{}).Do(req)
	if err != nil {
		t.Fatal(err)
	}
	var b bytes.Buffer
	_, _ = b.ReadFrom(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != 200 || strings.TrimSpace(b.String()) != "{}" {
		t.Fatalf("quit answer: %d %q", resp.StatusCode, b.String())
	}
	select {
	case <-f.quit:
	case <-time.After(5 * time.Second):
		t.Fatal("engine.Quit was not called")
	}
	select {
	case err := <-errc:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("server did not stop")
	}
	if _, err := (&http.Client{Timeout: time.Second}).Get(base + "/"); err == nil {
		t.Fatal("still listening")
	}
	if f.origin != "http://"+s.host {
		t.Fatalf("origin %q", f.origin)
	}
}

// ---------------------------------------------------------------- fix round 1

const applyBody = `{"assistants":[],"expose":[],"confirm_risky":[],"replace_foreign":[]}`

func liveReq(t *testing.T, base string, ck *http.Cookie, method, path, body string) (*http.Response, string) {
	t.Helper()
	req, _ := http.NewRequest(method, base+path, strings.NewReader(body))
	req.AddCookie(ck)
	req.Header.Set("Sec-Fetch-Site", "same-origin")
	if method == "POST" {
		req.Header.Set("Origin", base)
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := (&http.Client{Timeout: 20 * time.Second}).Do(req)
	if err != nil {
		return nil, ""
	}
	defer resp.Body.Close()
	var b bytes.Buffer
	_, _ = b.ReadFrom(resp.Body)
	return resp, b.String()
}

func TestQuitWaitsForRunningApply(t *testing.T) {
	s, f, base, ck, _, errc := startLive(t)
	f.applyDelay = 500 * time.Millisecond
	f.applyStarted = make(chan struct{})
	type res struct {
		code int
		body string
	}
	applied := make(chan res, 1)
	go func() {
		resp, b := liveReq(t, base, ck, "POST", "/api/connect/apply", applyBody)
		if resp == nil {
			applied <- res{}
			return
		}
		applied <- res{resp.StatusCode, b}
	}()
	<-f.applyStarted
	if resp, _ := liveReq(t, base, ck, "POST", "/api/quit", ""); resp == nil || resp.StatusCode != 200 {
		t.Fatal("quit not answered")
	}
	select {
	case r := <-applied:
		if r.code != 200 {
			t.Fatalf("the running apply got %d %s", r.code, r.body)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("apply never answered")
	}
	select {
	case err := <-errc:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("server did not stop")
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.applyCtxErr != nil {
		t.Fatalf("the apply's context was cancelled: %v", f.applyCtxErr)
	}
	if !f.applyFinished || !f.quitSawApply {
		t.Fatalf("engine.Quit ran before the apply finished (finished=%v sawApply=%v)", f.applyFinished, f.quitSawApply)
	}
	_ = s
}

func TestQuittingRefusesNewWork(t *testing.T) {
	s, f, base, ck, _, errc := startLive(t)
	f.applyDelay = 1500 * time.Millisecond
	f.applyStarted = make(chan struct{})
	go liveReq(t, base, ck, "POST", "/api/connect/apply", applyBody)
	<-f.applyStarted
	resp, sc := openStream(t, base, ck)
	defer resp.Body.Close()
	readFrames(t, sc, 1)
	liveReq(t, base, ck, "POST", "/api/quit", "")
	time.Sleep(100 * time.Millisecond)
	for _, rt := range contract {
		if rt.path == "/api/quit" {
			continue
		}
		method := rt.method
		r, body := liveReq(t, base, ck, method, rt.path, rt.body)
		if r == nil || r.StatusCode != 503 || !strings.Contains(body, `"error":"error.quitting"`) {
			t.Errorf("%s %s while quitting: %v %s", method, rt.path, r, body)
		}
	}
	if r, _ := liveReq(t, base, ck, "GET", "/api/events", ""); r == nil || r.StatusCode != 503 {
		t.Error("new event stream accepted while quitting")
	}
	if f.called("SetLang") || f.called("Goto") || f.called("SignInBegin") {
		t.Error("engine did new work while quitting")
	}
	r, body := liveReq(t, base, ck, "GET", "/auth/callback?code=a&state=b", "")
	if r == nil || r.StatusCode != 200 || !strings.Contains(body, "signin=failed") || f.called("SignInComplete") {
		t.Errorf("callback while quitting: %v %s", r, body)
	}
	ended := make(chan struct{})
	go func() {
		for sc.Scan() {
		}
		close(ended)
	}()
	select {
	case <-ended:
	case <-time.After(1200 * time.Millisecond):
		t.Fatal("the event stream stayed open while quitting")
	}
	select {
	case <-errc:
	case <-time.After(10 * time.Second):
		t.Fatal("server did not stop")
	}
	_ = s
}

func TestQuitRunsOnce(t *testing.T) {
	for i := 0; i < 5; i++ {
		_, f, base, ck, cancel, errc := startLive(t)
		var wg sync.WaitGroup
		wg.Add(2)
		go func() { defer wg.Done(); cancel() }() // the signal
		go func() { defer wg.Done(); liveReq(t, base, ck, "POST", "/api/quit", "") }()
		wg.Wait()
		select {
		case <-errc:
		case <-time.After(10 * time.Second):
			t.Fatal("server did not stop")
		}
		f.mu.Lock()
		n := f.quitCalls
		f.mu.Unlock()
		if n != 1 {
			t.Fatalf("round %d: engine.Quit called %d times", i, n)
		}
	}
}

func TestQuitWaitIsBounded(t *testing.T) {
	s, f, base, ck, cancel, errc := startLive(t)
	s.quitWait = 300 * time.Millisecond
	f.applyCtx = make(chan context.Context, 1)
	f.applyGo = make(chan struct{})
	go liveReq(t, base, ck, "POST", "/api/connect/apply", applyBody)
	<-f.applyCtx // a handler that never returns
	cancel()
	select {
	case <-errc:
	case <-time.After(10 * time.Second):
		t.Fatal("a stuck call held the exit")
	}
	close(f.applyGo)
}

func TestPanicIsAnsweredAndHarmless(t *testing.T) {
	s, f, base, ck, _, errc := startLive(t)
	f.panicLang = true
	r, body := liveReq(t, base, ck, "POST", "/api/lang", `{"lang":"en"}`)
	if r == nil || r.StatusCode != 500 || strings.TrimSpace(body) != `{"error":"error.internal"}` || strings.Contains(body, "hunter2") {
		t.Fatalf("%v %s", r, body)
	}
	if r, _ := liveReq(t, base, ck, "GET", "/api/state", ""); r == nil || r.StatusCode != 200 {
		t.Fatal("server unusable after a panic")
	}
	liveReq(t, base, ck, "POST", "/api/quit", "")
	select {
	case <-errc:
	case <-time.After(5 * time.Second):
		t.Fatal("a panicked handler left the in-flight counter wrong: quit hung")
	}
	_ = s
}

// the gate: every contract route, many ways to be refused, zero engine calls
func TestGateMatrix(t *testing.T) {
	rows := []struct {
		name string
		hdr  map[string]string // "" deletes
		ck   bool
	}{
		{"same-site with origin", map[string]string{"Sec-Fetch-Site": "same-site"}, true},
		{"same-site without origin", map[string]string{"Sec-Fetch-Site": "same-site", "Origin": ""}, true},
		{"origin null", map[string]string{"Sec-Fetch-Site": "", "Origin": "null"}, true},
		{"fetch-site none", map[string]string{"Sec-Fetch-Site": "none"}, true},
		{"curl-like", map[string]string{"Sec-Fetch-Site": "", "Origin": ""}, true},
		{"cross-site", map[string]string{"Sec-Fetch-Site": "cross-site"}, true},
		{"no cookie", nil, false},
	}
	for _, rt := range contract {
		for _, row := range rows {
			s, f, ck := newFakeServer(t)
			if !row.ck {
				ck = nil
			}
			w := request(s, rt, rt.method, ck, row.hdr)
			if w.Code != 403 {
				t.Errorf("%s %s [%s]: %d", rt.method, rt.path, row.name, w.Code)
			}
			if len(f.calls) != 0 {
				t.Errorf("%s %s [%s]: engine called %v", rt.method, rt.path, row.name, f.calls)
			}
		}
		// HEAD, even fully authenticated, never reaches the engine
		s, f, ck := newFakeServer(t)
		w := request(s, rt, "HEAD", ck, nil)
		if w.Code != 405 || len(f.calls) != 0 {
			t.Errorf("HEAD %s: %d calls %v", rt.path, w.Code, f.calls)
		}
	}
	s, _, ck := newFakeServer(t)
	if w := request(s, contractRoute{"GET", "/api/events", ""}, "HEAD", ck, nil); w.Code != 405 {
		t.Errorf("HEAD /api/events: %d", w.Code)
	}
}

func TestBodySizeBoundary(t *testing.T) {
	pre, suf := `{"lang":"`, `"}`
	exact := pre + strings.Repeat("a", 1<<20-len(pre)-len(suf)) + suf
	if len(exact) != 1<<20 {
		t.Fatal("test body is not 1 MiB")
	}
	s, f, ck := newFakeServer(t)
	if w := post(s, "/api/lang", exact, ck, nil); w.Code != 200 || !f.called("SetLang") {
		t.Fatalf("1 MiB: %d", w.Code)
	}
	s, f, ck = newFakeServer(t)
	if w := post(s, "/api/lang", exact+" ", ck, nil); w.Code != 400 || f.called("SetLang") {
		t.Fatalf("1 MiB + 1: %d", w.Code)
	}
	// chunked: no Content-Length
	r := httptest.NewRequest("POST", "http://"+testHost+"/api/lang", io.NopCloser(strings.NewReader(exact+" ")))
	r.ContentLength = -1
	r.TransferEncoding = []string{"chunked"}
	r.Host = testHost
	for k, v := range sameOrigin {
		r.Header.Set(k, v)
	}
	r.Header.Set("Content-Type", "application/json")
	r.AddCookie(ck)
	w := httptest.NewRecorder()
	s.Handler().ServeHTTP(w, r)
	if w.Code != 400 || f.called("SetLang") {
		t.Fatalf("chunked over the limit: %d", w.Code)
	}
}

// The emergency kit proof has its own limit of 64 KB, to the byte, and the
// tick that used to confirm the kit is gone from the apply body.
func TestKitVerifyBodyLimitAndNoTick(t *testing.T) {
	pre, suf := `{"file":"`, `"}`
	exact := pre + strings.Repeat("a", 64<<10-len(pre)-len(suf)) + suf
	if len(exact) != 64<<10 {
		t.Fatal("test body is not 64 KB")
	}
	s, f, ck := newFakeServer(t)
	if w := post(s, "/api/backups/kit/verify", exact, ck, nil); w.Code != 200 || !f.called("VerifyKit") {
		t.Fatalf("64 KB: %d %s", w.Code, w.Body.String())
	}
	s, f, ck = newFakeServer(t)
	if w := post(s, "/api/backups/kit/verify", exact+" ", ck, nil); w.Code != 400 || f.called("VerifyKit") {
		t.Fatalf("64 KB + 1: %d", w.Code)
	}
	s, f, ck = newFakeServer(t)
	if w := post(s, "/api/backups/kit/verify", `{"last4":"1234","extra":1}`, ck, nil); w.Code != 400 || f.called("VerifyKit") {
		t.Fatalf("unknown field: %d", w.Code)
	}
	if w := post(s, "/api/backups/apply", `{"automatic":true,"agents":[],"kit_saved":true}`, ck, nil); w.Code != 400 || f.called("BackupsApply") {
		t.Fatalf("the old kit_saved tick: %d", w.Code)
	}
	// a body on the copy route (it takes none) is refused before anything runs
	if w := post(s, "/api/backup/copy", `{}`, ck, nil); w.Code != 400 || f.called("BackupCopy") {
		t.Fatalf("body on the copy route: %d", w.Code)
	}
}

func TestCallbackReflectsNothingMore(t *testing.T) {
	s, f, _ := newFakeServer(t)
	for _, q := range []string{
		"code=%3Cscript%3Ealert(1)%3C%2Fscript%3E&state=%22%3E%3Cimg+src%3Dx%3E",
		"error=%3Cimg+src%3Dx+onerror%3Dalert(1)%3E&state=s",
	} {
		w := do(s, "GET", "/auth/callback?"+q, nil, nil)
		b := w.Body.String()
		for _, bad := range []string{"<script", "<img", "alert", "onerror", "src=x"} {
			if strings.Contains(b, bad) {
				t.Fatalf("%s: page contains %q", q, bad)
			}
		}
		if w.Code != 200 {
			t.Fatalf("%d", w.Code)
		}
	}
	f.mu.Lock()
	f.calls = nil
	f.mu.Unlock()
	w := do(s, "HEAD", "/auth/callback?code=a&state=b", nil, nil)
	if w.Code == 200 || f.called("SignInComplete") {
		t.Fatalf("HEAD callback: %d calls %v", w.Code, f.calls)
	}
}

func TestPlainAPI404IsJSON(t *testing.T) {
	s, _, ck := newFakeServer(t)
	for _, p := range []string{"/api", "/api/", "/api//state", "/api/state/../state", "/api/%2e%2e/state"} {
		w := request(s, contractRoute{"GET", p, ""}, "GET", ck, nil)
		if w.Code == 200 {
			t.Errorf("%s: 200", p)
		}
		if strings.HasPrefix(p, "/api/") && !strings.Contains(w.Header().Get("Content-Type"), "json") && w.Code != 403 {
			t.Errorf("%s: %d %q", p, w.Code, w.Header().Get("Content-Type"))
		}
	}
}

// ---------------------------------------------------------------- fix round 2

func TestNoBodyRouteDoesNotWaitForABody(t *testing.T) {
	s, f, base, ck, _, errc := startLive(t)
	conn, err := net.Dial("tcp", s.host)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	fmt.Fprintf(conn, "POST /api/check HTTP/1.1\r\nHost: %s\r\nCookie: %s=%s\r\nSec-Fetch-Site: same-origin\r\n"+
		"Origin: %s\r\nContent-Type: application/json\r\nContent-Length: 10\r\n\r\n", s.host, ck.Name, ck.Value, base)
	_ = conn.SetReadDeadline(time.Now().Add(2 * time.Second))
	line, err := bufio.NewReader(conn).ReadString('\n')
	if err != nil || !strings.Contains(line, " 400 ") {
		t.Fatalf("no prompt 400 for a body on a no-body route: %q %v", line, err)
	}
	if f.called("Check") {
		t.Fatal("the engine ran with an unread body pending")
	}
	t0 := time.Now()
	liveReq(t, base, ck, "POST", "/api/quit", "")
	select {
	case <-errc:
	case <-time.After(5 * time.Second):
		t.Fatal("quit delayed by the open connection")
	}
	if time.Since(t0) > 4*time.Second {
		t.Fatalf("quit took %v", time.Since(t0))
	}
}

func TestPanicInEventsReleasesSubscription(t *testing.T) {
	s, f, base, ck, _, errc := startLive(t)
	f.mu.Lock()
	f.panicState = true
	f.mu.Unlock()
	req, _ := http.NewRequest("GET", base+"/api/events", nil)
	req.AddCookie(ck)
	req.Header.Set("Sec-Fetch-Site", "same-origin")
	if resp, err := (&http.Client{Timeout: 5 * time.Second}).Do(req); err == nil {
		_, _ = io.Copy(io.Discard, resp.Body)
		resp.Body.Close()
	}
	for i := 0; i < 50 && s.hub.clientCount() != 0; i++ {
		time.Sleep(50 * time.Millisecond)
	}
	if n := s.hub.clientCount(); n != 0 {
		t.Fatalf("%d subscription(s) left after a panic", n)
	}
	f.mu.Lock()
	f.panicState = false
	f.mu.Unlock()
	if r, _ := liveReq(t, base, ck, "GET", "/api/state", ""); r == nil || r.StatusCode != 200 {
		t.Fatal("server unusable after a panic in the events handler")
	}
	s.hub.Publish("state", api.State{}) // the hub still works
	liveReq(t, base, ck, "POST", "/api/quit", "")
	select {
	case <-errc:
	case <-time.After(5 * time.Second):
		t.Fatal("quit hung")
	}
}

// ---------------------------------------------------------------- fix round 3

func waitStopped(t *testing.T, errc chan error, within time.Duration) time.Duration {
	t.Helper()
	t0 := time.Now()
	select {
	case <-errc:
		return time.Since(t0)
	case <-time.After(within):
		t.Fatal("server did not stop")
	}
	return 0
}

func quitCount(f *fakeEngine) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.quitCalls
}

func TestIdleQuitAfterSubscriberLeaves(t *testing.T) {
	s, f, base, ck, _, errc := startLive(t)
	s.setIdle(400*time.Millisecond, time.Hour, 20*time.Millisecond)
	resp, sc := openStream(t, base, ck)
	readFrames(t, sc, 1)
	resp.Body.Close()
	left := time.Now()
	waitStopped(t, errc, 5*time.Second)
	if time.Since(left) < 300*time.Millisecond {
		t.Fatalf("quit after only %v", time.Since(left))
	}
	if n := quitCount(f); n != 1 {
		t.Fatalf("engine.Quit called %d times", n)
	}
}

func TestIdleNeverOpened(t *testing.T) {
	s, f, _, _, _, errc := startLive(t)
	s.setIdle(time.Hour, 300*time.Millisecond, 20*time.Millisecond)
	waitStopped(t, errc, 5*time.Second)
	if n := quitCount(f); n != 1 {
		t.Fatalf("engine.Quit called %d times", n)
	}
}

func TestIdleReconnectCancels(t *testing.T) {
	s, f, base, ck, _, errc := startLive(t)
	s.setIdle(500*time.Millisecond, time.Hour, 20*time.Millisecond)
	resp, sc := openStream(t, base, ck)
	readFrames(t, sc, 1)
	resp.Body.Close()
	time.Sleep(250 * time.Millisecond)
	resp2, sc2 := openStream(t, base, ck) // a reload
	defer resp2.Body.Close()
	readFrames(t, sc2, 1)
	select {
	case <-errc:
		t.Fatal("quit although a subscriber was connected")
	case <-time.After(1200 * time.Millisecond):
	}
	if n := quitCount(f); n != 0 {
		t.Fatalf("engine.Quit called %d times", n)
	}
	// an API request also resets the timer
	resp2.Body.Close()
	for i := 0; i < 6; i++ {
		liveReq(t, base, ck, "GET", "/api/state", "")
		time.Sleep(150 * time.Millisecond)
	}
	if n := quitCount(f); n != 0 {
		t.Fatalf("quit although requests kept coming (%d)", n)
	}
}

func TestIdleWaitsForRunningCall(t *testing.T) {
	s, f, base, ck, _, errc := startLive(t)
	f.applyDelay = 900 * time.Millisecond
	f.applyStarted = make(chan struct{})
	s.setIdle(200*time.Millisecond, time.Hour, 20*time.Millisecond)
	resp, sc := openStream(t, base, ck)
	readFrames(t, sc, 1)
	resp.Body.Close()
	done := make(chan int, 1)
	go func() {
		r, _ := liveReq(t, base, ck, "POST", "/api/connect/apply", applyBody)
		if r == nil {
			done <- 0
			return
		}
		done <- r.StatusCode
	}()
	<-f.applyStarted
	time.Sleep(500 * time.Millisecond) // well past the idle time, call still running
	if n := quitCount(f); n != 0 {
		t.Fatal("idle quit started while a call was running")
	}
	if code := <-done; code != 200 {
		t.Fatalf("apply: %d", code)
	}
	waitStopped(t, errc, 5*time.Second)
	f.mu.Lock()
	defer f.mu.Unlock()
	if !f.quitSawApply || f.quitCalls != 1 {
		t.Fatalf("quitSawApply=%v calls=%d", f.quitSawApply, f.quitCalls)
	}
}

func TestSessionEndedPage(t *testing.T) {
	s, f, _ := newFakeServer(t)
	f.lang = "en"
	for _, p := range []string{"/", "/index.html", "/start?code=wrong", "/anything"} {
		w := do(s, "GET", p, nil, nil)
		b := w.Body.String()
		if w.Code != 403 || !strings.HasPrefix(w.Header().Get("Content-Type"), "text/html") {
			t.Errorf("%s: %d %q", p, w.Code, w.Header().Get("Content-Type"))
		}
		for _, bad := range []string{"<script", "<link", "<img", "<style", "src=", "http://", "https://"} {
			if strings.Contains(b, bad) {
				t.Errorf("%s: page contains %q", p, bad)
			}
		}
		if !strings.Contains(b, "<title>") || !strings.Contains(b, "start the program again") {
			t.Errorf("%s: page text: %s", p, b)
		}
		if !strings.Contains(w.Header().Get("Content-Security-Policy"), "default-src 'self'") || w.Header().Get("Cache-Control") != "no-store" {
			t.Errorf("%s: headers %v", p, w.Header())
		}
	}
	// /api/ keeps its plain refusal, and a bad Host still gets nothing special
	w := do(s, "GET", "/api/state", nil, nil)
	if w.Code != 403 || strings.Contains(w.Header().Get("Content-Type"), "html") {
		t.Errorf("api: %d %q", w.Code, w.Header().Get("Content-Type"))
	}
	w = do(s, "GET", "/", map[string]string{"Host": "evil.example"}, nil)
	if w.Code != 403 || strings.Contains(w.Body.String(), "<title>") {
		t.Errorf("bad host got the page")
	}
}

// ---------------------------------------------------------------- fix round 4

func TestIdleDuringSignIn(t *testing.T) {
	// begin, then no subscriber for longer than the short limit: still running;
	// the callback brings the short limit back
	s, f, base, ck, _, errc := startLive(t)
	s.setIdle(300*time.Millisecond, 3*time.Second, 20*time.Millisecond)
	resp, sc := openStream(t, base, ck)
	readFrames(t, sc, 1)
	resp.Body.Close()
	if r, _ := liveReq(t, base, ck, "POST", "/api/signin/begin", ""); r == nil || r.StatusCode != 200 {
		t.Fatal("signin/begin failed")
	}
	select {
	case <-errc:
		t.Fatal("quit during sign-in within the short limit")
	case <-time.After(1200 * time.Millisecond):
	}
	if r, _ := liveReq(t, base, ck, "GET", "/auth/callback?code=a&state=b", ""); r == nil || r.StatusCode != 200 {
		t.Fatal("callback failed")
	}
	if d := waitStopped(t, errc, 2*time.Second); d > 1500*time.Millisecond {
		t.Fatalf("short limit did not apply after the callback (%v)", d)
	}
	if n := quitCount(f); n != 1 {
		t.Fatalf("Quit %d times", n)
	}
}

func TestIdleDuringSignInSubscriberRestoresShortLimit(t *testing.T) {
	s, _, base, ck, _, errc := startLive(t)
	s.setIdle(300*time.Millisecond, 3*time.Second, 20*time.Millisecond)
	resp, sc := openStream(t, base, ck)
	readFrames(t, sc, 1)
	resp.Body.Close()
	liveReq(t, base, ck, "POST", "/api/signin/begin", "")
	time.Sleep(600 * time.Millisecond)
	resp, sc = openStream(t, base, ck) // the tab came back
	readFrames(t, sc, 1)
	resp.Body.Close()
	if d := waitStopped(t, errc, 2*time.Second); d > 1500*time.Millisecond {
		t.Fatalf("short limit did not apply after the subscriber returned (%v)", d)
	}
}

func TestIdleDuringSignInLongLimitStillQuits(t *testing.T) {
	s, f, base, ck, _, errc := startLive(t)
	s.setIdle(200*time.Millisecond, 1500*time.Millisecond, 20*time.Millisecond)
	resp, sc := openStream(t, base, ck)
	readFrames(t, sc, 1)
	resp.Body.Close()
	liveReq(t, base, ck, "POST", "/api/signin/begin", "")
	if d := waitStopped(t, errc, 5*time.Second); d < 1000*time.Millisecond {
		t.Fatalf("quit after %v, before the long limit", d)
	}
	if n := quitCount(f); n != 1 {
		t.Fatalf("Quit %d times", n)
	}
}

func TestFailedSignInBeginDoesNotExtend(t *testing.T) {
	s, f, base, ck, _, errc := startLive(t)
	f.err = &engine.Error{Key: "engine.no_address", Status: 409}
	s.setIdle(300*time.Millisecond, 10*time.Second, 20*time.Millisecond)
	resp, sc := openStream(t, base, ck)
	readFrames(t, sc, 1)
	resp.Body.Close()
	liveReq(t, base, ck, "POST", "/api/signin/begin", "")
	waitStopped(t, errc, 3*time.Second)
}

// ---------------------------------------------------------------- fix round 6

func reopenReq(s *Server, method string, hdr map[string]string) *httptest.ResponseRecorder {
	return internalReq(s, "/internal/reopen", method, hdr)
}

func internalReq(s *Server, path, method string, hdr map[string]string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, "http://"+testHost+path, nil)
	r.Host = testHost
	for k, v := range hdr {
		if k == "Host" {
			r.Host = v
		} else {
			r.Header.Set(k, v)
		}
	}
	w := httptest.NewRecorder()
	s.Handler().ServeHTTP(w, r)
	return w
}

func reopenURL(t *testing.T, w *httptest.ResponseRecorder) string {
	t.Helper()
	var v struct {
		Open string `json:"open"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &v); err != nil {
		t.Fatalf("body %q: %v", w.Body.String(), err)
	}
	return v.Open
}

func TestInternalEndpointsRefuseEveryoneButTheProgram(t *testing.T) {
	good := map[string]string{"X-Reopen-Key": "the-right-key"}
	with := func(k, v string) map[string]string {
		m := map[string]string{"X-Reopen-Key": "the-right-key"}
		m[k] = v
		return m
	}
	for _, path := range []string{"/internal/reopen", "/internal/quit"} {
		s, _ := newTest(t)
		s.SetInstanceKey("the-right-key")
		before := s.code
		for name, c := range map[string]struct {
			method string
			hdr    map[string]string
			want   int
		}{
			"wrong key":       {"POST", map[string]string{"X-Reopen-Key": "nope"}, 403},
			"no key":          {"POST", nil, 403},
			"empty key":       {"POST", map[string]string{"X-Reopen-Key": ""}, 403},
			"origin":          {"POST", with("Origin", "http://"+testHost), 403},
			"foreign origin":  {"POST", with("Origin", "http://evil.example"), 403},
			"origin null":     {"POST", with("Origin", "null"), 403},
			"referer":         {"POST", with("Referer", "http://evil.example/"), 403},
			"fetch site":      {"POST", with("Sec-Fetch-Site", "same-origin"), 403},
			"fetch site none": {"POST", with("Sec-Fetch-Site", "none"), 403},
			"bad host":        {"POST", with("Host", "evil.example"), 403},
			"GET":             {"GET", good, 405},
			"HEAD":            {"HEAD", good, 405},
		} {
			w := internalReq(s, path, c.method, c.hdr)
			if w.Code != c.want {
				t.Errorf("%s %s: %d", path, name, w.Code)
			}
			if strings.Contains(w.Body.String(), "code=") {
				t.Errorf("%s %s: a refused request got a start address", path, name)
			}
		}
		if s.code != before || s.isQuitting() {
			t.Fatalf("%s: a refused request changed the start code or started the quit", path)
		}
		// without a configured key nothing gets through
		s2, _ := newTest(t)
		if w := internalReq(s2, path, "POST", map[string]string{"X-Reopen-Key": ""}); w.Code != 403 {
			t.Fatalf("%s unset key: %d", path, w.Code)
		}
	}
}

func TestReopen(t *testing.T) {
	good := map[string]string{"X-Reopen-Key": "the-right-key"}
	s, _ := newTest(t)
	s.SetInstanceKey("the-right-key")
	before := s.code
	w := reopenReq(s, "POST", good)
	if w.Code != 200 || w.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("right key: %d %v", w.Code, w.Header())
	}
	if strings.Contains(w.Header().Get("Location"), "code=") {
		t.Fatalf("headers: %v", w.Header())
	}
	u := reopenURL(t, w)
	if !strings.HasPrefix(u, "http://"+testHost+"/start?code=") {
		t.Fatalf("start address %q", u)
	}
	code := strings.TrimPrefix(u, "http://"+testHost+"/start?code=")
	if code == before || code == "" {
		t.Fatal("not a fresh code")
	}
	// the fresh start URL works exactly once and sets the cookie
	if ck := login(t, s, code); ck == nil {
		t.Fatal("no cookie from the fresh code")
	}
	if w := do(s, "GET", "/start?code="+code, nil, nil); w.Code != 403 {
		t.Fatalf("code reused: %d", w.Code)
	}
}

func TestReopenFloodHandsOverOnce(t *testing.T) {
	s, _ := newTest(t)
	s.SetInstanceKey("k")
	n := 0
	for i := 0; i < 10; i++ {
		w := reopenReq(s, "POST", map[string]string{"X-Reopen-Key": "k"})
		switch {
		case w.Code == 200 && reopenURL(t, w) != "":
			n++
		case w.Code == 204 && w.Body.Len() == 0:
		default:
			t.Fatalf("%d %q", w.Code, w.Body.String())
		}
	}
	if n != 1 {
		t.Fatalf("%d start addresses for a flood", n)
	}
	// after the pause a new one is handed over
	s.mu.Lock()
	s.lastReopen = s.lastReopen.Add(-6 * time.Second)
	s.mu.Unlock()
	if w := reopenReq(s, "POST", map[string]string{"X-Reopen-Key": "k"}); w.Code != 200 {
		t.Fatalf("after the pause: %d", w.Code)
	}
}

func TestReopenRefusesWhenQuitting(t *testing.T) {
	s, _ := newTest(t)
	s.SetInstanceKey("k")
	before := s.code
	s.qmu.Lock()
	s.quitting = true
	s.qmu.Unlock()
	if w := reopenReq(s, "POST", map[string]string{"X-Reopen-Key": "k"}); w.Code != 503 || s.code != before {
		t.Fatalf("quitting: %d", w.Code)
	}
}

func TestInternalQuitRunsTheOrderlyQuit(t *testing.T) {
	s, _ := newTest(t)
	s.SetInstanceKey("k")
	w := internalReq(s, "/internal/quit", "POST", map[string]string{"X-Reopen-Key": "k"})
	if w.Code != 204 || w.Body.Len() != 0 {
		t.Fatalf("%d %q", w.Code, w.Body.String())
	}
	select {
	case <-s.quitCh:
	case <-time.After(2 * time.Second):
		t.Fatal("the quit did not start")
	}
	// asking twice is harmless
	if w := internalReq(s, "/internal/quit", "POST", map[string]string{"X-Reopen-Key": "k"}); w.Code != 204 {
		t.Fatalf("second quit: %d", w.Code)
	}
}

func TestASecondStartRightAfterTheFirstKeepsTheFirstCode(t *testing.T) {
	s, _ := newTest(t)
	s.SetInstanceKey("k")
	_, open, err := s.Listen()
	if err != nil {
		t.Fatal(err)
	}
	defer s.ln.Close()
	r := httptest.NewRequest("POST", "http://"+s.host+"/internal/reopen", nil)
	r.Host = s.host
	r.Header.Set("X-Reopen-Key", "k")
	w := httptest.NewRecorder()
	s.Handler().ServeHTTP(w, r)
	if w.Code != 204 || w.Body.Len() != 0 || !strings.HasSuffix(open, "code="+s.code) {
		t.Fatalf("%d %q: the first tab's code was replaced before it could be used", w.Code, w.Body.String())
	}
}

// ---------------------------------------------------------------- the install routes

func TestInstallRoutesRefuseABodyAndNeverReachTheEngine(t *testing.T) {
	for _, rt := range []contractRoute{{"GET", "/api/install", ""}, {"POST", "/api/install/open", ""}, {"POST", "/api/install/watch", ""}} {
		s, f, ck := newFakeServer(t)
		body := contractRoute{rt.method, rt.path, `{"x":1}`}
		w := request(s, body, rt.method, ck, nil)
		if w.Code != 400 || !strings.Contains(w.Body.String(), `"error":"error.bad_request"`) {
			t.Errorf("%s %s with a body: %d %s", rt.method, rt.path, w.Code, w.Body.String())
		}
		if len(f.calls) != 0 {
			t.Errorf("%s %s: the engine was called with a body: %v", rt.method, rt.path, f.calls)
		}
		wrong := "GET"
		if rt.method == "GET" {
			wrong = "POST"
		}
		if w := request(s, rt, wrong, ck, nil); w.Code != 405 {
			t.Errorf("%s %s with %s: %d", rt.method, rt.path, wrong, w.Code)
		}
	}
}

func TestInstallRoutesCallTheirEngineMethod(t *testing.T) {
	for path, want := range map[string]string{"/api/install": "InstallView", "/api/install/open": "InstallOpen", "/api/install/watch": "InstallWatch"} {
		method := "POST"
		if path == "/api/install" {
			method = "GET"
		}
		s, f, ck := newFakeServer(t)
		w := request(s, contractRoute{method, path, ""}, method, ck, nil)
		if w.Code != 200 || !f.called(want) {
			t.Errorf("%s: %d, calls %v", path, w.Code, f.calls)
		}
		var v api.InstallView
		if err := json.Unmarshal(w.Body.Bytes(), &v); err != nil || v.Found == nil {
			t.Errorf("%s: %v %s", path, err, w.Body.String())
		}
	}
}

func TestInstallErrorsKeepTheirKeyAndStatus(t *testing.T) {
	s, f, ck := newFakeServer(t)
	f.err = &engine.Error{Key: "engine.imager_running", Status: http.StatusConflict}
	w := request(s, contractRoute{"POST", "/api/install/open", ""}, "POST", ck, nil)
	if w.Code != 409 || !strings.Contains(w.Body.String(), `"error":"engine.imager_running"`) {
		t.Fatalf("%d %s", w.Code, w.Body.String())
	}
}

func TestCatalogCarriesVersionAndShell(t *testing.T) {
	get := func(s *Server, ck *http.Cookie) api.Catalog {
		w := request(s, contractRoute{"GET", "/api/catalog?lang=en", ""}, "GET", ck, nil)
		var c api.Catalog
		if err := json.Unmarshal(w.Body.Bytes(), &c); err != nil {
			t.Fatal(err)
		}
		return c
	}
	s, _, ck := newFakeServer(t)
	if c := get(s, ck); c.Shell != "browser" || c.Version != "" {
		t.Fatalf("defaults: shell %q version %q", c.Shell, c.Version)
	}
	s.SetVersion("0.3.0-dev+abc")
	s.SetShell("window")
	if c := get(s, ck); c.Shell != "window" || c.Version != "0.3.0-dev+abc" {
		t.Fatalf("set: shell %q version %q", c.Shell, c.Version)
	}
	s.SetShell("nonsense")
	if c := get(s, ck); c.Shell != "browser" {
		t.Fatalf("unknown mode: shell %q", c.Shell)
	}
}
