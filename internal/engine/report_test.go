package engine

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/plainhome/ai-connector/internal/api"
	"github.com/plainhome/ai-connector/internal/assistants"
	"github.com/plainhome/ai-connector/internal/ha"
	"github.com/plainhome/ai-connector/internal/imager"
	"github.com/plainhome/ai-connector/internal/trail"
)

// fake secrets, shaped like the real ones
const (
	fakeAccessKey = "ey" + "JhbGciOiJIUzI1NiJ9." + "ey" + "Jpc3MiOiJmYWtlMTIzNDU2Nzg5MCIsImlhdCI6MTc2NDAwMDAwMH0.Zm9vYmFyYmF6cXV4MTIzNDU2Nzg5MEFCQ0RFRkdISUo"
	fakeStartCode = "Qm9vZ3lXb29neTEyMzQ1Njc4OUFCQ0RFRkdISUpLTA"
	fakeEncKey    = "3H7Q-ABCD-9XYZ-12KM-PQRS-TUVW-4N8B-ZZ77"
)

var fakeSecrets = []string{fakeAccessKey, fakeStartCode, fakeEncKey}

type sink struct {
	mu    sync.Mutex
	lines []string
}

func (s *sink) add(f string, a ...any) {
	s.mu.Lock()
	s.lines = append(s.lines, fmt.Sprintf(f, a...))
	s.mu.Unlock()
}
func (s *sink) text() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return strings.Join(s.lines, "\n")
}

func noSecrets(t *testing.T, what, text string) {
	t.Helper()
	for _, s := range fakeSecrets {
		if strings.Contains(text, s) {
			t.Errorf("%s holds %q", what, s)
		}
	}
	if strings.Contains(text, "start="+fakeStartCode) {
		t.Errorf("%s holds a start address", what)
	}
}

func writeLog(t *testing.T, dir string) string {
	t.Helper()
	p := filepath.Join(dir, "plainhome-ai-connector.log")
	lines := []string{
		"2026-11-21T08:00:00Z pid=1 v  start (browser: true, search: true)",
		"2026-11-21T08:00:01Z pid=1 v  FIRST-RUN-LINE",
		"2026-11-22T08:00:00Z pid=2 v  start (browser: true, search: true)",
		"2026-11-22T08:00:01Z pid=2 v  SECOND-RUN-LINE http://127.0.0.1:41873/start?code=" + fakeStartCode,
		"2026-11-23T08:00:00Z pid=3 v  start (browser: true, search: true)",
		"2026-11-23T08:00:01Z pid=3 v  THIRD-RUN-LINE key " + fakeAccessKey + " and " + fakeEncKey,
	}
	if err := os.WriteFile(p, []byte(strings.Join(lines, "\n")+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestReportHoldsTheTrailAndNoSecret(t *testing.T) {
	r := newRig(t)
	lines := &sink{}
	r.e.opts.Trail = trail.New(lines.add, true)
	r.e.opts.LogPath = writeLog(t, r.state)
	r.e.opts.Version = "0.4.0-dev+abc1234"
	r.e.opts.SystemVersion = func() string { return "Test OS 1.2" }
	dl := filepath.Join(r.home, "Downloads")
	if err := os.MkdirAll(dl, 0o755); err != nil {
		t.Fatal(err)
	}
	r.toConnect()
	if _, err := r.apply(api.ConnectRequest{Assistants: []api.AssistantID{api.AssistantCodex}, Expose: []string{"light.kitchen"}}); err != nil {
		t.Fatal(err)
	}

	res, err := r.e.ReportSave(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if res.Folder != dl || filepath.Dir(res.Path) != dl || !strings.HasPrefix(filepath.Base(res.Path), "plainhome-ai-connector-report-") || !strings.HasSuffix(res.Path, ".txt") {
		t.Fatalf("saved at %+v", res)
	}
	b, err := os.ReadFile(res.Path)
	if err != nil {
		t.Fatal(err)
	}
	text := string(b)
	for _, want := range []string{
		"Program version: 0.4.0-dev+abc1234", "System: linux Test OS 1.2", "Current step: connect", "Step backup: done",
		"Assistants connected: codex", "Access level in use: control", "kind=config_file", "kind=safety_backup", "kind=token",
		"THIRD-RUN-LINE", "SECOND-RUN-LINE", // this run and the one before it
	} {
		if !strings.Contains(text, want) {
			t.Errorf("the report lacks %q", want)
		}
	}
	if strings.Contains(text, "FIRST-RUN-LINE") {
		t.Error("the report holds a third run")
	}
	noSecrets(t, "the report", text)
	if !strings.Contains(text, trail.Removed) {
		t.Error("the secrets in the log were not removed")
	}
	// the trail of the same run: rows, never a secret
	tl := lines.text()
	noSecrets(t, "the trail", tl)
	for _, want := range []string{"plan row 1:", "apply row 1:", "ok in", "kind=expose text="} {
		if !strings.Contains(tl, want) {
			t.Errorf("the detailed trail lacks %q", want)
		}
	}
	if !strings.Contains(tl, "names=") || !strings.Contains(tl, "ok in") {
		t.Errorf("an entity name is allowed in the trail:\n%s", tl)
	}
	// a second report is a second file; an existing file is never replaced
	again, err := r.e.ReportSave(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if again.Path == res.Path {
		t.Error("the second report replaced the first")
	}
}

func TestReportNeverReplacesAFile(t *testing.T) {
	r := newRig(t)
	stem := reportNamePrefix + "2026-11-22-083000"
	taken := filepath.Join(r.home, stem+".txt")
	if err := os.WriteFile(taken, []byte("mine"), 0o600); err != nil {
		t.Fatal(err)
	}
	res, err := r.e.ReportSave(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if res.Path == taken {
		t.Fatal("the existing file was used")
	}
	if b, _ := os.ReadFile(taken); string(b) != "mine" {
		t.Fatal("the existing file was changed")
	}
	if filepath.Base(res.Path) != stem+"-2.txt" {
		t.Fatalf("named %s", res.Path)
	}
	// without a log file the report says so and is still made
	b, _ := os.ReadFile(res.Path)
	if !strings.Contains(string(b), "(there is no log file)") {
		t.Error("no note about the missing log")
	}
}

func TestReportFailsInPlainKeysAndShowNeedsASavedReport(t *testing.T) {
	r := newRig(t)
	if _, err := r.e.ReportShow(); err == nil || err.(*Error).Key != keyReportNone {
		t.Fatalf("show before save: %v", err)
	}
	var opened []string
	r.e.openFolder = func(env assistants.Env, dir string) error { opened = append(opened, dir); return nil }
	res, err := r.e.ReportSave(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if ok, err := r.e.ReportShow(); err != nil || !ok.OK || len(opened) != 1 || opened[0] != filepath.Dir(res.Path) {
		t.Fatalf("show: %v %v", err, opened)
	}
	r.e.openFolder = func(env assistants.Env, dir string) error { return fmt.Errorf("no file manager") }
	if _, err := r.e.ReportShow(); err == nil || err.(*Error).Key != keyReportFolderFailed || err.(*Error).Params["path"] != res.Path {
		t.Fatalf("show failing: %v", err)
	}
	// a folder that cannot be written to
	r.e.env.Home = filepath.Join(r.home, "does", "not", "exist")
	if _, err := r.e.ReportSave(context.Background()); err == nil || err.(*Error).Key != keyReportFailed {
		t.Fatalf("save into a missing folder: %v", err)
	}
}

// The install step writes its own lines even in a normal build: the list, the Imager, each search round.
func TestInstallStepWritesItsLines(t *testing.T) {
	r := newInstallRig(t, "linux")
	lines := &sink{}
	r.e.opts.Trail = trail.New(lines.add, false) // a normal build: no detailed trail
	r.found = []api.Instance{{Name: "Home Assistant (Pi)", BaseURL: "http://192.168.1.50:8123", Version: "2026.11.2"}}
	r.state["http://192.168.1.50:8123"] = ha.OnboardingOpen
	if _, err := r.e.InstallOpen(context.Background()); err != nil {
		t.Fatal(err)
	}
	if _, err := r.e.InstallWatch(context.Background()); err != nil {
		t.Fatal(err)
	}
	r.im.startErr = imager.ErrDeclined
	_, _ = r.e.InstallOpen(context.Background())
	tl := lines.text()
	for _, want := range []string{
		"the list of operating systems was fetched", "Raspberry Pi Imager was started",
		`search round: 1 announced, 1 answered: "Home Assistant (Pi)" is onboarding (version "2026.11.2")`,
		"the person said no to the system's question",
	} {
		if !strings.Contains(tl, want) {
			t.Errorf("the install trail lacks %q:\n%s", want, tl)
		}
	}
	if strings.Contains(tl, "plan row") || strings.Contains(tl, "error: key=") {
		t.Error("the detailed lines were written in a normal build")
	}
	noSecrets(t, "the install trail", tl)
}

// The trail says which language is chosen: once at start, and again each time it changes.
func TestTrailNamesTheLanguage(t *testing.T) {
	lines := &sink{}
	e, err := New(Options{StateDir: t.TempDir(), Trail: trail.New(lines.add, false)})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.SetLang("da"); err != nil {
		t.Fatal(err)
	}
	if _, err := e.SetLang("da"); err != nil {
		t.Fatal(err)
	}
	if _, err := e.SetLang("de"); err != nil {
		t.Fatal(err)
	}
	tl := lines.text()
	if want := "language: en\nlanguage: da\nlanguage: de"; tl != want {
		t.Fatalf("the trail is %q, want %q", tl, want)
	}
}
