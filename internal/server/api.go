package server

import (
	"context"
	"encoding/json"
	"errors"
	"html"
	"io"
	"mime"
	"net/http"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/plainhome/ai-connector/catalog"
	"github.com/plainhome/ai-connector/internal/api"
	"github.com/plainhome/ai-connector/internal/engine"
)

// API is the part of the engine the server calls. *engine.Engine satisfies it.
type API interface {
	SetOrigin(origin string)
	State() api.State
	SetLang(lang string) (api.State, error)
	SetTheme(theme string) (api.State, error)
	Goto(step api.StepID) (api.State, error)
	Discover(ctx context.Context) (api.DiscoverResponse, error)
	// PromiseView is the page "What this program sends and stores".
	PromiseView(c *catalog.Catalog, lang string) api.PromiseView
	Connect(ctx context.Context, raw string) (api.FindConnectResponse, error)
	InstallView(ctx context.Context) (api.InstallView, error)
	InstallOpen(ctx context.Context) (api.InstallView, error)
	InstallPlace(ctx context.Context, way string, page int) (api.InstallView, error)
	InstallWatch(ctx context.Context) (api.InstallView, error)
	SignInBegin() (api.SignInBeginResponse, error)
	SignInComplete(ctx context.Context, state, code string) (api.State, error)
	Check(ctx context.Context) (api.CheckResult, error)
	BackupStart(ctx context.Context) (api.BackupStatus, error)
	BackupStatus() api.BackupStatus
	BackupCopy(ctx context.Context) (api.BackupStatus, error)
	Assistants() (api.AssistantsResponse, error)
	AssistantOpen(id api.AssistantID) (api.AssistantsResponse, error)
	AssistantTried(id api.AssistantID) (api.JournalResponse, error)
	FolderOpen() (api.OKResponse, error)
	// ReportSave writes the report for a helper into the Downloads folder (the person pressed the button).
	ReportSave(ctx context.Context) (api.ReportResult, error)
	// ReportShow shows the folder of the report that was just saved in the file manager.
	ReportShow() (api.OKResponse, error)
	FolderDelete() (api.OKResponse, error)
	ExposeView(ctx context.Context) (api.ExposeView, error)
	McpView(ctx context.Context) (api.McpView, error)
	ConnectPlan(ctx context.Context, req api.ConnectRequest) (api.PlanResponse, error)
	ConnectApply(ctx context.Context, req api.ConnectRequest) (api.ConnectResult, error)
	BackupsView(ctx context.Context) (api.BackupsView, error)
	BackupsApply(ctx context.Context, automatic bool, agents []string) (api.BackupsView, error)
	VerifyKit(ctx context.Context, req api.KitVerifyRequest) (api.KitVerifyResult, error)
	KitWaive(ctx context.Context, req api.KitWaiveRequest) (api.KitVerifyResult, error)
	Journal() api.JournalResponse
	Undo(ctx context.Context, ids []string) (api.UndoResponse, error)
	Quit(ctx context.Context) error
}

const (
	maxBody      = 1 << 20
	maxKitBody   = engine.KitMaxBytes // the emergency kit proof: a kit file is a few hundred bytes
	longDeadline = 21 * time.Minute   // the engine's applyTimeout (20 min, a Full apply installs an app) plus one, so the reply is not cut at the same instant
	shortTimeout = 60 * time.Second
)

// bodyRoutes read a request body; the read timeout guards them.
var bodyRoutes = map[string]bool{
	"/api/lang": true, "/api/theme": true, "/api/goto": true, "/api/install/place": true, "/api/find/connect": true, "/api/connect/plan": true,
	"/api/connect/apply": true, "/api/backups/apply": true, "/api/backups/kit/verify": true, "/api/backups/kit/waive": true, "/api/undo": true, "/api/assistants/open": true, "/api/assistants/tried": true, "/api/trail": true,
}

// clearReadDeadline removes the server's request read deadline: after the
// request is read it would otherwise end the connection's background read.
func clearReadDeadline(w http.ResponseWriter) {
	_ = http.NewResponseController(w).SetReadDeadline(time.Time{})
}

type route struct {
	method, path string
	h            http.HandlerFunc
}

func (s *Server) table() []route {
	return []route{
		{"GET", "/api/catalog", s.catalogH},
		{"GET", "/api/promise", s.promiseH},
		{"GET", "/api/state", func(w http.ResponseWriter, r *http.Request) { s.ok(w, s.eng.State()) }},
		{"POST", "/api/lang", s.lang},
		{"POST", "/api/theme", s.theme},
		{"POST", "/api/goto", s.gotoH},
		{"GET", "/api/install", s.installView},
		{"POST", "/api/install/open", s.installOpen},
		{"POST", "/api/install/place", s.installPlace},
		{"POST", "/api/install/watch", s.installWatch},
		{"POST", "/api/find/discover", s.discoverH},
		{"POST", "/api/find/connect", s.findConnect},
		{"POST", "/api/signin/begin", s.signinBegin},
		{"POST", "/api/check", s.check},
		{"POST", "/api/backup/start", s.backupStart},
		{"POST", "/api/backup/copy", s.backupCopy},
		{"GET", "/api/backup/status", func(w http.ResponseWriter, r *http.Request) { s.ok(w, s.eng.BackupStatus()) }},
		{"GET", "/api/assistants", s.assistants},
		{"POST", "/api/assistants/open", s.assistantOpen},
		{"POST", "/api/assistants/tried", s.assistantTried},
		{"POST", "/api/report", s.reportSave},
		{"POST", "/api/report/show", s.reportShow},
		{"POST", "/api/trail", s.trailH},
		{"POST", "/api/folder/open", s.folderOpen},
		{"POST", "/api/folder/delete", s.folderDelete},
		{"GET", "/api/expose", s.expose},
		{"GET", "/api/mcp", s.mcp},
		{"POST", "/api/connect/plan", s.connectPlan},
		{"POST", "/api/connect/apply", s.connectApply},
		{"GET", "/api/backups", s.backups},
		{"POST", "/api/backups/apply", s.backupsApply},
		{"POST", "/api/backups/kit/verify", s.kitVerify},
		{"POST", "/api/backups/kit/waive", s.kitWaive},
		{"GET", "/api/journal", func(w http.ResponseWriter, r *http.Request) { s.ok(w, s.eng.Journal()) }},
		{"POST", "/api/undo", s.undo},
		{"POST", "/api/quit", s.quit},
		{"GET", "/api/events", s.events},
	}
}

func (s *Server) routes() *http.ServeMux {
	mux := http.NewServeMux()
	for _, rt := range s.table() {
		mux.HandleFunc(rt.method+" "+rt.path, rt.h)
	}
	return mux
}

// serveAPI answers 404 for an unknown /api/ path and 405 for a known path with
// the wrong method, both in the JSON error shape; the mux does the rest.
func (s *Server) serveAPI(w http.ResponseWriter, r *http.Request) {
	w, logDone := s.logErrors(w, r)
	defer logDone()
	if s.isQuitting() {
		s.writeError(w, http.StatusServiceUnavailable, "error.quitting", "")
		return
	}
	var allowed []string
	known := false
	for _, rt := range s.table() {
		if rt.path != r.URL.Path {
			continue
		}
		known = true
		allowed = append(allowed, rt.method)
		if rt.method == r.Method { // HEAD is refused everywhere under /api/
			if rt.path != "/api/events" {
				if !s.enter() {
					s.writeError(w, http.StatusServiceUnavailable, "error.quitting", "")
					return
				}
				defer s.leave()
			}
			if !bodyRoutes[rt.path] {
				// No body is expected. A request that announces one is refused
				// before anything runs, and the connection is closed: an
				// unsent body must not hold it (or the quit) up.
				if r.ContentLength != 0 || len(r.TransferEncoding) > 0 {
					w.Header().Set("Connection", "close")
					s.writeError(w, http.StatusBadRequest, "error.bad_request", "")
					return
				}
				r.Body = http.NoBody
				clearReadDeadline(w)
			}
			s.mux.ServeHTTP(w, r)
			return
		}
	}
	if !known {
		s.writeError(w, http.StatusNotFound, "error.not_found", "")
		return
	}
	sort.Strings(allowed)
	w.Header().Set("Allow", strings.Join(allowed, ", "))
	s.writeError(w, http.StatusMethodNotAllowed, "error.method", "")
}

// ---------------------------------------------------------------- output

func (s *Server) writeJSON(w http.ResponseWriter, status int, v any) {
	b, err := json.Marshal(normalize(v))
	if err != nil {
		b, status = []byte(`{"error":"error.internal"}`), http.StatusInternalServerError
	}
	h := w.Header()
	h.Set("Content-Type", "application/json; charset=utf-8")
	h.Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_, _ = w.Write(append(b, '\n'))
}

func (s *Server) ok(w http.ResponseWriter, v any) { s.writeJSON(w, http.StatusOK, v) }

func (s *Server) writeError(w http.ResponseWriter, status int, key, detail string) {
	s.writeErrorParams(w, status, key, detail, nil)
}

// writeErrorParams answers an error. The detail goes through the same
// scrubbing as the log line: it ends up in what a person copies for a helper.
func (s *Server) writeErrorParams(w http.ResponseWriter, status int, key, detail string, params map[string]string) {
	s.writeJSON(w, status, api.ErrorResponse{Error: key, Detail: scrubDetail(detail), Params: params})
}

// fail maps an engine error to its status and key. Any other error is a 500
// with no detail: an unknown error may carry anything.
func (s *Server) fail(w http.ResponseWriter, err error) {
	var ee *engine.Error
	if errors.As(err, &ee) && ee.Key != "" {
		st := ee.Status
		if st < 400 || st > 599 {
			st = http.StatusInternalServerError
		}
		s.writeErrorParams(w, st, ee.Key, ee.Detail, ee.Params)
		return
	}
	s.writeError(w, http.StatusInternalServerError, "error.internal", "")
}

// respond writes v, or the error.
func respond[T any](s *Server, w http.ResponseWriter, v T, err error) {
	if err != nil {
		s.fail(w, err)
		return
	}
	s.ok(w, v)
}

// ---------------------------------------------------------------- input

// decode reads one JSON object from the body into v: JSON content type, at
// most 1 MiB, no unknown fields, nothing after the object.
func (s *Server) decode(w http.ResponseWriter, r *http.Request, v any) bool {
	return s.decodeMax(w, r, v, maxBody)
}

// decodeMax is decode with its own body limit.
func (s *Server) decodeMax(w http.ResponseWriter, r *http.Request, v any, limit int64) bool {
	mt, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || mt != "application/json" {
		s.writeError(w, http.StatusUnsupportedMediaType, "error.bad_request", "")
		return false
	}
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, limit))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		s.writeError(w, http.StatusBadRequest, "error.bad_request", "")
		return false
	}
	if _, err := dec.Token(); err != io.EOF {
		s.writeError(w, http.StatusBadRequest, "error.bad_request", "")
		return false
	}
	clearReadDeadline(w)
	return true
}

// long is the context for calls that must run to their recorded end even when
// the browser tab goes away: it follows the server's life, never the request.
func (s *Server) long() (context.Context, context.CancelFunc) {
	return context.WithTimeout(s.hard, longDeadline)
}

// change is long() for a call that changes something (an apply, an undo): it
// counts as running until its cancel is called, which Busy reports. A plain
// check does not use it: closing the window during a check loses nothing.
func (s *Server) change() (context.Context, context.CancelFunc) {
	ctx, cancel := s.long()
	s.qmu.Lock()
	s.changing++
	s.qmu.Unlock()
	var once sync.Once
	return ctx, func() {
		cancel()
		once.Do(func() {
			s.qmu.Lock()
			s.changing--
			s.qmu.Unlock()
		})
	}
}

func (s *Server) short() (context.Context, context.CancelFunc) {
	return context.WithTimeout(s.hard, shortTimeout)
}

// ---------------------------------------------------------------- handlers

func (s *Server) catalogH(w http.ResponseWriter, r *http.Request) {
	lang := r.URL.Query().Get("lang")
	served := "en"
	for _, l := range s.cat.Languages() {
		if l.Code == lang {
			served = lang
		}
	}
	s.vmu.RLock()
	c := api.Catalog{Lang: served, Texts: s.cat.Texts(served), Version: s.version, Origin: catalog.OriginURL, Shell: s.shell, LogFile: s.logFile}
	s.vmu.RUnlock()
	for _, l := range s.cat.Languages() {
		c.Languages = append(c.Languages, api.Language{Code: l.Code, Name: l.Name, Reviewed: l.Reviewed})
	}
	for _, st := range s.cat.Steps() {
		c.Steps = append(c.Steps, api.CatalogStep{ID: api.StepID(st.ID), Title: st.Title})
	}
	for _, i := range s.cat.Ideas(served) {
		c.Ideas = append(c.Ideas, api.Idea{ID: i.ID, Group: i.Group, Text: i.TextKey, Needs: i.NeedsKey, NeedsFull: i.NeedsFull})
	}
	for _, w := range s.cat.InstallWays() {
		way := api.InstallWay{ID: w.ID, Advanced: w.Advanced, Systems: w.Systems, Pages: []api.InstallPage{}}
		for _, p := range w.Pages {
			way.Pages = append(way.Pages, api.InstallPage{ID: p.ID, Shot: p.Shot, Link: p.Link, Systems: p.Systems, Untried: p.Untried})
		}
		c.InstallWays = append(c.InstallWays, way)
	}
	s.ok(w, c)
}

// trailPages are the only names a page may report: the steps, and the pages
// the wizard shows over or instead of a step. Anything else is not echoed.
var trailPages = func() map[string]bool {
	m := map[string]bool{"guide": true, "promise": true, "report": true}
	for _, id := range api.StepOrder {
		m[string(id)] = true
	}
	return m
}()

// trailH notes in the detailed trail which page the person is on. It changes
// nothing and answers ok whatever the name.
func (s *Server) trailH(w http.ResponseWriter, r *http.Request) {
	var b api.TrailRequest
	if !s.decode(w, r, &b) {
		return
	}
	s.vmu.RLock()
	tr := s.trail
	s.vmu.RUnlock()
	if trailPages[b.Page] {
		tr.Detailf("page: %s", b.Page)
	}
	s.ok(w, api.OKResponse{OK: true})
}

// reportSave takes no body: the report is made of what the program already holds.
func (s *Server) reportSave(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := s.short()
	defer cancel()
	v, err := s.eng.ReportSave(ctx)
	respond(s, w, v, err)
}

func (s *Server) reportShow(w http.ResponseWriter, r *http.Request) {
	v, err := s.eng.ReportShow()
	respond(s, w, v, err)
}

// promiseH answers the page "What this program sends and stores": the two
// lists with the places resolved for this computer. It reads, and changes nothing.
func (s *Server) promiseH(w http.ResponseWriter, r *http.Request) {
	lang := r.URL.Query().Get("lang")
	served := "en"
	for _, l := range s.cat.Languages() {
		if l.Code == lang {
			served = lang
		}
	}
	v := s.eng.PromiseView(s.cat, served)
	s.vmu.RLock()
	if s.logFile != "" {
		v.LogFile = s.logFile
	} else {
		v.LogFile = ""
	}
	s.vmu.RUnlock()
	s.ok(w, v)
}

func (s *Server) lang(w http.ResponseWriter, r *http.Request) {
	var b api.LangRequest
	if !s.decode(w, r, &b) {
		return
	}
	v, err := s.eng.SetLang(b.Lang)
	respond(s, w, v, err)
}

func (s *Server) theme(w http.ResponseWriter, r *http.Request) {
	var b api.ThemeRequest
	if !s.decode(w, r, &b) {
		return
	}
	v, err := s.eng.SetTheme(b.Theme)
	respond(s, w, v, err)
}

func (s *Server) gotoH(w http.ResponseWriter, r *http.Request) {
	var b api.GotoRequest
	if !s.decode(w, r, &b) {
		return
	}
	v, err := s.eng.Goto(b.Step)
	respond(s, w, v, err)
}

func (s *Server) discoverH(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), shortTimeout)
	defer cancel()
	v, err := s.eng.Discover(ctx)
	respond(s, w, v, err)
}

// The install routes need the session like every other route, take no body,
// and need no Home Assistant sign-in (there is no account yet).

func (s *Server) installView(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), shortTimeout)
	defer cancel()
	v, err := s.eng.InstallView(ctx)
	respond(s, w, v, err)
}

func (s *Server) assistantOpen(w http.ResponseWriter, r *http.Request) {
	var b api.AssistantOpenRequest
	if !s.decode(w, r, &b) {
		return
	}
	v, err := s.eng.AssistantOpen(b.ID)
	respond(s, w, v, err)
}

func (s *Server) assistantTried(w http.ResponseWriter, r *http.Request) {
	var b api.AssistantTriedRequest
	if !s.decode(w, r, &b) {
		return
	}
	v, err := s.eng.AssistantTried(b.ID)
	respond(s, w, v, err)
}

// folderOpen takes no body: the folder is the one the program made, fixed in the engine.
func (s *Server) folderOpen(w http.ResponseWriter, r *http.Request) {
	v, err := s.eng.FolderOpen()
	respond(s, w, v, err)
}

// folderDelete takes no body: the engine deletes only the folder it made and recorded.
func (s *Server) folderDelete(w http.ResponseWriter, r *http.Request) {
	v, err := s.eng.FolderDelete()
	respond(s, w, v, err)
}

func (s *Server) installOpen(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), shortTimeout)
	defer cancel()
	v, err := s.eng.InstallOpen(ctx)
	respond(s, w, v, err)
}

func (s *Server) installPlace(w http.ResponseWriter, r *http.Request) {
	var b api.InstallPlaceRequest
	if !s.decode(w, r, &b) {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), shortTimeout)
	defer cancel()
	v, err := s.eng.InstallPlace(ctx, b.Way, b.Page)
	respond(s, w, v, err)
}

func (s *Server) installWatch(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), shortTimeout)
	defer cancel()
	v, err := s.eng.InstallWatch(ctx)
	respond(s, w, v, err)
}

func (s *Server) findConnect(w http.ResponseWriter, r *http.Request) {
	var b api.ConnectURLRequest
	if !s.decode(w, r, &b) {
		return
	}
	ctx, cancel := s.short()
	defer cancel()
	var (
		v   api.FindConnectResponse
		err error
	)
	if ef, ok := s.eng.(interface {
		ConnectFrom(context.Context, string, *bool) (api.FindConnectResponse, error)
	}); ok {
		v, err = ef.ConnectFrom(ctx, b.URL, b.Found)
	} else {
		v, err = s.eng.Connect(ctx, b.URL)
	}
	respond(s, w, v, err)
}

func (s *Server) signinBegin(w http.ResponseWriter, r *http.Request) {
	v, err := s.eng.SignInBegin()
	if err == nil {
		s.signInStarted()
	}
	respond(s, w, v, err)
}

func (s *Server) check(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := s.long()
	defer cancel()
	v, err := s.eng.Check(ctx)
	respond(s, w, v, err)
}

func (s *Server) backupStart(w http.ResponseWriter, r *http.Request) {
	// The engine runs the backup on its own goroutine; the context is not used
	// after the call returns, but it must outlive the request all the same.
	v, err := s.eng.BackupStart(s.hard)
	respond(s, w, v, err)
}

// kitWaive records the deliberate way out (go on without proving the kit).
func (s *Server) kitWaive(w http.ResponseWriter, r *http.Request) {
	var b api.KitWaiveRequest
	if !s.decode(w, r, &b) {
		return
	}
	ctx, cancel := s.short()
	defer cancel()
	v, err := s.eng.KitWaive(ctx, b)
	respond(s, w, v, err)
}

// backupCopy starts the copy of the safety backup on this computer. The
// engine runs it on its own goroutine, so the context must outlive the request.
func (s *Server) backupCopy(w http.ResponseWriter, r *http.Request) {
	v, err := s.eng.BackupCopy(s.hard)
	respond(s, w, v, err)
}

func (s *Server) assistants(w http.ResponseWriter, r *http.Request) {
	v, err := s.eng.Assistants()
	respond(s, w, v, err)
}

func (s *Server) expose(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), shortTimeout)
	defer cancel()
	v, err := s.eng.ExposeView(ctx)
	respond(s, w, v, err)
}

func (s *Server) mcp(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), shortTimeout)
	defer cancel()
	v, err := s.eng.McpView(ctx)
	respond(s, w, v, err)
}

func (s *Server) connectPlan(w http.ResponseWriter, r *http.Request) {
	var b api.ConnectRequest
	if !s.decode(w, r, &b) {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), shortTimeout)
	defer cancel()
	v, err := s.eng.ConnectPlan(ctx, *b.Normalize())
	respond(s, w, v, err)
}

func (s *Server) connectApply(w http.ResponseWriter, r *http.Request) {
	var b api.ConnectRequest
	if !s.decode(w, r, &b) {
		return
	}
	ctx, cancel := s.change()
	defer cancel()
	v, err := s.eng.ConnectApply(ctx, *b.Normalize())
	respond(s, w, v, err)
}

func (s *Server) backups(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), shortTimeout)
	defer cancel()
	v, err := s.eng.BackupsView(ctx)
	respond(s, w, v, err)
}

func (s *Server) backupsApply(w http.ResponseWriter, r *http.Request) {
	var b api.BackupsApplyRequest
	if !s.decode(w, r, &b) {
		return
	}
	ctx, cancel := s.change()
	defer cancel()
	v, err := s.eng.BackupsApply(ctx, b.Automatic, b.Agents)
	respond(s, w, v, err)
}

// kitVerify answers only yes or no. The body is limited to 64 KB; neither the
// body nor the key is ever logged or echoed.
func (s *Server) kitVerify(w http.ResponseWriter, r *http.Request) {
	var b api.KitVerifyRequest
	if !s.decodeMax(w, r, &b, maxKitBody) {
		return
	}
	ctx, cancel := s.short()
	defer cancel()
	v, err := s.eng.VerifyKit(ctx, b)
	respond(s, w, v, err)
}

func (s *Server) undo(w http.ResponseWriter, r *http.Request) {
	var b api.UndoRequest
	if !s.decode(w, r, &b) {
		return
	}
	ctx, cancel := s.change()
	defer cancel()
	v, err := s.eng.Undo(ctx, b.Normalize().IDs)
	respond(s, w, v, err)
}

// quit answers first, then revokes the sign-in and stops the server.
func (s *Server) quit(w http.ResponseWriter, r *http.Request) {
	// Finish while the copy of the safety backup is being saved would cut it
	// off (a running change is waited for by the quit itself; the safety backup
	// runs inside Home Assistant and loses nothing): refuse with the "your backup
	// is still being saved" answer, which the page shows in words; the person
	// presses Finish again afterwards.
	if bs := s.eng.BackupStatus(); bs.Copy != nil && bs.Copy.State == api.BackupRunning {
		s.fail(w, &engine.Error{Key: "engine.copy_running", Status: http.StatusConflict})
		return
	}
	s.ok(w, struct{}{})
	if f, ok := w.(http.Flusher); ok {
		f.Flush()
	}
	go s.quitFor("finish")
}

// ---------------------------------------------------------------- sign-in callback

const maxQuery = 2048

// callback finishes a sign-in. It always answers 200 with a page that moves on
// to "/" (a same-origin navigation that carries the cookie). Nothing from the
// query is ever echoed, logged or stored here.
func (s *Server) callback(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", "GET")
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	q := r.URL.Query()
	code, st, herr := q.Get("code"), q.Get("state"), q.Get("error")
	if code == "" && herr == "" {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	good := false
	if herr == "" && code != "" && st != "" && len(code) <= maxQuery && len(st) <= maxQuery && s.enter() {
		ctx, cancel := s.short()
		_, err := s.eng.SignInComplete(ctx, st, code)
		cancel()
		s.leave()
		good = err == nil
		if good {
			// only a return the engine accepted ends the long sign-in wait: the
			// route needs no cookie, so anyone on this computer can call it
			s.signInArrived()
		}
	}
	target, msg := "/?signin=failed", "server.callback.failed"
	if good {
		target, msg = "/", "server.callback.ok"
	}
	texts := s.cat.Texts(s.eng.State().Lang)
	h := w.Header()
	h.Set("Content-Type", "text/html; charset=utf-8")
	h.Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
	var b strings.Builder
	b.WriteString("<!doctype html>\n<html><head><meta charset=\"utf-8\">")
	b.WriteString("<meta http-equiv=\"refresh\" content=\"0;url=" + target + "\">")
	b.WriteString("<title>" + html.EscapeString(texts["server.callback.title"]) + "</title></head><body>")
	b.WriteString("<p>" + html.EscapeString(texts[msg]) + "</p>")
	b.WriteString("<p><a href=\"" + target + "\">" + html.EscapeString(texts["server.callback.link"]) + "</a></p>")
	b.WriteString("</body></html>\n")
	_, _ = io.WriteString(w, b.String())
}
