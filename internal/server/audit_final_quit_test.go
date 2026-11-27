package server

import (
	"testing"
	"time"

	"github.com/plainhome/ai-connector/internal/api"
)

// Final review, Minor 4: a start of a newer version asks the running program to quit. While the
// backup copy is being saved that would stop the copy and remove it without a word, so the
// program answers 409 (busy) and does not start quitting. (A running change keeps its answer:
// 204 and the orderly quit that finishes it first. Idle: 204.)
func TestFinalInternalQuitIsRefusedWhileACopyIsSaved(t *testing.T) {
	s, _ := newTest(t)
	f := s.eng.(*fakeEngine)
	s.SetInstanceKey("k")
	f.mu.Lock()
	f.copyState = api.BackupRunning
	f.mu.Unlock()
	w := internalReq(s, "/internal/quit", "POST", map[string]string{"X-Reopen-Key": "k"})
	if w.Code != 409 {
		t.Fatalf("answer %d, want 409 while a copy is saved", w.Code)
	}
	select {
	case <-s.quitCh:
		t.Fatal("the program started to quit while the copy was being saved")
	case <-time.After(300 * time.Millisecond):
	}
	// once the copy is over the same request quits
	f.mu.Lock()
	f.copyState = api.BackupDone
	f.mu.Unlock()
	if w := internalReq(s, "/internal/quit", "POST", map[string]string{"X-Reopen-Key": "k"}); w.Code != 204 {
		t.Fatalf("after the copy: %d", w.Code)
	}
}
