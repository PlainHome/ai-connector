package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/plainhome/ai-connector/internal/window"
)

// Ruling (2026-12-02): "dev" = detailed trail + test switches; "beta" = detailed trail only;
// anything else (final, rc) = neither. detailedTrail decides the trail, devBuild keeps
// deciding the test switches.
func TestVersionClassesForTrailAndSwitches(t *testing.T) {
	cases := []struct {
		v               string
		trail, switches bool
	}{
		{"dev", true, true},
		{"0.7.0-dev.1", true, true},
		{"0.7.0-beta.1", true, false},
		{"0.7.0-beta.12", true, false},
		{"0.6.3", false, false},
		{"0.7.0", false, false},
		{"1.0.0-rc.1", false, false},
	}
	for _, c := range cases {
		if got := detailedTrail(c.v); got != c.trail {
			t.Errorf("detailedTrail(%q) = %v, want %v", c.v, got, c.trail)
		}
		if got := devBuild(c.v); got != c.switches {
			t.Errorf("devBuild(%q) = %v, want %v", c.v, got, c.switches)
		}
	}
}

func TestBetaWebViewHookIgnored(t *testing.T) {
	look := func(string) (string, bool) { return "--x", true }
	if webViewArgsHook(look, "0.7.0-beta.1") != nil {
		t.Error("a beta build honours the web view test switch")
	}
}

func betaRun(t *testing.T, v string) string {
	t.Helper()
	t.Setenv("PLAINHOME_AI_CONNECTOR_TEST_SSH_ADDR", "127.0.0.1:2222")
	old := version
	defer func() { version = old }()
	version = v
	w := windowAPI{Run: func(o window.Options) error { o.OnReady(); return nil }, Close: func() {}, Front: func() {}}
	state, home, _ := fakeSystem(t, w)
	if err := serve([]string{"--no-discovery", "--state-dir", state, "--home", home}, testRep()); err != nil {
		t.Fatal(err)
	}
	return readLog(t, state)
}

func TestBetaWritesDetailedTrailButIgnoresSwitches(t *testing.T) {
	lg := betaRun(t, "0.7.0-beta.1")
	if !strings.Contains(lg, "detailed trail: true") {
		t.Errorf("a beta build did not turn the detailed trail on:\n%s", lg)
	}
	if strings.Contains(lg, "SSH address taken from") {
		t.Errorf("a beta build used the SSH test switch:\n%s", lg)
	}
}

func TestFinalAndRCStayWithoutTrailAndSwitches(t *testing.T) {
	for _, v := range []string{"0.7.0", "1.0.0-rc.1"} {
		lg := betaRun(t, v)
		if !strings.Contains(lg, "detailed trail: false") || strings.Contains(lg, "SSH address taken from") {
			t.Errorf("%q: trail or switch active:\n%s", v, lg)
		}
	}
}

// The privacy text says when the detailed log is written; it must name beta builds too.
func TestPromiseLogTextNamesBetaBuilds(t *testing.T) {
	b, err := os.ReadFile(filepath.Join("..", "..", "catalog", "locales", "en", "promise.json"))
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]string
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatal(err)
	}
	s := m["ui.promise.file.log.what"]
	if !strings.Contains(s, `"dev"`) || !strings.Contains(s, `"beta"`) {
		t.Errorf("log text must say the detailed log is written when the version contains \"dev\" or \"beta\": %s", s)
	}
}
