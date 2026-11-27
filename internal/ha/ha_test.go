package ha

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestNormalize(t *testing.T) {
	ok := []struct{ in, want string }{
		{"homeassistant.local", "http://homeassistant.local:8123"},
		{"  HomeAssistant.Local  ", "http://homeassistant.local:8123"},
		{"192.168.1.5:8123", "http://192.168.1.5:8123"},
		{"192.168.1.5:80", "http://192.168.1.5:80"},
		{"http://ha.example.org", "http://ha.example.org:8123"},
		{"http://ha.example.org/", "http://ha.example.org:8123"},
		{"http://ha.example.org/lovelace/0?x=1#f", "http://ha.example.org"},
		{"https://example.org", "https://example.org"},
		{"HTTPS://Example.ORG:8443/a/b", "https://example.org:8443"},
		{"https://example.org:443", "https://example.org:443"},
		{"http://user:secret@host:9000/p", "http://host:9000"},
		{"[::1]", "http://[::1]:8123"},
		{"::1", "http://[::1]:8123"},
		{"[fe80::1]:8123", "http://[fe80::1]:8123"},
		{"http://[fe80::1%25eth0]:8123", "http://[fe80::1%25eth0]:8123"},
		{"fe80::1%eth0", "http://[fe80::1%25eth0]:8123"},
		{"http://[FE80::1%25Eth0]", "http://[fe80::1%25Eth0]:8123"},
		{"localhost:8123/lovelace", "http://localhost:8123"},
		{"https://[2001:db8::1]/x", "https://[2001:db8::1]"},
	}
	for _, c := range ok {
		got, err := Normalize(c.in)
		if err != nil || got != c.want {
			t.Errorf("Normalize(%q) = %q, %v; want %q", c.in, got, err, c.want)
		}
	}
	bad := []string{"", "   ", "ftp://host", "file:///etc/passwd", "javascript:alert(1)", "http://", "host:99999",
		"host:0", "host:abc", "mailto:x@y", "http:/evil", "https:evil.example", "user:pw@host", "data:text/html,x", "ws://host", "http://user:hunter2pass@/x", "a b"}
	for _, in := range bad {
		got, err := Normalize(in)
		if err == nil {
			t.Errorf("Normalize(%q) = %q, want error", in, got)
		} else if strings.Contains(err.Error(), "hunter2pass") {
			t.Errorf("error echoes the input's password")
		}
	}
}

func TestVersionAtLeast(t *testing.T) {
	cases := []struct {
		v    string
		y, m int
		want bool
	}{
		{"2026.2.0", 2026, 2, true},
		{"2026.2", 2026, 2, true},
		{"0.118.0", 2026, 2, false},
		{"0.118.0", 0, 118, true},
		{"2026.2.0", 2026, 3, false},
		{"2026.11.2", 2026, 2, true},
		{"2026.11.2", 2026, 11, true},
		{"2026.11.2", 2026, 12, false},
		{"2026.12.0b1", 2026, 12, true},
		{"2025.12.5", 2026, 2, false},
		{"2027.1.0", 2026, 12, true},
		{"garbage", 2026, 2, false},
		{"", 2026, 2, false},
		{"2026", 2026, 2, false},
		{"x.y.z", 2026, 2, false},
		{"2026.beta", 2026, 2, false},
	}
	for _, c := range cases {
		if got := VersionAtLeast(c.v, c.y, c.m); got != c.want {
			t.Errorf("VersionAtLeast(%q,%d,%d)=%v want %v", c.v, c.y, c.m, got, c.want)
		}
	}
}

// fakeHA is a minimal /auth/token endpoint.
type fakeHA struct {
	srv       *httptest.Server
	mu        sync.Mutex
	forms     []url.Values
	grants    int32
	expiresIn int
	failCode  int // when non-zero, every token request gets this status
	delay     time.Duration
}

func newFakeHA(t *testing.T) *fakeHA {
	f := &fakeHA{expiresIn: 1800}
	f.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if (r.URL.Path != "/auth/token" && r.URL.Path != "/auth/revoke") || r.Method != "POST" {
			http.NotFound(w, r)
			return
		}
		_ = r.ParseForm()
		if r.URL.Path == "/auth/revoke" {
			r.PostForm.Set("action", "revoke")
		}
		f.mu.Lock()
		f.forms = append(f.forms, r.PostForm)
		f.mu.Unlock()
		if f.delay > 0 {
			time.Sleep(f.delay)
		}
		if f.failCode != 0 {
			w.WriteHeader(f.failCode)
			_, _ = w.Write([]byte(`{"error":"invalid_grant","error_description":"SECRET-BODY-TEXT"}`))
			return
		}
		if r.PostForm.Get("action") == "revoke" {
			w.WriteHeader(200)
			return
		}
		n := atomic.AddInt32(&f.grants, 1)
		w.Header().Set("Content-Type", "application/json")
		body := `{"access_token":"ACCESS-` + string(rune('0'+n)) + `","token_type":"Bearer","expires_in":` + itoa(f.expiresIn)
		if r.PostForm.Get("grant_type") == "authorization_code" {
			body += `,"refresh_token":"REFRESH-1"`
		}
		_, _ = w.Write([]byte(body + `}`))
	}))
	t.Cleanup(f.srv.Close)
	return f
}

func itoa(n int) string { return strconv.Itoa(n) }

func (f *fakeHA) last() url.Values {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.forms[len(f.forms)-1]
}

type clock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *clock) Now() time.Time { c.mu.Lock(); defer c.mu.Unlock(); return c.t }
func (c *clock) Add(d time.Duration) {
	c.mu.Lock()
	c.t = c.t.Add(d)
	c.mu.Unlock()
}

func begin(t *testing.T, f *Flow, base string) (state string, q url.Values) {
	t.Helper()
	au, err := f.Begin(base, "http://127.0.0.1:5555")
	if err != nil {
		t.Fatal(err)
	}
	u, _ := url.Parse(au)
	return u.Query().Get("state"), u.Query()
}

func TestBeginBuildsAuthorizeURL(t *testing.T) {
	f := NewFlow()
	au, err := f.Begin("http://ha.local:8123", "http://127.0.0.1:5555")
	if err != nil {
		t.Fatal(err)
	}
	u, _ := url.Parse(au)
	if u.Scheme+"://"+u.Host != "http://ha.local:8123" || u.Path != "/auth/authorize" {
		t.Fatalf("wrong target: %s", u.Path)
	}
	q := u.Query()
	want := map[string]string{
		"response_type": "code", "client_id": "http://127.0.0.1:5555/",
		"redirect_uri": "http://127.0.0.1:5555/auth/callback", "code_challenge_method": "S256",
	}
	for k, v := range want {
		if q.Get(k) != v {
			t.Errorf("%s = %q, want %q", k, q.Get(k), v)
		}
	}
	if len(q.Get("state")) < 20 {
		t.Errorf("state too short")
	}
	// the challenge is S256 of the pending verifier
	sum := sha256.Sum256([]byte(f.pend.verifier))
	if q.Get("code_challenge") != base64.RawURLEncoding.EncodeToString(sum[:]) || len(f.pend.verifier) != 43 {
		t.Errorf("challenge does not match verifier")
	}
	if _, err := f.Begin("ftp://x", "http://127.0.0.1:1"); err == nil {
		t.Errorf("bad base accepted")
	}
	if _, err := f.Begin("http://ha.local:8123", "http://127.0.0.1:1/path"); err == nil {
		t.Errorf("origin with path accepted")
	}
}

func TestCompleteRejectsWrongState(t *testing.T) {
	fake := newFakeHA(t)
	flow := NewFlow()
	state, _ := begin(t, flow, fake.srv.URL)
	if _, err := flow.Complete(context.Background(), "nope", "code"); !errors.Is(err, ErrBadState) {
		t.Fatalf("got %v, want ErrBadState", err)
	}
	if len(fake.forms) != 0 {
		t.Fatalf("token endpoint was contacted on a wrong state")
	}
	// the pending sign-in survives a stranger's request
	if _, err := flow.Complete(context.Background(), state, "code"); err != nil {
		t.Fatalf("right state after a wrong one: %v", err)
	}
	// nothing pending at all
	if _, err := NewFlow().Complete(context.Background(), "x", "y"); !errors.Is(err, ErrNoPendingSignIn) {
		t.Fatalf("got %v", err)
	}
}

func TestCompleteIsSingleUse(t *testing.T) {
	fake := newFakeHA(t)
	flow := NewFlow()
	state, q := begin(t, flow, fake.srv.URL)
	s, err := flow.Complete(context.Background(), state, "the-code")
	if err != nil {
		t.Fatal(err)
	}
	form := fake.last()
	if form.Get("grant_type") != "authorization_code" || form.Get("code") != "the-code" ||
		form.Get("client_id") != q.Get("client_id") || len(form.Get("code_verifier")) != 43 {
		t.Errorf("token request has the wrong shape: %v", keys(form))
	}
	if s.BaseURL() != fake.srv.URL {
		t.Errorf("BaseURL %q", s.BaseURL())
	}
	if _, err := flow.Complete(context.Background(), state, "the-code"); !errors.Is(err, ErrNoPendingSignIn) {
		t.Fatalf("second Complete: %v", err)
	}
	// a failed exchange also consumes it
	fake.failCode = 400
	state, _ = begin(t, flow, fake.srv.URL)
	if _, err := flow.Complete(context.Background(), state, "c"); err == nil {
		t.Fatal("exchange failure not reported")
	}
	fake.failCode = 0
	if _, err := flow.Complete(context.Background(), state, "c"); !errors.Is(err, ErrNoPendingSignIn) {
		t.Fatalf("after failed exchange: %v", err)
	}
}

func keys(v url.Values) []string {
	var k []string
	for x := range v {
		k = append(k, x)
	}
	return k
}

func TestCompleteExpires(t *testing.T) {
	fake := newFakeHA(t)
	clk := &clock{t: time.Unix(1_800_000_000, 0)}
	flow := NewFlow(WithClock(clk.Now))
	state, _ := begin(t, flow, fake.srv.URL)
	clk.Add(10*time.Minute + time.Second)
	if _, err := flow.Complete(context.Background(), state, "c"); !errors.Is(err, ErrSignInExpired) {
		t.Fatalf("got %v", err)
	}
	if len(fake.forms) != 0 {
		t.Fatal("token endpoint contacted after expiry")
	}
}

func TestRefreshBeforeExpiry(t *testing.T) {
	fake := newFakeHA(t)
	fake.expiresIn = 1800
	clk := &clock{t: time.Unix(1_800_000_000, 0)}
	flow := NewFlow(WithClock(clk.Now))
	state, _ := begin(t, flow, fake.srv.URL)
	s, err := flow.Complete(context.Background(), state, "c")
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	a1, _ := s.AccessToken(ctx)
	clk.Add(1739 * time.Second) // 61 s left: no refresh
	a2, _ := s.AccessToken(ctx)
	if a1 != a2 || len(fake.forms) != 1 {
		t.Fatalf("refreshed too early (%d token requests)", len(fake.forms))
	}
	clk.Add(2 * time.Second) // 59 s left: refresh
	a3, err := s.AccessToken(ctx)
	if err != nil || a3 == a1 || len(fake.forms) != 2 {
		t.Fatalf("did not refresh within 60 s of expiry: err=%v forms=%d", err, len(fake.forms))
	}
	f := fake.last()
	if f.Get("grant_type") != "refresh_token" || f.Get("refresh_token") != "REFRESH-1" || f.Get("client_id") != "http://127.0.0.1:5555/" {
		t.Errorf("refresh request wrong shape")
	}
	// refresh failure surfaces as an error without the body
	clk.Add(time.Hour)
	fake.failCode = 400
	if _, err := s.AccessToken(ctx); err == nil || strings.Contains(err.Error(), "SECRET-BODY-TEXT") {
		t.Fatalf("refresh failure: %v", err)
	}
}

func TestRevoke(t *testing.T) {
	fake := newFakeHA(t)
	flow := NewFlow()
	state, _ := begin(t, flow, fake.srv.URL)
	s, _ := flow.Complete(context.Background(), state, "c")
	if err := s.Revoke(context.Background()); err != nil {
		t.Fatal(err)
	}
	f := fake.last()
	if f.Get("action") != "revoke" || f.Get("token") != "REFRESH-1" {
		t.Errorf("revoke request wrong shape: %v", keys(f))
	}
	if _, err := s.AccessToken(context.Background()); !errors.Is(err, ErrSessionClosed) {
		t.Errorf("session usable after revoke: %v", err)
	}
	n := len(fake.forms)
	if err := s.Revoke(context.Background()); err != nil || len(fake.forms) != n {
		t.Errorf("second revoke should be a no-op")
	}
}

func TestErrorsCarryNoToken(t *testing.T) {
	fake := newFakeHA(t)
	var seen []string
	rec := &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		seen = append(seen, r.URL.Host)
		return http.DefaultTransport.RoundTrip(r)
	})}
	flow := NewFlow(WithHTTPClient(rec))
	state, _ := begin(t, flow, fake.srv.URL)
	s, _ := flow.Complete(context.Background(), state, "c")
	tok, _ := s.AccessToken(context.Background())

	// a REST server that echoes nothing useful and 500s
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(500)
		_, _ = w.Write([]byte("body with " + tok + " and REFRESH-1"))
	}))
	defer api.Close()
	s.baseURL = api.URL
	var out map[string]any
	status, err := s.REST(context.Background(), "GET", "/api/states?token=zzz", nil, &out)
	if status != 500 || err == nil {
		t.Fatalf("status=%d err=%v", status, err)
	}
	var se *StatusError
	if !errors.As(err, &se) || se.Status != 500 {
		t.Errorf("not a StatusError: %v", err)
	}
	for _, bad := range []string{tok, "REFRESH-1", "zzz", "body with"} {
		if strings.Contains(err.Error(), bad) {
			t.Errorf("error leaks %q: %v", bad, err)
		}
	}
	// token-endpoint failure
	fake.failCode = 401
	if err := s.Revoke(context.Background()); err == nil || strings.Contains(err.Error(), "SECRET-BODY-TEXT") || strings.Contains(err.Error(), "REFRESH-1") {
		t.Errorf("revoke error: %v", err)
	}
	// String / GoString never print tokens
	for _, str := range []string{s.String(), (&Session{baseURL: "x", st: &sessState{access: tok}}).GoString()} {
		if strings.Contains(str, tok) || strings.Contains(str, "REFRESH") {
			t.Errorf("String leaks a token")
		}
	}
	if len(seen) == 0 {
		t.Errorf("injected client not used")
	}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestRESTBasics(t *testing.T) {
	fake := newFakeHA(t)
	var gotAuth, gotCT, gotBody string
	api := http.NewServeMux()
	api.HandleFunc("/api/echo", func(w http.ResponseWriter, r *http.Request) {
		gotAuth, gotCT = r.Header.Get("Authorization"), r.Header.Get("Content-Type")
		b := make([]byte, 100)
		n, _ := r.Body.Read(b)
		gotBody = string(b[:n])
		_, _ = w.Write([]byte(`{"ok":true}`))
	})
	// a redirect to another host must not be followed
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("redirect target was contacted (auth header sent: %v)", r.Header.Get("Authorization") != "")
	}))
	defer other.Close()
	api.HandleFunc("/api/redir", func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, other.URL+"/x", 302) })
	srv := httptest.NewServer(api)
	defer srv.Close()

	flow := NewFlow()
	state, _ := begin(t, flow, fake.srv.URL)
	s, _ := flow.Complete(context.Background(), state, "c")
	s.baseURL = srv.URL
	ctx := context.Background()

	var out struct{ OK bool }
	st, err := s.REST(ctx, "POST", "/api/echo", map[string]int{"a": 1}, &out)
	if err != nil || st != 200 || !out.OK || !strings.HasPrefix(gotAuth, "Bearer ACCESS-") || gotCT != "application/json" || gotBody != `{"a":1}` {
		t.Fatalf("st=%d err=%v auth=%v ct=%q body=%q", st, err, gotAuth != "", gotCT, gotBody)
	}
	for _, p := range []string{"api/echo", "", "//evil.example/x", "http://evil.example/x", "/a\\b"} {
		if _, err := s.REST(ctx, "GET", p, nil, nil); err == nil {
			t.Errorf("path %q accepted", p)
		}
	}
	st, _ = s.REST(ctx, "GET", "/api/redir", nil, nil)
	if st != 302 {
		t.Errorf("redirect status %d, want 302 returned as is", st)
	}
}

func TestProbe(t *testing.T) {
	mk := func(h http.HandlerFunc) string {
		s := httptest.NewServer(h)
		t.Cleanup(s.Close)
		return s.URL
	}
	ctx := context.Background()
	done := mk(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/onboarding" {
			_, _ = w.Write([]byte(`[{"step":"user","done":true},{"step":"core_config","done":true}]`))
			return
		}
		http.NotFound(w, r)
	})
	if r, err := Probe(ctx, done); err != nil || !r.Onboarded || r.BaseURL != done {
		t.Errorf("onboarded: %+v %v", r, err)
	}
	fresh := mk(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`[{"step":"user","done":false},{"step":"core_config","done":false}]`))
	})
	if r, err := Probe(ctx, fresh); err != nil || r.Onboarded {
		t.Errorf("fresh: %+v %v", r, err)
	}
	fallback := mk(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/auth/providers" {
			_, _ = w.Write([]byte(`{"providers":[{"name":"x","id":null,"type":"homeassistant"}]}`))
			return
		}
		http.NotFound(w, r)
	})
	if r, err := Probe(ctx, fallback); err != nil || !r.Onboarded {
		t.Errorf("fallback: %+v %v", r, err)
	}
	for name, h := range map[string]http.HandlerFunc{
		"plain":    func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte("<html>router</html>")) },
		"jsonlist": func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte(`[1,2,3]`)) },
		"empty":    func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte(`[]`)) },
		"404":      http.NotFound,
	} {
		if _, err := Probe(ctx, mk(h)); !errors.Is(err, ErrNotHomeAssistant) {
			t.Errorf("%s: got %v, want ErrNotHomeAssistant", name, err)
		}
	}
	// redirect to another host is not followed
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("probe followed a redirect to another host")
	}))
	defer other.Close()
	redir := mk(func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, other.URL, 302) })
	if _, err := Probe(ctx, redir); !errors.Is(err, ErrNotHomeAssistant) {
		t.Errorf("redirect: %v", err)
	}
	if _, err := Probe(ctx, "ftp://x"); err == nil {
		t.Errorf("bad scheme accepted")
	}
}

// Download streams a large body with the token in a header only, never in the
// URL, refuses a path that leaves the base URL, and turns a non-2xx reply into
// a StatusError that carries neither the query nor the body.
func TestDownloadUsesAHeaderAndStreams(t *testing.T) {
	fake := newFakeHA(t)
	var gotAuth, gotURL string
	body := strings.Repeat("x", 300000)
	api := http.NewServeMux()
	api.HandleFunc("/api/backup/download/", func(w http.ResponseWriter, r *http.Request) {
		gotAuth, gotURL = r.Header.Get("Authorization"), r.URL.String()
		if strings.HasSuffix(r.URL.Path, "/missing") {
			http.Error(w, "SECRET-BODY-TEXT", http.StatusNotFound)
			return
		}
		w.Header().Set("Content-Length", strconv.Itoa(len(body)))
		_, _ = w.Write([]byte(body))
	})
	srv := httptest.NewServer(api)
	defer srv.Close()
	flow := NewFlow()
	state, _ := begin(t, flow, fake.srv.URL)
	s, _ := flow.Complete(context.Background(), state, "c")
	s.baseURL = srv.URL
	ctx := context.Background()
	tok, _ := s.AccessToken(ctx)

	resp, err := s.Download(ctx, "/api/backup/download/abc?agent_id=backup.local")
	if err != nil {
		t.Fatal(err)
	}
	got, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if len(got) != len(body) || resp.ContentLength != int64(len(body)) {
		t.Fatalf("got %d bytes, length %d", len(got), resp.ContentLength)
	}
	if gotAuth != "Bearer "+tok || strings.Contains(gotURL, tok) {
		t.Fatalf("auth header %v, token in the URL: %v", gotAuth == "Bearer "+tok, strings.Contains(gotURL, tok))
	}
	_, err = s.Download(ctx, "/api/backup/download/missing?agent_id=x")
	var se *StatusError
	if !errors.As(err, &se) || se.Status != 404 || strings.Contains(err.Error(), "SECRET-BODY-TEXT") || strings.Contains(err.Error(), "agent_id") {
		t.Fatalf("error %v", err)
	}
	for _, p := range []string{"api/x", "", "//evil.example/x", "http://evil.example/x", "/a\\b", "/a b"} {
		if _, err := s.Download(ctx, p); err == nil {
			t.Errorf("path %q accepted", p)
		}
	}
	// a cancelled context stops the call
	cctx, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := s.Download(cctx, "/api/backup/download/abc"); err == nil {
		t.Error("a cancelled context was ignored")
	}
}

// A redirect on the download path is never followed: the token must not travel
// to wherever it points (another host, or the same host with the header).
func TestDownloadRefusesRedirects(t *testing.T) {
	fake := newFakeHA(t)
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("redirect target was contacted (auth header sent: %v)", r.Header.Get("Authorization") != "")
	}))
	defer other.Close()
	api := http.NewServeMux()
	api.HandleFunc("/api/backup/download/", func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, other.URL+"/x", 302) })
	srv := httptest.NewServer(api)
	defer srv.Close()
	flow := NewFlow()
	state, _ := begin(t, flow, fake.srv.URL)
	s, _ := flow.Complete(context.Background(), state, "c")
	s.baseURL = srv.URL
	resp, err := s.Download(context.Background(), "/api/backup/download/abc?agent_id=x")
	var se *StatusError
	if resp != nil || !errors.As(err, &se) || se.Status != 302 {
		t.Fatalf("resp %v err %v", resp, err)
	}
}
