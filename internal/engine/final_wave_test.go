package engine

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/plainhome/ai-connector/internal/trail"
)

// Final wave, I-4: the report for a helper and the log say which installation
// way and which page the person is on. Ids from the catalogue only.

func installReportText(t *testing.T, r *installRig) string {
	t.Helper()
	r.e.opts.Version = "0.7.0"
	r.e.opts.SystemVersion = func() string { return "Test OS 1.2" }
	if err := os.MkdirAll(filepath.Join(r.e.env.Home, "Downloads"), 0o755); err != nil {
		t.Fatal(err)
	}
	res, err := r.e.ReportSave(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(res.Path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestReportNamesTheInstallWayAndPage(t *testing.T) {
	r := newInstallRig(t, "windows")
	// page 8 of the mini PC way is "secureboot"
	if _, err := r.e.InstallPlace(context.Background(), "minipc", 8); err != nil {
		t.Fatal(err)
	}
	text := installReportText(t, r)
	for _, want := range []string{"Installation way: minipc", "Installation page: secureboot"} {
		if !strings.Contains(text, want) {
			t.Errorf("the report lacks %q:\n%s", want, text)
		}
	}
	noSecrets(t, "the report", text)
}

func TestReportSaysNoInstallWayChosen(t *testing.T) {
	r := newInstallRig(t, "windows")
	text := installReportText(t, r)
	if !strings.Contains(text, "Installation way: none chosen") {
		t.Errorf("the report must say \"Installation way: none chosen\" when there is none:\n%s", text)
	}
	if strings.Contains(text, "Installation page:") {
		t.Errorf("no way chosen, so no page line:\n%s", text)
	}
}

func TestInstallPlaceChangeIsLoggedWithIdsOnly(t *testing.T) {
	r := newInstallRig(t, "windows")
	lines := &sink{}
	r.e.opts.Trail = trail.New(lines.add, false) // a normal build
	if _, err := r.e.InstallPlace(context.Background(), "minipc", 8); err != nil {
		t.Fatal(err)
	}
	tl := lines.text()
	if !strings.Contains(tl, "minipc") || !strings.Contains(tl, "secureboot") {
		t.Errorf("the trail lacks a line naming way minipc and page secureboot:\n%s", tl)
	}
	// the same place again is no change: no second line
	n := strings.Count(tl, "secureboot")
	if _, err := r.e.InstallPlace(context.Background(), "minipc", 8); err != nil {
		t.Fatal(err)
	}
	if got := strings.Count(lines.text(), "secureboot"); got != n {
		t.Errorf("an unchanged place was logged again (%d lines, was %d)", got, n)
	}
	if _, err := r.e.InstallPlace(context.Background(), "minipc", 9); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(lines.text(), "boot") || strings.Count(lines.text(), "install") < 2 {
		t.Errorf("a changed place must add a line:\n%s", lines.text())
	}
	noSecrets(t, "the trail", lines.text())
}
