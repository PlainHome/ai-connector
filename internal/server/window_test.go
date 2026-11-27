package server

import (
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/plainhome/ai-connector/internal/api"
)

func TestQuitWithReasonWindow(t *testing.T) {
	s, f, _, _, _, errc := startLive(t)
	s.Quit("window")
	waitStopped(t, errc, 5*time.Second)
	if got := s.StopReason(); got != "window" {
		t.Fatalf("reason %q", got)
	}
	if n := quitCount(f); n != 1 {
		t.Fatalf("engine.Quit called %d times", n)
	}
	// a later reason does not replace the first, and a second Quit returns
	s.Quit("signal")
	if got := s.StopReason(); got != "window" {
		t.Fatalf("reason after a second quit: %q", got)
	}
}

func TestBusyOnlyWhileAChangeRuns(t *testing.T) {
	s, f, base, ck, _, _ := startLive(t)
	if s.Busy() {
		t.Fatal("busy at rest")
	}
	f.applyDelay = 600 * time.Millisecond
	f.applyStarted = make(chan struct{})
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
	if !s.Busy() {
		t.Fatal("not busy while an apply runs")
	}
	if code := <-done; code != 200 {
		t.Fatalf("apply: %d", code)
	}
	if s.Busy() {
		t.Fatal("still busy after the apply")
	}
	// the safety backup runs on an engine goroutine: the engine's state says so
	f.mu.Lock()
	f.backupState = api.BackupRunning
	f.mu.Unlock()
	if !s.Busy() {
		t.Fatal("not busy while the backup runs")
	}
	f.mu.Lock()
	f.backupState = api.BackupDone
	f.mu.Unlock()
	if s.Busy() {
		t.Fatal("busy after the backup ended")
	}
	// the copy of the safety backup being saved to this computer counts too
	f.mu.Lock()
	f.copyState = api.BackupRunning
	f.mu.Unlock()
	if !s.Busy() {
		t.Fatal("not busy while the copy is being saved")
	}
	f.mu.Lock()
	f.copyState = api.BackupDone
	f.mu.Unlock()
	if s.Busy() {
		t.Fatal("busy after the copy ended")
	}
	// a check is not a change
	if r, _ := liveReq(t, base, ck, "POST", "/api/check", ""); r == nil || s.Busy() {
		t.Fatal("a check made the server busy")
	}
}

func TestIdleStopSwitch(t *testing.T) {
	s, f, _, _, _, errc := startLive(t)
	s.SetIdleStop(false)
	s.setIdle(100*time.Millisecond, 100*time.Millisecond, 20*time.Millisecond)
	time.Sleep(600 * time.Millisecond)
	if n := quitCount(f); n != 0 || s.isQuitting() {
		t.Fatal("the idle stop fired while it was off")
	}
	s.SetIdleStop(true)
	waitStopped(t, errc, 5*time.Second)
	if s.StopReason() != "idle" {
		t.Fatalf("reason %q", s.StopReason())
	}
}

func TestReopenWithAWindowFrontsIt(t *testing.T) {
	good := map[string]string{"X-Reopen-Key": "k"}
	s, _ := newTest(t)
	s.SetInstanceKey("k")
	before := s.code
	var n atomic.Int32
	s.SetFront(func() { n.Add(1) })
	for i := 1; i <= 3; i++ { // no pause: every second start fronts the window
		w := reopenReq(s, "POST", good)
		if w.Code != 204 || w.Body.Len() != 0 {
			t.Fatalf("with a window: %d %q", w.Code, w.Body.String())
		}
		if int(n.Load()) != i {
			t.Fatalf("front called %d times after %d starts", n.Load(), i)
		}
	}
	if s.code != before {
		t.Fatal("a fronted window replaced the start code")
	}
	// the window is gone: the old behaviour, a fresh address
	s.SetFront(nil)
	w := reopenReq(s, "POST", good)
	if w.Code != 200 || !strings.Contains(w.Body.String(), "/start?code=") {
		t.Fatalf("without a window: %d %q", w.Code, w.Body.String())
	}
	if n.Load() != 3 {
		t.Fatal("front called without a window")
	}
}

func TestReopenWrongKeyDoesNotFront(t *testing.T) {
	s, _ := newTest(t)
	s.SetInstanceKey("k")
	var n atomic.Int32
	s.SetFront(func() { n.Add(1) })
	if w := reopenReq(s, "POST", map[string]string{"X-Reopen-Key": "bad"}); w.Code != 403 || n.Load() != 0 {
		t.Fatalf("%d, fronted %d", w.Code, n.Load())
	}
}

func TestNoSessionPageUsesTheWindowText(t *testing.T) {
	s, _ := newTest(t)
	get := func() string { return do(s, "GET", "/", nil, nil).Body.String() }
	if body := get(); !strings.Contains(body, "browser tab") {
		t.Fatalf("browser text missing: %q", body)
	}
	s.SetShell("window")
	body := get()
	if strings.Contains(body, "browser tab") || !strings.Contains(body, "window") {
		t.Fatalf("window text missing: %q", body)
	}
}
