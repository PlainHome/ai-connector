package server

import (
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"testing"

	"github.com/plainhome/ai-connector/internal/api"
	"github.com/plainhome/ai-connector/internal/engine"
	"github.com/plainhome/ai-connector/internal/trail"
)

type lines struct {
	mu sync.Mutex
	l  []string
}

func (x *lines) add(f string, a ...any) {
	x.mu.Lock()
	defer x.mu.Unlock()
	x.l = append(x.l, fmt.Sprintf(f, a...))
}

func (x *lines) all() string {
	x.mu.Lock()
	defer x.mu.Unlock()
	return strings.Join(x.l, "\n")
}

// A returned error is logged with its key, status and route, and a token that
// ends up in the detail is never written.
func TestReturnedErrorIsLoggedWithoutSecrets(t *testing.T) {
	s, f, ck := newFakeServer(t)
	var lg lines
	s.SetLog(lg.add)
	token := "eyJhbGciOiJIUzI1NiJ9.FAKETOKENFAKETOKENFAKETOKEN.sig"
	f.err = &engine.Error{Key: "engine.ha_refused", Status: 502, Detail: "GET http://ha.local:8123/api/x?access_token=" + token + " failed " + token}
	w := post(s, "/api/goto", `{"step":"find"}`, ck, sameOrigin)
	if w.Code != 502 {
		t.Fatalf("status %d", w.Code)
	}
	if strings.Contains(w.Body.String(), "FAKETOKEN") || strings.Contains(w.Body.String(), "access_token") {
		t.Fatalf("a secret reached the answer (and so the copied details): %s", w.Body.String())
	}
	out := lg.all()
	for _, want := range []string{"key=engine.ha_refused", "status=502", "route=POST /api/goto"} {
		if !strings.Contains(out, want) {
			t.Fatalf("log lacks %q: %s", want, out)
		}
	}
	if strings.Contains(out, "FAKETOKEN") || strings.Contains(out, "access_token") {
		t.Fatalf("a secret reached the log: %s", out)
	}
}

func TestSuccessAndUnknownRoutesLogNothingSecret(t *testing.T) {
	s, _, ck := newFakeServer(t)
	var lg lines
	s.SetLog(lg.add)
	do(s, "GET", "/api/state", sameOrigin, ck)
	if lg.all() != "" {
		t.Fatalf("a successful call was logged: %s", lg.all())
	}
	do(s, "GET", "/api/nope-SECRETPATH", sameOrigin, ck)
	if out := lg.all(); !strings.Contains(out, "key=error.not_found") || strings.Contains(out, "SECRETPATH") {
		t.Fatalf("unknown route: %s", out)
	}
}

// The refusal's parameters reach the wizard.
func TestErrorParamsReachTheWizard(t *testing.T) {
	s, f, ck := newFakeServer(t)
	f.err = &engine.Error{Key: "engine.step_not_reachable.step", Status: 409, Params: map[string]string{"step": "backup"}}
	w := post(s, "/api/goto", `{"step":"find"}`, ck, sameOrigin)
	var e api.ErrorResponse
	if err := json.Unmarshal(w.Body.Bytes(), &e); err != nil || w.Code != 409 || e.Params["step"] != "backup" {
		t.Fatalf("%d %s", w.Code, w.Body.String())
	}
}

// The catalogue carries the full path of the log file for the copied details.
func TestCatalogCarriesLogFile(t *testing.T) {
	s, _, ck := newFakeServer(t)
	s.SetLogFile("/state/plainhome-ai-connector.log")
	w := do(s, "GET", "/api/catalog?lang=en", sameOrigin, ck)
	if !strings.Contains(w.Body.String(), `"log_file":"/state/plainhome-ai-connector.log"`) {
		t.Fatalf("%s", w.Body.String()[:200])
	}
}

// In a build with the detailed trail every call is a line (method, route, status, time taken), the page the
// wizard reports is a line, and nothing else is echoed.
func TestDetailedTrailWritesCallsAndPages(t *testing.T) {
	s, _, ck := newFakeServer(t)
	var lg lines
	s.SetTrail(trail.New(lg.add, true))
	do(s, "GET", "/api/journal", sameOrigin, ck)
	do(s, "GET", "/api/state", sameOrigin, ck) // polled all the time: not a line each
	post(s, "/api/trail", `{"page":"guide"}`, ck, sameOrigin)
	post(s, "/api/trail", `{"page":"SECRET-PAGE-NAME"}`, ck, sameOrigin)
	out := lg.all()
	for _, want := range []string{"call: GET /api/journal -> 200 in ", "page: guide", "call: POST /api/trail -> 200"} {
		if !strings.Contains(out, want) {
			t.Errorf("the trail lacks %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "/api/state") || strings.Contains(out, "SECRET-PAGE-NAME") {
		t.Errorf("the trail holds too much:\n%s", out)
	}
}

func TestNormalBuildLogsNoCallsAndNeverTheStartCode(t *testing.T) {
	s, f, ck := newFakeServer(t)
	var lg lines
	tr := trail.New(lg.add, false)
	s.SetTrail(tr)
	do(s, "GET", "/api/journal", sameOrigin, ck)
	post(s, "/api/trail", `{"page":"guide"}`, ck, sameOrigin)
	if lg.all() != "" {
		t.Fatalf("a normal build wrote the detailed trail:\n%s", lg.all())
	}
	// the start code and the session key are values the trail never writes, also after a new start address
	s.mu.Lock()
	code, sess := s.code, s.session
	s.mu.Unlock()
	url, err := s.RenewStart()
	if err != nil {
		t.Fatal(err)
	}
	s.mu.Lock()
	fresh := s.code
	s.mu.Unlock()
	tr.Logf("code %s session %s fresh %s address %s", code, sess, fresh, url)
	f.err = &engine.Error{Key: "engine.x", Status: 500, Detail: "start code " + fresh}
	post(s, "/api/goto", `{"step":"find"}`, ck, sameOrigin)
	out := lg.all()
	for _, secret := range []string{code, sess, fresh} {
		if strings.Contains(out, secret) {
			t.Fatalf("a secret reached the log:\n%s", out)
		}
	}
	if !strings.Contains(out, "key=engine.x") {
		t.Fatalf("the error line is missing:\n%s", out)
	}
}

func TestCatalogCarriesTheIdeasOfTheLanguage(t *testing.T) {
	s, _, ck := newFakeServer(t)
	var en, da api.Catalog
	if err := json.Unmarshal(do(s, "GET", "/api/catalog?lang=en", sameOrigin, ck).Body.Bytes(), &en); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(do(s, "GET", "/api/catalog?lang=da", sameOrigin, ck).Body.Bytes(), &da); err != nil {
		t.Fatal(err)
	}
	ids := func(c api.Catalog) string {
		var out []string
		for _, i := range c.Ideas {
			out = append(out, i.ID)
		}
		return strings.Join(out, ",")
	}
	if len(en.Ideas) != 15 || !strings.Contains(ids(en), "local_garbage") || strings.Contains(ids(en), "aula") {
		t.Errorf("English ideas: %s", ids(en))
	}
	if len(da.Ideas) != 15 || !strings.Contains(ids(da), "local_da_aula") || strings.Contains(ids(da), "local_garbage") {
		t.Errorf("Danish ideas: %s", ids(da))
	}
	for _, i := range en.Ideas {
		if en.Texts[i.Text] == "" || en.Texts[i.Needs] == "" {
			t.Errorf("idea %s has no texts", i.ID)
		}
	}
}
