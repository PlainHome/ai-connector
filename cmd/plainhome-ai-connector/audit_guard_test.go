package main

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/plainhome/ai-connector/internal/engine"
	"github.com/plainhome/ai-connector/internal/server"
)

// Audit HIGH-01 (owner's decision, 2026-11-24): the minimum macOS becomes 13.3 and the
// request guard stays as it is. This guards the guard: an /api/ request with a good
// session cookie is refused when it carries neither Sec-Fetch-Site nor an Origin
// (what WebKit before 13.3 sends), and nothing from another origin is let in.
func TestRequestGuardStaysStrict(t *testing.T) {
	dir := t.TempDir()
	eng, err := engine.New(engine.Options{StateDir: dir, HomeDir: t.TempDir(), Now: time.Now, Hostname: "test"})
	if err != nil {
		t.Fatal(err)
	}
	srv, err := server.New(fstest.MapFS{"index.html": {Data: []byte("<!doctype html>")}}, eng)
	if err != nil {
		t.Fatal(err)
	}
	base, startURL, err := srv.Listen()
	base = strings.TrimSuffix(base, "/")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { _ = srv.Serve(ctx); close(done) }()
	t.Cleanup(func() {
		cancel()
		select {
		case <-done:
		case <-time.After(5 * time.Second):
		}
	})

	noRedirect := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }, Timeout: 5 * time.Second}
	resp, err := noRedirect.Get(startURL)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	cookies := resp.Cookies()
	if len(cookies) == 0 {
		t.Fatalf("the start address gave no session (status %d)", resp.StatusCode)
	}
	get := func(sfs, origin string) int {
		req, _ := http.NewRequest(http.MethodGet, base+"/api/state", nil)
		for _, c := range cookies {
			req.AddCookie(c)
		}
		if sfs != "" {
			req.Header.Set("Sec-Fetch-Site", sfs)
		}
		if origin != "" {
			req.Header.Set("Origin", origin)
		}
		r, err := noRedirect.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		r.Body.Close()
		return r.StatusCode
	}
	if got := get("same-origin", ""); got != 200 {
		t.Fatalf("control: same-origin with the session cookie gave %d, want 200", got)
	}
	if got := get("", base); got != 200 {
		t.Fatalf("control: own Origin and no Sec-Fetch-Site gave %d, want 200", got)
	}
	for name, c := range map[string][2]string{
		"no Sec-Fetch-Site and no Origin": {"", ""},
		"cross-site":                      {"cross-site", ""},
		"same-site":                       {"same-site", ""},
		"none":                            {"none", ""},
		"another Origin, no fetch site":   {"", "http://127.0.0.1:1"},
		"same-origin claim, other Origin": {"cross-site", base},
	} {
		if got := get(c[0], c[1]); got != 403 {
			t.Errorf("%s: status %d, want 403", name, got)
		}
	}
}
