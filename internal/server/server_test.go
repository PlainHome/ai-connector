package server

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"
	"time"
)

const testHost = "127.0.0.1:4242"

func newTest(t *testing.T) (*Server, string) {
	t.Helper()
	assets := fstest.MapFS{"index.html": {Data: []byte(`<div id="root"></div>`)}}
	s, err := New(assets, newFake())
	if err != nil {
		t.Fatal(err)
	}
	s.host = testHost
	return s, s.code
}

func do(s *Server, method, path string, hdr map[string]string, cookie *http.Cookie) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, "http://"+testHost+path, nil)
	r.Host = testHost
	for k, v := range hdr {
		if k == "Host" {
			r.Host = v
		} else {
			r.Header.Set(k, v)
		}
	}
	if cookie != nil {
		r.AddCookie(cookie)
	}
	w := httptest.NewRecorder()
	s.Handler().ServeHTTP(w, r)
	return w
}

func login(t *testing.T, s *Server, code string) *http.Cookie {
	t.Helper()
	w := do(s, "GET", "/start?code="+code, nil, nil)
	for _, c := range w.Result().Cookies() {
		if c.Name == s.cookieName() {
			return c
		}
	}
	t.Fatalf("no cookie, status %d", w.Code)
	return nil
}

func TestStartCodeSetsCookieAndRedirects(t *testing.T) {
	s, code := newTest(t)
	w := do(s, "GET", "/start?code="+code, nil, nil)
	if w.Code != 302 || w.Header().Get("Location") != "/" {
		t.Fatalf("got %d %q", w.Code, w.Header().Get("Location"))
	}
	var c *http.Cookie
	for _, x := range w.Result().Cookies() {
		if x.Name == s.cookieName() {
			c = x
		}
	}
	if c == nil || !c.HttpOnly || c.SameSite != http.SameSiteStrictMode || c.Path != "/" || c.Value == "" {
		t.Fatalf("bad cookie %+v", c)
	}
	if c.Value == code {
		t.Fatal("cookie must not equal start code")
	}
}

func TestCookieNameCarriesPort(t *testing.T) {
	s, code := newTest(t)
	ck := login(t, s, code)
	if ck.Name != "has_session_4242" {
		t.Fatalf("cookie name %q", ck.Name)
	}
	// Another instance's cookie (same value, other name) is not accepted.
	other := &http.Cookie{Name: "has_session_4243", Value: ck.Value}
	if w := do(s, "GET", "/", nil, other); w.Code != 403 {
		t.Fatalf("foreign cookie name got %d", w.Code)
	}
	legacy := &http.Cookie{Name: "has_session", Value: ck.Value}
	if w := do(s, "GET", "/", nil, legacy); w.Code != 403 {
		t.Fatalf("unscoped cookie name got %d", w.Code)
	}
}

func TestStartIsGetOnly(t *testing.T) {
	s, code := newTest(t)
	for _, m := range []string{"HEAD", "OPTIONS"} {
		if w := do(s, m, "/start?code="+code, nil, nil); w.Code != 405 {
			t.Fatalf("%s got %d", m, w.Code)
		}
	}
	if w := do(s, "POST", "/start?code="+code, map[string]string{"Origin": "http://" + testHost}, nil); w.Code != 405 {
		t.Fatalf("POST got %d", w.Code)
	}
	if w := do(s, "GET", "/start?code="+code, nil, nil); w.Code != 302 {
		t.Fatalf("GET after HEAD got %d (code was consumed)", w.Code)
	}
}

func TestAPIRequiresSameOrigin(t *testing.T) {
	s, code := newTest(t)
	ck := login(t, s, code)
	origin := "http://" + testHost
	cases := []struct {
		name string
		hdr  map[string]string
		want int
	}{
		{"cross-site", map[string]string{"Sec-Fetch-Site": "cross-site"}, 403},
		{"same-site", map[string]string{"Sec-Fetch-Site": "same-site"}, 403},
		{"none", map[string]string{"Sec-Fetch-Site": "none"}, 403},
		{"no headers", nil, 403},
		{"foreign origin", map[string]string{"Origin": "http://evil.example"}, 403},
		{"same-origin fetch metadata", map[string]string{"Sec-Fetch-Site": "same-origin"}, 404},
		{"matching origin only", map[string]string{"Origin": origin}, 404},
		{"cross-site beats matching origin", map[string]string{"Sec-Fetch-Site": "cross-site", "Origin": origin}, 403},
	}
	for _, c := range cases {
		if w := do(s, "GET", "/api/x", c.hdr, ck); w.Code != c.want {
			t.Errorf("%s: got %d want %d", c.name, w.Code, c.want)
		}
	}
	// Non-API GET is not subject to the rule.
	if w := do(s, "GET", "/", nil, ck); w.Code != 200 {
		t.Fatalf("index got %d", w.Code)
	}
}

func TestSecurityHeaders(t *testing.T) {
	s, code := newTest(t)
	ck := login(t, s, code)
	want := map[string]string{
		"X-Content-Type-Options":  "nosniff",
		"Referrer-Policy":         "no-referrer",
		"Content-Security-Policy": "default-src 'self'; frame-ancestors 'none'; base-uri 'none'; form-action 'self'",
	}
	for name, w := range map[string]*httptest.ResponseRecorder{
		"index":     do(s, "GET", "/", nil, ck),
		"forbidden": do(s, "GET", "/", nil, nil),
		"start":     do(s, "GET", "/start?code=nope", nil, nil),
		"bad host":  do(s, "GET", "/", map[string]string{"Host": "evil.example"}, nil),
	} {
		for k, v := range want {
			if got := w.Header().Get(k); got != v {
				t.Errorf("%s: %s = %q", name, k, got)
			}
		}
	}
}

func TestNoDirectoryListing(t *testing.T) {
	assets := fstest.MapFS{
		"index.html":         {Data: []byte("root")},
		"assets/a.js":        {Data: []byte("x")},
		"withidx/index.html": {Data: []byte("idx")},
	}
	s, err := New(assets, newFake())
	if err != nil {
		t.Fatal(err)
	}
	s.host = testHost
	ck := login(t, s, s.code)
	if w := do(s, "GET", "/assets/", nil, ck); w.Code != 404 {
		t.Fatalf("dir without index got %d %q", w.Code, w.Body.String())
	}
	if w := do(s, "GET", "/assets", nil, ck); w.Code != 404 && w.Code != 301 {
		t.Fatalf("dir no slash got %d", w.Code)
	}
	if w := do(s, "GET", "/assets/a.js", nil, ck); w.Code != 200 {
		t.Fatalf("file got %d", w.Code)
	}
	if w := do(s, "GET", "/withidx/", nil, ck); w.Code != 200 {
		t.Fatalf("dir with index got %d", w.Code)
	}
}

func TestStartCodeIsSingleUse(t *testing.T) {
	s, code := newTest(t)
	login(t, s, code)
	if w := do(s, "GET", "/start?code="+code, nil, nil); w.Code != 403 {
		t.Fatalf("got %d", w.Code)
	}
}

func TestStartCodeExpires(t *testing.T) {
	s, code := newTest(t)
	base := time.Now()
	s.now = func() time.Time { return base }
	s.issued = base
	s.now = func() time.Time { return base.Add(121 * time.Second) }
	if w := do(s, "GET", "/start?code="+code, nil, nil); w.Code != 403 {
		t.Fatalf("got %d", w.Code)
	}
}

func TestStartCodeValidAt119s(t *testing.T) {
	s, code := newTest(t)
	base := time.Now()
	s.issued = base
	s.now = func() time.Time { return base.Add(119 * time.Second) }
	if w := do(s, "GET", "/start?code="+code, nil, nil); w.Code != 302 {
		t.Fatalf("got %d", w.Code)
	}
}

func TestWrongCodeIs403(t *testing.T) {
	s, _ := newTest(t)
	if w := do(s, "GET", "/start?code=nope", nil, nil); w.Code != 403 {
		t.Fatalf("got %d", w.Code)
	}
}

func TestNoCookieIs403(t *testing.T) {
	s, _ := newTest(t)
	for _, p := range []string{"/", "/api/x", "/assets/a.js"} {
		if w := do(s, "GET", p, nil, nil); w.Code != 403 {
			t.Fatalf("%s got %d", p, w.Code)
		}
	}
	if w := do(s, "GET", "/", nil, &http.Cookie{Name: s.cookieName(), Value: "bogus"}); w.Code != 403 {
		t.Fatalf("bogus cookie got %d", w.Code)
	}
}

func TestHostCheck(t *testing.T) {
	s, code := newTest(t)
	ck := login(t, s, code)
	for _, h := range []string{"evil.example:4242", "localhost:4242", "127.0.0.1", "127.0.0.1:4243"} {
		if w := do(s, "GET", "/", map[string]string{"Host": h}, ck); w.Code != 403 {
			t.Fatalf("%s got %d", h, w.Code)
		}
	}
	s2, code2 := newTest(t)
	if w := do(s2, "GET", "/start?code="+code2, map[string]string{"Host": "evil.example:4242"}, nil); w.Code != 403 {
		t.Fatalf("start with bad host got %d", w.Code)
	}
}

func TestOriginCheck(t *testing.T) {
	s, code := newTest(t)
	ck := login(t, s, code)
	if w := do(s, "POST", "/api/x", nil, ck); w.Code != 403 {
		t.Fatalf("no origin got %d", w.Code)
	}
	if w := do(s, "POST", "/api/x", map[string]string{"Origin": "http://evil.example"}, ck); w.Code != 403 {
		t.Fatalf("foreign origin got %d", w.Code)
	}
	if w := do(s, "POST", "/api/x", map[string]string{"Origin": "http://" + testHost}, ck); w.Code == 403 {
		t.Fatalf("right origin got %d", w.Code)
	}
}

func TestServesIndex(t *testing.T) {
	s, code := newTest(t)
	ck := login(t, s, code)
	w := do(s, "GET", "/", nil, ck)
	if w.Code != 200 || !strings.Contains(w.Body.String(), `id="root"`) {
		t.Fatalf("got %d %q", w.Code, w.Body.String())
	}
}

func TestServeShutdownIsCleanAfterTimeoutElapsed(t *testing.T) {
	s, _ := newTest(t)
	s.shutdownTimeout = 20 * time.Millisecond
	if _, _, err := s.Listen(); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	errc := make(chan error, 1)
	go func() { errc <- s.Serve(ctx) }()
	time.Sleep(100 * time.Millisecond) // longer than the timeout
	conn, err := net.Dial("tcp", s.host)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close() // a new, non-idle connection
	time.Sleep(20 * time.Millisecond)
	cancel()
	select {
	case err := <-errc:
		if err != nil {
			t.Fatalf("Serve returned %v, want nil", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("Serve did not return")
	}
}
