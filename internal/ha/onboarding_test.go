package ha

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
)

func serve(t *testing.T, h http.HandlerFunc) string {
	t.Helper()
	s := httptest.NewServer(h)
	t.Cleanup(s.Close)
	return s.URL
}

func TestOnboardingStateTable(t *testing.T) {
	cases := []struct {
		name string
		h    http.HandlerFunc
		want OnboardingState
	}{
		{"user step open", func(w http.ResponseWriter, r *http.Request) {
			_, _ = w.Write([]byte(`[{"step":"user","done":false},{"step":"core_config","done":false}]`))
		}, OnboardingOpen},
		{"user step done, others open", func(w http.ResponseWriter, r *http.Request) {
			_, _ = w.Write([]byte(`[{"step":"user","done":true},{"step":"core_config","done":false}]`))
		}, OnboardingOpen}, // E1: user done but another step open is not ready
		{"all done", func(w http.ResponseWriter, r *http.Request) {
			_, _ = w.Write([]byte(`[{"step":"user","done":true},{"step":"core_config","done":true}]`))
		}, OnboardingDone},
		{"only a non-user step listed, done (same rule as Probe)", func(w http.ResponseWriter, r *http.Request) {
			_, _ = w.Write([]byte(`[{"step":"core_config","done":true}]`))
		}, OnboardingDone},
		{"404 like the landing page", func(w http.ResponseWriter, r *http.Request) { http.NotFound(w, r) }, OnboardingNone},
		{"html for every path", func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "text/html")
			_, _ = w.Write([]byte("<html>Preparing Home Assistant</html>"))
		}, OnboardingNone},
		{"json that is not the list", func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte(`{"step":"user"}`)) }, OnboardingNone},
		{"empty list", func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte(`[]`)) }, OnboardingNone},
		{"entries without the fields", func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte(`[{"x":1}]`)) }, OnboardingNone},
		{"server error", func(w http.ResponseWriter, r *http.Request) { http.Error(w, "x", 500) }, OnboardingNone},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, err := OnboardingStateWith(context.Background(), nil, serve(t, c.h))
			if err != nil || got != c.want {
				t.Fatalf("got %v, %v; want %v", got, err, c.want)
			}
		})
	}
}

func TestOnboardingStateNothingAnswersIsAnError(t *testing.T) {
	s := httptest.NewServer(http.NotFoundHandler())
	base := s.URL
	s.Close()
	if _, err := OnboardingStateWith(context.Background(), nil, base); err == nil || errors.Is(err, ErrNotHomeAssistant) {
		t.Fatalf("err = %v", err)
	}
}

func TestOnboardingStateAsksOnlyOnePath(t *testing.T) {
	var paths []string
	base := serve(t, func(w http.ResponseWriter, r *http.Request) { paths = append(paths, r.URL.Path); http.NotFound(w, r) })
	_, _ = OnboardingStateWith(context.Background(), nil, base)
	if len(paths) != 1 || paths[0] != "/api/onboarding" {
		t.Fatalf("paths = %v", paths)
	}
}

// A landing page ("Preparing Home Assistant") must never read as a working
// Home Assistant to the Find step's own probe.
func TestProbeNeverAcceptsALandingPage(t *testing.T) {
	landing := func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/" {
			w.Header().Set("Content-Type", "text/html")
			_, _ = w.Write([]byte("<html>Preparing Home Assistant</html>"))
			return
		}
		http.NotFound(w, r)
	}
	everything := func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		_, _ = w.Write([]byte("<html>Preparing Home Assistant</html>"))
	}
	for name, h := range map[string]http.HandlerFunc{"404 elsewhere": landing, "200 everywhere": everything} {
		if res, err := Probe(context.Background(), serve(t, h)); !errors.Is(err, ErrNotHomeAssistant) {
			t.Errorf("%s: probe = %+v, %v", name, res, err)
		}
	}
}

// E1: the watch and Probe can never disagree about "onboarded".
func TestE1WatchReadyAgreesWithProbe(t *testing.T) {
	bodies := []string{
		`[{"step":"user","done":true},{"step":"core_config","done":false}]`,
		`[{"step":"user","done":true},{"step":"core_config","done":true}]`,
		`[{"step":"user","done":false}]`,
		`[{"step":"core_config","done":true}]`,
	}
	for _, b := range bodies {
		base := serve(t, func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte(b)) })
		st, err := OnboardingStateWith(context.Background(), nil, base)
		pr, perr := Probe(context.Background(), base)
		if err != nil || perr != nil {
			t.Fatal(err, perr)
		}
		if (st == OnboardingDone) != pr.Onboarded {
			t.Fatalf("%s: watch=%v probe=%v", b, st, pr.Onboarded)
		}
	}
}
