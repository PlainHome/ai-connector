package engine

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/plainhome/ai-connector/internal/api"
	"github.com/plainhome/ai-connector/internal/ha"
	"github.com/plainhome/ai-connector/internal/imager"
)

// The install step: for someone with no Home Assistant yet. The program hands
// over to Raspberry Pi Imager with a list that holds only Home Assistant OS,
// then watches the network for the new Home Assistant. It never writes a
// disk; the Imager does that, in its own window. None of these calls needs a
// sign-in (there is no account yet), and they work only while the current
// step is install.
//
// Nothing here is journalled: the one thing written on this computer is the
// list file in the program's own state folder, which holds nothing secret.

const (
	keyImagerMissing     = "engine.imager_missing"
	keyImagerRunning     = "engine.imager_running"
	keyImagerListFailed  = "engine.imager_list_failed"
	keyImagerListEmpty   = "engine.imager_list_empty"
	keyImagerDeclined    = "engine.imager_declined"
	keyImagerStartFailed = "engine.imager_start_failed"

	// listFileName is the list the Imager is started with, in the state folder.
	listFileName = "haos-imager-list.json"
	// maxWatched bounds how many announced addresses one round asks.
	maxWatched = 8
)

// imagerTools is what the install step needs from the imager package. The
// engine tests replace it, so no test starts a program or opens a connection.
type imagerTools interface {
	Find(env imager.Env) (imager.Found, bool)
	Running(env imager.Env) bool
	Start(env imager.Env, f imager.Found, listPath string) error
	FetchList(ctx context.Context, c *http.Client, url string) ([]byte, error)
}

type realImager struct{}

func (realImager) Find(env imager.Env) (imager.Found, bool) { return imager.Find(env) }
func (realImager) Running(env imager.Env) bool              { return imager.Running(env) }
func (realImager) Start(env imager.Env, f imager.Found, list string) error {
	return imager.Start(env, f, list)
}
func (realImager) FetchList(ctx context.Context, c *http.Client, url string) ([]byte, error) {
	return imager.FetchList(ctx, c, url)
}

// installEnv is the engine's environment as the imager package sees it.
func (e *Engine) installEnv() imager.Env {
	e.mu.Lock()
	defer e.mu.Unlock()
	return imager.Env{GOOS: e.env.GOOS, Home: e.env.Home, Getenv: e.env.Getenv, LookPath: e.env.LookPath}.WithSystemFolders()
}

// inInstallStep refuses every install call outside the install step.
func (e *Engine) inInstallStep() error {
	if api.StepID(e.store.Get().Current) != api.StepInstall {
		return errNotReachable()
	}
	return nil
}

func (e *Engine) imagerInfo() api.ImagerInfo {
	env := e.installEnv()
	_, installed := e.imager.Find(env)
	return api.ImagerInfo{
		Installed:   installed,
		Running:     e.imager.Running(env),
		DownloadURL: imager.DownloadURL(env.GOOS),
		PageURL:     imager.PageURL,
	}
}

func (e *Engine) installView() api.InstallView {
	e.mu.Lock()
	found := append([]api.InstallInstance{}, e.installFound...)
	e.mu.Unlock()
	return *(&api.InstallView{Imager: e.imagerInfo(), Found: found}).Normalize()
}

// InstallView reports the Imager as it is now and what the last watch found.
func (e *Engine) InstallView(ctx context.Context) (api.InstallView, error) {
	if err := e.inInstallStep(); err != nil {
		return api.InstallView{}, err
	}
	return e.installView(), nil
}

// InstallOpen builds the list file and starts the Imager with it. It refuses
// when the Imager is not installed, and when one is already open (a running
// Imager would ignore the list).
func (e *Engine) InstallOpen(ctx context.Context) (api.InstallView, error) {
	if err := e.inInstallStep(); err != nil {
		return api.InstallView{}, err
	}
	e.installMu.Lock() // one start at a time
	defer e.installMu.Unlock()
	env := e.installEnv()
	tr := e.opts.Trail
	f, ok := e.imager.Find(env)
	if !ok {
		tr.Logf("install: Raspberry Pi Imager was asked for and is not installed")
		return api.InstallView{}, &Error{Key: keyImagerMissing, Status: http.StatusConflict}
	}
	if e.imager.Running(env) {
		tr.Logf("install: Raspberry Pi Imager is already open, so it was not started")
		return api.InstallView{}, &Error{Key: keyImagerRunning, Status: http.StatusConflict}
	}
	src, err := e.imager.FetchList(ctx, e.client, imager.ListURL)
	if err != nil {
		tr.Logf("install: the list of operating systems could not be fetched: %v", err)
		return api.InstallView{}, &Error{Key: keyImagerListFailed, Status: http.StatusBadGateway}
	}
	tr.Logf("install: the list of operating systems was fetched (%d bytes)", len(src))
	list, err := imager.BuildList(src)
	switch {
	case errors.Is(err, imager.ErrEmptyList):
		tr.Logf("install: the list holds no Home Assistant entry for a Raspberry Pi")
		return api.InstallView{}, &Error{Key: keyImagerListEmpty, Status: http.StatusBadGateway}
	case err != nil:
		tr.Logf("install: the list could not be read: %v", err)
		return api.InstallView{}, &Error{Key: keyImagerListFailed, Status: http.StatusBadGateway}
	}
	path, err := e.writeList(list)
	if err != nil {
		tr.Logf("install: the list could not be written: %v", err)
		return api.InstallView{}, &Error{Key: keyImagerStartFailed, Status: http.StatusInternalServerError}
	}
	switch err := e.imager.Start(env, f, path); {
	case errors.Is(err, imager.ErrDeclined):
		tr.Logf("install: the person said no to the system's question; Raspberry Pi Imager was not started")
		return api.InstallView{}, &Error{Key: keyImagerDeclined, Status: http.StatusConflict}
	case err != nil:
		tr.Logf("install: Raspberry Pi Imager could not be started: %v", err)
		return api.InstallView{}, &Error{Key: keyImagerStartFailed, Status: http.StatusInternalServerError}
	}
	tr.Logf("install: Raspberry Pi Imager was started with the program's list")
	return e.installView(), nil
}

// writeList writes the list into the state folder with a temp file and a
// rename, so the Imager never sees half a file, and returns its absolute path.
// The file is closed before it is returned.
func (e *Engine) writeList(b []byte) (string, error) {
	dir, err := filepath.Abs(e.opts.StateDir)
	if err != nil {
		return "", err
	}
	removeStaleTempLists(dir, time.Now().Add(-time.Hour))
	tmp, err := os.CreateTemp(dir, ".list-*.tmp")
	if err != nil {
		return "", err
	}
	name := tmp.Name()
	fail := func(err error) (string, error) {
		_ = tmp.Close()
		_ = os.Remove(name)
		return "", err
	}
	if _, err := tmp.Write(b); err != nil {
		return fail(err)
	}
	if err := tmp.Sync(); err != nil {
		return fail(err)
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(name)
		return "", err
	}
	// the Imager may run as another user (an administrator's), and the file
	// holds nothing secret
	_ = os.Chmod(name, 0o644)
	final := filepath.Join(dir, listFileName)
	if err := os.Rename(name, final); err != nil {
		_ = os.Remove(name)
		return "", err
	}
	return final, nil
}

// removeStaleTempLists deletes leftovers of an interrupted writeList: regular
// files named exactly like its temp files and last written before cutoff.
func removeStaleTempLists(dir string, cutoff time.Time) {
	ents, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	for _, d := range ents {
		n := d.Name()
		if !strings.HasPrefix(n, ".list-") || !strings.HasSuffix(n, ".tmp") || !d.Type().IsRegular() {
			continue
		}
		if info, err := d.Info(); err == nil && info.ModTime().Before(cutoff) {
			_ = os.Remove(filepath.Join(dir, n))
		}
	}
}

// watchGate is the engine's one gate for InstallWatch, so two rounds never
// run at once. A channel, not a mutex: a waiting call can give up when its
// context ends.
func (e *Engine) watchGate() chan struct{} {
	e.installGateOnce.Do(func() { e.installGate = make(chan struct{}, 1) })
	return e.installGate
}

// InstallWatch does one round of the network search and says how far each
// Home Assistant it finds has come:
//
//	preparing   the announcement carries the landingpage mark, or the version
//	            is the sentinel 0000.0.0, or the address answers on the web but
//	            not with the onboarding list
//	onboarding  the onboarding list answers and the user step is not done
//	ready       the user step is done
//
// The wizard polls; the engine keeps no timer. An address that answers
// nothing at all is not listed. Only addresses the search returned are asked.
func (e *Engine) InstallWatch(ctx context.Context) (api.InstallView, error) {
	if err := e.inInstallStep(); err != nil {
		return api.InstallView{}, err
	}
	if e.opts.Discover == nil {
		return e.installView(), nil // the search is off: nothing to watch with
	}
	// one round at a time: a second call (another tab, a slow round) waits for
	// the first and then runs, so an older round cannot overwrite a newer one
	gate := e.watchGate()
	select {
	case gate <- struct{}{}:
		defer func() { <-gate }()
	case <-ctx.Done():
		return api.InstallView{}, ctx.Err() // the last result stays
	}
	if err := ctx.Err(); err != nil {
		return api.InstallView{}, err
	}
	res, err := e.Discover(ctx)
	if err != nil {
		return api.InstallView{}, err // the last result stays
	}
	var cands []api.Instance
	seen := map[string]bool{}
	for _, in := range res.Instances {
		k := hostPort(in.BaseURL)
		if k == "" || seen[k] {
			continue
		}
		seen[k] = true
		if len(cands) < maxWatched {
			cands = append(cands, in)
		}
	}
	out := make([]*api.InstallInstance, len(cands))
	var wg sync.WaitGroup
	for i, in := range cands {
		wg.Add(1)
		go func() {
			defer wg.Done()
			out[i] = e.classify(ctx, in)
		}()
	}
	wg.Wait()
	if err := ctx.Err(); err != nil {
		return api.InstallView{}, err // cancelled midway: answers are incomplete, keep the last result
	}
	found := []api.InstallInstance{}
	for _, f := range out {
		if f != nil {
			found = append(found, *f)
		}
	}
	sort.SliceStable(found, func(i, j int) bool { return found[i].Name < found[j].Name })
	e.mu.Lock()
	e.installFound = found
	e.mu.Unlock()
	e.logSearchRound("install", len(res.Instances), found)
	return e.installView(), nil
}

// sentinelVersion is what a Home Assistant OS that is still preparing
// announces instead of a version.
const sentinelVersion = "0000.0.0"

// classify returns nil for an address that answers nothing.
func (e *Engine) classify(ctx context.Context, in api.Instance) *api.InstallInstance {
	out := &api.InstallInstance{Name: in.Name, URL: in.BaseURL, Version: in.Version, State: api.InstallPreparing}
	if in.Version == sentinelVersion {
		out.Version = ""
	}
	if in.Landing || in.Version == sentinelVersion {
		return out
	}
	st, err := e.onboarding(ctx, in.BaseURL)
	if err != nil {
		return nil
	}
	switch st {
	case ha.OnboardingOpen:
		out.State = api.InstallOnboarding
	case ha.OnboardingDone:
		out.State = api.InstallReady
	default:
		// No onboarding list: a landing page, or a Home Assistant set up long
		// ago (after a restart it no longer serves that list). The Find step's
		// own probe tells the two apart, so an existing instance is "ready".
		if res, perr := e.probe(ctx, in.BaseURL); perr == nil && res.Onboarded {
			out.State = api.InstallReady
		}
	}
	return out
}

// logSearchRound writes what one round of the search found and in which state
// each Home Assistant was: the name, the state and the version, never more.
func (e *Engine) logSearchRound(where string, announced int, found []api.InstallInstance) {
	if len(found) == 0 {
		e.opts.Trail.Logf("%s: search round: %d announced, none answered", where, announced)
		return
	}
	parts := make([]string, 0, len(found))
	for _, f := range found {
		parts = append(parts, fmt.Sprintf("%q is %s (version %q)", f.Name, f.State, f.Version))
	}
	e.opts.Trail.Logf("%s: search round: %d announced, %d answered: %s", where, announced, len(found), strings.Join(parts, "; "))
}
