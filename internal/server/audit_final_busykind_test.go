package server

import (
	"testing"
	"time"

	"github.com/plainhome/ai-connector/internal/api"
)

// Final review, Important 1. Contract (test writer's choice of name; behaviour is what counts):
//
//	func (s *Server) BusyKind() string
//
// returns "" when nothing runs, "change" while an apply or undo runs alone, "change_copy" while
// a change and the copy run together (round 2), "backup" while only the safety backup runs, "copy" while only
// the copy of the backup is being saved to this computer. Busy() stays and is true exactly when
// BusyKind() is not "".
func TestFinalBusyKindTellsWhatRuns(t *testing.T) {
	s0, f, base, ck, _, _ := startLive(t)
	// asserted through an interface so that the package compiles before the method exists
	s, ok := any(s0).(interface{ BusyKind() string })
	if !ok {
		t.Fatal("Server has no BusyKind() string")
	}
	if k := s.BusyKind(); k != "" {
		t.Fatalf("kind %q at rest", k)
	}
	f.mu.Lock()
	f.copyState = api.BackupRunning
	f.mu.Unlock()
	if k := s.BusyKind(); k != "copy" {
		t.Fatalf("only a copy runs: kind %q, want copy", k)
	}
	if !s0.Busy() {
		t.Fatal("Busy() false while a copy runs")
	}
	// a change at the same time: the change wins (its question and behaviour stay)
	f.applyDelay = 600 * time.Millisecond
	f.applyStarted = make(chan struct{})
	done := make(chan struct{})
	go func() {
		liveReq(t, base, ck, "POST", "/api/connect/apply", applyBody)
		close(done)
	}()
	<-f.applyStarted
	if k := s.BusyKind(); k != "change_copy" {
		t.Fatalf("a change and a copy run: kind %q, want change_copy (round 2)", k)
	}
	<-done
	if k := s.BusyKind(); k != "copy" {
		t.Fatalf("after the change, the copy still runs: kind %q", k)
	}
	f.mu.Lock()
	f.copyState = api.BackupDone
	f.backupState = api.BackupRunning
	f.mu.Unlock()
	if k := s.BusyKind(); k != "backup" {
		t.Fatalf("only the safety backup runs: kind %q, want backup", k)
	}
	f.mu.Lock()
	f.backupState = api.BackupDone
	f.mu.Unlock()
	if k := s.BusyKind(); k != "" || s0.Busy() {
		t.Fatalf("idle again: kind %q busy %v", k, s0.Busy())
	}
}

// Round 2: a change alone is still "change".
func TestFinalBusyKindChangeAlone(t *testing.T) {
	s0, f, base, ck, _, _ := startLive(t)
	s, ok := any(s0).(interface{ BusyKind() string })
	if !ok {
		t.Fatal("Server has no BusyKind() string")
	}
	f.applyDelay = 500 * time.Millisecond
	f.applyStarted = make(chan struct{})
	done := make(chan struct{})
	go func() {
		liveReq(t, base, ck, "POST", "/api/connect/apply", applyBody)
		close(done)
	}()
	<-f.applyStarted
	if k := s.BusyKind(); k != "change" {
		t.Fatalf("a change alone: kind %q, want change", k)
	}
	<-done
}
