package engine

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/plainhome/ai-connector/internal/api"
)

// Beta.2 task 7. A real Mac run (2026-12-04): the wizard showed the mini PC
// watch page as step 12 while the report said "13 of 13" (the report counted
// the Windows-only page), and the report said "Step backups: skipped" after the
// person had pressed Skip on the backups page (the page sends automatic:false
// when nothing is set up and the button reads "Skip"). Both lines must be true
// and say who did what.

func reportOn(t *testing.T, r *rig, goos string) string {
	t.Helper()
	env := testEnv(r.home)
	env.GOOS = goos
	r.e.SetEnv(env)
	r.e.opts.Version = "0.7.0"
	r.e.opts.SystemVersion = func() string { return "Test OS 1.2" }
	if err := os.MkdirAll(filepath.Join(r.home, "Downloads"), 0o755); err != nil {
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

func watchPageIndex(t *testing.T) int {
	t.Helper()
	c, err := installCatalog()
	if err != nil {
		t.Fatal(err)
	}
	for _, w := range c.InstallWays() {
		if w.ID == "minipc" {
			return len(w.Pages) - 1 // "watch" is the last page
		}
	}
	t.Fatal("no minipc way")
	return 0
}

func TestReport_WatchPageNumberIsTheWizardsNumber(t *testing.T) {
	for _, tc := range []struct {
		goos string
		want string
	}{
		{"darwin", "Installation page: watch (12 of 12)"},
		{"linux", "Installation page: watch (12 of 12)"},
		{"windows", "Installation page: watch (13 of 13)"},
	} {
		t.Run(tc.goos, func(t *testing.T) {
			r := newRig(t)
			env := testEnv(r.home)
			env.GOOS = tc.goos
			r.e.SetEnv(env)
			if _, err := r.e.Goto(api.StepInstall); err != nil {
				t.Fatal(err)
			}
			if _, err := r.e.InstallPlace(context.Background(), "minipc", watchPageIndex(t)); err != nil {
				t.Fatal(err)
			}
			text := reportOn(t, r, tc.goos)
			if !strings.Contains(text, tc.want) {
				t.Errorf("want %q in:\n%s", tc.want, text)
			}
		})
	}
}

func TestReport_AWindowsOnlyPageIsNotCountedOnAMac(t *testing.T) {
	r := newRig(t)
	if _, err := r.e.Goto(api.StepInstall); err != nil {
		t.Fatal(err)
	}
	env := testEnv(r.home)
	env.GOOS = "darwin"
	r.e.SetEnv(env)
	// page 3 ("setup") is the 3rd page the Mac shows (need, download, setup)
	if _, err := r.e.InstallPlace(context.Background(), "minipc", 3); err != nil {
		t.Fatal(err)
	}
	text := reportOn(t, r, "darwin")
	if !strings.Contains(text, "Installation page: setup (3 of 12)") {
		t.Errorf("a Mac counts without the Windows-only page:\n%s", text)
	}
}

func backupsReport(t *testing.T, automatic bool) (string, *rig) {
	t.Helper()
	r := newRig(t)
	r.toConnect()
	ctx := context.Background()
	must(r.apply(fullRequest()))
	must(r.e.Goto(api.StepBackups))
	if automatic {
		must(r.applyKit(ctx, true, nil))
	} else {
		// the page's Skip: nothing set up, so Next sends automatic:false
		must(r.e.BackupsApply(ctx, false, nil))
	}
	return reportOn(t, r, "darwin"), r
}

func TestReport_BackupsTurnedOnIsDone(t *testing.T) {
	text, _ := backupsReport(t, true)
	if !strings.Contains(text, "Step backups: done") {
		t.Errorf("automatic backups were applied and the kit proven, the step is done:\n%s", text)
	}
}

func TestReport_BackupsSkippedByThePersonSaysSo(t *testing.T) {
	text, r := backupsReport(t, false)
	if got := r.e.State().Steps[api.StepBackups]; got != api.StatusSkipped {
		t.Fatalf("the step is %s, want skipped", got)
	}
	if !strings.Contains(text, "Step backups: skipped by the person") {
		t.Errorf("the report must say who skipped:\n%s", text)
	}
	if strings.Contains(text, "Step backups: skipped\n") {
		t.Errorf("bare 'skipped' for backups must be gone:\n%s", text)
	}
}

// The Mac run of 2026-12-04: automatic:false with a 200 and nothing of ours set
// up is the person's own choice (the page offers "Skip"), so it is a real skip
// by the person and not a bug.
func TestReport_TheMacRunWasAPersonsSkip(t *testing.T) {
	text, _ := backupsReport(t, false)
	if !strings.Contains(text, "skipped by the person") || strings.Contains(text, "Step backups: done") {
		t.Errorf("an automatic:false run with nothing set up is the person's skip:\n%s", text)
	}
}
