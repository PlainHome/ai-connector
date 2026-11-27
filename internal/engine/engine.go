// Package engine is what actually does things in plainhome-ai-connector: it holds the
// signed-in session, decides what will change (plan), does it (apply), records
// it (journal) and can take it back (undo). The local HTTP server exposes its
// methods one-to-one; every method returns an internal/api type.
//
// Rules this package keeps:
//   - No secret (session token, long-lived token, backup password) is stored
//     in the engine beyond the call that needs it, journalled, persisted or
//     returned. Errors carry text keys and a secret-free detail.
//   - Every change is announced by ConnectPlan before ConnectApply does it, and
//     journalled with what undo needs.
//   - All Home Assistant traffic (probe, sign-in, REST, websocket, MCP verify)
//     goes through one *http.Client whose dialer records every address.
//
// Concurrency: short methods take e.mu. Long operations (BackupStart's
// goroutine, ConnectApply, Undo, BackupsApply) take the busy flag instead and
// never hold e.mu while talking to Home Assistant; a second long operation is
// refused with engine.busy (409).
package engine

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"os"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode"

	"github.com/plainhome/ai-connector/internal/api"
	"github.com/plainhome/ai-connector/internal/assistants"
	"github.com/plainhome/ai-connector/internal/ha"
	"github.com/plainhome/ai-connector/internal/links"
	"github.com/plainhome/ai-connector/internal/state"
	"github.com/plainhome/ai-connector/internal/trail"
)

// Options configure New.
type Options struct {
	StateDir string // where state.json lives
	HomeDir  string // the user's home directory (assistant config files)
	// Discover lists Home Assistant instances on the network. nil: discovery off.
	Discover func(ctx context.Context) ([]api.Instance, error)
	// NameResolve resolves a host name with the system resolver. With Discover
	// set, Discover also tries the standard names homeassistant.local and
	// homeassistant on port 8123 (see find_names.go). nil: not tried.
	NameResolve func(ctx context.Context, host string) ([]net.IP, error)
	// Notify receives server-sent events: "state" api.State, "backup"
	// api.BackupStatus, "connect" api.ConnectEvent. May be nil. It is called
	// without any engine lock held and must not block for long.
	Notify   func(event string, payload any)
	Now      func() time.Time
	Hostname string // the computer's name, used in token names

	// The Full helper level.
	// SSHAddr gives the address of the SSH app for host (the stored Home
	// Assistant's host) and the app's port. nil: net.JoinHostPort(host, port).
	// The test hook PLAINHOME_AI_CONNECTOR_TEST_SSH_ADDR is wired through it.
	SSHAddr func(host string, port int) string
	// SSHDial dials the SSH app. nil: the network (recorded in the dial log).
	SSHDial func(ctx context.Context, network, addr string) (net.Conn, error)
	// Rules returns the house rules (AGENTS.md) in lang with {folder} and
	// {ha_url} filled (catalog.Rules). nil or "": no house rules are written.
	Rules func(lang string, params map[string]string) string
	// LegacyRules returns the earlier shipped house rules texts filled with the same
	// values: an AGENTS.md equal to one of them is the program's own, unchanged. nil: none known.
	LegacyRules func(params map[string]string) []string
	// GlobalNote returns the short note for an assistant's own global
	// instructions file, with {folder} filled (catalog.GlobalNote); nil or "":
	// no note is written. GlobalNoteTemplates returns the note's texts with
	// {folder} left in, to recognise the program's own block.
	GlobalNote          func(lang string, params map[string]string) string
	GlobalNoteTemplates func() []string

	// Trail is where the engine writes its log lines (every line is cleaned by
	// the trail first). nil: nothing is logged.
	Trail *trail.Trail
	// LogPath is the program's log file and Version the program's version: both
	// only for the report a person can save for a helper. SystemVersion names the
	// operating system and its version for the same report (nil: the real one).
	LogPath       string
	Version       string
	SystemVersion func() string
}

// Engine is safe for concurrent use.
type Engine struct {
	forceNoShell bool // tests only: plan as on Windows without Git for Windows, on any system
	opts         Options
	store        *state.Store
	env          assistants.Env
	files        configFiles
	client       *http.Client
	dials        *dialLog
	flow         *ha.Flow
	host         string

	// newHA wraps a fresh session; replaced in tests.
	newHA func(*ha.Session) homeAssistant
	// complete finishes a sign-in; replaced in tests.
	complete func(ctx context.Context, state, code string) (homeAssistant, error)
	// failAppend makes journal appends of a kind fail (tests only).
	failAppend func(kind string) bool
	// probe checks an address; replaced in tests.
	probe func(ctx context.Context, baseURL string) (ha.ProbeResult, error)
	// imager and onboarding serve the install step; replaced in tests.
	imager imagerTools
	// apps starts an assistant's desktop app (the assistants page); replaced in tests.
	apps appStarter
	// openFolder shows a folder in the system's file manager; replaced in tests.
	openFolder func(env assistants.Env, dir string) error
	// installConnected: a Find connect succeeded while the install page was
	// the current step. In memory only (guarded by mu); it decides whether
	// leaving install marks it done or skipped.
	installConnected bool
	onboarding       func(ctx context.Context, baseURL string) (ha.OnboardingState, error)
	// kit does the computer-side work of the Full level; waits bound its
	// waits. Both are replaced in tests.
	kit   fullKit
	waits fullWaits

	life   context.Context
	cancel context.CancelFunc
	wg     sync.WaitGroup // apply, undo, backups apply: Quit waits for these
	// watchWG: the safety backup watcher; Quit cancels it without waiting long
	watchWG sync.WaitGroup

	mu     sync.Mutex
	origin string
	sess   homeAssistant
	facts  *api.Facts
	busy   bool
	backup api.BackupStatus
	// backupBase is the instance the current e.backup belongs to
	backupBase string
	// copy is the copy of the safety backup on this computer (backupcopy.go);
	// freeSpace reports the free bytes of a folder's disk (replaced in tests)
	copy      copyRun
	freeSpace func(dir string) (uint64, error)
	// test seams of the copy: a writer wrapper, and a hook before the last step
	copyWriter      func(w io.Writer) io.Writer
	copyBeforeFinal func(final string)
	// kitTries are the times of the recent emergency kit proofs (guarded by mu)
	kitTries []time.Time
	// installFound is the last result of InstallWatch; installMu serialises
	// InstallOpen (one start at a time).
	// reportPath is the last report saved in this run (guarded by mu)
	reportPath      string
	installFound    []api.InstallInstance
	installMu       sync.Mutex
	installGate     chan struct{} // see watchGate
	installGateOnce sync.Once
	quitting        bool
	goos            atomic.Value // string, set with env

	// The guard for Home Assistants the program found (dial.go): the host names
	// of found instances in use or being connected (a set that only grows in a
	// run), and foundKeys, the host:port keys of the instances the search and the
	// standard names listed in this run. All guarded by mu.
	foundHosts map[string]bool
	foundKeys  map[string]bool
	// lookup resolves a name with the system's resolver and keeps the zone of a
	// link-local IPv6 address; rawDial opens the connection. Both are replaced in tests.
	lookup  func(ctx context.Context, host string) ([]net.IPAddr, error)
	rawDial func(ctx context.Context, network, addr string) (net.Conn, error)
}

// New opens the state in opts.StateDir and applies the resume rule: after a
// restart nobody is signed in, and a wizard that had got past sign-in goes
// back to the sign-in step (earlier steps stay done).
func New(opts Options) (*Engine, error) {
	if opts.StateDir == "" {
		return nil, errors.New("engine: StateDir is required")
	}
	if opts.Now == nil {
		opts.Now = time.Now
	}
	st, err := state.Open(opts.StateDir)
	if err != nil {
		return nil, err
	}
	home := opts.HomeDir
	if home == "" {
		home, _ = os.UserHomeDir()
	}
	e := &Engine{
		opts:  opts,
		store: st,
		env:   assistants.Env{GOOS: runtime.GOOS, Home: home, Getenv: os.Getenv},
		host:  sanitizeHostname(opts.Hostname),
	}
	e.goos.Store(e.env.GOOS)
	if l := st.Get().Lang; knownLang(l) {
		opts.Trail.Logf("language: %s", l)
	} else {
		opts.Trail.Logf("language: not a known code")
	}
	e.freeSpace = diskFree
	e.files = realFiles{}
	e.kit = realKit()
	e.waits = defaultWaits()
	e.lookup = func(ctx context.Context, host string) ([]net.IPAddr, error) {
		return net.DefaultResolver.LookupIPAddr(ctx, host)
	}
	e.rawDial = (&net.Dialer{Timeout: 10 * time.Second, KeepAlive: 30 * time.Second}).DialContext
	e.foundKeys = map[string]bool{}
	e.foundHosts = map[string]bool{}
	if st.Get().BaseHow == howFound {
		e.markFound(st.Get().BaseURL)
	}
	e.client, e.dials = newRecordingClient(e)
	e.flow = ha.NewFlow(ha.WithHTTPClient(e.client), ha.WithClock(opts.Now))
	e.newHA = func(s *ha.Session) homeAssistant { return &realHA{s: s, client: e.client} }
	e.complete = func(ctx context.Context, st, code string) (homeAssistant, error) {
		s, err := e.flow.Complete(ctx, st, code)
		if err != nil {
			return nil, err
		}
		return e.newHA(s), nil
	}
	e.probe = func(ctx context.Context, baseURL string) (ha.ProbeResult, error) {
		return ha.ProbeWith(ctx, e.client, baseURL)
	}
	e.imager = realImager{}
	e.apps = realApps{}
	e.openFolder = assistants.OpenFolder
	e.onboarding = func(ctx context.Context, baseURL string) (ha.OnboardingState, error) {
		return ha.OnboardingStateWith(ctx, e.client, baseURL)
	}
	e.life, e.cancel = context.WithCancel(context.Background())
	e.backup = api.BackupStatus{State: api.BackupIdle}

	// Resume rule.
	if err := st.Update(func(d *state.Data) {
		// A state file from before "done" was kept: when every step before the last
		// page is finished (sign-in and check do not count, a restart resets them),
		// the wizard was finished, wherever the file was last written.
		if stepStatus(*d, api.StepDone) != api.StatusDone && beforeDoneFinished(*d) {
			setStep(d, api.StepDone, api.StatusDone)
		}
		// A state file from a build before the install step has no entry for
		// it. Past Welcome, that means the step was never taken: skipped.
		if _, ok := d.Steps[string(api.StepInstall)]; !ok && finished(stepStatus(*d, api.StepWelcome)) {
			setStep(d, api.StepInstall, api.StatusSkipped)
		}
		if stepIndex(api.StepID(d.Current)) < 0 {
			d.Current = string(api.StepWelcome)
		}
		if stepIndex(api.StepID(d.Current)) > stepIndex(api.StepSignin) {
			d.Current = string(api.StepSignin)
		}
		// nobody is signed in after a restart, and Check must pass again
		if d.Steps[string(api.StepSignin)] == string(api.StatusDone) {
			setStep(d, api.StepSignin, api.StatusTodo)
		}
		if _, ok := d.Steps[string(api.StepCheck)]; ok {
			setStep(d, api.StepCheck, api.StatusTodo)
		}
	}); err != nil {
		return nil, err
	}
	return e, nil
}

// SetEnv replaces the assistant environment (tests; the server need not call it).
func (e *Engine) SetEnv(env assistants.Env) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.env = env
	e.goos.Store(env.GOOS)
}

// osName is the system the engine behaves as; it is read without e.mu so the
// error mapping can run anywhere.
func (e *Engine) osName() string {
	s, _ := e.goos.Load().(string)
	return s
}

// SetOrigin records the wizard's own origin ("http://127.0.0.1:PORT"). The
// server calls it once before anything else.
func (e *Engine) SetOrigin(origin string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.origin = strings.TrimRight(origin, "/")
}

// sanitizeHostname keeps printable characters (no control or format
// characters), trims, and cuts to 40 characters.
func sanitizeHostname(h string) string {
	var b strings.Builder
	n := 0
	for _, r := range strings.TrimSpace(h) {
		if !unicode.IsPrint(r) || r == '"' || r == '\\' {
			continue
		}
		if n == 40 {
			break
		}
		b.WriteRune(r)
		n++
	}
	out := strings.TrimSpace(b.String())
	if state.ContainsSecretShape(out) {
		// a 40-character mixed run would make the token's journal entry
		// unstorable; 39 characters cannot match the shape
		out = strings.TrimSpace(string([]rune(out)[:39]))
	}
	if out == "" {
		out = "this computer"
	}
	return out
}

// ---------------------------------------------------------------- events

func (e *Engine) notify(event string, payload any) {
	if e.opts.Notify == nil {
		return
	}
	e.mu.Lock()
	q := e.quitting
	e.mu.Unlock()
	if q {
		return
	}
	e.opts.Notify(event, payload)
}

func (e *Engine) notifyState() { e.notify("state", e.State()) }

// ---------------------------------------------------------------- busy

func (e *Engine) beginLong() error {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.quitting {
		return errQuitting()
	}
	if e.busy {
		return errBusy()
	}
	e.busy = true
	e.wg.Add(1)
	return nil
}

// beginWatch is beginLong for the safety backup: it holds the busy flag but
// is not waited for by Quit (M6). The backup runs inside Home Assistant; the
// engine only watches it, so Quit stops watching at once instead of waiting.
func (e *Engine) beginWatch() error {
	return e.beginWatchWith(nil)
}

// beginWatchWith takes the busy flag and, under the same lock, records st as
// the backup status: no reader sees "busy" with a status of an earlier run.
func (e *Engine) beginWatchWith(st *api.BackupStatus) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.quitting {
		return errQuitting()
	}
	if e.busy {
		return errBusy()
	}
	e.busy = true
	e.watchWG.Add(1)
	if st != nil {
		e.backupBase = e.store.Get().BaseURL
		e.backup = *st
	}
	return nil
}

func (e *Engine) endWatch() {
	e.mu.Lock()
	e.busy = false
	e.mu.Unlock()
	e.watchWG.Done()
}

// endLong releases the busy flag. Callers notify AFTER it, so a wizard that
// reacts to the event at once is not refused with engine.busy.
func (e *Engine) endLong() {
	e.mu.Lock()
	e.busy = false
	e.mu.Unlock()
	e.wg.Done()
}

func (e *Engine) isBusy() bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.busy
}

// longCtx is the context of a long operation: not cancelled with the
// caller's request (a half-done change must be finished and journalled), but
// bounded by the engine's lifetime and by d.
func (e *Engine) longCtx(ctx context.Context, d time.Duration) (context.Context, context.CancelFunc) {
	c, cancel := context.WithTimeout(context.WithoutCancel(ctx), d)
	stop := context.AfterFunc(e.life, cancel)
	return c, func() { stop(); cancel() }
}

// setStepIf sets a step status only if the stored base URL is still base: a
// long operation that started on one Home Assistant never marks steps for
// another.
func (e *Engine) setStepIf(base string, s api.StepID, st api.StepStatus) error {
	return e.store.Update(func(d *state.Data) {
		if d.BaseURL == base {
			setStep(d, s, st)
		}
	})
}

// session returns the signed-in session or engine.not_signed_in.
func (e *Engine) session() (homeAssistant, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.sess == nil {
		return nil, errNotSignedIn()
	}
	return e.sess, nil
}

// fail maps err to an *Error. When the session has expired it signs the
// wizard out: signed_in false, current back to sign-in.
func (e *Engine) fail(err error) *Error {
	ee := mapErrOS(e.osName(), err)
	e.opts.Trail.Detailf("error: key=%s status=%d detail=%q", ee.Key, ee.Status, ee.Detail)
	if ee.Key == keySessionExpired {
		e.dropSession()
	}
	return ee
}

func (e *Engine) dropSession() {
	e.mu.Lock()
	s := e.sess
	e.sess = nil
	e.facts = nil
	e.mu.Unlock()
	if s != nil {
		s.Close()
	}
	_ = e.store.Update(func(d *state.Data) {
		if stepIndex(api.StepID(d.Current)) > stepIndex(api.StepSignin) {
			d.Current = string(api.StepSignin)
		}
		if d.Steps[string(api.StepSignin)] == string(api.StatusDone) {
			d.Steps[string(api.StepSignin)] = string(api.StatusTodo)
		}
		if _, ok := d.Steps[string(api.StepCheck)]; ok {
			setStep(d, api.StepCheck, api.StatusTodo)
		}
	})
	e.notifyState()
}

// ---------------------------------------------------------------- state

func stepIndex(s api.StepID) int {
	for i, x := range api.StepOrder {
		if x == s {
			return i
		}
	}
	return -1
}

func stepStatus(d state.Data, s api.StepID) api.StepStatus {
	if v, ok := d.Steps[string(s)]; ok && v != "" {
		return api.StepStatus(v)
	}
	return api.StatusTodo
}

func finished(st api.StepStatus) bool { return st == api.StatusDone || st == api.StatusSkipped }

// reachable: every step before s is done or skipped, and for steps after the
// safety backup, a safety backup of THIS instance is journalled.
func reachable(d state.Data, s api.StepID) bool {
	i := stepIndex(s)
	if i < 0 {
		return false
	}
	for _, p := range api.StepOrder[:i] {
		if !finished(stepStatus(d, p)) {
			return false
		}
	}
	if i > stepIndex(api.StepBackup) && !safetyBackupFor(d, d.BaseURL) {
		return false
	}
	return true
}

// safetyBackupFor: a safety backup of base is journalled in this state file.
func safetyBackupFor(d state.Data, base string) bool {
	for _, j := range d.Journal {
		if j.Kind == kindSafetyBackup && base != "" && j.Undo["base_url"] == base {
			return true
		}
	}
	return false
}

func setStep(d *state.Data, s api.StepID, st api.StepStatus) { d.Steps[string(s)] = string(st) }

// State returns the wizard state.
func (e *Engine) State() api.State {
	d := e.store.Get()
	e.mu.Lock()
	signed := e.sess != nil
	connectedHere := e.installConnected
	var facts *api.Facts
	if e.facts != nil {
		f := *e.facts
		facts = &f
	}
	e.mu.Unlock()
	out := api.State{
		Lang:             d.Lang,
		Theme:            d.Theme,
		Current:          api.StepID(d.Current),
		Steps:            map[api.StepID]api.StepStatus{},
		BaseURL:          d.BaseURL,
		SignedIn:         signed,
		Facts:            facts,
		Links:            map[string]string{},
		DiscoveryEnabled: e.opts.Discover != nil,
		CanVisit:         canVisit(d, signed, connectedHere),
	}
	for _, s := range api.StepOrder {
		st := stepStatus(d, s)
		if s == out.Current && st == api.StatusTodo {
			st = api.StatusActive
		}
		out.Steps[s] = st
	}
	if d.BaseURL != "" {
		v := ""
		if facts != nil {
			v = facts.Version
		}
		out.Links = links.Resolve(d.BaseURL, v)
	}
	return *out.Normalize()
}

// SetLang stores the language.
func (e *Engine) SetLang(lang string) (api.State, error) {
	lang = strings.TrimSpace(lang)
	if !knownLang(lang) {
		return api.State{}, errBadInput("lang")
	}
	prev := e.store.Get().Lang
	if err := e.store.Update(func(d *state.Data) { d.Lang = lang }); err != nil {
		return api.State{}, e.fail(err)
	}
	if prev != lang {
		e.opts.Trail.Logf("language: %s", lang)
	}
	e.notifyState()
	return e.State(), nil
}

// SetTheme stores the colour theme: system, light or dark.
func (e *Engine) SetTheme(theme string) (api.State, error) {
	if theme != "system" && theme != "light" && theme != "dark" {
		return api.State{}, errBadInput("theme")
	}
	if err := e.store.Update(func(d *state.Data) { d.Theme = theme }); err != nil {
		return api.State{}, e.fail(err)
	}
	e.notifyState()
	return e.State(), nil
}

// uiSteps are completed by moving forward from them: they hold choices the
// wizard keeps itself (welcome text, assistant choice, access level).
var uiSteps = map[api.StepID]bool{api.StepWelcome: true, api.StepInstall: true, api.StepAssistants: true, api.StepAccess: true}

// skipInstall: going to Find without the optional install step marks that
// step skipped (the default path, Welcome then Find). It only applies once
// Welcome is finished, and never undoes a done or skipped install.
func skipInstall(d *state.Data, target api.StepID) {
	if target == api.StepFind && finished(stepStatus(*d, api.StepWelcome)) && !finished(stepStatus(*d, api.StepInstall)) {
		setStep(d, api.StepInstall, api.StatusSkipped)
	}
}

// Goto moves to step. Moving forward from a UI-only step marks it done
// (moving from access to connect is the Control acknowledgement). Any other
// target must have every earlier step done or skipped; steps after sign-in
// (except done) also need a signed-in session.
func (e *Engine) Goto(step api.StepID) (api.State, error) {
	if stepIndex(step) < 0 {
		return api.State{}, errBadInput("step")
	}
	e.mu.Lock()
	signed := e.sess != nil
	connectedHere := e.installConnected
	e.mu.Unlock()
	var refuse *Error
	leftInstall := false
	err := e.store.Update(func(d *state.Data) {
		refuse, leftInstall = gotoApply(d, step, signed, connectedHere)
	})
	if err == nil && leftInstall {
		e.mu.Lock()
		e.installConnected = false
		e.mu.Unlock()
	}
	if err != nil {
		return api.State{}, e.fail(err)
	}
	if refuse != nil {
		// a UI step may have been marked done above; that is kept (it is true)
		return api.State{}, refuse
	}
	e.notifyState()
	return e.State(), nil
}

// gotoApply is the rule of Goto, on d: it leaves the step being left marked
// (done or skipped, as that is true), and either moves Current to step or
// returns why not. State() runs it on a copy to say which steps can be visited
// now, so the wizard never offers a click that Goto would refuse.
func gotoApply(d *state.Data, step api.StepID, signed, connectedHere bool) (refuse *Error, leftInstall bool) {
	cur := api.StepID(d.Current)
	if uiSteps[cur] && stepIndex(step) > stepIndex(cur) && reachable(*d, cur) {
		if cur == api.StepInstall && !connectedHere {
			// "I already have Home Assistant": nothing was set up here.
			// A step that was done earlier stays done.
			if api.StepStatus(d.Steps[string(cur)]) != api.StatusDone {
				setStep(d, cur, api.StatusSkipped)
			}
		} else {
			setStep(d, cur, api.StatusDone)
		}
	}
	skipInstall(d, step)
	if !reachable(*d, step) {
		return errNotReachableAt(blockingStep(*d, step)), false
	}
	if step == api.StepDone {
		// reaching the last page is what a restart remembers (see wizardFinished)
		setStep(d, api.StepDone, api.StatusDone)
	}
	if !signed && stepIndex(step) > stepIndex(api.StepSignin) && step != api.StepDone {
		return errNotSignedInToGo(), false
	}
	d.Current = string(step)
	return nil, cur == api.StepInstall && step != cur
}

// blockingStep is the step to finish before s can be opened: the first earlier
// step that is not finished, or the safety backup when only that is missing.
func blockingStep(d state.Data, s api.StepID) api.StepID {
	i := stepIndex(s)
	if i < 0 {
		return ""
	}
	for _, p := range api.StepOrder[:i] {
		// The install step is optional: it is never the thing to finish.
		if p != api.StepInstall && !finished(stepStatus(d, p)) {
			return p
		}
	}
	if i > stepIndex(api.StepBackup) && !safetyBackupFor(d, d.BaseURL) {
		return api.StepBackup
	}
	return ""
}

// canVisit lists the steps Goto would open right now (never the current one).
func canVisit(d state.Data, signed, connectedHere bool) []api.StepID {
	out := []api.StepID{}
	for _, s := range api.StepOrder {
		if string(s) == d.Current {
			continue
		}
		c := d
		c.Steps = make(map[string]string, len(d.Steps))
		for k, v := range d.Steps {
			c.Steps[k] = v
		}
		if refuse, _ := gotoApply(&c, s, signed, connectedHere); refuse == nil {
			out = append(out, s)
		}
	}
	return out
}

// Journal lists every journalled change, oldest first.
func (e *Engine) Journal() api.JournalResponse {
	d := e.store.Get()
	out := api.JournalResponse{Entries: []api.JournalEntry{}}
	for _, j := range d.Journal {
		p := map[string]string{}
		for k, v := range j.Params {
			p[k] = v
		}
		// entries of earlier builds carry the old names ("Claude Code", "Codex"):
		// the person's names are used for every entry that knows its assistant
		if id := p["assistant_id"]; id != "" && p["assistant"] != "" {
			p["assistant"] = displayName(id)
		}
		out.Entries = append(out.Entries, api.JournalEntry{
			ID: j.ID, Time: j.Time, Kind: j.Kind, Target: j.Target, Text: j.Text, Params: p, Undone: j.Undone,
		})
	}
	return *out.Normalize()
}

// Quit revokes the sign-in (best effort, 5 s), closes connections and stops
// notifications. Safe to call twice.
func (e *Engine) Quit(ctx context.Context) error {
	e.mu.Lock()
	if e.quitting {
		e.mu.Unlock()
		return nil
	}
	e.quitting = true
	e.mu.Unlock()
	// let a running apply/undo/backups change finish and journal (bounded),
	// then stop whatever still runs (a long backup is only watched, it goes
	// on in Home Assistant)
	done := make(chan struct{})
	go func() { e.wg.Wait(); close(done) }()
	select {
	case <-done:
	case <-time.After(quitWait):
	}
	e.cancel()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
	}
	wdone := make(chan struct{})
	go func() { e.watchWG.Wait(); close(wdone) }()
	select {
	case <-wdone:
	case <-time.After(5 * time.Second):
	}
	e.mu.Lock()
	s := e.sess
	e.sess = nil
	e.mu.Unlock()
	if s != nil {
		rctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		_ = s.Revoke(rctx)
		cancel()
		s.Close()
	}
	e.client.CloseIdleConnections()
	return nil
}

// quitWait bounds how long Quit waits for a running long operation.
var quitWait = 30 * time.Second

func (e *Engine) now() time.Time { return e.opts.Now() }

func (e *Engine) nowRFC() string { return e.now().UTC().Format(time.RFC3339) }
