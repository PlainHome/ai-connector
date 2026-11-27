package main

import (
	"errors"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"
)

// Round 2, item 2: a newer program meets a running older one that is saving a backup copy and
// answers /internal/quit with 409. Decision: no waiting. run() returns errCopyRunning within a
// second or two (the helper's busyWait is 5 s, so a wait on the lock fails this), asks the old
// program to quit at most once, does not end it (no terminate, no end-by-name), never takes the
// folder, and the old program's lock is still held afterwards. main.go maps errCopyRunning to the
// message key server.error.copy_running (checked in source; the message box itself is not
// reachable from here).
func TestFinalHandoverWhileACopyIsSavedRefusesAtOnce(t *testing.T) {
	r := startRunning(t, "0.9", 4242)
	r.quit = func(w http.ResponseWriter) { http.Error(w, "a copy is being saved", http.StatusConflict) }
	h, rec := testHandover(r, "1.0")
	start := time.Now()
	lock, manual, err := h.run()
	took := time.Since(start)
	if lock != nil {
		lock.Release()
		t.Fatal("the new program took the folder while the old one is saving a copy")
	}
	if !errors.Is(err, errCopyRunning) || manual != "" {
		t.Fatalf("err %v manual %q, want errCopyRunning", err, manual)
	}
	if took > 2*time.Second {
		t.Fatalf("took %v: the new program must tell the person at once, not wait", took)
	}
	if len(rec.terminated) != 0 || rec.byName != 0 {
		t.Fatalf("the old program was ended: terminated %v byName %d", rec.terminated, rec.byName)
	}
	if r.quits > 1 {
		t.Fatalf("the old program was asked to quit %d times", r.quits)
	}
	if l, e := acquireInstance(r.dir); e == nil {
		l.Release()
		t.Fatal("the old program's folder lock is gone")
	}
}

func TestFinalCopyRunningMessageKeyIsShown(t *testing.T) {
	b, err := os.ReadFile("main.go")
	if err != nil {
		t.Fatal(err)
	}
	src := string(b)
	i := strings.Index(src, "errors.Is(err, errCopyRunning)")
	if i < 0 || !strings.Contains(src[i:min(len(src), i+200)], `"server.error.copy_running"`) {
		t.Fatal("main.go must show server.error.copy_running on errCopyRunning")
	}
}
