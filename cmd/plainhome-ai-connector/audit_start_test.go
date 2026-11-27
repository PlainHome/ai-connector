package main

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/plainhome/ai-connector/internal/window"
)

// Audit HIGH-04: a second start, while the first one holds the state folder, must
// leave the first one's files alone: its log (even a large one) and its window marker.

func failingWindow(t *testing.T) windowAPI {
	return windowAPI{
		Run:   func(window.Options) error { t.Error("the second start tried a window"); return nil },
		Close: func() {}, Front: func() {},
	}
}

func TestSecondStartDoesNotEmptyTheRunningProgramsLog(t *testing.T) {
	_, home, _ := fakeSystem(t, failingWindow(t))
	r := startRunning(t, version, os.Getpid())
	logPath := filepath.Join(r.dir, logName)
	big := bytes.Repeat([]byte("x"), logMaxSize+50<<10) // larger than the size at which a start begins afresh
	big[len(big)-1] = '\n'
	if err := os.WriteFile(logPath, big, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := serve([]string{"--no-discovery", "--state-dir", r.dir, "--home", home}, testRep()); err != nil {
		t.Fatal(err)
	}
	st, err := os.Stat(logPath)
	if err != nil {
		t.Fatal(err)
	}
	if st.Size() < int64(len(big)) {
		t.Fatalf("the second start shortened the running program's log from %d to %d bytes", len(big), st.Size())
	}
	b, _ := os.ReadFile(logPath)
	if !bytes.HasPrefix(b, big[:1000]) {
		t.Fatal("the beginning of the running program's log was changed")
	}
	if r.reopens != 1 {
		t.Fatalf("the running program was asked to reopen %d times, want 1", r.reopens)
	}
}

// macOS from Finder (no console): a second start used to consume the marker of
// the first start's window attempt before it found out that the folder was taken.
func TestSecondStartKeepsTheRunningProgramsWindowMarkerOnMac(t *testing.T) {
	_, home, _, _ := macFinderSystem(t, failingWindow(t))
	r := startRunning(t, version, os.Getpid())
	marker := filepath.Join(r.dir, windowMarker)
	if err := os.WriteFile(marker, []byte("2026-11-24T10:00:00Z\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := serve([]string{"--no-discovery", "--state-dir", r.dir, "--home", home}, testRep()); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(marker); err != nil {
		t.Fatalf("the second start removed the window marker of the program that is still starting its window: %v", err)
	}
}

// Guard (passes today): on Windows and for the browser the marker is only touched
// by the program that holds the folder.
func TestSecondStartKeepsTheWindowMarkerOnWindows(t *testing.T) {
	_, home, _ := fakeSystem(t, failingWindow(t))
	r := startRunning(t, version, os.Getpid())
	marker := filepath.Join(r.dir, windowMarker)
	if err := os.WriteFile(marker, []byte("x\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := serve([]string{"--no-discovery", "--state-dir", r.dir, "--home", home}, testRep()); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(marker); err != nil {
		t.Fatalf("marker gone: %v", err)
	}
}

// Audit MED-04 part 3: --foreground after a flag that takes a value was missed, so
// the program detached into the background. Tested through serve so that it does
// not matter how the flags are passed on internally.
func TestForegroundAfterAValueFlagKeepsItInPlace(t *testing.T) {
	w := windowAPI{Run: func(window.Options) error { return errors.New("no web view") }, Close: func() {}, Front: func() {}}
	state, home, opened, started := macFinderSystem(t, w)
	browserOpen = func(u string) error { *opened = append(*opened, u); go selfTerm(); return nil }
	args := []string{"--no-discovery", "--state-dir", state, "--home", home, "--browser", "--foreground"}
	if err := serve(args, testRep()); err != nil {
		t.Fatal(err)
	}
	if len(*started) != 0 || len(*opened) != 1 {
		t.Fatalf("started %v opened %v: --foreground (after --state-dir and --home) means in place", *started, *opened)
	}
}

// Guard (passes today): the same flags without --foreground still hand over to a copy.
func TestValueFlagsWithoutForegroundStillDetachOnMac(t *testing.T) {
	w := windowAPI{Run: func(window.Options) error { return errors.New("no web view") }, Close: func() {}, Front: func() {}}
	state, home, opened, started := macFinderSystem(t, w)
	args := []string{"--no-discovery", "--state-dir", state, "--home", home, "--browser"}
	if err := serve(args, testRep()); err != nil {
		t.Fatal(err)
	}
	if len(*started) != 1 || len(*opened) != 0 {
		t.Fatalf("started %v opened %v: a Finder start for the browser hands over", *started, *opened)
	}
}

// Audit MED-03 part 5: while the "stop the change?" question is open, another
// close request (a second click on the window's X) must not open a second question
// and must say no (false), either at once or after the first answer. It must never
// be lost or hang. The owner window of the question is Windows only (see the report).
func TestCloseWhileTheQuestionIsOpenDoesNotAskTwice(t *testing.T) {
	texts := func() map[string]string { return map[string]string{} }
	release := make(chan struct{})
	entered := make(chan struct{}, 4)
	var mu sync.Mutex
	asked := 0
	ask := func(title, text, yes, no string) (bool, bool, error) {
		mu.Lock()
		asked++
		mu.Unlock()
		entered <- struct{}{}
		<-release
		return false, true, nil // the person says no
	}
	canClose := makeCanClose(func() bool { return true }, ask, texts, func(string, ...any) {})
	first := make(chan bool, 1)
	go func() { first <- canClose() }()
	select {
	case <-entered:
	case <-time.After(2 * time.Second):
		t.Fatal("the question was never asked")
	}
	second := make(chan bool, 1)
	go func() { second <- canClose() }()
	var secondGot, secondArrived bool
	select {
	case secondGot = <-second:
		secondArrived = true
	case <-entered:
		t.Fatal("a second question was opened while the first is still open")
	case <-time.After(300 * time.Millisecond):
		// not back yet: it may be waiting for the first answer
	}
	if secondArrived && secondGot {
		t.Fatal("a second close request while the question is open closed the window")
	}
	close(release)
	if <-first {
		t.Fatal("the answer was no, but the window closed")
	}
	if !secondArrived {
		select {
		case secondGot = <-second:
		case <-time.After(2 * time.Second):
			t.Fatal("the second close request never returned")
		}
		if secondGot {
			t.Fatal("a second close request answered yes although the person said no")
		}
	}
	mu.Lock()
	n := asked
	mu.Unlock()
	if n != 1 {
		t.Fatalf("the question was asked %d times for two close requests", n)
	}
	// Guard: once the question is over, the next close asks again.
	canClose()
	mu.Lock()
	n = asked
	mu.Unlock()
	if n != 2 {
		t.Fatalf("a later close request asked %d times in all, want 2", n)
	}
}

// What Windows does: the second click on the X arrives inside the open message box,
// on the same goroutine (thread), i.e. from inside the question's own callback.
// It must say no at once and must not wait for itself.
func TestCloseFromInsideTheOpenQuestionReturnsFalseAtOnce(t *testing.T) {
	texts := func() map[string]string { return map[string]string{} }
	var canClose func() bool
	asked := 0
	var nested bool
	ask := func(title, text, yes, no string) (bool, bool, error) {
		asked++
		if asked == 1 {
			nested = canClose() // same goroutine, question still open
		}
		return false, true, nil
	}
	canClose = makeCanClose(func() bool { return true }, ask, texts, func(string, ...any) {})
	done := make(chan bool, 1)
	go func() { done <- canClose() }()
	select {
	case got := <-done:
		if got {
			t.Fatal("the first request closed although the person said no")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("deadlock: a close request from inside the open question waited for itself")
	}
	if nested {
		t.Fatal("the nested close request returned true")
	}
	if asked != 1 {
		t.Fatalf("asked %d times, want 1", asked)
	}
}
