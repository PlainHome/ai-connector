package engine

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/plainhome/ai-connector/internal/api"
	"github.com/plainhome/ai-connector/internal/assistants"
	"github.com/plainhome/ai-connector/internal/ha"
	"github.com/plainhome/ai-connector/internal/haws"
)

// fakeHA is a small in-memory Home Assistant for the engine's logic. Every
// behaviour it models is also exercised for real in the integration tests.
type fakeHA struct {
	mu sync.Mutex

	base         string
	busyOnce     bool                     // RunBackup first waits for "another backup" (stage waiting_other)
	notConfirmed bool                     // RunBackup: the backup is not found in backup/info afterwards
	verifyErr    error                    // VerifyMCP fails with this (e.g. a network failure)
	noIss        bool                     // CreateToken returns a token without a readable id
	twin         bool                     // CreateToken also makes a second token with the same name
	drop         map[string]int           // per call name: how many calls fail with a dropped connection first
	deadlines    map[string]bool          // per call name: did a call run with a deadline
	lastLeft     map[string]time.Duration // per call name: time left until the deadline, last call

	facts     ha.Facts
	tokens    map[string]tokenInfo // id -> info
	values    map[string]string    // token value -> id (what we handed out)
	mcpIDs    []string
	scope     map[string]mcpScope
	noNarrow  bool
	ents      []entity
	bcfg      backupConfig
	password  string // set through UpdateBackupConfig
	agents    []backupAgent
	backups   []backupResult
	backupErr error
	block     chan struct{} // RunBackup waits on it when non-nil
	// the backup copy: the size Home Assistant reports (0: 3000), a download
	// that sends dlShort bytes too few, or stalls half way until dlBlock closes
	backupSize int64
	dlShort    int64
	dlBlock    chan struct{}
	dlNoLength bool  // the download sends no Content-Length
	dlExtra    int64 // the download sends this many bytes too many
	noSize     bool  // BackupDetails reports no size
	dlCalls    int
	fail       map[string]error
	revoked    bool
	closed     int
	writes     int // count of mutating calls
	secretVal  string
	calls      []string

	app           *fakeApp // the Supervisor's SSH app; nil: no Supervisor (Container)
	failTokenName string   // CreateToken fails for a name containing this
	uniqueNames   bool     // CreateToken refuses a name that a long-lived token already has (as Home Assistant does)
	// lostAfter: the call takes effect, then reports a dropped connection
	// (an ambiguous failure: AddonInstall, AddonConfigure, CreateToken)
	lostAfter map[string]bool
	// otherApps are the user's other installed apps (for AddonPorts);
	// portsErr makes that read fail
	otherApps []addonPorts
	portsErr  error
	// infoHook runs inside every AddonInfo (lock held) with the call number
	infoHook  func(n int, a *fakeApp)
	infoCalls int
}

// fakeApp models the SSH app as measured on Home Assistant OS 18.4
// (measured with a real instance): a fresh install is stopped, boot
// auto, watchdog off, port 22, user hassio, no keys; options must be sent
// complete; keys take effect only at a start or restart (live).
type fakeApp struct {
	inStore    bool
	installed  bool
	state      string
	boot       string
	watchdog   bool
	options    map[string]any
	network    map[string]any
	live       []string // the authorized_keys the running app uses
	neverStart bool     // start/restart leave it in "startup"
	starts     int
	restarts   int
	installs   int
	uninstalls int
	bodies     []map[string]any // every AddonConfigure body
}

func defaultAppOptions() map[string]any {
	return map[string]any{
		"ssh": map[string]any{"username": "hassio", "password": "", "authorized_keys": []any{}, "sftp": false,
			"compatibility_mode": false, "allow_agent_forwarding": false, "allow_remote_port_forwarding": false, "allow_tcp_forwarding": false},
		"zsh": true, "share_sessions": false, "packages": []any{}, "init_commands": []any{},
	}
}

// installedApp is a user's own running app with one key of theirs.
func installedApp(keys ...string) *fakeApp {
	o := defaultAppOptions()
	ks := []any{}
	for _, k := range keys {
		ks = append(ks, k)
	}
	o["ssh"].(map[string]any)["authorized_keys"] = ks
	return &fakeApp{inStore: true, installed: true, state: "started", boot: "auto", options: o,
		network: map[string]any{"22/tcp": float64(22)}, live: keys}
}

func newFakeHA() *fakeHA {
	return &fakeHA{
		base:   testBase,
		facts:  ha.Facts{Version: "2026.11.2", InstallationType: "Home Assistant OS", IsAdmin: true, UserID: "id-anne", UserName: "Anne", LocationName: "Home"},
		tokens: map[string]tokenInfo{}, values: map[string]string{}, scope: map[string]mcpScope{},
		ents: []entity{
			{ID: "light.kitchen", Name: "Kitchen light"},
			{ID: "light.hall", Name: "Hall", Exposed: true},
			{ID: "sensor.temp", Name: "Temperature", InRegistry: true, Platform: "demo"},
			{ID: "binary_sensor.door", Name: "Front door", InRegistry: true, Platform: "demo"},
			{ID: "lock.front", Name: "Front lock"},
			{ID: "switch.heater", Name: "Heater"},
			{ID: "media_player.tv", Name: "TV"},
		},
		bcfg:      backupConfig{Recurrence: "never", AgentIDs: []string{}},
		agents:    []backupAgent{{ID: "backup.local", Name: "local"}, {ID: "onedrive.abc", Name: "Anne's OneDrive"}},
		fail:      map[string]error{},
		secretVal: "SessionSecretValue9xYz" + randHex(16),
	}
}

// newFakeHAOS is the Home Assistant OS profile: the only local backup
// agent is hassio.local (the Supervisor), and installation type HAOS.
func newFakeHAOS() *fakeHA {
	f := newFakeHA()
	f.facts.InstallationType = "Home Assistant OS"
	f.facts.HasSupervisor = true
	f.agents = []backupAgent{{ID: "hassio.local", Name: "local"}, {ID: "onedrive.abc", Name: "Anne's OneDrive"}}
	f.app = &fakeApp{inStore: true}
	return f
}

func randHex(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// op records a call and fails it if injected; like a real client it fails
// on a cancelled context.
func (f *fakeHA) op(ctx context.Context, name string) error {
	f.calls = append(f.calls, name)
	if f.deadlines == nil {
		f.deadlines = map[string]bool{}
	}
	if f.lastLeft == nil {
		f.lastLeft = map[string]time.Duration{}
	}
	if dl, ok := ctx.Deadline(); ok {
		f.deadlines[name] = true
		f.lastLeft[name] = time.Until(dl)
	} else {
		f.lastLeft[name] = -1
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if f.drop[name] > 0 {
		f.drop[name]--
		return &lostError{call: name}
	}
	return f.fail[name]
}

func (f *fakeHA) BaseURL() string { return f.base }

func (f *fakeHA) Facts(ctx context.Context) (ha.Facts, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.facts, f.op(ctx, "Facts")
}

func (f *fakeHA) ListTokens(ctx context.Context) ([]tokenInfo, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.op(ctx, "ListTokens"); err != nil {
		return nil, err
	}
	var out []tokenInfo
	for _, t := range f.tokens {
		out = append(out, t)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out, nil
}

func fakeJWT(iss string) string {
	enc := base64.RawURLEncoding.EncodeToString
	h := enc([]byte(`{"alg":"HS256","typ":"JWT"}`))
	p := enc([]byte(`{"iss":"` + iss + `","iat":1,"exp":2}`))
	return h + "." + p + "." + enc([]byte(randHex(16)+"SigNature"))
}

func (f *fakeHA) CreateToken(ctx context.Context, name string, days int) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.op(ctx, "CreateToken"); err != nil {
		return "", err
	}
	if f.failTokenName != "" && strings.Contains(name, f.failTokenName) {
		return "", &haws.Error{Code: "home_assistant_error", Message: "x"}
	}
	if f.uniqueNames {
		for _, t := range f.tokens {
			if t.Type == typeLongLived && t.ClientName == name {
				return "", &haws.Error{Code: "home_assistant_error", Message: "x"}
			}
		}
	}
	f.writes++
	id := randHex(16)
	tok := fakeJWT(id)
	if f.noIss {
		tok = "opaque" + randHex(20) + "TokenValue"
	}
	f.tokens[id] = tokenInfo{ID: id, ClientName: name, Type: typeLongLived}
	f.values[tok] = id
	if f.lostAfter["CreateToken"] && strings.Contains(name, "terminal") {
		return "", &lostError{call: "CreateToken"}
	}
	if f.twin {
		tid := randHex(16)
		f.tokens[tid] = tokenInfo{ID: tid, ClientName: name, Type: typeLongLived}
	}
	return tok, nil
}

func (f *fakeHA) DeleteToken(ctx context.Context, id string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.op(ctx, "DeleteToken"); err != nil {
		return err
	}
	f.writes++
	if _, ok := f.tokens[id]; !ok {
		return &haws.Error{Code: "invalid_token_id", Message: "x"}
	}
	delete(f.tokens, id)
	return nil
}

func (f *fakeHA) McpEntries(ctx context.Context) ([]string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.mcpIDs...), f.op(ctx, "McpEntries")
}

func (f *fakeHA) CreateMcpEntry(ctx context.Context) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.op(ctx, "CreateMcpEntry"); err != nil {
		return "", err
	}
	f.writes++
	id := "entry" + randHex(4)
	f.mcpIDs = append(f.mcpIDs, id)
	f.scope[id] = mcpScope{AllAPIs: true, RequireAdmin: true, HasReadOnly: true}
	return id, nil
}

func (f *fakeHA) DeleteMcpEntry(ctx context.Context, id string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.op(ctx, "DeleteMcpEntry"); err != nil {
		return err
	}
	f.writes++
	f.mcpIDs = slices.DeleteFunc(f.mcpIDs, func(x string) bool { return x == id })
	delete(f.scope, id)
	return nil
}

func (f *fakeHA) ReadMcpScope(ctx context.Context, id string) (mcpScope, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.op(ctx, "ReadMcpScope"); err != nil {
		return mcpScope{}, err
	}
	s, ok := f.scope[id]
	if !ok {
		return mcpScope{}, &ha.StatusError{Method: "POST", Path: optionsPath, Status: 404}
	}
	return s, nil
}

func (f *fakeHA) SetMcpScope(ctx context.Context, id string, s mcpScope) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.op(ctx, "SetMcpScope"); err != nil {
		return err
	}
	if _, ok := f.scope[id]; !ok {
		return &ha.StatusError{Method: "POST", Path: optionsPath, Status: 404}
	}
	if f.noNarrow && !s.AllAPIs {
		return errCannotNarrow
	}
	f.writes++
	f.scope[id] = s
	return nil
}

func (f *fakeHA) Entities(ctx context.Context) ([]entity, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]entity(nil), f.ents...), f.op(ctx, "Entities")
}

func (f *fakeHA) SetExposed(ctx context.Context, ids []string, expose bool) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.op(ctx, "SetExposed"); err != nil {
		return err
	}
	f.writes++
	for i := range f.ents {
		if slices.Contains(ids, f.ents[i].ID) {
			f.ents[i].Exposed = expose
		}
	}
	return nil
}

func (f *fakeHA) exposed() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []string
	for _, e := range f.ents {
		if e.Exposed {
			out = append(out, e.ID)
		}
	}
	return out
}

func (f *fakeHA) BackupConfig(ctx context.Context) (backupConfig, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	c := f.bcfg
	c.HasPassword = f.password != ""
	return c, f.op(ctx, "BackupConfig")
}

func (f *fakeHA) BackupAgents(ctx context.Context) ([]backupAgent, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]backupAgent(nil), f.agents...), f.op(ctx, "BackupAgents")
}

func (f *fakeHA) UpdateBackupConfig(ctx context.Context, u backupUpdate) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.op(ctx, "UpdateBackupConfig"); err != nil {
		return err
	}
	f.writes++
	// like Home Assistant: only the sent parts change
	f.bcfg.AgentIDs = append([]string{}, u.AgentIDs...)
	f.bcfg.Recurrence = u.Recurrence
	f.bcfg.Days = u.Days
	f.bcfg.Time = ""
	if u.Time != nil {
		f.bcfg.Time = *u.Time
	}
	if u.Password != "" {
		f.password = u.Password
	}
	if u.ClearPassword {
		f.password = ""
	}
	if u.Retention != nil {
		f.bcfg.RetentionCopies, f.bcfg.RetentionDays = u.Retention.Copies, u.Retention.Days
	}
	if u.Configured != nil {
		f.bcfg.AutomaticConfigured = *u.Configured
	}
	return nil
}

func (f *fakeHA) RunBackup(ctx context.Context, name string, automatic bool, local string, stage func(string)) (backupResult, error) {
	f.mu.Lock()
	knownLocal := false
	for _, ag := range f.agents {
		knownLocal = knownLocal || ag.ID == local
	}
	f.mu.Unlock()
	if !automatic && !knownLocal {
		// as Home Assistant: "At least one available backup agent must be selected, got [...]"
		return backupResult{}, &Error{Key: keyBackupRefused, Detail: "code home_assistant_error", Status: 502}
	}
	f.mu.Lock()
	block, berr, busy, missing := f.block, f.backupErr, f.busyOnce, f.notConfirmed
	f.busyOnce = false
	f.mu.Unlock()
	if busy {
		stage("waiting_other")
	}
	stage("home_assistant")
	if block != nil {
		select {
		case <-block:
		case <-ctx.Done():
			return backupResult{}, ctx.Err()
		}
	}
	if berr != nil {
		return backupResult{}, berr
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if automatic && len(f.bcfg.AgentIDs) == 0 {
		// as Home Assistant 2026.11.2: "At least one available backup agent must be selected, got []"
		return backupResult{}, &haCallErr{call: "backup/generate_with_automatic_settings", err: &haws.Error{Code: "home_assistant_error"}}
	}
	f.writes++
	r := backupResult{ID: randHex(4), Name: name, UsedSettings: automatic}
	if automatic {
		r.Name = "Automatic backup 2026.11.2"
	}
	stage("upload_to_agents")
	if missing {
		return backupResult{}, &Error{Key: keyBackupNotFound, Status: 502}
	}
	f.backups = append(f.backups, r)
	return r, nil
}

func (f *fakeHA) sizeLocked() int64 {
	if f.backupSize > 0 {
		return f.backupSize
	}
	return 3000
}

func (f *fakeHA) BackupDetails(ctx context.Context, id string) (backupFiles, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.op(ctx, "BackupDetails"); err != nil {
		return nil, err
	}
	for _, b := range f.backups {
		if b.ID == id {
			agent := "backup.local"
			for _, a := range f.agents {
				if a.ID == "hassio.local" {
					agent = a.ID
				}
			}
			sz := f.sizeLocked()
			if f.noSize {
				sz = 0
			}
			return backupFiles{agent: {Size: sz, Protected: f.password != ""}}, nil
		}
	}
	return nil, &Error{Key: keyBackupNotFound, Status: 502}
}

// ctxReader gives its data and, when stall is set, waits half way for the
// stall channel or the context.
type ctxReader struct {
	ctx   context.Context
	data  []byte
	stall chan struct{}
	pos   int
}

func (r *ctxReader) Read(p []byte) (int, error) {
	if r.stall != nil && r.pos >= len(r.data)/2 {
		select {
		case <-r.stall:
			r.stall = nil
		case <-r.ctx.Done():
			return 0, r.ctx.Err()
		}
	}
	if r.pos >= len(r.data) {
		return 0, io.EOF
	}
	end := len(r.data)
	if r.stall != nil && end > len(r.data)/2 {
		end = len(r.data) / 2
	}
	n := copy(p, r.data[r.pos:end])
	r.pos += n
	return n, nil
}

func (r *ctxReader) Close() error { return nil }

// fakeBackupBytes is the content of the fake backup: n bytes of a pattern.
func fakeBackupBytes(n int64) []byte {
	b := make([]byte, n)
	for i := range b {
		b[i] = byte(i % 251)
	}
	return b
}

func (f *fakeHA) DownloadBackup(ctx context.Context, id, agent string) (io.ReadCloser, int64, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.dlCalls++
	if err := f.op(ctx, "DownloadBackup"); err != nil {
		return nil, 0, err
	}
	size := f.sizeLocked()
	data := fakeBackupBytes(size - f.dlShort + f.dlExtra)
	cl := int64(len(data))
	if f.dlNoLength {
		cl = -1
	}
	return &ctxReader{ctx: ctx, data: data, stall: f.dlBlock}, cl, nil
}

func (f *fakeHA) KeyMatches(ctx context.Context, match func(key string) bool) (bool, bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.op(ctx, "KeyMatches"); err != nil {
		return false, false, err
	}
	if f.password == "" {
		return false, false, nil
	}
	return match(f.password), true, nil
}

func (f *fakeHA) VerifyMCP(ctx context.Context, token string) (int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.verifyErr != nil {
		return 0, f.verifyErr
	}
	if len(f.mcpIDs) == 0 {
		return 0, &verifyError{key: keyVerifyNoMCP}
	}
	id, ok := f.values[token]
	if _, live := f.tokens[id]; !ok || !live {
		return 0, &verifyError{key: keyVerifyUnauthorized}
	}
	if f.scope[f.mcpIDs[0]].kind() == "assist" {
		return 6, nil
	}
	return 21, nil
}

// ---------------------------------------------------------------- the app

func (f *fakeHA) supOp(ctx context.Context, name string) error {
	if err := f.op(ctx, name); err != nil {
		return err
	}
	if f.app == nil {
		return errNoSupervisor()
	}
	return nil
}

func (f *fakeHA) AddonInStore(ctx context.Context, slug string) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.supOp(ctx, "AddonInStore"); err != nil {
		return false, err
	}
	return slug == sshAppSlug && f.app.inStore, nil
}

func (f *fakeHA) AddonInfo(ctx context.Context, slug string) (addonInfo, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.supOp(ctx, "AddonInfo"); err != nil {
		return addonInfo{}, err
	}
	a := f.app
	f.infoCalls++
	if f.infoHook != nil {
		f.infoHook(f.infoCalls, a)
	}
	if slug != sshAppSlug || !a.installed {
		return addonInfo{}, nil
	}
	return addonInfo{Installed: true, State: a.state, Boot: a.boot, Watchdog: a.watchdog,
		Options: cloneOptions(a.options), Network: cloneOptions(a.network)}, nil
}

func (f *fakeHA) AddonPorts(ctx context.Context) ([]addonPorts, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.supOp(ctx, "AddonPorts"); err != nil {
		return nil, err
	}
	if f.portsErr != nil {
		return nil, f.portsErr
	}
	return append([]addonPorts(nil), f.otherApps...), nil
}

func (f *fakeHA) AddonInstall(ctx context.Context, slug string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.supOp(ctx, "AddonInstall"); err != nil {
		return err
	}
	a := f.app
	if a.installed {
		return &haws.Error{Code: "home_assistant_error", Message: "already installed"}
	}
	f.writes++
	a.installs++
	a.installed, a.state, a.boot, a.watchdog = true, "stopped", "auto", false
	a.options, a.network, a.live = defaultAppOptions(), map[string]any{"22/tcp": float64(22)}, nil
	if f.lostAfter["AddonInstall"] {
		return &lostError{call: "AddonInstall"}
	}
	return nil
}

func (f *fakeHA) AddonUninstall(ctx context.Context, slug string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.supOp(ctx, "AddonUninstall"); err != nil {
		return err
	}
	f.writes++
	a := f.app
	a.uninstalls++
	a.installed, a.state, a.options, a.network, a.live = false, "", nil, nil, nil
	return nil
}

// AddonConfigure refuses a partial options object, as the Supervisor does.
func (f *fakeHA) AddonConfigure(ctx context.Context, slug string, body map[string]any) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.supOp(ctx, "AddonConfigure"); err != nil {
		return err
	}
	a := f.app
	if !a.installed {
		return &haws.Error{Code: "home_assistant_error", Message: "not installed"}
	}
	opts, ok := body["options"].(map[string]any)
	if !ok {
		return &haws.Error{Code: "home_assistant_error", Message: "no options"}
	}
	opts = cloneOptions(opts)
	for _, k := range []string{"ssh", "zsh", "share_sessions", "packages", "init_commands"} {
		if _, ok := opts[k]; !ok {
			return &haws.Error{Code: "home_assistant_error", Message: "Missing option"}
		}
	}
	f.writes++
	a.bodies = append(a.bodies, cloneOptions(body))
	a.options = opts
	if n, ok := body["network"].(map[string]any); ok {
		a.network = cloneOptions(n)
	}
	if b, ok := body["boot"].(string); ok {
		a.boot = b
	}
	if w, ok := body["watchdog"].(bool); ok {
		a.watchdog = w
	}
	if f.lostAfter["AddonConfigure"] {
		f.lostAfter["AddonConfigure"] = false // once
		return &lostError{call: "AddonConfigure"}
	}
	return nil
}

func (a *fakeApp) run() {
	if a.neverStart {
		a.state = "startup"
		return
	}
	a.state = "started"
	a.live = appKeys(a.options)
}

func (f *fakeHA) AddonStart(ctx context.Context, slug string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.supOp(ctx, "AddonStart"); err != nil {
		return err
	}
	f.writes++
	f.app.starts++
	f.app.run()
	return nil
}

func (f *fakeHA) AddonRestart(ctx context.Context, slug string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.supOp(ctx, "AddonRestart"); err != nil {
		return err
	}
	f.writes++
	f.app.restarts++
	f.app.run()
	return nil
}

// liveKeys are the keys the running app accepts now (for sshtest).
func (f *fakeHA) liveKeys() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.app == nil || f.app.state != "started" {
		return nil
	}
	return append([]string(nil), f.app.live...)
}

func (f *fakeHA) Revoke(ctx context.Context) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.revoked = true
	return nil
}

func (f *fakeHA) Close() {
	f.mu.Lock()
	f.closed++
	f.mu.Unlock()
}

func (f *fakeHA) liveTokens() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.tokens)
}

func (f *fakeHA) tokenValues() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []string
	for v := range f.values {
		out = append(out, v)
	}
	return out
}

// ---------------------------------------------------------------- rig

const testBase = "http://192.168.1.20:8123"

// rig is an engine with a temp state dir, a temp home with realistic
// assistant config files, and a fake Home Assistant.
type rig struct {
	t      *testing.T
	e      *Engine
	f      *fakeHA
	home   string
	state  string
	events chan evt
	orig   map[string][]byte
}

type evt struct {
	name    string
	payload any
}

const claudeJSON = `{
  "numStartups": 42,
  "theme": "dark",
  "mcpServers": {
    "github": {
      "type": "http",
      "url": "https://api.githubcopilot.com/mcp/"
    }
  },
  "projects": {
    "/home/anne/work": {
      "mcpServers": {
        "local-db": {"command": "db-mcp", "args": ["--port", "5432"]}
      }
    }
  }
}
`

const geminiJSON = `{
	"mcpServers": {
		"context7": {
			"serverUrl": "https://mcp.context7.com/mcp"
		}
	}
}
`

const codexTOML = `# Codex settings
model = "gpt-5"  # the default model

[mcp_servers.docs]
url = "https://docs.example/mcp"
`

func seedHome(t *testing.T, home string) map[string][]byte {
	t.Helper()
	files := map[string]string{
		".claude.json":                   claudeJSON,
		".gemini/config/mcp_config.json": geminiJSON,
		".codex/config.toml":             codexTOML,
	}
	out := map[string][]byte{}
	for rel, content := range files {
		p := filepath.Join(home, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
		out[p] = []byte(content)
	}
	return out
}

func testEnv(home string) assistants.Env {
	return assistants.Env{GOOS: "linux", Home: home, Getenv: func(string) string { return "" },
		LookPath: func(string) (string, error) { return "", errors.New("not found") }}
}

// shortTemp is a temp dir with a short name. t.TempDir() names contain the
// test name plus digits, a 40+ mixed-case run that the state package's
// secret-shape check refuses in a journalled path.
func shortTemp(t *testing.T) string {
	t.Helper()
	d, err := os.MkdirTemp("", "eng")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(d) })
	return d
}

func newRig(t *testing.T) *rig {
	t.Helper()
	r := &rig{t: t, f: newFakeHA(), home: shortTemp(t), state: shortTemp(t), events: make(chan evt, 1000)}
	r.orig = seedHome(t, r.home)
	r.e = r.open()
	return r
}

func (r *rig) open() *Engine {
	r.t.Helper()
	e, err := New(Options{StateDir: r.state, HomeDir: r.home, Hostname: "anne-laptop",
		Notify: func(n string, p any) {
			select {
			case r.events <- evt{n, p}:
			default:
			}
		},
		Now: func() time.Time { return time.Date(2026, 11, 22, 8, 30, 0, 0, time.UTC) }})
	if err != nil {
		r.t.Fatal(err)
	}
	e.SetEnv(testEnv(r.home))
	e.SetOrigin("http://127.0.0.1:41234")
	e.probe = func(ctx context.Context, base string) (ha.ProbeResult, error) {
		return ha.ProbeResult{BaseURL: base, Onboarded: true}, nil
	}
	e.complete = func(ctx context.Context, st, code string) (homeAssistant, error) {
		if st != "good-state" {
			return nil, ha.ErrBadState
		}
		return r.f, nil
	}
	r.t.Cleanup(func() { _ = e.Quit(context.Background()) })
	return e
}

// must panics on an error (the test fails with the error's key; values
// passed here never carry secrets).
func must[T any](v T, err error) T {
	if err != nil {
		panic(fmt.Sprintf("unexpected error: %v", err))
	}
	return v
}

// toSignedIn walks welcome -> find -> sign-in.
func (r *rig) toSignedIn() {
	r.t.Helper()
	ctx := context.Background()
	must(r.e.Goto(api.StepFind))
	must(r.e.Connect(ctx, "192.168.1.20"))
	must(r.e.SignInComplete(ctx, "good-state", "code"))
}

// toConnect walks to the connect step, including a safety backup.
func (r *rig) toConnect() {
	r.t.Helper()
	ctx := context.Background()
	r.toSignedIn()
	if res := must(r.e.Check(ctx)); !res.OK {
		r.t.Fatalf("check not ok: %+v", res.Problems)
	}
	must(r.e.Goto(api.StepBackup))
	must(r.e.BackupStart(ctx))
	r.waitBackup(api.BackupDone)
	must(r.e.Goto(api.StepAssistants))
	must(r.e.Goto(api.StepAccess))
	must(r.e.Goto(api.StepConnect))
}

// apply plans req and applies it with the plan's id, as the wizard does.
func (r *rig) apply(req api.ConnectRequest) (api.ConnectResult, error) {
	ctx := context.Background()
	p, err := r.e.ConnectPlan(ctx, req)
	if err != nil {
		return api.ConnectResult{}, err
	}
	req.PlanID = p.PlanID
	return r.e.ConnectApply(ctx, req)
}

func (r *rig) waitBackup(want api.BackupState) api.BackupStatus {
	r.t.Helper()
	deadline := time.After(5 * time.Second)
	for {
		st := r.e.BackupStatus()
		if st.State == want {
			// the busy flag is released right after the last status
			for i := 0; i < 100; i++ {
				r.e.mu.Lock()
				b := r.e.busy
				r.e.mu.Unlock()
				if !b {
					break
				}
				time.Sleep(5 * time.Millisecond)
			}
			return st
		}
		select {
		case <-deadline:
			r.t.Fatalf("backup state %s, want %s", st.State, want)
		case <-time.After(5 * time.Millisecond):
		}
	}
}

// applyKit is BackupsApply plus the proof of the emergency kit, as the wizard
// does it: apply, prove with the last four characters of the key Home
// Assistant (the fake) holds, apply again so the step is computed from the mark.
func (r *rig) applyKit(ctx context.Context, automatic bool, agents []string) (api.BackupsView, error) {
	v, err := r.e.BackupsApply(ctx, automatic, agents)
	if err != nil || r.f.password == "" {
		return v, err
	}
	r.e.mu.Lock()
	r.e.kitTries = nil
	r.e.mu.Unlock()
	if res, err := r.e.VerifyKit(ctx, api.KitVerifyRequest{Last4: r.f.password[len(r.f.password)-4:]}); err != nil || !res.OK {
		return v, fmt.Errorf("kit proof failed: %v", err)
	}
	return r.e.BackupsApply(ctx, automatic, agents)
}

func (r *rig) readFile(p string) []byte {
	r.t.Helper()
	b, err := os.ReadFile(p)
	if err != nil {
		r.t.Fatal(err)
	}
	return b
}

func jsonOf(t *testing.T, v any) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func fullRequest() api.ConnectRequest {
	return api.ConnectRequest{
		Assistants:   []api.AssistantID{api.AssistantClaudeCode, api.AssistantAntigravity, api.AssistantCodex},
		Expose:       []string{"light.kitchen", "sensor.temp", "binary_sensor.door", "lock.front"},
		ConfirmRisky: []string{"lock"},
	}
}
