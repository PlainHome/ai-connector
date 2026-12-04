package engine

// The Full helper level (design 5.2 step 6, rulings 1-8 of the full-helper
// plan): on top of the Control rows, an SSH key on this computer, Home
// Assistant's SSH app with that key, a login test, a token for the terminal
// with a marked block in ~/.profile, and a working copy of the configuration
// in ~/ha-config. Every row follows the journal discipline of journal.go;
// undo is in full_undo.go.

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"golang.org/x/crypto/ssh"

	"github.com/plainhome/ai-connector/internal/api"
	"github.com/plainhome/ai-connector/internal/assistants"
	"github.com/plainhome/ai-connector/internal/full"
	"github.com/plainhome/ai-connector/internal/sshx"
	"github.com/plainhome/ai-connector/internal/state"
)

// Journal kinds of the Full level. ssh_key, profile and workdir are file
// kinds (no Home Assistant part); ssh_app is a Home Assistant kind. workdir
// is kept: never undone, shown like the safety backup. The terminal's token
// is kind token with target shell.
const (
	kindSSHKey  = "ssh_key"
	kindSSHApp  = "ssh_app"
	kindProfile = "profile"
	kindWorkdir = "workdir"
)

const (
	sshAppSlug  = "a0d7b954_ssh" // Advanced SSH & Web Terminal (community apps)
	sshAppPort  = 22             // the app's container port, and the host port asked for first
	shellTarget = "shell"
	fetchLimit  = 1 << 30 // the decompressed configuration copy, at most 1 GiB
	loginCmd    = "ha core info"
	loginMaxOut = 256 << 10
	// .ssh and .cloud hold keys and cloud tokens: never copied (and never
	// unpacked either, see full.Untar)
	fetchCmd     = `tar czf - -C /config --exclude=.storage --exclude='*.db*' --exclude='*.log*' --exclude=deps --exclude=tts --exclude=backups --exclude=.ssh --exclude=.cloud .`
	keyCommentPx = "plainhome-ai-connector-"
	commitMsg    = "Home Assistant configuration, copied by plainhome-ai-connector"
	sshTimeout   = 15 * time.Second
)

// noteProfileRewritten: an earlier profile entry whose block was written
// again; the newer entry undoes the file.
const noteProfileRewritten = "engine.note.profile_rewritten"

// noteConfigOwnFiles: Home Assistant's own file with a name the program writes itself was not copied.
const noteConfigOwnFiles = "engine.note.config_own_files"

// Error keys of the known_hosts file (texts in engine.json).
const (
	keyKnownHostsInTheWay = "engine.known_hosts_in_the_way"
	keyKnownHostsFailed   = "engine.known_hosts_failed"
)

// The names the Full level uses under the user's home folder. The page that
// lists what the program writes (promise.go) reads them from here.
const (
	sshDirName  = ".ssh"
	profileName = ".profile"
	workdirName = "ha-config"
)

// keyNames are the key file names in ~/.ssh, in order of preference (ruling 1).
var keyNames = []string{"ha", "plainhome-ai-connector"}

// keyNamesFor are the key file names for a name suffix (design 5.18): "ha-cabin",
// "plainhome-ai-connector-cabin".
func keyNamesFor(suffix string) []string {
	return []string{keyNames[0] + suffix, keyNames[1] + suffix}
}

// knownHostsSuffix: the program's known_hosts file is <key name>_known_hosts
// in ~/.ssh, e.g. ha_known_hosts.
const knownHostsSuffix = "_known_hosts"

// sshHostPorts are the host ports the program asks for, in order: the app's
// own 22, then two others for a Home Assistant whose port 22 is taken by
// another app (typically the official Terminal & SSH).
var sshHostPorts = []int{22, 2222, 2223}

// profileBlockFormat is written into the profile entry. The block of an
// earlier build has no marker, so it is rewritten (never kept as it is).
const profileBlockFormat = "2"

// shellTokenName is the terminal token's name in Home Assistant's token list.
// It carries the installation's own short id after the computer's name.
func (e *Engine) shellTokenName() string {
	return "PlainHome AI Connector: terminal on " + e.host + " (" + e.installID() + ")"
}

// legacyShellTokenName is the name older builds used: no id, so another
// computer with the same name may own such a key. It keeps the program's
// earlier name on purpose: it must match what those builds really made.
func (e *Engine) legacyShellTokenName() string { return "AI setup: terminal on " + e.host }

// installID is made once and kept in the state (not secret).
func (e *Engine) installID() string {
	if id := e.store.Get().InstallID; id != "" {
		return id
	}
	const alphabet = "abcdefghjkmnpqrstuvwxyz23456789"
	var b [6]byte
	_, _ = rand.Read(b[:])
	id := make([]byte, 6)
	for i := range id {
		id[i] = alphabet[int(b[i])%len(alphabet)]
	}
	fresh := string(id)
	_ = e.store.Update(func(d *state.Data) {
		if d.InstallID == "" {
			d.InstallID = fresh
		}
	})
	if got := e.store.Get().InstallID; got != "" {
		return got
	}
	return fresh
}

// fullSetup is what the plan decided for the Full rows; apply starts from it.
type fullSetup struct {
	sshDir, keyName, keyPath string
	knownHostsPath           string // the program's own known_hosts file, next to the key
	reuseKey                 bool
	keyComment               string // of a reused key
	host, user               string
	port                     int
	profilePath, workdir     string
	gitPath                  string
	rules                    string   // the house rules text, "" for none
	legacyRules              []string // earlier shipped texts, filled for this folder
	withClaude               bool
	helpers                  []helperFile // the helper scripts for the working folder (see full_folder.go)
	helperKind               string       // other, windows, windows_nossh or windows_notmade
	psName, wsName           string       // the names the PowerShell helper and ws.py are really written under ("" for none)
	sshConfigPath            string       // the program's own ssh settings file (Windows with the PowerShell helper), "" for none
	rulesName                string       // the name the house rules are really written under (AGENTS.md, or a side file)
	instrNote                string       // the note for the assistants' own instruction files, "" for none
	instrShapes              []string     // the note's templates, for recognising the program's own block
	noShell                  bool         // Windows without Git for Windows (a bash.exe alone may be the WSL launcher)
	suffix                   string       // this Home Assistant's name suffix ("" = the plain names), the one Connect chose once for the run
	entryName                string       // the assistants' entry name of this run: "homeassistant" plus the suffix
	location                 string       // Home Assistant's name for the place, for the texts
}

// fullRun lives for one apply: the key in memory, the app's login values and
// the host key pinned by the first SSH connection (ruling 3).
type fullRun struct {
	setup     *fullSetup
	key       full.Key
	signer    ssh.Signer
	user      string
	port      int
	hostKey   ssh.PublicKey
	restarted bool // the app was (re)started in this apply: its keys may lag
}

func (s *fullSetup) run() *fullRun {
	return &fullRun{setup: s, user: s.user, port: s.port}
}

// drop forgets the key and the pinned host key at the end of the apply.
func (f *fullRun) drop() { f.signer, f.hostKey = nil, nil }

// fullAllowed: rulings 6. A Supervisor (Home Assistant OS) and the one
// explicit confirmation.
func (e *Engine) fullAllowed(ctx context.Context, s homeAssistant, req api.ConnectRequest) error {
	e.mu.Lock()
	facts := e.facts
	e.mu.Unlock()
	has := false
	if facts != nil {
		has = facts.HasSupervisor
	} else {
		f, err := s.Facts(ctx)
		if err != nil {
			return err
		}
		has = f.HasSupervisor
	}
	if !has {
		return errNoSupervisor()
	}
	if !req.ConfirmFull {
		return &Error{Key: keyFullNotConfirmed, Status: http.StatusBadRequest}
	}
	return nil
}

// ---------------------------------------------------------------- reading the app

func appSSH(opts map[string]any) (map[string]any, bool) {
	m, ok := opts["ssh"].(map[string]any)
	return m, ok
}

// appKeys are the app's authorized_keys lines.
func appKeys(opts map[string]any) []string {
	m, _ := appSSH(opts)
	var out []string
	switch v := m["authorized_keys"].(type) {
	case []any:
		for _, x := range v {
			if s, ok := x.(string); ok {
				out = append(out, s)
			}
		}
	case []string:
		out = append(out, v...)
	}
	return out
}

// appKeysStrict reads authorized_keys like appKeys, but says false when it is
// there and is not a list of strings: such a value is never read as empty.
// An absent value is an empty list.
func appKeysStrict(opts map[string]any) ([]string, bool) {
	m, _ := appSSH(opts)
	switch v := m["authorized_keys"].(type) {
	case nil:
		return nil, true
	case []string:
		return slices.Clone(v), true
	case []any:
		out := make([]string, 0, len(v))
		for _, x := range v {
			s, ok := x.(string)
			if !ok {
				return nil, false
			}
			out = append(out, s)
		}
		return out, true
	}
	return nil, false
}

// lineComment is the whole comment of an authorized_keys line: everything
// after the key type and the key, fields joined by one space. Our key's
// comment (plainhome-ai-connector-<8 hex>) must equal it exactly.
func lineComment(line string) string {
	f := strings.Fields(line)
	if len(f) < 3 {
		return ""
	}
	return strings.Join(f[2:], " ")
}

func hasKeyComment(lines []string, comment string) bool {
	for _, l := range lines {
		if comment != "" && lineComment(l) == comment {
			return true
		}
	}
	return false
}

func appUser(opts map[string]any) string {
	m, _ := appSSH(opts)
	if u, ok := m["username"].(string); ok && u != "" {
		return u
	}
	return "root"
}

func appPassword(opts map[string]any) string {
	m, _ := appSSH(opts)
	p, _ := m["password"].(string)
	return p
}

// appPort is the host port of the app's 22/tcp, 0 when it has none.
func appPort(network map[string]any) int {
	switch v := network["22/tcp"].(type) {
	case float64:
		return int(v)
	case int:
		return v
	case json.Number:
		n, _ := strconv.Atoi(string(v))
		return n
	case string:
		n, _ := strconv.Atoi(v)
		return n
	}
	return 0
}

// cloneOptions copies an options object deeply (JSON round trip), so the
// caller's map is never changed.
func cloneOptions(o map[string]any) map[string]any {
	b, err := json.Marshal(o)
	if err != nil {
		return map[string]any{}
	}
	var out map[string]any
	if json.Unmarshal(b, &out) != nil || out == nil {
		return map[string]any{}
	}
	return out
}

// freshAppBody is the ONE request that sets up an app this program just
// installed (ruling 2): the complete options as read back from the app with
// only the login fields changed, the port, boot and watchdog. Proven in one
// POST on Home Assistant OS 18.4.
func freshAppBody(opts map[string]any, line string, port int) (map[string]any, error) {
	o := cloneOptions(opts)
	m, ok := appSSH(o)
	if !ok {
		return nil, &Error{Key: keySSHAppUnusable, Detail: "no ssh options", Status: http.StatusBadGateway}
	}
	m["username"] = "root"
	m["password"] = ""
	m["authorized_keys"] = []any{line}
	m["sftp"] = true
	return map[string]any{"options": o, "network": map[string]any{"22/tcp": port}, "boot": "auto", "watchdog": true}, nil
}

// withKeys returns a copy of opts whose authorized_keys are lines.
func withKeys(opts map[string]any, lines []string) map[string]any {
	o := cloneOptions(opts)
	m, ok := appSSH(o)
	if !ok {
		m = map[string]any{}
		o["ssh"] = m
	}
	ks := make([]any, 0, len(lines))
	for _, l := range lines {
		ks = append(ks, l)
	}
	m["authorized_keys"] = ks
	return o
}

// ---------------------------------------------------------------- the plan

func activeEntries(d state.Data, kind string) []state.Entry {
	var out []state.Entry
	for _, j := range d.Journal {
		if j.Kind == kind && !j.Undone {
			out = append(out, j)
		}
	}
	return out
}

// profileSuffixOf is the name suffix a profile journal entry was written under:
// entries from before per-Home-Assistant names have none, which is the plain "".
func profileSuffixOf(j state.Entry) string { return j.Undo["suffix"] }

// activeProfile is activeFor for the profile file, but only for the block of one
// name suffix written for base: one file holds the blocks of several Home
// Assistants, and another one's block is never this one's (design 5.18).
func activeProfile(d state.Data, path, suffix, base string) (state.Entry, bool) {
	var found state.Entry
	ok := false
	for _, j := range activeEntries(d, kindProfile) {
		if j.Undo["path"] == path && profileSuffixOf(j) == suffix && j.Undo["base_url"] == base {
			found, ok = j, true // the newest wins
		}
	}
	return found, ok
}

// rulesParams are the values the house rules text is filled with.
func (e *Engine) rulesParams(d state.Data, st *fullSetup, base string) map[string]string {
	p := map[string]string{"folder": st.workdir, "ha_url": base, "helper": st.psName, "ws": orDefault(st.wsName, full.HelperWSName),
		"suffix": st.suffix, "entry": st.entryName, "location": st.location, "address": st.host}
	// every Home Assistant of this computer that has a helper in the profile, this one included
	type one struct{ suffix, url string }
	list := []one{{st.suffix, base}}
	for _, j := range activeEntries(d, kindProfile) {
		sfx := profileSuffixOf(j)
		if j.Undo["path"] != st.profilePath || sfx == st.suffix {
			continue
		}
		list = append(list, one{sfx, j.Undo["url"]})
	}
	if len(list) > 1 {
		sort.Slice(list, func(i, k int) bool { return list[i].suffix < list[k].suffix })
		var parts []string
		for _, o := range list {
			parts = append(parts, "`ha_ssh"+full.FuncSuffix(o.suffix)+"` ("+o.url+")")
		}
		p["others"] = strings.Join(parts, ", ")
	}
	return p
}

func activeFor(d state.Data, kind, path string) (state.Entry, bool) {
	var found state.Entry
	ok := false
	for _, j := range activeEntries(d, kind) {
		if j.Undo["path"] == path || j.Undo["private_path"] == path {
			found, ok = j, true // the newest wins
		}
	}
	return found, ok
}

// activeForBase is activeFor, but only for entries written for base.
func activeForBase(d state.Data, kind, path, base string) (state.Entry, bool) {
	var found state.Entry
	ok := false
	for _, j := range activeEntries(d, kind) {
		if (j.Undo["path"] == path || j.Undo["private_path"] == path) && j.Undo["base_url"] == base {
			found, ok = j, true // the newest wins
		}
	}
	return found, ok
}

func fileGone(p string) bool {
	_, err := os.Lstat(p)
	return errors.Is(err, os.ErrNotExist)
}

func profileErr(err error) error {
	switch {
	case errors.Is(err, full.ErrProfileDamaged):
		return &Error{Key: keyProfileDamaged, Status: http.StatusConflict}
	case errors.Is(err, full.ErrProfileLink):
		return &Error{Key: keyProfileLink, Status: http.StatusConflict}
	}
	return &Error{Key: keyProfileUnreadable, Status: http.StatusConflict}
}

// chooseSSHPort reads the other installed apps and returns the first of
// sshHostPorts that none of them maps. A read that fails is "unknown": 22.
// Every port taken is a refusal.
func (e *Engine) chooseSSHPort(ctx context.Context, s homeAssistant) (int, error) {
	apps, err := s.AddonPorts(ctx)
	if err != nil {
		if ctx.Err() != nil {
			return 0, ctx.Err()
		}
		return sshAppPort, nil
	}
	taken := map[int]bool{}
	for _, a := range apps {
		for _, p := range a.Ports {
			taken[p] = true
		}
	}
	for _, p := range sshHostPorts {
		if !taken[p] {
			return p, nil
		}
	}
	return 0, &Error{Key: keySSHPortsTaken, Status: http.StatusConflict}
}

// loginBlockCheck: can the ~/.profile block carry this user name and port?
// Asked at plan time with a placeholder token, so that a refusal is plain
// and early, not "file open in another program" at apply.
func (st *fullSetup) loginBlockCheck(base, user string, port int) error {
	v := full.ProfileVars{Host: st.host, URL: base, Token: "placeholder-token", KeyPath: "$HOME/.ssh/" + st.keyName,
		KnownHostsPath: "$HOME/.ssh/" + st.keyName + knownHostsSuffix, User: "root", Port: sshAppPort, Suffix: st.suffix}
	if _, err := full.ProfileBlock(v); err != nil {
		return nil // the address itself is the problem: not this check's business
	}
	v.User, v.Port = user, port
	if _, err := full.ProfileBlock(v); err != nil {
		return &Error{Key: keySSHAppLoginUnsupported, Status: http.StatusConflict}
	}
	return nil
}

// buildFullPlan decides the Full rows after the Control rows. It changes
// nothing; every refusal of the Full level happens here.
func (e *Engine) buildFullPlan(ctx context.Context, s homeAssistant, d state.Data, base string,
	req api.ConnectRequest, tokens []tokenInfo, suffix, location string) ([]plannedChange, *fullSetup, error) {
	e.mu.Lock()
	env := e.env
	e.mu.Unlock()
	u, err := url.Parse(base)
	if err != nil || u.Hostname() == "" {
		return nil, nil, &Error{Key: keyNoAddress, Status: http.StatusConflict}
	}
	home := env.Home
	st := &fullSetup{
		sshDir:      filepath.Join(home, sshDirName),
		host:        u.Hostname(),
		profilePath: filepath.Join(home, profileName),
		workdir:     filepath.Join(home, workdirName+suffix),
		withClaude:  slices.Contains(req.Assistants, api.AssistantClaudeCode),
		suffix:      suffix,
		entryName:   assistants.ServerName + suffix,
		location:    location,
	}
	names := keyNamesFor(suffix)
	lang := d.Lang
	if lang == "" {
		lang = "en"
	}
	if e.opts.LegacyRules != nil {
		st.legacyRules = e.opts.LegacyRules(map[string]string{"folder": st.workdir, "ha_url": base})
	}
	lookOK := func(name string) string {
		if env.LookPath == nil {
			return ""
		}
		if p, err := env.LookPath(name); err == nil {
			return p
		}
		return ""
	}
	st.gitPath = lookOK("git")
	if st.gitPath != "" && env.GOOS == "darwin" && e.kit.xcodeSelect != nil {
		// /usr/bin/git can be the shim that opens the "install developer
		// tools" dialog: git counts only when the developer tools are there
		if err := e.kit.xcodeSelect(ctx); err != nil {
			st.gitPath = ""
		}
	}
	st.noShell = (env.GOOS == "windows" && lookOK("git") == "") || e.forceNoShell

	// every entry these rows can journal must be storable before anything happens
	probe := []state.Entry{
		e.newEntry(base, kindSSHKey, filepath.Join(st.sshDir, names[1]), "change.ssh_key.done",
			map[string]string{"file": filepath.Join(st.sshDir, names[1]), "public_file": filepath.Join(st.sshDir, names[1]) + ".pub"},
			map[string]string{"private_path": filepath.Join(st.sshDir, names[1]), "public_path": filepath.Join(st.sshDir, names[1]) + ".pub", "comment": keyCommentPx + "0a1b2c3d",
				"known_hosts_path": filepath.Join(st.sshDir, names[1]+knownHostsSuffix)}),
		e.newEntry(base, kindProfile, st.profilePath, "change.profile.done",
			map[string]string{"file": st.profilePath, "backup_file": st.profilePath + ".plainhome-ai-connector-20261122-083000-2.bak"},
			map[string]string{"path": st.profilePath, "host": st.host, "url": base, "user": "root", "port": "65535",
				"known_hosts": "$HOME/.ssh/" + names[1] + knownHostsSuffix}),
		e.newEntry(base, kindWorkdir, st.workdir, "change.workdir.done", map[string]string{"folder": st.workdir}, map[string]string{"path": st.workdir}),
		e.newEntry(base, kindToken, shellTarget, "change.token.shell.done", map[string]string{"name": e.shellTokenName()}, nil),
	}
	for _, en := range probe {
		if !storable(en) {
			return nil, nil, &Error{Key: keyFullPathNotStorable, Status: http.StatusBadRequest}
		}
	}

	var rows []plannedChange

	// 1. the key (ruling 1): ours from an earlier run is reused; else the
	// first free name; files that are not ours are never touched
	for _, name := range names {
		p := filepath.Join(st.sshDir, name)
		j, ok := activeForBase(d, kindSSHKey, p, base)
		if !ok {
			continue // none, or the key of another Home Assistant: never reused
		}
		if k, _, err := e.kit.loadKey(p); err == nil && k.Comment != "" && k.Comment == j.Undo["comment"] {
			st.keyName, st.keyPath, st.reuseKey, st.keyComment = name, p, true, k.Comment
			break
		}
	}
	if !st.reuseKey {
		for _, name := range names {
			p := filepath.Join(st.sshDir, name)
			if fileGone(p) && fileGone(p+".pub") {
				st.keyName, st.keyPath = name, p
				break
			}
		}
		if st.keyName == "" {
			return nil, nil, &Error{Key: keySSHKeyInTheWay, Status: http.StatusConflict}
		}
		name, path := st.keyName, st.keyPath
		rows = append(rows, plannedChange{
			change: api.Change{Kind: api.ChangeSSHKey, Target: path, Text: "change.ssh_key.plan",
				Params: map[string]string{"file": path, "public_file": path + ".pub"}},
			done: "change.ssh_key.done",
			run:  func(ctx context.Context, r *applyRun) (string, error) { return e.runSSHKey(ctx, r, name) },
		})
	}

	st.knownHostsPath = filepath.Join(st.sshDir, st.keyName+knownHostsSuffix)

	// 2. the SSH app (ruling 2)
	info, err := s.AddonInfo(ctx, sshAppSlug)
	if err != nil {
		return nil, nil, err
	}
	if !info.Installed {
		in, err := s.AddonInStore(ctx, sshAppSlug)
		if err != nil {
			return nil, nil, err
		}
		if !in {
			return nil, nil, &Error{Key: keySSHAppNotInStore, Status: http.StatusConflict}
		}
		port, err := e.chooseSSHPort(ctx, s)
		if err != nil {
			return nil, nil, err
		}
		st.user, st.port = "root", port
		rows = append(rows, plannedChange{
			change: api.Change{Kind: api.ChangeSSHApp, Target: sshAppSlug, Text: "change.ssh_app.install.plan",
				Params: map[string]string{"port": strconv.Itoa(port)}},
			done: "change.ssh_app.install.done",
			run:  e.runInstallApp,
		})
	} else {
		if _, ok := appSSH(info.Options); !ok {
			return nil, nil, &Error{Key: keySSHAppUnusable, Detail: "no ssh options", Status: http.StatusBadGateway}
		}
		keys, ok := appKeysStrict(info.Options)
		if !ok {
			return nil, nil, &Error{Key: keySSHAppUnusable, Detail: "authorized_keys", Status: http.StatusBadGateway}
		}
		st.user = appUser(info.Options)
		st.port = appPort(info.Network)
		needPort := st.port == 0
		if needPort {
			port, err := e.chooseSSHPort(ctx, s)
			if err != nil {
				return nil, nil, err
			}
			st.port = port
		}
		if err := st.loginBlockCheck(base, st.user, st.port); err != nil {
			return nil, nil, err
		}
		addKey := !st.reuseKey || !hasKeyComment(keys, st.keyComment)
		needStart := info.State != "started"
		var what []string
		if addKey {
			what = append(what, "key")
		}
		if needStart {
			what = append(what, "start")
		}
		if needPort {
			what = append(what, "port")
		}
		if len(what) > 0 {
			k := "change.ssh_app.existing." + strings.Join(what, "_")
			ptext, params := k+".plan", map[string]string{"port": strconv.Itoa(st.port)}
			if st.user != "root" {
				// the app's own user may not write /config; the program does not change it
				ptext, params = k+".user.plan", map[string]string{"user": st.user, "port": strconv.Itoa(st.port)}
			}
			rows = append(rows, plannedChange{
				change: api.Change{Kind: api.ChangeSSHApp, Target: sshAppSlug, Text: ptext, Params: params},
				done:   k + ".done",
				run: func(ctx context.Context, r *applyRun) (string, error) {
					return e.runExistingApp(ctx, r, addKey, needPort, k+".done")
				},
			})
		}
	}

	// 3. the login test: always; it notes Home Assistant's identity in the
	// program's own known_hosts file
	rows = append(rows, plannedChange{
		change: api.Change{Kind: api.ChangeSSHLogin, Target: "ssh", Text: "change.ssh_login.plan",
			Params: map[string]string{"host": st.host, "known_hosts_file": st.knownHostsPath}},
		done: "change.ssh_login.done",
		run:  e.runSSHLogin,
	})

	// 4 and 5. the terminal's token and the ~/.profile block (ruling 4)
	pinfo, err := e.kit.profileInspect(st.profilePath, st.suffix)
	if err != nil {
		return nil, nil, profileErr(err)
	}
	pj, pOurs := activeProfile(d, st.profilePath, st.suffix, base)
	// a block between the program's own markers that has the program's own
	// shape is the program's, whoever's notes know it (the state folder may
	// have been lost); only one that does not validate is left alone
	foreignOwn := pinfo.HasBlock && !pOurs && pinfo.OwnShape
	if pinfo.HasBlock && !pOurs && !pinfo.OwnShape {
		return nil, nil, &Error{Key: keyProfileForeign, Status: http.StatusConflict, Params: map[string]string{"file": st.profilePath}}
	}
	tname := e.shellTokenName()
	existing := ourTokens(tokens, tname)
	// a key under this computer's name without an id was made by an older build;
	// it is replaced too, but another computer with the same name may own it
	legacy := ourTokens(tokens, e.legacyShellTokenName())
	legacyUnknown := false
	for _, id := range legacy {
		known := false
		for _, tj := range activeEntries(d, kindToken) {
			if tj.Target == shellTarget && tj.Undo["refresh_token_id"] == id {
				known = true
			}
		}
		if !known {
			legacyUnknown = true
		}
	}
	keep := false
	if pOurs && pinfo.HasBlock && pinfo.BlockFingerprint == pj.Undo["block_fp"] && pinfo.TokenFingerprint == pj.Undo["token_fp"] &&
		pj.Undo["host"] == st.host && pj.Undo["url"] == base && pj.Undo["key_path"] == "$HOME/.ssh/"+st.keyName && pj.Undo["known_hosts"] == "$HOME/.ssh/"+st.keyName+knownHostsSuffix &&
		pj.Undo["user"] == st.user && pj.Undo["port"] == strconv.Itoa(st.port) && pj.Undo["block_format"] == profileBlockFormat {
		for _, tj := range activeEntries(d, kindToken) {
			// a key under this computer's name without an id (an older build) that the
			// journal knows, with the profile block intact, is as good as one with the id
			if tj.Target == shellTarget && (contains(existing, tj.Undo["refresh_token_id"]) || contains(legacy, tj.Undo["refresh_token_id"])) {
				keep = true
			}
		}
	}
	if !keep {
		params := map[string]string{"name": tname}
		text := "change.token.shell.plan"
		all := append(append([]string{}, existing...), legacy...)
		switch {
		case legacyUnknown:
			text = "change.token.shell.replace_legacy_shared.plan"
			params["name"] = e.legacyShellTokenName()
		case len(legacy) > 0:
			text = "change.token.shell.replace_legacy.plan"
			params["name"] = e.legacyShellTokenName()
		case len(all) == 1:
			text = "change.token.shell.replace.plan"
		case len(all) > 1:
			text = "change.token.shell.replace_many.plan.other"
			params["count"] = strconv.Itoa(len(all))
		}
		old := all
		rows = append(rows, plannedChange{
			change: api.Change{Kind: api.ChangeToken, Target: shellTarget, Text: text, Params: params},
			done:   "change.token.shell.done",
			run: func(ctx context.Context, r *applyRun) (string, error) {
				// Home Assistant refuses a second token with the same name, so the old
				// one(s) go first, as for an assistant's token
				return e.makeToken(ctx, r, shellTarget, tname, old, map[string]string{"name": tname})
			},
		})
		ptext, pdone := "change.profile.plan", "change.profile.done"
		switch {
		case !pinfo.Exists:
			ptext, pdone = "change.profile.create.plan", "change.profile.create.done"
		case pinfo.HasBlock:
			ptext, pdone = "change.profile.update.plan", "change.profile.update.done"
			if foreignOwn {
				ptext = "change.profile.replace_earlier.plan"
			}
		}
		if st.noShell {
			// Windows with neither bash nor git: say that Git for Windows is needed
			nogit := map[string]string{
				"change.profile.plan":                 "change.profile.nogit.plan",
				"change.profile.done":                 "change.profile.nogit.done",
				"change.profile.create.plan":          "change.profile.create_nogit.plan",
				"change.profile.create.done":          "change.profile.create_nogit.done",
				"change.profile.update.plan":          "change.profile.update_nogit.plan",
				"change.profile.update.done":          "change.profile.update_nogit.done",
				"change.profile.replace_earlier.plan": "change.profile.replace_earlier_nogit.plan",
			}
			if v := nogit[ptext]; v != "" {
				ptext = v
			}
			if v := nogit[pdone]; v != "" {
				pdone = v
			}
		}
		rows = append(rows, plannedChange{
			change: api.Change{Kind: api.ChangeProfile, Target: st.profilePath, Text: ptext, Params: map[string]string{"file": st.profilePath}},
			done:   pdone,
			run:    func(ctx context.Context, r *applyRun) (string, error) { return e.runProfile(ctx, r, pdone) },
		})
	}

	// 6. the working folder (ruling 5)
	ws, werr := e.kit.workdirState(st.workdir)
	if werr != nil {
		ws = full.DirInUse
	}
	wj, wOurs := activeFor(d, kindWorkdir, st.workdir)
	folderOurs := false // the folder is the one this program made (or makes now)
	// The helper scripts, and the house rules that name them: decided before the
	// rows, because a person's file in the way sends the program's own to a side
	// file, and the rules must name what was really written.
	var wjp *state.Entry
	if wOurs && ws == full.DirInUse {
		wjp = &wj
	}
	if ws != full.DirInUse || (wOurs && wj.Undo["base_url"] == base) {
		e.prepareHelpers(env, st, wjp)
	}
	if e.opts.Rules != nil {
		st.rules = e.opts.Rules(lang, e.rulesParams(d, st, base))
	}
	switch {
	case wOurs && ws == full.DirInUse && wj.Undo["base_url"] != base:
		// the copy of ANOTHER Home Assistant: left alone, and the row says so
		rows = append(rows, plannedChange{
			change: api.Change{Kind: api.ChangeWorkdir, Target: st.workdir, Text: "change.workdir.other_host.plan",
				Params: map[string]string{"folder": st.workdir, "address": wj.Undo["base_url"]}},
			done: "change.workdir.other_host.done",
			run:  func(context.Context, *applyRun) (string, error) { return "", nil },
		})
	case wOurs && ws == full.DirInUse && e.rulesRow(&rows, st, wj):
		// the house rules of the earlier copy: see rulesRow
		folderOurs = true
		e.helpersRow(&rows, st, &wj)
	case wOurs && ws == full.DirInUse:
		// the copy from an earlier run: kept as it is, and the plan says so
		folderOurs = true
		rows = append(rows, plannedChange{
			change: api.Change{Kind: api.ChangeWorkdir, Target: st.workdir, Text: "change.workdir.earlier.plan", Params: map[string]string{"folder": st.workdir}},
			done:   "change.workdir.earlier.done",
			run: func(context.Context, *applyRun) (string, error) {
				e.recordRulesFP(st, wj)
				e.recordHelperFPs(st, wj)
				return "", nil
			},
		})
		e.helpersRow(&rows, st, &wj)
	case ws == full.DirInUse:
		rows = append(rows, plannedChange{
			change: api.Change{Kind: api.ChangeWorkdir, Target: st.workdir, Text: "change.workdir.in_use.plan", Params: map[string]string{"folder": st.workdir}},
			done:   "change.workdir.in_use.done",
			run:    func(context.Context, *applyRun) (string, error) { return "", nil },
		})
	default:
		text := "change.workdir.plan"
		if st.gitPath == "" {
			text = "change.workdir.no_git.plan"
		}
		rows = append(rows, plannedChange{
			// host: the SSH errors of the fetch name it
			change: api.Change{Kind: api.ChangeWorkdir, Target: st.workdir, Text: text, Params: map[string]string{"folder": st.workdir, "host": st.host}},
			// done text set by runWorkdir: with history, without git, or git failed
			run: e.runWorkdir,
		})
		folderOurs = true
		e.helpersRow(&rows, st, nil)
	}
	if folderOurs {
		st.rulesName = full.RulesName
		if wOurs && ws == full.DirInUse && st.rules != "" {
			if act, err := full.RulesPlan(st.workdir, st.rules, wj.Undo["rules_fp"], st.legacyRules); err == nil && act == full.RulesSideFile {
				st.rulesName = full.RulesSideTargetFor(st.workdir, st.rules, wj.Undo["rules_fp"], st.legacyRules)
			}
		}
		e.instructionRows(&rows, st, d, lang, req, env)
	}
	return rows, st, nil
}

// ---------------------------------------------------------------- apply: key

// ensureKey loads the key into the run (a key reused from an earlier run).
func (e *Engine) ensureKey(r *applyRun) error {
	f := r.full
	if f.signer != nil {
		return nil
	}
	k, signer, err := e.kit.loadKey(f.setup.keyPath)
	if err != nil || (f.setup.reuseKey && k.Comment != f.setup.keyComment) {
		return &Error{Key: keySSHKeyFailed, Status: http.StatusConflict}
	}
	f.key, f.signer = k, signer
	return nil
}

func (e *Engine) runSSHKey(ctx context.Context, r *applyRun, name string) (string, error) {
	f := r.full
	var b [4]byte
	_, _ = rand.Read(b[:])
	comment := keyCommentPx + hex.EncodeToString(b[:])
	k, err := e.kit.createKey(f.setup.sshDir, name, comment)
	if err != nil {
		return "", &Error{Key: keySSHKeyFailed, Status: http.StatusConflict}
	}
	_, signer, err := e.kit.loadKey(k.PrivatePath)
	takeBack := func(key error) (string, error) {
		if rerr := e.kit.removeKey(k); rerr != nil {
			return "", errComp(keyCompSSHKey)
		}
		// the folder this call made for the key goes too, while it is empty
		if k.DirCreated {
			_ = full.RemoveEmptyDir(filepath.Dir(k.PrivatePath))
		}
		return "", key
	}
	if err != nil {
		return takeBack(&Error{Key: keySSHKeyFailed, Status: http.StatusConflict})
	}
	en := e.newEntry(r.base, kindSSHKey, k.PrivatePath, "change.ssh_key.done",
		map[string]string{"file": k.PrivatePath, "public_file": k.PublicPath,
			"known_hosts_file": filepath.Join(f.setup.sshDir, name+knownHostsSuffix)},
		map[string]string{"private_path": k.PrivatePath, "public_path": k.PublicPath, "comment": k.Comment,
			"known_hosts_path": filepath.Join(f.setup.sshDir, name+knownHostsSuffix)})
	if k.DirCreated {
		en.Undo["ssh_dir_created"] = filepath.Dir(k.PrivatePath)
	}
	jid, err := e.appendEntry(en, func(d *state.Data) {
		// an earlier key entry of the same path whose files are gone: settled
		for i := range d.Journal[:len(d.Journal)-1] {
			x := &d.Journal[i]
			if x.Kind == kindSSHKey && !x.Undone && x.Undo["private_path"] == k.PrivatePath {
				x.Undone = true
			}
		}
	})
	if err != nil {
		return takeBack(errStateWriteReverted())
	}
	f.key, f.signer = k, signer
	return jid, nil
}

// ---------------------------------------------------------------- apply: the app

// appErr turns a Supervisor failure into the row's key; a lost connection or
// an ended session keeps its own key (it says something different).
func appErr(goos, key string, err error) error {
	ee := mapErrOS(goos, err)
	switch ee.Key {
	case keyMacLocalNetwork, keySessionExpired, keyConnectionLost, keyFullNeedsSupervisor, keySSHAppNotStarted, keySSHAppUnusable, keyOffNetwork:
		return ee
	}
	d := ee.Detail
	if d == "" {
		d = ee.Key
	}
	return &Error{Key: key, Detail: d, Status: http.StatusBadGateway}
}

// waitStarted polls the app until it is started (bounded, ruling 2).
func (e *Engine) waitStarted(ctx context.Context, s homeAssistant) error {
	deadline := time.Now().Add(e.waits.appMax)
	for {
		info, err := s.AddonInfo(ctx, sshAppSlug)
		if err != nil {
			return err
		}
		if info.State == "started" {
			return nil
		}
		if time.Now().After(deadline) {
			return &Error{Key: keySSHAppNotStarted, Status: http.StatusBadGateway}
		}
		if err := sleepCtx(ctx, e.waits.appPoll); err != nil {
			return err
		}
	}
}

func sleepCtx(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

// runInstallApp: install, journal at once (undo can uninstall), then the one
// configuring request, start, and wait for "started". A failure after the
// journal entry leaves the entry in place: undo takes the app away. An install
// that reports an error may still have happened (a lost reply, a timeout):
// the app is looked at again and, if it is there now, journalled before the
// error is returned.
func (e *Engine) runInstallApp(ctx context.Context, r *applyRun) (string, error) {
	if err := e.ensureKey(r); err != nil {
		return "", err
	}
	f := r.full
	s := r.s
	// the plan saw no app. If one is there now, the user installed it in
	// between: it is never ours, and nothing is installed over it
	if now, err := s.AddonInfo(ctx, sshAppSlug); err != nil {
		return "", err
	} else if now.Installed {
		return "", &Error{Key: keyPlanChanged, Status: http.StatusConflict}
	}
	journal := func() (string, error) {
		jid, err := e.appendEntry(e.newEntry(r.base, kindSSHApp, sshAppSlug, "change.ssh_app.install.done",
			map[string]string{"port": strconv.Itoa(f.setup.port)},
			map[string]string{"slug": sshAppSlug, "comment": f.key.Comment, "installed": "true", "port": strconv.Itoa(f.setup.port)}), nil)
		if err != nil {
			cctx, cancel := compCtx(ctx)
			defer cancel()
			if uerr := s.AddonUninstall(cctx, sshAppSlug); uerr != nil {
				return "", errComp(keyCompSSHApp)
			}
			return "", errStateWriteReverted()
		}
		return jid, nil
	}
	if err := s.AddonInstall(ctx, sshAppSlug); err != nil {
		cctx, cancel := compCtx(ctx)
		info, ierr := s.AddonInfo(cctx, sshAppSlug)
		cancel()
		if ierr == nil && info.Installed {
			// the plan saw no app: this one is ours although the reply failed
			jid, jerr := journal()
			if jerr != nil {
				return "", jerr
			}
			return jid, appErr(e.osName(), keySSHAppInstall, err)
		}
		return "", appErr(e.osName(), keySSHAppInstall, err)
	}
	jid, err := journal()
	if err != nil {
		return "", err
	}
	info, err := s.AddonInfo(ctx, sshAppSlug)
	if err != nil {
		return jid, appErr(e.osName(), keySSHAppConfig, err)
	}
	if !info.Installed {
		return jid, &Error{Key: keySSHAppInstall, Detail: "not installed after install", Status: http.StatusBadGateway}
	}
	body, err := freshAppBody(info.Options, f.key.AuthorizedLine, f.setup.port)
	if err != nil {
		return jid, err
	}
	if err := s.AddonConfigure(ctx, sshAppSlug, body); err != nil {
		return jid, appErr(e.osName(), keySSHAppConfig, err)
	}
	// from now on the app carries our line: undo finds it by its comment and
	// leaves an app without it alone (a reinstall by the user)
	_ = e.store.Update(func(d *state.Data) {
		for i := range d.Journal {
			if d.Journal[i].ID == jid {
				d.Journal[i].Undo["configured"] = "true"
			}
		}
	})
	f.user, f.port = "root", f.setup.port
	if err := s.AddonStart(ctx, sshAppSlug); err != nil {
		return jid, appErr(e.osName(), keySSHAppNotStarted, err)
	}
	f.restarted = true
	if err := e.waitStarted(ctx, s); err != nil {
		return jid, appErr(e.osName(), keySSHAppNotStarted, err)
	}
	return jid, nil
}

// runExistingApp adds our key line to the user's app and changes nothing
// else, except starting it when it is stopped and giving it port 22 when it
// has none (ruling 2). The app reads its options at start, so a running app is
// restarted. Every row that changes the app is journalled (so the Done page
// lists it); Undo["key_added"] says whether undo has a key line to remove.
// Undo never stops the app or takes the port back (the note says so), so
// neither is recorded.
func (e *Engine) runExistingApp(ctx context.Context, r *applyRun, addKey, needPort bool, done string) (string, error) {
	if err := e.ensureKey(r); err != nil {
		return "", err
	}
	f := r.full
	s := r.s
	info, err := s.AddonInfo(ctx, sshAppSlug)
	if err != nil {
		return "", err
	}
	if !info.Installed {
		return "", &Error{Key: keyPlanChanged, Status: http.StatusConflict}
	}
	lines, ok := appKeysStrict(info.Options)
	if !ok {
		return "", &Error{Key: keySSHAppUnusable, Detail: "authorized_keys", Status: http.StatusBadGateway}
	}
	add := addKey && !hasKeyComment(lines, f.key.Comment)
	port := strconv.Itoa(f.setup.port)
	// portAdded: this program gave the app its port (undo takes it back when
	// the app would be left with neither key nor password)
	entry := func(keyAdded, portAdded bool) state.Entry {
		return e.newEntry(r.base, kindSSHApp, sshAppSlug, done, map[string]string{"port": port},
			map[string]string{"slug": sshAppSlug, "comment": f.key.Comment, "installed": "false", "key_added": boolStr(keyAdded),
				"port_added": boolStr(portAdded), "port": port})
	}
	configured := false
	if add || needPort {
		body := map[string]any{"options": cloneOptions(info.Options)}
		if add {
			body["options"] = withKeys(info.Options, append(slices.Clone(lines), f.key.AuthorizedLine))
		}
		if needPort {
			body["network"] = map[string]any{"22/tcp": f.setup.port}
		}
		if err := s.AddonConfigure(ctx, sshAppSlug, body); err != nil {
			if add {
				// the request may have taken effect (a lost reply): if our line
				// is in the app now, it is journalled before the error returns
				cctx, cancel := compCtx(ctx)
				now, ierr := s.AddonInfo(cctx, sshAppSlug)
				cancel()
				if ierr == nil && now.Installed && hasKeyComment(appKeys(now.Options), f.key.Comment) {
					gotPort := needPort && appPort(now.Network) == f.setup.port
					if jid, jerr := e.appendEntry(entry(true, gotPort), nil); jerr == nil {
						return jid, appErr(e.osName(), keySSHAppConfig, err)
					}
				}
			}
			return "", appErr(e.osName(), keySSHAppConfig, err)
		}
		configured = true
		if needPort {
			f.port = f.setup.port
		}
	}
	jid, err := e.appendEntry(entry(add, needPort && configured), nil)
	if err != nil {
		if !configured {
			return "", errStateWriteNothing() // nothing was changed yet
		}
		// the app was not restarted yet: putting options and network back is enough
		back := map[string]any{"options": cloneOptions(info.Options)}
		if needPort {
			back["network"] = cloneOptions(info.Network)
		}
		cctx, cancel := compCtx(ctx)
		defer cancel()
		if cerr := s.AddonConfigure(cctx, sshAppSlug, back); cerr != nil {
			return "", errComp(keyCompSSHApp)
		}
		return "", errStateWriteReverted()
	}
	if info.State == "started" {
		if configured {
			if err := s.AddonRestart(ctx, sshAppSlug); err != nil {
				return jid, appErr(e.osName(), keySSHAppNotStarted, err)
			}
			f.restarted = true
		}
	} else {
		if err := s.AddonStart(ctx, sshAppSlug); err != nil {
			return jid, appErr(e.osName(), keySSHAppNotStarted, err)
		}
		f.restarted = true
	}
	if err := e.waitStarted(ctx, s); err != nil {
		return jid, appErr(e.osName(), keySSHAppNotStarted, err)
	}
	return jid, nil
}

// ---------------------------------------------------------------- apply: SSH

// sshConnect logs in to the app. The first connection of an apply pins the
// host key (ruling 3) and is retried: a port forward accepts a TCP connect
// even when nothing listens, so every dial or handshake failure other than a
// refused key or a changed host key is retried for waits.sshMax; a refused key
// is retried for waits.authMax when the app was (re)started in this apply
// (its keys take effect a moment after the start). Later connections must
// present the pinned key and are not retried.
func (e *Engine) sshConnect(ctx context.Context, r *applyRun) (sshClient, error) {
	if err := e.ensureKey(r); err != nil {
		return nil, err
	}
	f := r.full
	first := f.hostKey == nil
	start := time.Now()
	for {
		// The ssh package flattens a failed connection to plain text; this call
		// remembers, for itself only, whether the guard refused the name.
		refused := false
		inner := e.sshDialer()
		c, err := e.kit.dial(ctx, sshx.DialOptions{Addr: e.sshAddr(f.setup.host, f.port), User: f.user, Signer: f.signer,
			HostKey: f.hostKey, Timeout: sshTimeout, Dial: func(ctx context.Context, network, addr string) (net.Conn, error) {
				conn, derr := inner(ctx, network, addr)
				if errors.Is(derr, errOffNetwork) {
					refused = true
				}
				return conn, derr
			}})
		if err == nil {
			if first {
				f.hostKey = c.HostKey()
			}
			return c, nil
		}
		var key string
		switch {
		case errors.Is(err, sshx.ErrHostKeyChanged):
			return nil, &Error{Key: keySSHHostKeyChanged, Status: http.StatusBadGateway, Params: hostParam(f.setup.host)}
		case ctx.Err() != nil:
			return nil, ctx.Err()
		case refused:
			// nothing was sent, and trying again would only look the name up again
			return nil, &Error{Key: keyOffNetwork, Status: http.StatusBadGateway}
		case errors.Is(err, sshx.ErrAuth):
			key = keySSHLoginRefused
			if !first || !f.restarted || time.Since(start) >= e.waits.authMax {
				return nil, &Error{Key: key, Status: http.StatusBadGateway, Params: hostParam(f.setup.host)}
			}
		default:
			key = keySSHUnreachable
			if !first || time.Since(start) >= e.waits.sshMax {
				return nil, sshUnreachable(e.osName(), f.setup.host, err)
			}
		}
		if err := sleepCtx(ctx, e.waits.sshStep); err != nil {
			return nil, err
		}
	}
}

func hostParam(host string) map[string]string { return map[string]string{"host": host} }

// runSSHLogin logs in once and runs `ha core info`, which must exit 0.
func (e *Engine) runSSHLogin(ctx context.Context, r *applyRun) (string, error) {
	c, err := e.sshConnect(ctx, r)
	if err != nil {
		return "", err
	}
	defer c.Close()
	_, exit, err := c.Run(ctx, loginCmd, loginMaxOut)
	if err != nil {
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		return "", &Error{Key: keySSHLoginFailed, Status: http.StatusBadGateway, Params: hostParam(r.full.setup.host)}
	}
	if exit != 0 {
		return "", &Error{Key: keySSHLoginFailed, Detail: "exit " + strconv.Itoa(exit), Status: http.StatusBadGateway, Params: hostParam(r.full.setup.host)}
	}
	return "", e.noteKnownHost(r)
}

// noteKnownHost writes the program's own known_hosts file: one line, for the
// real host and the app's port, holding the host key this apply's login
// presented. On a later run the file is simply written again, which is what
// repairs ha_ssh after the app was reinstalled. The key's journal entry names
// the file first (an entry made by an earlier build lacks it), so undo removes
// it too.
func (e *Engine) noteKnownHost(r *applyRun) error {
	f := r.full
	st := f.setup
	if f.hostKey == nil {
		return &Error{Key: keyKnownHostsFailed, Status: http.StatusInternalServerError}
	}
	err := e.store.Update(func(d *state.Data) {
		for i := range d.Journal {
			x := &d.Journal[i]
			if x.Kind == kindSSHKey && !x.Undone && x.Undo["private_path"] == st.keyPath && x.Undo["known_hosts_path"] == "" {
				x.Undo["known_hosts_path"] = st.knownHostsPath
				if x.Params == nil {
					x.Params = map[string]string{}
				}
				x.Params["known_hosts_file"] = st.knownHostsPath
			}
		}
	})
	if err != nil {
		return errStateWriteNothing()
	}
	if err := e.kit.writeKnownHosts(st.knownHostsPath, st.host, f.port, f.hostKey); err != nil {
		if errors.Is(err, full.ErrKnownHostsInTheWay) {
			return &Error{Key: keyKnownHostsInTheWay, Status: http.StatusConflict}
		}
		return &Error{Key: keyKnownHostsFailed, Status: http.StatusInternalServerError}
	}
	return nil
}

// ---------------------------------------------------------------- apply: ~/.profile

// runProfile writes the block with the token made by the row before. If the
// write fails, that token is taken back (as for an assistant's settings
// file); if the journal append fails after the write, the block is taken out
// again too.
func (e *Engine) runProfile(ctx context.Context, r *applyRun, done string) (string, error) {
	f := r.full
	tok := r.tokens[shellTarget]
	if tok == "" {
		return "", &Error{Key: keyNotAttempted, Status: http.StatusInternalServerError}
	}
	st := f.setup
	vars := full.ProfileVars{Host: st.host, URL: r.base, Token: tok, KeyPath: "$HOME/.ssh/" + st.keyName,
		KnownHostsPath: "$HOME/.ssh/" + st.keyName + knownHostsSuffix, User: f.user, Port: f.port, Suffix: st.suffix}
	tok = ""
	res, err := e.kit.profileWrite(st.profilePath, vars, e.now())
	vars.Token = ""
	if err != nil {
		e.rollbackToken(ctx, r, shellTarget)
		if r.removedOld[shellTarget] {
			return "", &Error{Key: keyProfileWriteFailedGone, Status: http.StatusInternalServerError, Params: map[string]string{"file": st.profilePath}}
		}
		return "", &Error{Key: keyProfileWriteFailed, Status: http.StatusInternalServerError}
	}
	d := e.store.Get()
	created := res.Created
	if prev, ok := activeFor(d, kindProfile, st.profilePath); ok {
		created = prev.Undo["created"] == "true" // the file as it was before the first write
	}
	params := map[string]string{"file": st.profilePath}
	if res.BackupPath != "" {
		params["backup_file"] = res.BackupPath
	}
	en := e.newEntry(r.base, kindProfile, st.profilePath, done, params, map[string]string{
		"path": st.profilePath, "created": boolStr(created), "block_fp": res.BlockFingerprint, "token_fp": res.TokenFingerprint,
		"block_format": profileBlockFormat, "suffix": st.suffix,
		"host": vars.Host, "url": vars.URL, "key_path": vars.KeyPath, "known_hosts": vars.KnownHostsPath, "user": vars.User, "port": strconv.Itoa(vars.Port),
	})
	jid, err := e.appendEntry(en, func(d *state.Data) {
		for i := range d.Journal[:len(d.Journal)-1] {
			x := &d.Journal[i]
			if x.Kind == kindProfile && !x.Undone && x.Undo["path"] == st.profilePath && profileSuffixOf(*x) == st.suffix && x.Undo["base_url"] == r.base {
				markIn(d, x.ID, noteProfileRewritten) // the new entry carries the undo of the file
			}
		}
	})
	if err != nil {
		if _, rerr := e.kit.profileRemove(st.profilePath, st.suffix, res.Created, res.BlockFingerprint, e.now()); rerr != nil {
			return "", errComp(keyCompProfile)
		}
		e.rollbackToken(ctx, r, shellTarget)
		if r.removedOld[shellTarget] {
			return "", &Error{Key: keyProfileWriteFailedGone, Status: http.StatusInternalServerError, Params: map[string]string{"file": st.profilePath}}
		}
		return "", errStateWriteReverted()
	}
	return jid, nil
}

// ---------------------------------------------------------------- apply: the working folder

// runWorkdir fetches /config over SSH into ~/ha-config (absent or empty),
// writes .gitignore and the house rules, and commits when git is there. On a
// failure a folder made in this run is removed again; a folder that was there
// (empty) is not touched further.
func (e *Engine) runWorkdir(ctx context.Context, r *applyRun) (string, error) {
	st := r.full.setup
	dir := st.workdir
	ws, err := e.kit.workdirState(dir)
	if err != nil || ws == full.DirInUse {
		return "", &Error{Key: keyWorkdirChanged, Status: http.StatusConflict}
	}
	created := ws == full.DirAbsent
	fail := func(key string) (string, error) {
		if created {
			_ = os.RemoveAll(dir)
		} else {
			key += keyWorkdirKeptSuffix
		}
		return "", &Error{Key: key, Status: http.StatusBadGateway}
	}
	c, err := e.sshConnect(ctx, r)
	if err != nil {
		return "", err
	}
	var own []string
	exit, err := c.Stream(ctx, fetchCmd, func(rd io.Reader) error {
		stats, uerr := e.kit.untar(rd, dir, fetchLimit)
		own = stats.Own
		return uerr
	})
	c.Close()
	switch {
	case errors.Is(err, full.ErrTooBig):
		return fail(keyWorkdirTooBig)
	case err != nil, exit != 0:
		return fail(keyWorkdirFetch)
	}
	if err := e.kit.writeGitignore(dir); err != nil && !errors.Is(err, full.ErrExists) {
		return fail(keyWorkdirFetch)
	}
	// the fetched configuration may bring its own AGENTS.md / CLAUDE.md: it
	// is kept, the house rules are not written, and the row says so
	ownRules, rulesFP := false, ""
	if st.rules != "" {
		if err := e.kit.writeRules(dir, st.rules, st.withClaude); err != nil {
			if !errors.Is(err, full.ErrExists) {
				return fail(keyWorkdirFetch)
			}
			ownRules = true
		} else {
			rulesFP = full.RulesFingerprint(st.rules)
		}
	}
	text, git := "change.workdir.no_git.done", "false"
	if st.gitPath != "" {
		if err := e.kit.gitCommit(ctx, st.gitPath, dir, commitMsg); err != nil {
			text = "change.workdir.git_failed.done"
		} else {
			text, git = "change.workdir.done", "true"
		}
	}
	if ownRules {
		text = map[string]string{
			"change.workdir.done":            "change.workdir.own_rules.done",
			"change.workdir.no_git.done":     "change.workdir.own_rules_no_git.done",
			"change.workdir.git_failed.done": "change.workdir.own_rules_git_failed.done",
		}[text]
	}
	jparams := map[string]string{"folder": dir, "git": git}
	if len(own) > 0 {
		// Home Assistant's own file with a name the program writes itself was not copied:
		// said in the result row and kept in the journal entry
		sort.Strings(own)
		jparams["skipped"] = strings.Join(own, ", ")
		jparams["undo_note"] = noteConfigOwnFiles
	}
	jid, err := e.appendEntry(e.newEntry(r.base, kindWorkdir, dir, text, jparams,
		map[string]string{"path": dir, "created": boolStr(created), "rules_fp": rulesFP}), func(d *state.Data) {
		// a folder made again: the record of the earlier deletion is history now, not current
		for i := range d.Journal[:len(d.Journal)-1] {
			if x := &d.Journal[i]; x.Kind == kindWorkdirDeleted && !x.Undone && filepath.Clean(x.Undo["path"]) == dir {
				markIn(d, x.ID, noteFolderAgain)
			}
		}
	})
	if err != nil {
		if !created {
			// the folder was there (empty) before: the copy stays, unrecorded
			return "", &Error{Key: keyWorkdirUnrecorded, Status: http.StatusInternalServerError}
		}
		if rerr := os.RemoveAll(dir); rerr != nil {
			return "", errComp(keyCompWorkdir)
		}
		return "", errStateWriteReverted()
	}
	r.results[r.current].Text = text
	if len(own) > 0 {
		r.results[r.current].Params["skipped"] = jparams["skipped"]
		r.results[r.current].Params["undo_note"] = noteConfigOwnFiles
	}
	return jid, nil
}

// rulesRow adds the row for the house rules of a working folder this program
// made in an earlier run, when the rules there are not the current ones. It
// reports false (and adds nothing) when there is nothing to do, so the plain
// "kept as it is" row is used. AGENTS.md is replaced only when it is exactly
// what the program wrote (its fingerprint is in the journal entry); a file
// that may have been changed, or that an older build wrote without a
// fingerprint, is never overwritten: the new text is saved as AGENTS.new.md.
// A file the program wrote (fingerprint recorded) and the person changed is
// kept and stays the rules the assistant follows (RulesKeepEdited); the
// recorded fingerprint of the program's text is left as it is.
func (e *Engine) rulesRow(rows *[]plannedChange, st *fullSetup, wj state.Entry) bool {
	if st.rules == "" {
		return false
	}
	act, err := full.RulesPlan(st.workdir, st.rules, wj.Undo["rules_fp"], st.legacyRules)
	if err != nil || act == full.RulesKeep {
		return false
	}
	text := map[full.RulesAction]string{
		full.RulesAdd:        "change.workdir.rules_add",
		full.RulesReplace:    "change.workdir.rules_replace",
		full.RulesSideFile:   "change.workdir.rules_side",
		full.RulesKeepEdited: "change.workdir.rules_kept_edited",
	}[act]
	*rows = append(*rows, plannedChange{
		change: api.Change{Kind: api.ChangeWorkdir, Target: st.workdir, Text: text + ".plan",
			Params: map[string]string{"folder": st.workdir, "side": full.RulesSideTargetFor(st.workdir, st.rules, wj.Undo["rules_fp"], st.legacyRules)}},
		done: text + ".done",
		run: func(ctx context.Context, r *applyRun) (string, error) {
			return e.runRules(r, wj)
		},
	})
	return true
}

// runRules does what rulesRow planned, deciding again from the file as it is now.
func (e *Engine) runRules(r *applyRun, wj state.Entry) (string, error) {
	st := r.full.setup
	act, side, err := full.RulesApply(st.workdir, st.rules, wj.Undo["rules_fp"], st.legacyRules, st.withClaude)
	if err != nil {
		return "", &Error{Key: keyRulesFailed, Status: http.StatusInternalServerError, Params: map[string]string{"folder": st.workdir}}
	}
	text := map[full.RulesAction]string{
		full.RulesKeep:       "change.workdir.earlier.done",
		full.RulesAdd:        "change.workdir.rules_add.done",
		full.RulesReplace:    "change.workdir.rules_replace.done",
		full.RulesSideFile:   "change.workdir.rules_side.done",
		full.RulesKeepEdited: "change.workdir.rules_kept_edited.done",
	}[act]
	// RulesKeepEdited and RulesSideFile keep the recorded fingerprint: it is
	// the program's own text, so a later run still knows the file was once the program's
	fp := wj.Undo["rules_fp"]
	if act == full.RulesAdd || act == full.RulesReplace || act == full.RulesKeep && fp == "" {
		fp = full.RulesFingerprint(st.rules)
	}
	_ = e.store.Update(func(d *state.Data) {
		for i := range d.Journal {
			j := &d.Journal[i]
			if j.ID != wj.ID || j.Undone {
				continue
			}
			j.Undo["rules_fp"] = fp
			if act == full.RulesSideFile || act == full.RulesKeepEdited {
				j.Text = text
				j.Params["side"] = side
			}
		}
	})
	e.recordHelperFPs(st, wj)
	r.results[r.current].Text = text
	return wj.ID, nil
}

// recordRulesFP: the rules file is exactly the current text and no fingerprint
// is kept for the folder yet (an older build): keep it now, so that the next
// change of the rules replaces the file instead of making a side file.
func (e *Engine) recordRulesFP(st *fullSetup, wj state.Entry) {
	if st.rules == "" || wj.Undo["rules_fp"] != "" {
		return
	}
	b, err := os.ReadFile(filepath.Join(st.workdir, "AGENTS.md"))
	if err != nil || string(b) != st.rules {
		return
	}
	fp := full.RulesFingerprint(st.rules)
	_ = e.store.Update(func(d *state.Data) {
		for i := range d.Journal {
			if j := &d.Journal[i]; j.ID == wj.ID && !j.Undone && j.Undo["rules_fp"] == "" {
				j.Undo["rules_fp"] = fp
			}
		}
	})
}

func orDefault(s, d string) string {
	if s == "" {
		return d
	}
	return s
}
