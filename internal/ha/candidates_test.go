package ha

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"
)

func TestCanonical(t *testing.T) {
	for in, want := range map[string]string{
		"http://host:80":      "http://host",
		"https://host:443":    "https://host",
		"http://host:8123":    "http://host:8123",
		"https://host:80":     "https://host:80", // 80 is not https' default
		"http://host:443":     "http://host:443",
		"http://[fd00::1]:80": "http://[fd00::1]",
		"http://host":         "http://host",
	} {
		if got := Canonical(in); got != want {
			t.Errorf("Canonical(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestCandidates(t *testing.T) {
	for _, c := range []struct {
		in   string
		want []string
	}{
		{"192.168.1.5", []string{"http://192.168.1.5:8123", "http://192.168.1.5"}},
		{"ha.local", []string{"http://ha.local:8123", "http://ha.local"}},
		{"192.168.1.5:8123", []string{"http://192.168.1.5:8123", "http://192.168.1.5"}},
		{"http://192.168.1.5:8123/lovelace", []string{"http://192.168.1.5:8123", "http://192.168.1.5"}},
		{"192.168.1.5:8080", []string{"http://192.168.1.5:8080"}},
		{"192.168.1.5:80", []string{"http://192.168.1.5"}},
		{"https://ha.example.org", []string{"https://ha.example.org"}},
		{"https://ha.example.org:8123", []string{"https://ha.example.org:8123"}},
		{"https://ha.example.org:443", []string{"https://ha.example.org"}},
		{"http://ha.example.org/ha", []string{"http://ha.example.org"}}, // a path: no port is added
		{"[fd00::1]", []string{"http://[fd00::1]:8123", "http://[fd00::1]"}},
	} {
		got, err := Candidates(c.in)
		if err != nil || !reflect.DeepEqual(got, c.want) {
			t.Errorf("Candidates(%q) = %v, %v; want %v", c.in, got, err, c.want)
		}
	}
	for _, bad := range []string{"", "ftp://x", "javascript:alert(1)"} {
		if _, err := Candidates(bad); err == nil {
			t.Errorf("Candidates(%q): no error", bad)
		}
	}
}

func fakeProbe(results map[string]error) (func(context.Context, string) (ProbeResult, error), *[]string) {
	var tried []string
	return func(_ context.Context, base string) (ProbeResult, error) {
		tried = append(tried, base)
		if err, ok := results[base]; ok && err != nil {
			return ProbeResult{}, err
		}
		return ProbeResult{BaseURL: base, Onboarded: true}, nil
	}, &tried
}

func TestFirstAccepted(t *testing.T) {
	refused := errors.New("GET /api/onboarding: request failed")
	cands := []string{"http://h:8123", "http://h"}
	ctx := context.Background()

	p, tried := fakeProbe(map[string]error{"http://h:8123": refused})
	if r, err := FirstAccepted(ctx, cands, p); err != nil || r.BaseURL != "http://h" || len(*tried) != 2 {
		t.Fatalf("fallback: %+v %v %v", r, err, *tried)
	}
	p, tried = fakeProbe(map[string]error{"http://h:8123": ErrNotHomeAssistant})
	if r, err := FirstAccepted(ctx, cands, p); err != nil || r.BaseURL != "http://h" {
		t.Fatalf("something else on the first port: %+v %v", r, err)
	}
	// the first answers: the second is never tried
	p, tried = fakeProbe(nil)
	if r, _ := FirstAccepted(ctx, cands, p); r.BaseURL != "http://h:8123" || len(*tried) != 1 {
		t.Fatalf("first accepted: %v", *tried)
	}
	// "this is Home Assistant but use https": stop, no second try
	p, tried = fakeProbe(map[string]error{"http://h:8123": ErrTryHTTPS})
	if _, err := FirstAccepted(ctx, cands, p); !errors.Is(err, ErrTryHTTPS) || len(*tried) != 1 {
		t.Fatalf("try https: %v %v", err, *tried)
	}
	// all fail: the FIRST candidate's error
	other := errors.New("GET /api/onboarding: request failed (second)")
	p, _ = fakeProbe(map[string]error{"http://h:8123": refused, "http://h": other})
	if _, err := FirstAccepted(ctx, cands, p); err != refused {
		t.Fatalf("want the first error, got %v", err)
	}
	// a cancelled context ends it
	cctx, cancel := context.WithCancel(ctx)
	cancel()
	p, tried = fakeProbe(map[string]error{"http://h:8123": cctx.Err()})
	if _, err := FirstAccepted(cctx, cands, p); err == nil || len(*tried) != 1 {
		t.Fatalf("cancelled: %v %v", err, *tried)
	}
}

// The real probe against loopback servers: the port typed or defaulted does
// not answer, the other one does.
func TestFirstAcceptedOverLoopback(t *testing.T) {
	hass := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/onboarding" {
			_, _ = w.Write([]byte(`[{"step":"user","done":true}]`))
			return
		}
		http.NotFound(w, r)
	}))
	defer hass.Close()
	web := httptest.NewServer(http.NotFoundHandler()) // answers, but is not Home Assistant
	defer web.Close()
	closed := httptest.NewServer(http.NotFoundHandler())
	closedURL := closed.URL
	closed.Close()

	for name, cands := range map[string][]string{
		"first refused":        {closedURL, hass.URL},
		"first something else": {web.URL, hass.URL},
	} {
		r, err := FirstAccepted(context.Background(), cands, func(ctx context.Context, b string) (ProbeResult, error) {
			return ProbeWith(ctx, nil, b)
		})
		if err != nil || r.BaseURL != hass.URL || !r.Onboarded {
			t.Errorf("%s: %+v %v", name, r, err)
		}
	}
	if _, err := FirstAccepted(context.Background(), []string{closedURL, web.URL}, func(ctx context.Context, b string) (ProbeResult, error) {
		return ProbeWith(ctx, nil, b)
	}); err == nil {
		t.Fatal("nothing is Home Assistant, yet accepted")
	}
}

func TestProbeResultIsCanonical(t *testing.T) {
	// the probe's BaseURL never carries the scheme's default port
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`[{"step":"user","done":true}]`))
	}))
	defer srv.Close()
	r, err := ProbeWith(context.Background(), nil, srv.URL)
	if err != nil || r.BaseURL != srv.URL { // a non-default port stays
		t.Fatalf("%+v %v", r, err)
	}
}
