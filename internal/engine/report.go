package engine

import (
	"bufio"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"context"

	"github.com/plainhome/ai-connector/internal/api"
	"github.com/plainhome/ai-connector/internal/trail"
)

// "Save a report for a helper": the person presses a button and ONE plain text
// file is written to the Downloads folder (the same folder rule as the copy of
// the safety backup). It holds the log of this and the previous run, the
// program's version, the system and its version, the wizard's state without
// anything secret, and the kinds and outcomes of the journal. Nothing is sent
// anywhere; the person can read the file before handing it on. The text of the
// file is English on purpose: it is read by a helper, like the log.
const (
	reportNamePrefix = "plainhome-ai-connector-report-"
	reportMaxLog     = 600 << 10
)

// ReportSave writes the report and returns where it is. A file that exists is
// never replaced: the name gets a number.
func (e *Engine) ReportSave(ctx context.Context) (api.ReportResult, error) {
	dir := e.saveDir()
	text := e.buildReport()
	stem := reportNamePrefix + e.now().Format("2006-01-02-150405")
	path, err := writeNewFile(dir, stem, ".txt", []byte(text))
	if err != nil {
		e.opts.Trail.Logf("the report could not be saved: %v", err)
		return api.ReportResult{}, &Error{Key: keyReportFailed, Status: http.StatusInternalServerError, Params: map[string]string{"folder": dir}}
	}
	e.opts.Trail.Logf("a report for a helper was saved by the person")
	e.mu.Lock()
	e.reportPath = path
	e.mu.Unlock()
	return api.ReportResult{Path: path, Folder: dir}, nil
}

// ReportShow shows the folder of the report saved in this run.
func (e *Engine) ReportShow() (api.OKResponse, error) {
	e.mu.Lock()
	p, env := e.reportPath, e.env
	e.mu.Unlock()
	if p == "" {
		return api.OKResponse{}, &Error{Key: keyReportNone, Status: http.StatusConflict}
	}
	if err := e.openFolder(env, filepath.Dir(p)); err != nil {
		return api.OKResponse{}, &Error{Key: keyReportFolderFailed, Status: http.StatusConflict, Params: map[string]string{"path": p}}
	}
	return api.OKResponse{OK: true}, nil
}

// writeNewFile creates dir/<stem><ext>, or <stem>-2<ext> and so on when the
// name is taken, with mode 0600, and never opens an existing file.
func writeNewFile(dir, stem, ext string, b []byte) (string, error) {
	for n := 1; n < 1000; n++ {
		name := stem + ext
		if n > 1 {
			name = fmt.Sprintf("%s-%d%s", stem, n, ext)
		}
		p := filepath.Join(dir, name)
		f, err := os.OpenFile(p, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
		if err != nil {
			if os.IsExist(err) {
				continue
			}
			return "", err
		}
		_, werr := f.Write(b)
		if cerr := f.Close(); werr == nil {
			werr = cerr
		}
		if werr != nil {
			_ = os.Remove(p) // only the file this call made
			return "", werr
		}
		return p, nil
	}
	return "", fmt.Errorf("no free file name")
}

// buildReport is the text of the report. Every line of it passes trail.Scrub.
func (e *Engine) buildReport() string {
	d := e.store.Get()
	st := e.State()
	e.mu.Lock()
	env := e.env
	facts := e.facts
	e.mu.Unlock()
	var b strings.Builder
	line := func(format string, a ...any) { fmt.Fprintf(&b, "%s\n", trail.Scrub(fmt.Sprintf(format, a...))) }
	line("PlainHome AI Connector: report for a helper")
	line("This is a plain text file. It was saved because the person pressed a button; the program sent it nowhere.")
	line("It holds no access key, encryption key or sign-in code. It can hold the address of the Home Assistant, names of devices and folder names.")
	line("")
	line("== The program and the computer")
	line("Made: %s", e.now().Format(time.RFC3339))
	line("Program version: %s", orDefault(e.opts.Version, "unknown"))
	line("System: %s %s", env.GOOS, e.systemVersion())
	if knownLang(st.Lang) {
		line("Language: %s", st.Lang)
	} else {
		line("Language: not a known code")
	}
	line("Colour theme: %s", st.Theme)
	line("")
	line("== The wizard")
	line("Current step: %s", st.Current)
	// The installation way and page: ids from the catalogue, nothing else.
	installWay, installPage, installPages, installNumber := "", "", 0, 0
	if c, err := installCatalog(); err == nil {
		if id, _ := installPageID(c, d.InstallWay, d.InstallPage); id != "" {
			installWay, installPage = d.InstallWay, id
			installNumber, installPages = installPageNumber(c, env.GOOS, d.InstallWay, d.InstallPage)
		}
	}
	if installWay == "" {
		line("Installation way: none chosen")
	} else {
		line("Installation way: %s", installWay)
		line("Installation page: %s (%d of %d)", installPage, installNumber, installPages)
	}
	line("Signed in to Home Assistant: %v", st.SignedIn)
	if st.BaseURL != "" {
		line("Home Assistant address: %s (%s)", st.BaseURL, orDefault(d.BaseHow, "typed"))
	} else {
		line("Home Assistant address: none chosen yet")
	}
	if facts != nil {
		line("Home Assistant version: %s", facts.Version)
		line("Home Assistant installation type: %s", facts.InstallationType)
		line("Home Assistant has a Supervisor: %v", facts.HasSupervisor)
	} else {
		line("Home Assistant version and installation type: not known (not signed in)")
	}
	ids := make([]string, 0, len(st.Steps))
	for id := range st.Steps {
		ids = append(ids, string(id))
	}
	sort.Slice(ids, func(i, j int) bool { return stepIndex(api.StepID(ids[i])) < stepIndex(api.StepID(ids[j])) })
	for _, id := range ids {
		if api.StepID(id) == api.StepBackups && st.Steps[api.StepID(id)] == api.StatusSkipped {
			line("Step %s: skipped by the person", id) // the page's "Skip" button; no other path skips it
			continue
		}
		line("Step %s: %s", id, st.Steps[api.StepID(id)])
	}
	level, assistants := "not chosen", []string{}
	for _, j := range d.Journal {
		if j.Undone {
			continue
		}
		if j.Kind == kindConfigFile && j.Params["assistant_id"] != "" {
			assistants = append(assistants, j.Params["assistant_id"])
		}
	}
	if len(assistants) > 0 {
		level = "control"
		if fullLive(d, d.BaseURL) {
			level = "full"
		}
	}
	line("Access level in use: %s", level)
	line("Assistants connected: %s", orDefault(strings.Join(assistants, ", "), "none"))
	line("")
	line("== The journal (what the program changed; kinds and outcomes only)")
	if len(d.Journal) == 0 {
		line("(nothing)")
	}
	for _, j := range d.Journal {
		state := "in place"
		if j.Undone {
			state = "undone"
		}
		line("%s  kind=%s  text=%s  %s", j.Time, j.Kind, j.Text, state)
	}
	line("")
	line("== The log of this run and the run before it")
	lines, ok := e.logOfLastTwoRuns()
	if !ok {
		line("(there is no log file)")
	}
	for _, l := range lines {
		line("%s", l)
	}
	return b.String()
}

// logOfLastTwoRuns reads the log file and returns the lines from the start of
// the run before the last one (a run starts with the line "start (").
func (e *Engine) logOfLastTwoRuns() ([]string, bool) {
	if e.opts.LogPath == "" {
		return nil, false
	}
	f, err := os.Open(e.opts.LogPath)
	if err != nil {
		return nil, false
	}
	defer f.Close()
	var all []string
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 64<<10), 1<<20)
	for sc.Scan() {
		all = append(all, sc.Text())
	}
	var starts []int
	for i, l := range all {
		if strings.Contains(l, "  start (") {
			starts = append(starts, i)
		}
	}
	from := 0
	if len(starts) >= 2 {
		from = starts[len(starts)-2]
	} else if len(starts) == 1 {
		from = starts[0]
	}
	out := all[from:]
	size := 0
	for i := len(out) - 1; i >= 0; i-- {
		size += len(out[i]) + 1
		if size > reportMaxLog {
			out = out[i+1:]
			break
		}
	}
	return out, true
}

func (e *Engine) systemVersion() string {
	if e.opts.SystemVersion != nil {
		return e.opts.SystemVersion()
	}
	return osVersion()
}
