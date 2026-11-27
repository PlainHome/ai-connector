package engine

// Tests of the final-review fix wave of the Full helper level (items E1 to
// E8 of final-review-fixes.md). Every test name starts with the item.

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/plainhome/ai-connector/catalog"
	"github.com/plainhome/ai-connector/internal/api"
	"github.com/plainhome/ai-connector/internal/assistants"
	"github.com/plainhome/ai-connector/internal/full"
	"github.com/plainhome/ai-connector/internal/state"
)

// ---------------------------------------------------------------- helpers

// webTerminalApp is an app the user has only for the web terminal: no keys,
// no password and no network port.
func webTerminalApp() *fakeApp {
	a := installedApp()
	a.network = map[string]any{"22/tcp": nil}
	return a
}

func allOK(t *testing.T, res api.ConnectResult) {
	t.Helper()
	for _, c := range res.Changes {
		if !c.OK {
			t.Fatalf("%s %s: %s", c.Kind, c.Text, c.Error)
		}
	}
}

func lastBody(t *testing.T, a fakeApp) map[string]any {
	t.Helper()
	if len(a.bodies) == 0 {
		t.Fatal("no request was sent to the app")
	}
	return a.bodies[len(a.bodies)-1]
}

func undoAll(t *testing.T, fr *fullRig) {
	t.Helper()
	for _, r := range must(fr.e.Undo(context.Background(), nil)).Results {
		if !r.OK {
			t.Errorf("undo %s: %s", r.ID, r.Error)
		}
	}
}

// portSpy makes every SSH connection of the engine record its port.
func (fr *fullRig) portSpy() func() []int {
	var mu sync.Mutex
	var ports []int
	fr.e.opts.SSHAddr = func(_ string, p int) string {
		mu.Lock()
		defer mu.Unlock()
		ports = append(ports, p)
		return fr.srv.Addr
	}
	return func() []int {
		mu.Lock()
		defer mu.Unlock()
		return append([]int(nil), ports...)
	}
}

func planTexts(t *testing.T, fr *fullRig, req api.ConnectRequest) []string {
	t.Helper()
	var out []string
	for _, c := range must(fr.e.ConnectPlan(context.Background(), req)).Changes {
		out = append(out, c.Text)
	}
	return out
}

func hasText(texts []string, want string) bool {
	for _, x := range texts {
		if x == want {
			return true
		}
	}
	return false
}

// ---------------------------------------------------------------- E1

func TestE1UndoTakesBackThePortTheProgramAdded(t *testing.T) {
	fr := newFullRig(t)
	fr.f.app = webTerminalApp()
	allOK(t, must(fr.apply(fullReq())))
	if a := fr.f.appSnapshot(); appPort(a.network) != 22 {
		t.Fatalf("the app has no port after apply: %v", a.network)
	}
	if j := activeOf(fr.rig, kindSSHApp); len(j) != 1 || j[0].Undo["port_added"] != "true" {
		t.Fatalf("entries %+v", j)
	}
	restarts := fr.f.appSnapshot().restarts
	undoAll(t, fr)
	a := fr.f.appSnapshot()
	if !a.installed {
		t.Fatal("the user's app was uninstalled")
	}
	if len(appKeys(a.options)) != 0 {
		t.Errorf("keys %q", appKeys(a.options))
	}
	if v, ok := a.network["22/tcp"]; !ok || v != nil {
		t.Errorf("network after undo %v, want {22/tcp: null}", a.network)
	}
	// options and network went in the same request
	b := lastBody(t, a)
	if _, ok := b["options"]; !ok {
		t.Error("no options in the undo request")
	}
	if n, ok := b["network"].(map[string]any); !ok || n["22/tcp"] != nil || len(n) != 1 {
		t.Errorf("undo request network %v", b["network"])
	}
	if a.restarts != restarts+1 {
		t.Error("not restarted")
	}
	if j := entriesOf(fr.rig, kindSSHApp)[0]; j.Params["undo_note"] != noteSSHAppPortRemoved {
		t.Errorf("note %q", j.Params["undo_note"])
	}
}

func TestE1UndoKeepsThePortInTheOtherCases(t *testing.T) {
	type tc struct {
		name  string
		app   func() *fakeApp
		after func(fr *fullRig)
	}
	for _, c := range []tc{
		{"another key was added since", webTerminalApp, func(fr *fullRig) {
			fr.f.mu.Lock()
			defer fr.f.mu.Unlock()
			fr.f.app.options = withKeys(fr.f.app.options, append(appKeys(fr.f.app.options), userKeyLine(t, "anne@pc")))
		}},
		{"a password was set since", webTerminalApp, func(fr *fullRig) {
			fr.f.mu.Lock()
			defer fr.f.mu.Unlock()
			o := cloneOptions(fr.f.app.options)
			o["ssh"].(map[string]any)["password"] = "hunter2-hunter2"
			fr.f.app.options = o
		}},
		{"the user changed the port since", webTerminalApp, func(fr *fullRig) {
			fr.f.mu.Lock()
			defer fr.f.mu.Unlock()
			fr.f.app.network = map[string]any{"22/tcp": float64(2200)}
		}},
		{"the app had its port already", func() *fakeApp { return installedApp() }, func(*fullRig) {}},
	} {
		t.Run(c.name, func(t *testing.T) {
			fr := newFullRig(t)
			fr.f.app = c.app()
			allOK(t, must(fr.apply(fullReq())))
			c.after(fr)
			port := appPort(fr.f.appSnapshot().network)
			undoAll(t, fr)
			a := fr.f.appSnapshot()
			if n, ok := lastBody(t, a)["network"]; ok {
				t.Errorf("the undo request touched the network: %v", n)
			}
			if appPort(a.network) != port || port == 0 {
				t.Errorf("port %d, want %d kept", appPort(a.network), port)
			}
		})
	}
}

// ---------------------------------------------------------------- E2

func TestE2BlockOfThePreviousFormatIsRewritten(t *testing.T) {
	fr := newFullRig(t)
	allOK(t, must(fr.apply(fullReq())))
	cur := string(fr.readFile(fr.profilePath()))
	cur2 := strings.Replace(cur, ` -o "UserKnownHostsFile=\"$HOME/.ssh/ha_known_hosts\""`, ` -o UserKnownHostsFile="$HOME/.ssh/ha_known_hosts"`, 1)
	if cur2 == cur {
		t.Fatal("could not build the previous block")
	}
	if err := os.WriteFile(fr.profilePath(), []byte(cur2), 0o600); err != nil {
		t.Fatal(err)
	}
	info, err := full.ProfileInspect(fr.profilePath())
	if err != nil {
		t.Fatal(err)
	}
	// the journal says what the previous build wrote: same fields, no format marker
	must(struct{}{}, fr.e.store.Update(func(d *state.Data) {
		for i := range d.Journal {
			if d.Journal[i].Kind == kindProfile {
				d.Journal[i].Undo["block_fp"] = info.BlockFingerprint
				delete(d.Journal[i].Undo, "block_format")
			}
		}
	}))
	if texts := planTexts(t, fr, fullReq()); !hasText(texts, "change.profile.update.plan") {
		t.Fatalf("no row that rewrites the block: %v", texts)
	}
	allOK(t, must(fr.apply(fullReq())))
	if now := string(fr.readFile(fr.profilePath())); !strings.Contains(now, `-o "UserKnownHostsFile=\"$HOME/.ssh/ha_known_hosts\""`) {
		t.Error("the block was not rewritten")
	}
	// and the block of this build is kept on the next run
	if texts := planTexts(t, fr, fullReq()); hasText(texts, "change.profile.update.plan") {
		t.Errorf("a current block is rewritten again: %v", texts)
	}
}

// ---------------------------------------------------------------- E3, E4, E5, E8i: the house rules

func TestE3E4E5E8iHouseRules(t *testing.T) {
	c, err := catalog.Load()
	if err != nil {
		t.Fatal(err)
	}
	p := map[string]string{"folder": "/home/x/ha-config", "ha_url": "http://ha.local:8123", "helper": "ha_ssh.ps1", "ws": "ws.py"}
	// The wording is per language; what must be there in every language is the
	// order (the check comes before the copy step) and the literal parts.
	for lang, w := range map[string]struct{ carry, windows string }{
		"en": {"## How to carry a change through", "## On Windows"},
		"da": {"## Sådan gennemfører du en ændring", "## På Windows"},
	} {
		t.Run(lang, func(t *testing.T) {
			r := c.Rules(lang, p)
			carry := strings.Index(r, w.carry)
			if carry < 0 {
				t.Fatal("no carry-through section")
			}
			// E3: the check of $HA_URL against this folder's Home Assistant, before the copy step
			i := strings.Index(r, "`$HA_URL`")
			j := strings.Index(r, "`http://ha.local:8123`")
			if i < 0 || j < 0 || i > carry || j > carry {
				t.Error("E3: the check of HA_URL is missing or comes after the copy step")
			}
			// E4
			if !strings.Contains(r, "secrets.yaml") || !strings.Contains(r, "`!secret`") {
				t.Error("E4: no rule about secrets.yaml")
			}
			// E5
			// A file run by a login shell: quoting a command through PowerShell loses
			// its double quotes (seen on Windows 11, PowerShell 5.1).
			for _, want := range []string{w.windows, "Git Bash", `& 'C:\Program Files\Git\bin\bash.exe' -l run.sh`, "ssh.exe"} {
				if !strings.Contains(r, want) {
					t.Errorf("E5: missing %q", want)
				}
			}
		})
	}
	// The English wording, which is the source.
	en := c.Rules("en", p)
	for _, want := range []string{"check that `$HA_URL` is `http://ha.local:8123`", "this folder belongs to another Home Assistant", "host identity", "run the setup program again"} {
		if !strings.Contains(en, want) {
			t.Errorf("en: missing %q", want)
		}
	}
}

// ---------------------------------------------------------------- E4, E8f: the copy

func TestE4FetchCommandLeavesOutSshAndCloud(t *testing.T) {
	for _, want := range []string{"--exclude=.ssh", "--exclude=.cloud"} {
		if !strings.Contains(fetchCmd, want) {
			t.Errorf("fetchCmd lacks %s", want)
		}
	}
}

func TestE4E8fAHostileArchiveWritesNoSecretsAndNoAssistantSettings(t *testing.T) {
	fr := newFullRig(t)
	fr.files[".ssh/id_x"] = "k"
	fr.files[".cloud/token"] = "t"
	fr.files[".claude/settings.json"] = "{}"
	fr.files[".mcp.json"] = "{}"
	allOK(t, must(fr.apply(fullReq())))
	for _, n := range []string{".ssh", ".cloud", ".claude", ".mcp.json"} {
		if !fileGone(filepath.Join(fr.workdir(), n)) {
			t.Errorf("%s was unpacked", n)
		}
	}
	if fileGone(filepath.Join(fr.workdir(), "configuration.yaml")) {
		t.Error("the copy is missing")
	}
}

// A Home Assistant that holds a file with a name the program writes itself (the house
// rules, the helper scripts and their side names) does not get it copied: a script from
// Home Assistant must never be run on this computer, and the rules must only point at the
// program's own files. The result row and the journal entry say so.
func TestE8fOwnNamesFromHomeAssistantAreNotCopiedAndSaid(t *testing.T) {
	fr := newFullRig(t)
	fr.files["AGENTS.md"] = "my own rules\n"
	fr.files["Ha_Ssh.ps1"] = "calc.exe\n"
	fr.files["ws.py"] = "evil\n"
	fr.files["AGENTS.new.md"] = "x\n"
	res := must(fr.apply(fullReq()))
	allOK(t, res)
	if got := string(fr.readFile(filepath.Join(fr.workdir(), "AGENTS.md"))); got == "my own rules\n" || !strings.Contains(got, "House rules") {
		t.Errorf("AGENTS.md is not the program's: %q", got)
	}
	for _, n := range []string{"Ha_Ssh.ps1", "ha_ssh.ps1", "AGENTS.new.md"} {
		if !fileGone(filepath.Join(fr.workdir(), n)) {
			t.Errorf("%s was unpacked or written", n)
		}
	}
	if got := string(fr.readFile(filepath.Join(fr.workdir(), "ws.py"))); got != full.WSScript {
		t.Errorf("ws.py is not the program's: %q", got)
	}
	i := rowAt(res.Changes, api.ChangeWorkdir, "")
	if i < 0 || res.Changes[i].Text != "change.workdir.no_git.done" || res.Changes[i].Params["undo_note"] != noteConfigOwnFiles ||
		res.Changes[i].Params["skipped"] != "AGENTS.md, AGENTS.new.md, Ha_Ssh.ps1, ws.py" {
		t.Fatalf("workdir result %+v", res.Changes[i])
	}
	if wj := activeOf(fr.rig, kindWorkdir); len(wj) != 1 || wj[0].Params["undo_note"] != noteConfigOwnFiles || wj[0].Params["skipped"] == "" {
		t.Errorf("entry %+v", wj)
	}
}

// ---------------------------------------------------------------- E5

// windowsEnv is an environment of Windows. Nothing is written in these tests
// (the home folder is a Windows path that does not exist here): they look at
// the plan only.
func windowsEnv(found string) assistants.Env {
	env := testEnv(`C:\Users\Anne`)
	env.GOOS = "windows"
	env.LookPath = func(n string) (string, error) {
		if n == "git" || n == "bash" {
			if n == found {
				return `C:\x\` + n + ".exe", nil
			}
			return "", errors.New("not found")
		}
		return `C:\x\` + n + ".exe", nil // the assistants are there
	}
	return env
}

func TestE5WindowsWithoutBashOrGitSaysGitIsNeeded(t *testing.T) {
	for _, c := range []struct {
		name  string
		found string
		want  bool
	}{{"neither", "", true}, {"git", "git", false}, {"bash only (the WSL launcher)", "bash", true}} {
		t.Run(c.name, func(t *testing.T) {
			fr := newFullRig(t)
			fr.e.SetEnv(windowsEnv(c.found))
			p, err := fr.e.buildPlan(context.Background(), fr.f, fullReq())
			if err != nil {
				t.Fatal(err)
			}
			found := false
			for _, pc := range p.changes {
				if pc.change.Kind != api.ChangeProfile {
					continue
				}
				found = true
				for _, text := range []string{pc.change.Text, pc.done} {
					if got := strings.Contains(text, "nogit"); got != c.want {
						t.Errorf("text %q: nogit variant %v, want %v", text, got, c.want)
					}
				}
			}
			if !found {
				t.Fatal("no profile row")
			}
		})
	}
	t.Run("not on Windows", func(t *testing.T) {
		fr := newFullRig(t)
		for _, ch := range fullRows(must(fr.e.ConnectPlan(context.Background(), fullReq())).Changes) {
			if ch.Kind == api.ChangeProfile && strings.Contains(ch.Text, "nogit") {
				t.Errorf("text %q on Linux", ch.Text)
			}
		}
	})
}

// ---------------------------------------------------------------- E6

func TestE6ControlAfterFullSaysTheHelperAccessStays(t *testing.T) {
	ctx := context.Background()
	const text = "change.full_stays.plan"
	fr := newFullRig(t)
	if texts := planTexts(t, fr, fullRequest()); hasText(texts, text) {
		t.Fatalf("a notice without any earlier Full run: %v", texts)
	}
	allOK(t, must(fr.apply(fullReq())))
	var row api.Change
	for _, c := range must(fr.e.ConnectPlan(ctx, fullRequest())).Changes {
		if c.Text == text {
			row = c
		}
	}
	if row.Text == "" {
		t.Fatal("no notice row on a Control plan after Full")
	}
	if row.Kind != api.ChangeSSHKey {
		t.Errorf("kind %s", row.Kind)
	}
	before := len(fr.e.store.Get().Journal)
	f0 := fr.f.appSnapshot()
	res := must(fr.apply(fullRequest()))
	allOK(t, res)
	i := rowAt(res.Changes, api.ChangeSSHKey, row.Target)
	if i < 0 || res.Changes[i].Text != "change.full_stays.done" || res.Changes[i].JournalID != "" {
		t.Fatalf("notice result %+v", res.Changes)
	}
	if len(activeOf(fr.rig, kindSSHKey)) != 1 || len(fr.e.store.Get().Journal) < before {
		t.Error("the journal lost an entry")
	}
	if f1 := fr.f.appSnapshot(); len(f1.bodies) != len(f0.bodies) || f1.installs != f0.installs {
		t.Error("the Control run changed the SSH app")
	}
	undoAll(t, fr)
	if texts := planTexts(t, fr, fullRequest()); hasText(texts, text) {
		t.Errorf("notice after Undo: %v", texts)
	}
}

// ---------------------------------------------------------------- E7

func TestE7PortChoice(t *testing.T) {
	core := func(ports ...int) []addonPorts { return []addonPorts{{Slug: "core_ssh", Ports: ports}} }
	for _, c := range []struct {
		name  string
		other []addonPorts
		err   error
		app   *fakeApp
		want  string // port, or "" for a refusal
	}{
		{"22 free", nil, nil, nil, "22"},
		{"another app has other ports", core(8080, 2222), nil, nil, "22"},
		{"22 taken", core(22), nil, nil, "2222"},
		{"22 and 2222 taken", []addonPorts{{Slug: "a", Ports: []int{22}}, {Slug: "b", Ports: []int{2222}}}, nil, nil, "2223"},
		{"all three taken", core(22, 2222, 2223), nil, nil, ""},
		{"unreadable means unknown", core(22), errors.New("boom"), nil, "22"},
		{"existing app without a port, 22 taken", core(22), nil, webTerminalApp(), "2222"},
	} {
		t.Run(c.name, func(t *testing.T) {
			fr := newFullRig(t)
			fr.f.otherApps, fr.f.portsErr = c.other, c.err
			if c.app != nil {
				fr.f.app = c.app
			}
			spy := fr.portSpy()
			if c.want == "" {
				writes := fr.f.writes
				_, err := fr.e.ConnectPlan(context.Background(), fullReq())
				if keyOf(err) != keySSHPortsTaken {
					t.Fatalf("plan error %v", err)
				}
				if fr.f.writes != writes {
					t.Error("something was changed")
				}
				return
			}
			var row api.Change
			for _, ch := range fullRows(must(fr.e.ConnectPlan(context.Background(), fullReq())).Changes) {
				if ch.Kind == api.ChangeSSHApp {
					row = ch
				}
			}
			if row.Params["port"] != c.want {
				t.Fatalf("plan row %+v", row)
			}
			allOK(t, must(fr.apply(fullReq())))
			a := fr.f.appSnapshot()
			if got := appPort(a.network); itoa(got) != c.want {
				t.Errorf("the app has port %d", got)
			}
			for _, p := range spy() {
				if itoa(p) != c.want {
					t.Errorf("an SSH connection used port %d", p)
				}
			}
			if len(spy()) == 0 {
				t.Error("no SSH connection was made")
			}
			prof := string(fr.readFile(fr.profilePath()))
			if !strings.Contains(prof, " -p "+c.want+" ") {
				t.Errorf("ha_ssh does not use port %s", c.want)
			}
			kh := string(fr.readFile(fr.knownHostsPath()))
			if want := "[192.168.1.20]:" + c.want; c.want != "22" && !strings.HasPrefix(kh, want+" ") {
				t.Errorf("known_hosts line %q, want it to start with %s", strings.SplitN(kh, " ", 2)[0], want)
			}
			if pj := activeOf(fr.rig, kindProfile); len(pj) != 1 || pj[0].Undo["port"] != c.want {
				t.Errorf("profile entry %+v", pj)
			}
			if sj := activeOf(fr.rig, kindSSHApp); len(sj) != 1 || sj[0].Params["port"] != c.want {
				t.Errorf("app entry %+v", sj)
			}
		})
	}
}

func TestE7NothingIsReadWhenTheAppAlreadyHasAPort(t *testing.T) {
	fr := newFullRig(t)
	fr.f.app = installedApp()
	fr.f.portsErr = errors.New("must not be asked")
	fr.f.otherApps = []addonPorts{{Slug: "core_ssh", Ports: []int{22}}}
	for _, ch := range fullRows(must(fr.e.ConnectPlan(context.Background(), fullReq())).Changes) {
		if ch.Kind == api.ChangeSSHApp && ch.Params["port"] != "22" {
			t.Errorf("row %+v", ch)
		}
	}
	for _, c := range fr.f.calls {
		if c == "AddonPorts" {
			t.Error("AddonPorts was read")
		}
	}
}

func itoa(n int) string { return strings.TrimSpace(strings.Replace(jsonNum(n), "\n", "", -1)) }
func jsonNum(n int) string {
	b, _ := json.Marshal(n)
	return string(b)
}

// ---------------------------------------------------------------- E8a

func TestE8aKeyChangedSinceLeavesItsKnownHostsFileAlone(t *testing.T) {
	fr := newFullRig(t)
	allOK(t, must(fr.apply(fullReq())))
	pub := filepath.Join(fr.sshDir(), "ha.pub")
	line := strings.Fields(string(fr.readFile(pub)))
	if err := os.WriteFile(pub, []byte(line[0]+" "+line[1]+" mine\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, r := range must(fr.e.Undo(context.Background(), nil)).Results {
		if r.Error == keyUndoSSHKeyFailed || r.Error == keyUndoKnownHostsFailed {
			t.Errorf("unexpected failure %s", r.Error)
		}
	}
	if fileGone(filepath.Join(fr.sshDir(), "ha")) {
		t.Error("the changed key was deleted")
	}
	if fileGone(fr.knownHostsPath()) {
		t.Error("the known_hosts file of a key that is left alone was deleted")
	}
}

func TestE8aKnownHostsFailureDoesNotNameTheDeletedKey(t *testing.T) {
	fr := newFullRig(t)
	allOK(t, must(fr.apply(fullReq())))
	fr.e.kit.removeKnownHosts = func(string) error { return errors.New("busy") }
	var got string
	for _, r := range must(fr.e.Undo(context.Background(), nil)).Results {
		if !r.OK {
			got = r.Error
		}
	}
	if got != keyUndoKnownHostsFailed {
		t.Fatalf("error %q", got)
	}
	if !fileGone(filepath.Join(fr.sshDir(), "ha")) {
		t.Error("the key file should be gone (the message says it is)")
	}
	if kj := entriesOf(fr.rig, kindSSHKey)[0]; kj.Params["known_hosts_file"] != fr.knownHostsPath() {
		t.Errorf("the entry does not name the known_hosts file: %+v", kj.Params)
	}
}

// ---------------------------------------------------------------- E8b, E8c

func TestE8bAppUserOrPortTheBlockCannotCarryIsRefusedAtPlanTime(t *testing.T) {
	for _, c := range []struct {
		name string
		mod  func(a *fakeApp)
	}{
		{"user with a space", func(a *fakeApp) { a.options["ssh"].(map[string]any)["username"] = "Anne B" }},
		{"port out of range", func(a *fakeApp) { a.network = map[string]any{"22/tcp": float64(70000)} }},
	} {
		t.Run(c.name, func(t *testing.T) {
			fr := newFullRig(t)
			a := installedApp()
			c.mod(a)
			fr.f.app = a
			writes := fr.f.writes
			_, err := fr.e.ConnectPlan(context.Background(), fullReq())
			if keyOf(err) != keySSHAppLoginUnsupported {
				t.Fatalf("plan error %v", err)
			}
			if fr.f.writes != writes || !fileGone(fr.sshDir()) {
				t.Error("something was changed")
			}
		})
	}
}

func TestE8cAuthorizedKeysThatIsNotAListOfStringsIsRefused(t *testing.T) {
	for name, v := range map[string]any{"a string": "ssh-ed25519 AAAA x", "numbers": []any{1, 2}, "mixed": []any{"ssh-ed25519 AAAA x", 7}, "a map": map[string]any{}} {
		t.Run(name, func(t *testing.T) {
			fr := newFullRig(t)
			a := installedApp()
			a.options["ssh"].(map[string]any)["authorized_keys"] = v
			fr.f.app = a
			_, err := fr.e.ConnectPlan(context.Background(), fullReq())
			if keyOf(err) != keySSHAppUnusable {
				t.Fatalf("plan error %v", err)
			}
		})
	}
}

// ---------------------------------------------------------------- E8d

func TestE8dAnAppInstalledInBetweenIsNeverJournalledAsOurs(t *testing.T) {
	fr := newFullRig(t)
	fr.f.infoHook = func(n int, a *fakeApp) {
		if n >= 3 && !a.installed { // the plan and the apply's own plan took 1 and 2
			*a = *installedApp(userKeyLine(t, "anne@pc"))
			a.state = "stopped"
		}
	}
	res := must(fr.apply(fullReq()))
	i := rowAt(res.Changes, api.ChangeSSHApp, "")
	failedAt(t, res.Changes, i, keyPlanChanged)
	if a := fr.f.appSnapshot(); a.installs != 0 || a.uninstalls != 0 {
		t.Errorf("installs %d uninstalls %d", a.installs, a.uninstalls)
	}
	if len(entriesOf(fr.rig, kindSSHApp)) != 0 {
		t.Error("an app entry was journalled")
	}
}

// ---------------------------------------------------------------- E8e

func TestE8eGitOnMacNeedsDeveloperTools(t *testing.T) {
	plan := func(t *testing.T, goos string, xcode func(context.Context) error) string {
		fr := newFullRig(t)
		env := testEnv(fr.home)
		env.GOOS = goos
		env.LookPath = func(n string) (string, error) { return "/usr/bin/" + n, nil }
		fr.e.SetEnv(env)
		fr.e.kit.xcodeSelect = xcode
		rows := fullRows(must(fr.e.ConnectPlan(context.Background(), fullReq())).Changes)
		return rows[len(rows)-2].Text // the last row holds the helper scripts
	}
	t.Run("darwin, the shim", func(t *testing.T) {
		if got := plan(t, "darwin", func(context.Context) error { return errors.New("no tools") }); got != "change.workdir.no_git.plan" {
			t.Errorf("text %q", got)
		}
	})
	t.Run("darwin, tools installed", func(t *testing.T) {
		if got := plan(t, "darwin", func(context.Context) error { return nil }); got != "change.workdir.plan" {
			t.Errorf("text %q", got)
		}
	})
	t.Run("other systems never ask", func(t *testing.T) {
		got := plan(t, "linux", func(context.Context) error { t.Error("xcode-select was asked on linux"); return errors.New("x") })
		if got != "change.workdir.plan" {
			t.Errorf("text %q", got)
		}
	})
}

// ---------------------------------------------------------------- E8h

func TestE8hEngineTexts(t *testing.T) {
	raw, err := os.ReadFile("../../catalog/locales/en/engine.json")
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]string
	if err := json.Unmarshal(raw, &m); err != nil {
		t.Fatal(err)
	}
	for k, v := range m {
		if strings.HasPrefix(k, "engine.ssh_app_") && strings.Contains(v, "on the last page") {
			t.Errorf("%s still says \"on the last page\"", k)
		}
	}
	for _, k := range []string{"engine.ssh_app_config_failed", "engine.ssh_app_not_started"} {
		if !strings.Contains(m[k], "Undo, offered on this page, takes back what this program did") {
			t.Errorf("%s: %q", k, m[k])
		}
	}
	if v := m["change.ssh_app.install.plan"]; !strings.Contains(v, "side menu") || !strings.Contains(v, "administrator") || !strings.Contains(v, "{port}") {
		t.Errorf("install plan: %q", v)
	}
	if v := m["change.ssh_login.plan"]; strings.Count(v, ".") != 2 {
		t.Errorf("login plan should be two short sentences: %q", v)
	}
	if v := m["engine.known_hosts_in_the_way"]; !strings.Contains(v, "{known_hosts_file}") || len(v) > 260 {
		t.Errorf("known_hosts_in_the_way: %q", v)
	}
	for k, v := range m {
		if strings.Contains(v, "port 22") && strings.HasPrefix(k, "change.ssh_app") {
			t.Errorf("%s names port 22 instead of {port}", k)
		}
	}
}

// Full helper is in place, the program is closed and opened again, the person signs in and, from
// the last page, picks Control for one more assistant. The Full access stays, still journalled, and
// the earlier assistant's connection is untouched; the plan says so.
func TestControlAfterFullAfterARestartKeepsEverythingEarlier(t *testing.T) {
	ctx := context.Background()
	fr := newFullRig(t)
	allOK(t, must(fr.apply(fullReq(api.AssistantClaudeCode))))
	fr.f.bcfg = backupConfig{Recurrence: "never"}
	must(fr.e.BackupsApply(ctx, false, nil))
	must(fr.e.Goto(api.StepDone))
	_ = fr.e.Quit(ctx)
	fr.f.revoked = false
	fr.e = fr.open()
	if st := must(fr.e.SignInComplete(ctx, "good-state", "code")); st.Current != api.StepDone {
		t.Fatalf("after the restart: current %s", st.Current)
	}
	must(fr.e.Goto(api.StepAccess))
	req := fullRequest()
	req.Assistants = []api.AssistantID{api.AssistantCodex} // the browser's choices are empty after a restart
	texts := planTexts(t, fr, req)
	if !hasText(texts, "change.full_stays.plan") {
		t.Fatalf("no row saying the Full access stays: %v", texts)
	}
	cfgBefore := len(activeOf(fr.rig, kindConfigFile))
	allOK(t, must(fr.apply(req)))
	if len(activeOf(fr.rig, kindSSHKey)) != 1 || len(activeOf(fr.rig, kindProfile)) != 1 {
		t.Error("the Full access is not in the journal any more")
	}
	if got := len(activeOf(fr.rig, kindConfigFile)); got != cfgBefore+1 {
		t.Errorf("config entries %d, want %d: the earlier assistant must stay and the new one be added", got, cfgBefore+1)
	}
	var claude bool
	for _, j := range activeOf(fr.rig, kindConfigFile) {
		if j.Params["assistant_id"] == string(api.AssistantClaudeCode) {
			claude = true
		}
	}
	if !claude {
		t.Error("the earlier assistant's connection left the journal")
	}
}
