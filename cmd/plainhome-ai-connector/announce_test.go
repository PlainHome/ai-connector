package main

import (
	"bytes"
	"errors"
	"path/filepath"
	"strings"
	"testing"
)

func TestAnnouncePlan(t *testing.T) {
	for _, c := range []struct {
		term, noBrowser bool
		json, human     bool
	}{
		{false, false, true, false}, // pipe, browser opened: machine line
		{false, true, true, false},
		{true, true, true, false}, // terminal but no browser: the line is the only way in
		{true, false, false, true},
	} {
		j, h := announcePlan(c.term, c.noBrowser)
		if j != c.json || h != c.human {
			t.Errorf("term=%v noBrowser=%v: got json=%v human=%v", c.term, c.noBrowser, j, h)
		}
	}
}

var testTexts = map[string]string{
	"server.console.running":     "The program is running.",
	"server.console.opening":     "The wizard opens in your browser.",
	"server.console.keep_open":   "Keep this window open while you use it.",
	"server.console.close":       "Close this window (or press Ctrl+C) to stop the program.",
	"server.console.manual":      "The browser could not be opened. Open this address by hand: {url}",
	"server.console.manual_note": "It works once, for two minutes.",
}

const (
	tURL  = "http://127.0.0.1:5555/"
	tOpen = "http://127.0.0.1:5555/start?code=SECRETCODE"
)

func run(term, noBrowser bool, openErr error) (out string, opened int) {
	var b bytes.Buffer
	announceStart(&b, term, noBrowser, tURL, tOpen, testTexts, func(string) error { opened++; return openErr }, nil)
	return b.String(), opened
}

func TestPipeGetsOnlyTheJSONLine(t *testing.T) {
	out, opened := run(false, false, nil)
	want := `{"url":"http://127.0.0.1:5555/","open":"http://127.0.0.1:5555/start?code=SECRETCODE"}` + "\n"
	if out != want || opened != 1 {
		t.Fatalf("out %q opened %d", out, opened)
	}
	out, opened = run(false, true, nil)
	if out != want || opened != 0 {
		t.Fatalf("no-browser: out %q opened %d", out, opened)
	}
}

func TestTerminalGetsHumanTextWithoutTheCode(t *testing.T) {
	out, opened := run(true, false, nil)
	if opened != 1 || strings.Contains(out, "SECRETCODE") || strings.Contains(out, "{") || strings.Contains(out, "code=") {
		t.Fatalf("opened %d out %q", opened, out)
	}
	for _, k := range []string{"running", "opening", "keep_open", "close"} {
		if !strings.Contains(out, testTexts["server.console."+k]) {
			t.Errorf("missing %s: %q", k, out)
		}
	}
}

func TestTerminalBrowserFailureShowsTheAddress(t *testing.T) {
	out, _ := run(true, false, errors.New("no opener"))
	if !strings.Contains(out, tOpen) || !strings.Contains(out, testTexts["server.console.manual_note"]) {
		t.Fatalf("%q", out)
	}
	if strings.Contains(out, "{url}") || strings.Contains(out, `"url"`) {
		t.Fatalf("raw placeholder or JSON: %q", out)
	}
}

func TestTerminalNoBrowserPrintsJSON(t *testing.T) {
	out, opened := run(true, true, nil)
	if opened != 0 || !strings.HasPrefix(out, `{"url":`) {
		t.Fatalf("%q %d", out, opened)
	}
}

func TestDefaultStateDir(t *testing.T) {
	cfg := func() (string, error) { return filepath.Join("roaming"), nil }
	get := func(m map[string]string) func(string) string { return func(k string) string { return m[k] } }
	local := filepath.Join("C:", "Users", "x", "AppData", "Local")
	got, err := defaultStateDir("windows", get(map[string]string{"LOCALAPPDATA": local}), cfg)
	if err != nil || got != filepath.Join(local, "plainhome-ai-connector") {
		t.Fatalf("windows: %q %v", got, err)
	}
	got, _ = defaultStateDir("windows", get(nil), cfg)
	if got != filepath.Join("roaming", "plainhome-ai-connector") {
		t.Fatalf("windows fallback: %q", got)
	}
	for _, goos := range []string{"darwin", "linux"} {
		got, _ = defaultStateDir(goos, get(map[string]string{"LOCALAPPDATA": local}), cfg)
		if got != filepath.Join("roaming", "plainhome-ai-connector") {
			t.Fatalf("%s: %q", goos, got)
		}
	}
	if _, err := defaultStateDir("linux", get(nil), func() (string, error) { return "", errors.New("x") }); err == nil {
		t.Fatal("no error without a config dir")
	}
}
