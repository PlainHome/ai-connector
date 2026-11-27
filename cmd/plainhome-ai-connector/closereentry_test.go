package main

import (
	"testing"
	"time"
)

// A second close request that arrives from inside the open question (the same
// goroutine: on Windows the question's message loop delivers it) must return false
// at once and must not open a second question.
func TestCloseFromInsideTheOpenQuestionReturnsAtOnce(t *testing.T) {
	asked := 0
	var canClose func() bool
	got := make(chan bool, 1)
	ask := func(title, text, yes, no string) (bool, bool, error) {
		asked++
		got <- canClose()
		return false, true, nil
	}
	canClose = makeCanClose(func() bool { return true }, ask, func() map[string]string { return map[string]string{} }, func(string, ...any) {})
	done := make(chan bool, 1)
	go func() { done <- canClose() }()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("the close check froze when a close request came from inside the question")
	}
	if g := <-got; g {
		t.Fatal("the nested close request returned true")
	}
	if asked != 1 {
		t.Fatalf("question asked %d times, want 1", asked)
	}
}
