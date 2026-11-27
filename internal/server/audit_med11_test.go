package server

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/plainhome/ai-connector/internal/api"
	"github.com/plainhome/ai-connector/internal/engine"
)

// MED-11 part 1: Finish (POST /api/quit) must not silently end the program while
// the copy of the safety backup is still being saved to this computer (the
// window's X already asks first, through Busy). Whatever the fix does (refuse
// with an answer, or wait for the copy), the engine must not be told to quit
// while the copy runs.
func TestAuditQuitDoesNotAbortARunningBackupCopy(t *testing.T) {
	_, f, base, ck, _, _ := startLive(t)
	f.mu.Lock()
	f.copyState = api.BackupRunning
	f.mu.Unlock()
	liveReq(t, base, ck, "POST", "/api/quit", "")
	time.Sleep(700 * time.Millisecond)
	if n := quitCount(f); n != 0 {
		t.Fatalf("the engine was told to quit %d time(s) while a backup copy was being saved", n)
	}
}

// Guard: with nothing running, Finish still ends the program.
func TestAuditQuitStillWorksWhenNothingRuns(t *testing.T) {
	_, f, base, ck, _, errc := startLive(t)
	liveReq(t, base, ck, "POST", "/api/quit", "")
	waitStopped(t, errc, 5*time.Second)
	if n := quitCount(f); n != 1 {
		t.Fatalf("Quit called %d times", n)
	}
}

// MED-11 part 2: a request to /auth/callback that is not a real sign-in return
// (it needs no cookie, so anyone on the machine can send it) must not shorten
// the long idle limit that belongs to a sign-in in progress.
func TestAuditStrayCallbackDoesNotShortenSignInTimeout(t *testing.T) {
	cases := map[string]func(f *fakeEngine) string{
		"state does not match": func(f *fakeEngine) string {
			f.mu.Lock()
			f.err = &engine.Error{Key: "engine.signin_bad_state", Status: 400}
			f.mu.Unlock()
			return "/auth/callback?code=a&state=b"
		},
		"no code at all": func(f *fakeEngine) string { return "/auth/callback?state=b" },
		"nothing at all": func(f *fakeEngine) string { return "/auth/callback" },
	}
	for name, mk := range cases {
		t.Run(name, func(t *testing.T) {
			s, f, base, ck, _, errc := startLive(t)
			s.setIdle(300*time.Millisecond, 4*time.Second, 20*time.Millisecond)
			resp, sc := openStream(t, base, ck)
			readFrames(t, sc, 1)
			resp.Body.Close()
			if r, _ := liveReq(t, base, ck, "POST", "/api/signin/begin", ""); r == nil || r.StatusCode != 200 {
				t.Fatal("signin/begin failed")
			}
			path := mk(f)
			cl := &http.Client{Timeout: 5 * time.Second}
			req, _ := http.NewRequest("GET", base+path, nil) // no cookie, as a stranger would
			if resp, err := cl.Do(req); err == nil {
				resp.Body.Close()
			}
			select {
			case <-errc:
				t.Fatal("a stray callback request ended the sign-in's long wait")
			case <-time.After(1500 * time.Millisecond):
			}
			if n := quitCount(f); n != 0 {
				t.Fatalf("Quit %d times", n)
			}
		})
	}
}

// Guard: a genuine sign-in return (Home Assistant accepts the state and code)
// still brings the short limit back.
func TestAuditGenuineCallbackStillCounts(t *testing.T) {
	s, f, base, ck, _, errc := startLive(t)
	s.setIdle(300*time.Millisecond, 4*time.Second, 20*time.Millisecond)
	resp, sc := openStream(t, base, ck)
	readFrames(t, sc, 1)
	resp.Body.Close()
	if r, _ := liveReq(t, base, ck, "POST", "/api/signin/begin", ""); r == nil || r.StatusCode != 200 {
		t.Fatal("signin/begin failed")
	}
	if r, body := liveReq(t, base, ck, "GET", "/auth/callback?code=a&state=b", ""); r == nil || r.StatusCode != 200 || !strings.Contains(body, "url=/") {
		t.Fatal("callback failed")
	}
	if d := waitStopped(t, errc, 3*time.Second); d > 2*time.Second {
		t.Fatalf("short limit did not apply after the genuine return (%v)", d)
	}
	if n := quitCount(f); n != 1 {
		t.Fatalf("Quit %d times", n)
	}
}
