package main

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"
)

func TestUseMessageBoxDarwin(t *testing.T) {
	cases := []struct {
		goos       string
		hasConsole bool
		want       bool
	}{
		{"windows", false, true}, {"windows", true, false},
		{"darwin", false, true}, {"darwin", true, false},
		{"linux", false, false}, {"linux", true, false},
	}
	for _, c := range cases {
		if got := useMessageBox(c.goos, c.hasConsole); got != c.want {
			t.Errorf("useMessageBox(%q,%v)=%v want %v", c.goos, c.hasConsole, got, c.want)
		}
	}
}

// The script is constant; the message and the title travel in the environment.
func TestDialogCommandKeepsTextOutOfTheScript(t *testing.T) {
	nasty := "he said \"hi\"; do shell script \"touch /tmp/x\"\\n \\ ' \n second line \" & quit"
	title := "Title \" with ' quotes"
	argv, env := dialogCommand(title, nasty)
	joined := strings.Join(argv, "\x00")
	for _, bad := range []string{"shell script", "second line", "hi", "Title", "quotes", "touch"} {
		if strings.Contains(joined, bad) {
			t.Fatalf("argv contains message text %q: %q", bad, argv)
		}
	}
	other, _ := dialogCommand("x", "y")
	if strings.Join(other, "\x00") != joined {
		t.Fatal("the command line depends on the text")
	}
	if argv[0] != "/usr/bin/osascript" || argv[1] != "-e" || len(argv) != 3 {
		t.Fatalf("unexpected argv %q", argv)
	}
	if !strings.Contains(argv[2], `system attribute "PLAINHOME_AI_CONNECTOR_MSG"`) || !strings.Contains(argv[2], `system attribute "PLAINHOME_AI_CONNECTOR_TITLE"`) {
		t.Fatalf("script does not read the environment: %q", argv[2])
	}
	got := map[string]string{}
	for _, kv := range env {
		k, v, _ := strings.Cut(kv, "=")
		got[k] = v
	}
	if got["PLAINHOME_AI_CONNECTOR_MSG"] != nasty || got["PLAINHOME_AI_CONNECTOR_TITLE"] != title {
		t.Fatalf("text not passed unchanged: %q", env)
	}
}

func TestDialogCommandCleansTextOnlyWhereTheSystemRequires(t *testing.T) {
	_, env := dialogCommand("t\x00x", "a\x00b")
	for _, kv := range env {
		if strings.ContainsRune(kv, 0) {
			t.Fatalf("NUL in environment entry %q", kv)
		}
	}
	long := strings.Repeat("ä", 50000)
	_, env = dialogCommand("t", long)
	for _, kv := range env {
		if len(kv) > 20000 {
			t.Fatalf("entry of %d bytes", len(kv))
		}
	}
}

func TestStderrUsable(t *testing.T) {
	null, err := os.Open(os.DevNull)
	if err != nil {
		t.Skip("no " + os.DevNull)
	}
	defer null.Close()
	if stderrUsable(null) {
		t.Error("/dev/null counts as a console")
	}
	r, w, _ := os.Pipe()
	defer r.Close()
	defer w.Close()
	if !stderrUsable(w) {
		t.Error("a pipe does not count")
	}
	f, _ := os.CreateTemp(t.TempDir(), "log")
	defer f.Close()
	if !stderrUsable(f) {
		t.Error("a file does not count")
	}
	closed, _ := os.CreateTemp(t.TempDir(), "c")
	closed.Close()
	if stderrUsable(closed) {
		t.Error("a closed handle counts")
	}
	if stderrUsable(nil) {
		t.Error("nil counts")
	}
}

// Fix round 1.

func TestConsoleAvailableNeedsBothHandlesDead(t *testing.T) {
	null, err := os.Open(os.DevNull)
	if err != nil {
		t.Skip("no " + os.DevNull)
	}
	defer null.Close()
	r, w, _ := os.Pipe()
	defer r.Close()
	defer w.Close()
	closed, _ := os.CreateTemp(t.TempDir(), "c")
	closed.Close()
	for _, c := range []struct {
		name     string
		out, err *os.File
		want     bool
	}{
		{"both null (Finder)", null, null, false},
		{"both closed", closed, closed, false},
		{"null and closed", null, closed, false},
		{"stdout pipe, stderr null (2>/dev/null | head)", w, null, true},
		{"stdout null, stderr pipe", null, w, true},
		{"both pipes", w, w, true},
	} {
		if got := consoleAvailable(c.out, c.err); got != c.want {
			t.Errorf("%s: %v want %v", c.name, got, c.want)
		}
	}
}

func TestDialogTextIsCapped(t *testing.T) {
	_, env := dialogCommand(strings.Repeat("T", 500), strings.Repeat("ä", 5000))
	for _, kv := range env {
		k, v, _ := strings.Cut(kv, "=")
		limit := dialogMaxText
		if k == dialogTitleEnv {
			limit = dialogMaxTitle
		}
		if n := len([]rune(v)); n > limit+1 {
			t.Errorf("%s has %d characters", k, n)
		}
	}
	if _, env := dialogCommand("t", "short"); !strings.Contains(strings.Join(env, "|"), "PLAINHOME_AI_CONNECTOR_MSG=short|") {
		t.Errorf("a short text was changed: %q", env)
	}
	if dialogMaxText > 1100 {
		t.Errorf("cap %d", dialogMaxText)
	}
}

func TestShowWithFallback(t *testing.T) {
	var log, errw bytes.Buffer
	logf := func(f string, a ...any) { fmt.Fprintf(&log, f+"\n", a...) }
	secret := "http://127.0.0.1:41234/start#code-SECRET"
	// shown: nothing else happens
	showWithFallback(func(string, string) error { return nil }, logf, &errw, "T", secret)
	if log.Len() != 0 || errw.Len() != 0 {
		t.Fatalf("log %q stderr %q", log.String(), errw.String())
	}
	// failed: the error is logged WITHOUT the text, and the text goes to stderr
	showWithFallback(func(string, string) error { return errors.New("osascript: boom") }, logf, &errw, "T", secret)
	if !strings.Contains(log.String(), "the dialog could not be shown: osascript: boom") {
		t.Errorf("log %q", log.String())
	}
	if strings.Contains(log.String(), "SECRET") {
		t.Errorf("text in the log: %q", log.String())
	}
	if !strings.Contains(errw.String(), secret) {
		t.Errorf("stderr %q", errw.String())
	}
	// no logger is fine
	showWithFallback(func(string, string) error { return errors.New("x") }, nil, &errw, "T", "x")
}
