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

	"github.com/plainhome/ai-connector/catalog"
	"github.com/plainhome/ai-connector/internal/api"
	"github.com/plainhome/ai-connector/internal/ha"
	"github.com/plainhome/ai-connector/internal/imager"
	"github.com/plainhome/ai-connector/internal/state"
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
	keyInstallPlace      = "engine.install_place_invalid"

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

func (e *Engine) installView() (api.InstallView, error) {
	e.mu.Lock()
	found := append([]api.InstallInstance{}, e.installFound...)
	e.mu.Unlock()
	d := e.store.Get()
	c, err := installCatalog()
	if err != nil {
		e.opts.Trail.Logf("install: the catalogue could not be loaded: %v", err)
		return api.InstallView{}, &Error{Key: keyInternal, Status: http.StatusInternalServerError}
	}
	// A saved place the catalogue no longer has (a way renamed or shortened, a
	// damaged file) is reported as no place; the file is left as it is.
	way, page := d.InstallWay, d.InstallPage
	if !installPlaceExists(c, way, page) {
		way, page = "", 0
	}
	v := &api.InstallView{Imager: e.imagerInfo(), Found: found, Way: way, Page: page, Links: installLinks(c, e.installEnv().GOOS, d.Lang), System: e.installEnv().GOOS}
	return *v.Normalize(), nil
}

// installCatalog loads the catalogue once: it is embedded in the program and
// never changes while it runs, and the watch page asks for the view every few
// seconds.
var installCatalog = sync.OnceValues(catalog.Load)

// installPageID is the catalogue id of a saved place's page and the number of
// pages of its way, or "" when the catalogue has no such place.
func installPageID(c *catalog.Catalog, way string, page int) (string, int) {
	for _, w := range c.InstallWays() {
		if w.ID == way && page >= 0 && page < len(w.Pages) {
			return w.Pages[page].ID, len(w.Pages)
		}
	}
	return "", 0
}

// installPageNumber is the number the wizard shows for a page: its place among
// the pages this system shows (a page with Systems is shown only on those), and
// how many pages that is. The same rule as shownOn in the wizard.
func installPageNumber(c *catalog.Catalog, goos, way string, page int) (n, total int) {
	for _, w := range c.InstallWays() {
		if w.ID != way {
			continue
		}
		for i, p := range w.Pages {
			if len(p.Systems) > 0 && !containsString(p.Systems, goos) {
				continue
			}
			total++
			if i <= page {
				n = total
			}
		}
	}
	return n, total
}

func containsString(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

// installPlaceExists says whether the catalogue has this way and page.
func installPlaceExists(c *catalog.Catalog, way string, page int) bool {
	for _, w := range c.InstallWays() {
		if w.ID == way && page >= 0 && page < len(w.Pages) {
			return true
		}
	}
	return false
}

// installLinks picks the pinned addresses for this system and language: the
// forwarding download for Windows and macOS, the releases page elsewhere, and
// the Secure Boot guide in the language when it has one, else in English.
func installLinks(c *catalog.Catalog, goos, lang string) api.InstallLinksView {
	l := c.InstallLinks()
	dl := l.InstallerDownload[goos]
	if dl == "" {
		dl = l.InstallerReleases
	}
	sb := l.SecureBootGuide[lang]
	if sb == "" {
		sb = l.SecureBootGuide["en"]
	}
	return api.InstallLinksView{InstallerVersion: l.InstallerVersion, InstallerDownload: dl, InstallerReleases: l.InstallerReleases, SecureBootGuide: sb, HAInstallGuide: l.HAInstallGuide}
}

// InstallPlace keeps where the person is in the install pages, so a restart
// returns to it. ("", 0) clears it. A place the catalogue does not have
// changes nothing. It stores the way and the page number, nothing else.
func (e *Engine) InstallPlace(ctx context.Context, way string, page int) (api.InstallView, error) {
	if err := e.inInstallStep(); err != nil {
		return api.InstallView{}, err
	}
	valid := way == "" && page == 0
	pageID := ""
	if !valid {
		c, err := installCatalog()
		if err != nil {
			e.opts.Trail.Logf("install: the catalogue could not be loaded: %v", err)
			return api.InstallView{}, &Error{Key: keyInternal, Status: http.StatusInternalServerError}
		}
		pageID, _ = installPageID(c, way, page)
		valid = pageID != ""
	}
	if !valid {
		return api.InstallView{}, &Error{Key: keyInstallPlace, Status: http.StatusBadRequest}
	}
	// A way starts when the person comes to a way's first page from another place:
	// the search of that moment is what "was already there" means. A reload (the
	// same place again) does not take it again, and neither does coming back to a
	// way after leaving it: the first clean list stands, or a Home Assistant
	// installed in between would become "already there". Only a list that was not
	// clean is taken again. Both lists end when a Home Assistant is chosen (Find).
	var snap []string
	snapOK, snapTaken := false, false
	if cur := e.store.Get(); way != "" && page == 0 && cur.InstallWay != way && !cur.InstallSeenOK {
		snap, snapOK = e.installSnapshot(ctx)
		snapTaken = true
	}
	changed := false
	if err := e.store.Update(func(d *state.Data) {
		if snapTaken && !d.InstallSeenOK {
			d.InstallSeen, d.InstallSeenOK = snap, snapOK // what was seen being set up stays
		}
		changed = d.InstallWay != way || d.InstallPage != page
		d.InstallWay, d.InstallPage = way, page
	}); err != nil {
		return api.InstallView{}, err
	}
	// One line per change of place, so a helper can see where the person got
	// stuck: the catalogue's ids only.
	if changed {
		if way == "" {
			e.opts.Trail.Logf("install: place none")
		} else {
			e.opts.Trail.Logf("install: place %s/%s", way, pageID)
		}
	}
	return e.installView()
}

// instanceKeys are the identities of a found Home Assistant: its own id when the
// announcement carried one, and its address and port. Either one matching means
// the same instance (a name hit has no id; an instance may answer on another port).
func instanceKeys(in api.Instance) []string {
	var ks []string
	if in.ID != "" {
		ks = append(ks, in.ID)
	}
	if k := hostPort(in.BaseURL); k != "" {
		ks = append(ks, k)
	}
	return ks
}

// installSnapshotBound limits the one search made when a way starts.
const installSnapshotBound = 15 * time.Second

// installSnapshot searches once and returns the keys of what it saw. ok is true
// only for a clean search (no part failed) that found at least one instance:
// an empty or partial list proves nothing about what was already there.
func (e *Engine) installSnapshot(ctx context.Context) ([]string, bool) {
	if e.opts.Discover == nil {
		return nil, false
	}
	sctx, cancel := context.WithTimeout(ctx, installSnapshotBound)
	defer cancel()
	res, partial, err := e.discover(sctx)
	if err != nil || partial || sctx.Err() != nil || len(res.Instances) == 0 {
		e.opts.Trail.Logf("install: the search at the start of the way was not clean or found nothing; nothing will be marked old")
		return nil, false
	}
	set := map[string]bool{}
	for _, in := range res.Instances {
		for _, k := range instanceKeys(in) {
			set[k] = true
		}
	}
	keys := make([]string, 0, len(set))
	for k := range set {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	e.opts.Trail.Logf("install: the search at the start of the way saw %d", len(res.Instances))
	return keys, true
}

// InstallView reports the Imager as it is now and what the last watch found.
func (e *Engine) InstallView(ctx context.Context) (api.InstallView, error) {
	if err := e.inInstallStep(); err != nil {
		return api.InstallView{}, err
	}
	return e.installView()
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
	return e.installView()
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
		return e.installView() // the search is off: nothing to watch with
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
	keys := make([][]string, len(cands))
	var wg sync.WaitGroup
	for i, in := range cands {
		wg.Add(1)
		go func() {
			defer wg.Done()
			out[i] = e.classify(ctx, in)
			keys[i] = instanceKeys(in)
		}()
	}
	wg.Wait()
	if err := ctx.Err(); err != nil {
		return api.InstallView{}, err // cancelled midway: answers are incomplete, keep the last result
	}
	d := e.store.Get()
	hasAny := func(list []string, ks []string) bool {
		for _, k := range ks {
			for _, v := range list {
				if v == k {
					return true
				}
			}
		}
		return false
	}
	found := []api.InstallInstance{}
	var newKeys []string
	for i, f := range out {
		if f == nil {
			continue
		}
		ks := keys[i]
		inSnap := d.InstallSeenOK && hasAny(d.InstallSeen, ks)
		// only a Home Assistant seen being set up is evidence of "new"; one in a clean
		// start snapshot is never new, whatever it shows later (a restart passes through every state)
		if f.State == api.InstallOnboarding && !inSnap && !hasAny(d.InstallNew, ks) {
			newKeys = append(newKeys, ks...)
		}
		switch {
		case hasAny(d.InstallNew, ks) || hasAny(newKeys, ks):
			// seen being set up while it was not in the clean list of that moment: new,
			// also when a list taken later (the first one was not clean) holds it
			f.Mark = markNew
		case inSnap:
			f.Mark = markOld
		case d.InstallSeenOK && !cands[i].FromName:
			f.Mark = markNew
		}
		found = append(found, *f)
	}
	if len(newKeys) > 0 {
		if err := e.store.Update(func(d *state.Data) { d.InstallNew = append(d.InstallNew, newKeys...) }); err != nil {
			e.opts.Trail.Logf("install: the state could not be saved: %v", err)
		}
	}
	// new first, then unmarked, then old; by name inside each
	rank := func(m string) int {
		switch m {
		case markNew:
			return 0
		case markOld:
			return 2
		}
		return 1
	}
	sort.SliceStable(found, func(i, j int) bool {
		if ri, rj := rank(found[i].Mark), rank(found[j].Mark); ri != rj {
			return ri < rj
		}
		return found[i].Name < found[j].Name
	})
	e.mu.Lock()
	e.installFound = found
	e.mu.Unlock()
	e.logSearchRound("install", len(res.Instances), found)
	return e.installView()
}

// The marks of a listed Home Assistant after an install.
const (
	markNew = "new"
	markOld = "old"
)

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
