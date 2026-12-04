package engine

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/knownhosts"

	"github.com/plainhome/ai-connector/internal/api"
	"github.com/plainhome/ai-connector/internal/full"
	"github.com/plainhome/ai-connector/internal/haws"
	"github.com/plainhome/ai-connector/internal/sshx/sshtest"
	"github.com/plainhome/ai-connector/internal/state"
)

// ---------------------------------------------------------------- rig

// fullRig is a rig on Home Assistant OS with an in-process SSH server that
// plays the SSH app: it accepts the keys the fake app runs with, answers
// `ha core info` and streams a small configuration for the fetch.
type fullRig struct {
	*rig
	srv *sshtest.Server

	mu        sync.Mutex
	cmds      []string
	files     map[string]string
	breakTar  atomic.Bool
	rotate    atomic.Bool // a new host key after the login test
	refuseAll atomic.Bool // no key is accepted
	loginExit atomic.Int32
}

func newFullRig(t *testing.T) *fullRig {
	t.Helper()
	r := newRig(t)
	r.f = newFakeHAOS()
	fr := &fullRig{rig: r, files: map[string]string{
		"configuration.yaml":         "homeassistant:\n  name: Home\n",
		"automations.yaml":           "[]\n",
		"packages/lights.yaml":       "light: []\n",
		"custom_components/x/a.json": "{}\n",
	}}
	fr.srv = sshtest.Start(t, fr.authorized, fr.exec)
	r.e.opts.SSHAddr = func(string, int) string { return fr.srv.Addr }
	r.e.opts.Rules = func(lang string, p map[string]string) string {
		return "# House rules (" + lang + ")\nFolder: " + p["folder"] + "\nHome Assistant: " + p["ha_url"] + "\n"
	}
	r.e.waits = fullWaits{appPoll: 5 * time.Millisecond, appMax: 100 * time.Millisecond, sshStep: 10 * time.Millisecond,
		sshMax: 300 * time.Millisecond, authMax: 100 * time.Millisecond}
	r.toConnect()
	return fr
}

func (fr *fullRig) authorized() []ssh.PublicKey {
	if fr.refuseAll.Load() {
		return nil
	}
	var out []ssh.PublicKey
	for _, l := range fr.f.liveKeys() {
		if pk, _, _, _, err := ssh.ParseAuthorizedKey([]byte(l)); err == nil {
			out = append(out, pk)
		}
	}
	return out
}

func (fr *fullRig) exec(cmd string, w io.Writer) int {
	fr.mu.Lock()
	fr.cmds = append(fr.cmds, cmd)
	files := fr.files
	fr.mu.Unlock()
	switch cmd {
	case loginCmd:
		if fr.rotate.Load() {
			fr.srv.Rotate()
		}
		_, _ = io.WriteString(w, "arch: amd64\nversion: 2026.11.2\n")
		return int(fr.loginExit.Load())
	case fetchCmd:
		b := tarGz(fr.t, files)
		if fr.breakTar.Load() {
			b = b[:len(b)/2]
		}
		_, _ = w.Write(b)
		return 0
	}
	return 127
}

func (fr *fullRig) commands() []string {
	fr.mu.Lock()
	defer fr.mu.Unlock()
	return append([]string(nil), fr.cmds...)
}

func tarGz(t testing.TB, files map[string]string) []byte {
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	names := make([]string, 0, len(files))
	for n := range files {
		names = append(names, n)
	}
	slices.Sort(names)
	for _, n := range names {
		c := files[n]
		if err := tw.WriteHeader(&tar.Header{Name: "./" + n, Mode: 0o644, Size: int64(len(c)), Typeflag: tar.TypeReg}); err != nil {
			t.Fatal(err)
		}
		_, _ = tw.Write([]byte(c))
	}
	// pad with incompressible data so a cut stream breaks inside the files
	pad := make([]byte, 64<<10)
	_, _ = rand.Read(pad)
	_ = tw.WriteHeader(&tar.Header{Name: "./www/pad.bin", Mode: 0o644, Size: int64(len(pad)), Typeflag: tar.TypeReg})
	_, _ = tw.Write(pad)
	_ = tw.Close()
	_ = gz.Close()
	return buf.Bytes()
}

func fullReq(ids ...api.AssistantID) api.ConnectRequest {
	r := fullRequest()
	if len(ids) > 0 {
		r.Assistants = ids
	}
	r.Level, r.ConfirmFull = api.LevelFull, true
	return r
}

func (r *rig) sshDir() string      { return filepath.Join(r.home, ".ssh") }
func (r *rig) profilePath() string { return filepath.Join(r.home, ".profile") }
func (r *rig) workdir() string     { return filepath.Join(r.home, "ha-config") }

// snapshot is every file under dir: path -> mode and content.
func snapshot(t *testing.T, dir string) map[string]string {
	t.Helper()
	out := map[string]string{}
	_ = filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		fi, _ := os.Lstat(p)
		v := fi.Mode().String()
		if fi.Mode().IsRegular() {
			b, _ := os.ReadFile(p)
			v += ":" + string(b)
		}
		out[p] = v
		return nil
	})
	return out
}

func sameSnapshot(t *testing.T, a, b map[string]string) {
	t.Helper()
	for k, v := range a {
		if b[k] != v {
			t.Errorf("changed or gone: %s", k)
		}
	}
	for k := range b {
		if _, ok := a[k]; !ok {
			t.Errorf("new: %s", k)
		}
	}
}

func keyOf(err error) string {
	var ee *Error
	if errors.As(err, &ee) {
		return ee.Key
	}
	if err == nil {
		return ""
	}
	return "not an *Error: " + err.Error()
}

// fullRows are the rows of the Full level (after the Control rows).
func fullRows(cs []api.Change) []api.Change {
	var out []api.Change
	for _, c := range cs {
		switch c.Kind {
		case api.ChangeSSHKey, api.ChangeSSHApp, api.ChangeSSHLogin, api.ChangeProfile, api.ChangeWorkdir:
			out = append(out, c)
		case api.ChangeToken:
			if c.Target == shellTarget {
				out = append(out, c)
			}
		}
	}
	return out
}

func kindsOf(cs []api.Change) []string {
	var out []string
	for _, c := range cs {
		out = append(out, string(c.Kind))
	}
	return out
}

func entriesOf(r *rig, kind string) []state.Entry {
	var out []state.Entry
	for _, j := range r.e.store.Get().Journal {
		if j.Kind == kind {
			out = append(out, j)
		}
	}
	return out
}

func activeOf(r *rig, kind string) []state.Entry {
	var out []state.Entry
	for _, j := range entriesOf(r, kind) {
		if !j.Undone {
			out = append(out, j)
		}
	}
	return out
}

func (f *fakeHA) shellToken(name string) (id, value string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for v, tid := range f.values {
		if t, ok := f.tokens[tid]; ok && t.ClientName == name {
			return tid, v
		}
	}
	return "", ""
}

func (f *fakeHA) appSnapshot() fakeApp {
	f.mu.Lock()
	defer f.mu.Unlock()
	a := *f.app
	a.options = cloneOptions(f.app.options)
	a.network = cloneOptions(f.app.network)
	return a
}

func userKeyLine(t *testing.T, comment string) string {
	pub, _, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	pk, _ := ssh.NewPublicKey(pub)
	return strings.TrimSpace(string(ssh.MarshalAuthorizedKey(pk))) + " " + comment
}

func ourLine(t *testing.T, r *rig, name string) string {
	t.Helper()
	return strings.TrimSpace(string(r.readFile(filepath.Join(r.sshDir(), name+".pub"))))
}

// rowAt is the index of the first result of kind (and target, if given).
func rowAt(res []api.AppliedChange, kind api.ChangeKind, target string) int {
	for i, c := range res {
		if c.Kind == kind && (target == "" || c.Target == target) {
			return i
		}
	}
	return -1
}

// failedAt: rows before i ok, row i failed with key, rows after it not attempted.
func failedAt(t *testing.T, res []api.AppliedChange, i int, key string) {
	t.Helper()
	if i < 0 {
		t.Fatal("row not found")
	}
	for k, c := range res {
		switch {
		case k < i && !c.OK && c.Error != keyTokenRolledBack: // a token taken back with the failing write
			t.Errorf("row %d (%s) before the failure: %s", k, c.Kind, c.Error)
		case k == i && (c.OK || c.Error != key):
			t.Errorf("row %d (%s): ok=%v error %q, want %q", k, c.Kind, c.OK, c.Error, key)
		case k > i && (c.OK || c.Error != keyNotAttempted):
			t.Errorf("row %d (%s) after the failure: ok=%v error %q", k, c.Kind, c.OK, c.Error)
		}
	}
}

// ---------------------------------------------------------------- step 1: refusals

// storePlainSuffix records a stored suffix "" for this Home Assistant with no
// journal entry behind it (what a plan alone used to leave). The stored suffix
// is re-checked: a foreign item under the plain names leads to a new suffix,
// never to a refusal and never to an overwrite (design 5.18 rules 1-2).
func storePlainSuffix(fr *fullRig) {
	_ = fr.e.store.Update(func(d *state.Data) {
		if d.Suffixes == nil {
			d.Suffixes = map[string]string{}
		}
		d.Suffixes[testBase] = ""
	})
}

func TestFullRefusalsChangeNothing(t *testing.T) {
	ctx := context.Background()
	cases := []struct {
		name  string
		setup func(fr *fullRig)
		req   func() api.ConnectRequest
		key   string
	}{
		{"no supervisor in the facts", func(fr *fullRig) {
			fr.f.app = nil
			fr.e.mu.Lock()
			fr.e.facts.HasSupervisor = false
			fr.e.mu.Unlock()
		}, func() api.ConnectRequest { return fullReq() }, keyFullNeedsSupervisor},
		{"facts say no Supervisor", func(fr *fullRig) {
			fr.e.mu.Lock()
			fr.e.facts.HasSupervisor = false
			fr.e.mu.Unlock()
		}, func() api.ConnectRequest { return fullReq() }, keyFullNeedsSupervisor},
		{"Supervisor answers unknown_command", func(fr *fullRig) { fr.f.app = nil }, func() api.ConnectRequest { return fullReq() }, keyFullNeedsSupervisor},
		{"not confirmed", func(*fullRig) {}, func() api.ConnectRequest { q := fullReq(); q.ConfirmFull = false; return q }, keyFullNotConfirmed},
		{"unknown level", func(*fullRig) {}, func() api.ConnectRequest { q := fullReq(); q.Level = "root"; return q }, keyBadInput},
		{"app not in the store", func(fr *fullRig) { fr.f.app.inStore = false }, func() api.ConnectRequest { return fullReq() }, keySSHAppNotInStore},
		{"damaged profile block", func(fr *fullRig) {
			_ = os.WriteFile(fr.profilePath(), []byte("export A=1\n# >>> plainhome-ai-connector (managed)\nexport HA_TOKEN=\"x\"\n"), 0o644)
		}, func() api.ConnectRequest { return fullReq() }, keyProfileDamaged},
		{"profile is a link", func(fr *fullRig) {
			_ = os.WriteFile(filepath.Join(fr.home, "real-profile"), []byte("x\n"), 0o600)
			_ = os.Symlink(filepath.Join(fr.home, "real-profile"), fr.profilePath())
		}, func() api.ConnectRequest { return fullReq() }, keyProfileLink},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			fr := newFullRig(t)
			c.setup(fr)
			before := snapshot(t, fr.home)
			writes := fr.f.writes
			_, err := fr.e.ConnectPlan(ctx, c.req())
			if keyOf(err) != c.key {
				t.Fatalf("plan: %q, want %q", keyOf(err), c.key)
			}
			q := c.req()
			q.PlanID = "000000000000000000000000"
			if _, err := fr.e.ConnectApply(ctx, q); keyOf(err) != c.key {
				t.Fatalf("apply: %q, want %q", keyOf(err), c.key)
			}
			if fr.f.writes != writes {
				t.Errorf("Home Assistant got %d writes", fr.f.writes-writes)
			}
			sameSnapshot(t, before, snapshot(t, fr.home))
			if n := len(fr.commands()); n != 0 {
				t.Errorf("%d SSH commands", n)
			}
		})
	}
}

// A foreign item under the plain names is never a refusal and never overwritten:
// the run moves to its own suffix. This holds for a stored suffix "" that has no
// live journal entry behind it too (it is re-checked, design 5.18 rules 1-2).
func TestFullTakenPlainNamesLeadToANewSuffix(t *testing.T) {
	ctx := context.Background()
	cases := []struct {
		name  string
		setup func(t *testing.T, fr *fullRig) (watch []string)
	}{
		{"both key names taken", func(t *testing.T, fr *fullRig) []string {
			ha, pc := filepath.Join(fr.sshDir(), "ha"), filepath.Join(fr.sshDir(), "plainhome-ai-connector.pub")
			_ = os.MkdirAll(fr.sshDir(), 0o700)
			_ = os.WriteFile(ha, []byte("someone's\n"), 0o600)
			_ = os.WriteFile(pc, []byte("other\n"), 0o644)
			return []string{ha, pc}
		}},
		{"profile block nobody journalled and not of the program's shape", func(t *testing.T, fr *fullRig) []string {
			b, err := full.ProfileBlock(full.ProfileVars{Host: "h", URL: "http://h:8123", Token: "abc", KeyPath: "$HOME/.ssh/ha", KnownHostsPath: "$HOME/.ssh/ha_known_hosts", User: "root", Port: 22})
			if err != nil {
				t.Fatal(err)
			}
			b = strings.Replace(b, "export HA_URL", "touch /tmp/x\nexport HA_URL", 1)
			_ = os.WriteFile(fr.profilePath(), []byte(b), 0o600)
			return []string{fr.profilePath()}
		}},
	}
	for _, c := range cases {
		for _, stored := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/stored_plain=%v", c.name, stored), func(t *testing.T) {
				fr := newFullRig(t)
				watch := c.setup(t, fr)
				orig := map[string][]byte{}
				for _, p := range watch {
					orig[p], _ = os.ReadFile(p)
				}
				if stored {
					storePlainSuffix(fr)
				}
				if _, err := fr.e.ConnectPlan(ctx, fullReq()); err != nil {
					t.Fatalf("plan refuses (%q) instead of choosing a new suffix", keyOf(err))
				}
				mustApplyOK(t, fr, fullReq())
				for _, p := range watch {
					if got, _ := os.ReadFile(p); !bytes.HasPrefix(got, orig[p]) {
						t.Errorf("foreign %s changed", filepath.Base(p))
					}
				}
				if s, ok := fr.e.store.Get().Suffixes[testBase]; !ok || s == "" {
					t.Errorf("stored suffix %q, want a new one", s)
				}
			})
		}
	}
}

func TestFullNotAvailableKeyIsGone(t *testing.T) {
	raw, err := os.ReadFile("../../catalog/locales/en/engine.json")
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(raw, []byte("engine.full_not_available")) {
		t.Error("engine.full_not_available is still in engine.json")
	}
}

// ---------------------------------------------------------------- step 2: the plan

func TestFullPlanFresh(t *testing.T) {
	fr := newFullRig(t)
	p := must(fr.e.ConnectPlan(context.Background(), fullReq()))
	rows := fullRows(p.Changes)
	// the last row is the helper scripts in the working folder
	want := []string{"ssh_key", "ssh_app", "ssh_login", "token", "profile", "workdir", "workdir"}
	if got := kindsOf(rows); !slices.Equal(got, want) {
		t.Fatalf("full rows %v, want %v", got, want)
	}
	// the Control rows come first
	if got := kindsOf(p.Changes[len(p.Changes)-7:]); !slices.Equal(got, want) {
		t.Errorf("full rows are not last: %v", kindsOf(p.Changes))
	}
	key := filepath.Join(fr.sshDir(), "ha")
	checks := []struct {
		i      int
		text   string
		params map[string]string
	}{
		{0, "change.ssh_key.plan", map[string]string{"file": key, "public_file": key + ".pub"}},
		{1, "change.ssh_app.install.plan", nil},
		{2, "change.ssh_login.plan", map[string]string{"host": "192.168.1.20"}},
		{3, "change.token.shell.plan", map[string]string{"name": fr.e.shellTokenName()}},
		{4, "change.profile.create.plan", map[string]string{"file": fr.profilePath()}},
		{5, "change.workdir.no_git.plan", map[string]string{"folder": fr.workdir()}},
	}
	for _, c := range checks {
		if rows[c.i].Text != c.text {
			t.Errorf("row %d text %q, want %q", c.i, rows[c.i].Text, c.text)
		}
		for k, v := range c.params {
			if rows[c.i].Params[k] != v {
				t.Errorf("row %d param %s=%q, want %q", c.i, k, rows[c.i].Params[k], v)
			}
		}
	}
	if _, ok := rows[3].Params["assistant_id"]; ok {
		t.Error("the terminal's token must not carry assistant_id")
	}
}

func TestFullPlanVariants(t *testing.T) {
	ctx := context.Background()
	t.Run("app already installed", func(t *testing.T) {
		fr := newFullRig(t)
		fr.f.app = installedApp(userKeyLine(t, "anne@pc"))
		rows := fullRows(must(fr.e.ConnectPlan(ctx, fullReq())).Changes)
		if rows[1].Kind != api.ChangeSSHApp || rows[1].Text != "change.ssh_app.existing.key.user.plan" {
			t.Fatalf("app row %+v", rows[1])
		}
	})
	t.Run("app installed, stopped, no port", func(t *testing.T) {
		fr := newFullRig(t)
		fr.f.app = installedApp()
		fr.f.app.state = "stopped"
		fr.f.app.network = map[string]any{"22/tcp": nil}
		rows := fullRows(must(fr.e.ConnectPlan(ctx, fullReq())).Changes)
		if rows[1].Text != "change.ssh_app.existing.key_start_port.user.plan" {
			t.Fatalf("app row %q", rows[1].Text)
		}
	})
	t.Run("working folder in use", func(t *testing.T) {
		fr := newFullRig(t)
		_ = os.MkdirAll(fr.workdir(), 0o700)
		_ = os.WriteFile(filepath.Join(fr.workdir(), "notes.txt"), []byte("mine\n"), 0o600)
		rows := fullRows(must(fr.e.ConnectPlan(ctx, fullReq())).Changes)
		// a folder that is not ours: the run goes on under its own folder (location "Home" = number)
		if w := rows[len(rows)-1]; w.Kind != api.ChangeWorkdir || w.Params["folder"] != filepath.Join(fr.home, "ha-config-2") {
			t.Fatalf("workdir row %+v", w)
		}
		// a stored "" with no journal behind it is re-checked: the foreign folder is still not ours
		storePlainSuffix(fr)
		rows = fullRows(must(fr.e.ConnectPlan(ctx, fullReq())).Changes)
		if w := rows[len(rows)-1]; w.Kind != api.ChangeWorkdir || w.Params["folder"] != filepath.Join(fr.home, "ha-config-2") {
			t.Fatalf("workdir row with a stored plain suffix %+v", w)
		}
		if b, _ := os.ReadFile(filepath.Join(fr.workdir(), "notes.txt")); string(b) != "mine\n" {
			t.Fatal("the foreign folder was touched")
		}
	})
	t.Run("ha taken by another key", func(t *testing.T) {
		fr := newFullRig(t)
		_ = os.MkdirAll(fr.sshDir(), 0o700)
		_ = os.WriteFile(filepath.Join(fr.sshDir(), "ha"), []byte("someone's\n"), 0o600)
		rows := fullRows(must(fr.e.ConnectPlan(ctx, fullReq())).Changes)
		if rows[0].Params["file"] != filepath.Join(fr.sshDir(), "ha-2") { // location "Home" = number
			t.Fatalf("key row %+v", rows[0])
		}
		storePlainSuffix(fr)
		rows = fullRows(must(fr.e.ConnectPlan(ctx, fullReq())).Changes)
		if rows[0].Params["file"] != filepath.Join(fr.sshDir(), "ha-2") { // re-checked: the plain key is still someone else's
			t.Fatalf("key row with a stored plain suffix %+v", rows[0])
		}
	})
	t.Run("profile exists", func(t *testing.T) {
		fr := newFullRig(t)
		_ = os.WriteFile(fr.profilePath(), []byte("export A=1\n"), 0o644)
		rows := fullRows(must(fr.e.ConnectPlan(ctx, fullReq())).Changes)
		if rows[4].Text != "change.profile.plan" {
			t.Fatalf("profile row %q", rows[4].Text)
		}
	})
}

// ---------------------------------------------------------------- step 3: apply, the good path

func TestFullApplyGoodPath(t *testing.T) {
	for _, withGit := range []bool{false, true} {
		name := "without git"
		if withGit {
			name = "with git"
		}
		t.Run(name, func(t *testing.T) {
			gitPath, gerr := exec.LookPath("git")
			if withGit && gerr != nil {
				t.Skip("git is not on PATH")
			}
			fr := newFullRig(t)
			if withGit {
				env := testEnv(fr.home)
				env.LookPath = func(string) (string, error) { return gitPath, nil }
				fr.e.SetEnv(env)
			}
			for len(fr.events) > 0 {
				<-fr.events
			}
			res := must(fr.apply(fullReq()))
			for i, c := range res.Changes {
				if !c.OK {
					t.Fatalf("row %d (%s %s): %s", i, c.Kind, c.Text, c.Error)
				}
			}
			// one connect event per row
			seen := map[int]int{}
			for len(fr.events) > 0 {
				ev := <-fr.events
				if ce, ok := ev.payload.(api.ConnectEvent); ok && ev.name == "connect" {
					seen[ce.Index]++
				}
			}
			if len(seen) != len(res.Changes) {
				t.Errorf("events for %d rows, want %d", len(seen), len(res.Changes))
			}
			for i, n := range seen {
				if n != 1 {
					t.Errorf("row %d: %d events", i, n)
				}
			}
			// the key
			priv := filepath.Join(fr.sshDir(), "ha")
			k, _, err := full.LoadKey(priv)
			if err != nil {
				t.Fatalf("key: %v", err)
			}
			if !strings.HasPrefix(k.Comment, keyCommentPx) || len(k.Comment) != len(keyCommentPx)+8 {
				t.Errorf("comment %q", k.Comment)
			}
			// the app
			a := fr.f.appSnapshot()
			if !a.installed || a.state != "started" || appPort(a.network) != 22 || a.boot != "auto" || !a.watchdog {
				t.Errorf("app: installed %v state %q port %d boot %q watchdog %v", a.installed, a.state, appPort(a.network), a.boot, a.watchdog)
			}
			if appUser(a.options) != "root" || appPassword(a.options) != "" {
				t.Errorf("app user %q password set %v", appUser(a.options), appPassword(a.options) != "")
			}
			if ks := appKeys(a.options); len(ks) != 1 || ks[0] != ourLine(t, fr.rig, "ha") {
				t.Errorf("app keys %d", len(ks))
			}
			if m, _ := appSSH(a.options); m["sftp"] != true || a.options["zsh"] != true || m["allow_tcp_forwarding"] != false {
				t.Error("the other options were not kept")
			}
			if len(a.bodies) != 1 {
				t.Errorf("%d configure requests, want one", len(a.bodies))
			}
			// the login and the fetch
			cmds := fr.commands()
			if len(cmds) != 2 || cmds[0] != loginCmd || cmds[1] != fetchCmd {
				t.Errorf("commands %q", cmds)
			}
			// the token and ~/.profile
			tid, tok := fr.f.shellToken(fr.e.shellTokenName())
			if tid == "" {
				t.Fatal("no terminal token")
			}
			prof := string(fr.readFile(fr.profilePath()))
			for _, want := range []string{`export HA_TOKEN="` + tok + `"`, `export HA_HOST="192.168.1.20"`, `export HA_URL="` + testBase + `"`, `$HOME/.ssh/ha`, `root@$HA_HOST`, "-p 22"} {
				if !strings.Contains(prof, want) {
					t.Errorf("profile lacks %q", strings.ReplaceAll(want, tok, "<token>"))
				}
			}
			// the working folder
			wd := fr.workdir()
			for n, c := range fr.files {
				if got, err := os.ReadFile(filepath.Join(wd, n)); err != nil || string(got) != c {
					t.Errorf("workdir %s: %v", n, err)
				}
			}
			if _, err := os.Stat(filepath.Join(wd, ".gitignore")); err != nil {
				t.Error("no .gitignore")
			}
			if ag := string(fr.readFile(filepath.Join(wd, "AGENTS.md"))); !strings.Contains(ag, "(en)") || !strings.Contains(ag, wd) {
				t.Errorf("AGENTS.md %q", ag)
			}
			if c := string(fr.readFile(filepath.Join(wd, "CLAUDE.md"))); c != "@AGENTS.md\n" {
				t.Errorf("CLAUDE.md %q", c)
			}
			wj := activeOf(fr.rig, kindWorkdir)
			if len(wj) != 1 || wj[0].Params["folder"] != wd {
				t.Fatalf("workdir entries %+v", wj)
			}
			last := res.Changes[rowAt(res.Changes, api.ChangeWorkdir, "")]
			if withGit {
				out, err := exec.Command(gitPath, "-C", wd, "log", "--oneline").Output()
				if err != nil || strings.Count(strings.TrimSpace(string(out)), "\n") != 0 || len(out) == 0 {
					t.Errorf("git log: %v %q", err, out)
				}
				if last.Text != "change.workdir.done" || wj[0].Params["git"] != "true" {
					t.Errorf("done text %q git %q", last.Text, wj[0].Params["git"])
				}
			} else {
				if _, err := os.Stat(filepath.Join(wd, ".git")); err == nil {
					t.Error(".git without git")
				}
				if last.Text != "change.workdir.no_git.done" || wj[0].Text != "change.workdir.no_git.done" {
					t.Errorf("done text %q / %q", last.Text, wj[0].Text)
				}
			}
			// the journal
			for _, kind := range []string{kindSSHKey, kindSSHApp, kindProfile, kindWorkdir} {
				if n := len(activeOf(fr.rig, kind)); n != 1 {
					t.Errorf("%d active %s entries", n, kind)
				}
			}
			var shell []state.Entry
			for _, j := range activeOf(fr.rig, kindToken) {
				if j.Target == shellTarget {
					shell = append(shell, j)
				}
			}
			if len(shell) != 1 || shell[0].Undo["refresh_token_id"] != tid || shell[0].Text != "change.token.shell.done" {
				t.Errorf("shell token entries %+v", shell)
			}
			for _, j := range fr.e.store.Get().Journal {
				if !storable(j) {
					t.Errorf("entry %s holds a secret-shaped value", j.Kind)
				}
			}
			if fr.e.State().Steps[api.StepConnect] != api.StatusDone {
				t.Error("connect step not done")
			}
		})
	}
}

func TestFullHouseRulesFollowLanguageAndAssistants(t *testing.T) {
	fr := newFullRig(t)
	must(fr.e.SetLang("da"))
	res := must(fr.apply(fullReq(api.AssistantCodex)))
	for _, c := range res.Changes {
		if !c.OK {
			t.Fatalf("%s: %s", c.Kind, c.Error)
		}
	}
	if ag := string(fr.readFile(filepath.Join(fr.workdir(), "AGENTS.md"))); !strings.Contains(ag, "(da)") {
		t.Errorf("AGENTS.md %q", ag)
	}
	if _, err := os.Lstat(filepath.Join(fr.workdir(), "CLAUDE.md")); err == nil {
		t.Error("CLAUDE.md without Claude Code")
	}
}

// TestStateAndJournalHaveNoSecretsFull is TestStateAndJournalHaveNoSecrets
// for a Full apply: the tokens and the private key appear nowhere in outputs,
// events or state.json; neither does the public key.
func TestStateAndJournalHaveNoSecretsFull(t *testing.T) {
	fr := newFullRig(t)
	ctx := context.Background()
	var outputs []string
	add := func(v any) { outputs = append(outputs, jsonOf(t, v)) }
	add(must(fr.e.ConnectPlan(ctx, fullReq())))
	add(must(fr.apply(fullReq())))
	add(fr.e.State())
	add(fr.e.Journal())
	add(must(fr.e.ConnectPlan(ctx, fullReq())))
	privRaw := string(fr.readFile(filepath.Join(fr.sshDir(), "ha")))
	pubB64 := strings.Fields(ourLine(t, fr.rig, "ha"))[1]
	for len(fr.events) > 0 {
		add((<-fr.events).payload)
	}
	add(must(fr.e.Undo(ctx, nil)))
	add(fr.e.Journal())
	outputs = append(outputs, string(fr.readFile(filepath.Join(fr.state, "state.json"))))
	var secrets []string
	secrets = append(secrets, fr.f.tokenValues()...)
	for _, l := range strings.Split(privRaw, "\n") {
		if len(l) >= 40 && !strings.HasPrefix(l, "-----") {
			secrets = append(secrets, l)
		}
	}
	secrets = append(secrets, pubB64)
	if len(secrets) < 6 {
		t.Fatalf("only %d values to look for", len(secrets))
	}
	for i, s := range secrets {
		for j, o := range outputs {
			if strings.Contains(o, s) {
				t.Errorf("value %d (len %d) found in output %d", i, len(s), j)
			}
		}
	}
}

// ---------------------------------------------------------------- step 4: apply, failures

func TestFullApplyFailures(t *testing.T) {
	type check func(t *testing.T, fr *fullRig, res api.ConnectResult)
	cases := []struct {
		name   string
		setup  func(fr *fullRig)
		kind   api.ChangeKind
		target string
		key    string
		check  check
	}{
		{"install fails", func(fr *fullRig) { fr.f.fail["AddonInstall"] = &haws.Error{Code: "home_assistant_error"} },
			api.ChangeSSHApp, "", keySSHAppInstall, func(t *testing.T, fr *fullRig, _ api.ConnectResult) {
				if len(activeOf(fr.rig, kindSSHKey)) != 1 || len(entriesOf(fr.rig, kindSSHApp)) != 0 {
					t.Error("key must stay journalled, no app entry")
				}
			}},
		{"app never starts", func(fr *fullRig) { fr.f.app.neverStart = true },
			api.ChangeSSHApp, "", keySSHAppNotStarted, func(t *testing.T, fr *fullRig, _ api.ConnectResult) {
				if a := activeOf(fr.rig, kindSSHApp); len(a) != 1 || a[0].Undo["installed"] != "true" {
					t.Fatalf("the installed app must be journalled: %+v", a)
				}
				// undo takes it away again
				must(fr.e.Undo(context.Background(), nil))
				if fr.f.appSnapshot().installed {
					t.Error("undo left the app installed")
				}
			}},
		{"login refused", func(fr *fullRig) { fr.refuseAll.Store(true) },
			api.ChangeSSHLogin, "", keySSHLoginRefused, nil},
		{"login command fails", func(fr *fullRig) { fr.loginExit.Store(1) },
			api.ChangeSSHLogin, "", keySSHLoginFailed, nil},
		{"host key changes between login and fetch", func(fr *fullRig) { fr.rotate.Store(true) },
			api.ChangeWorkdir, "", keySSHHostKeyChanged, func(t *testing.T, fr *fullRig, _ api.ConnectResult) {
				if _, err := os.Lstat(fr.workdir()); err == nil {
					t.Error("working folder written")
				}
				if slices.Contains(fr.commands(), fetchCmd) {
					t.Error("the fetch ran against the new host key")
				}
			}},
		{"token creation fails", func(fr *fullRig) { fr.f.failTokenName = "terminal" },
			api.ChangeToken, shellTarget, keyHARefused, func(t *testing.T, fr *fullRig, _ api.ConnectResult) {
				if id, _ := fr.f.shellToken(fr.e.shellTokenName()); id != "" {
					t.Error("a terminal token exists")
				}
				if _, err := os.Lstat(fr.profilePath()); err == nil {
					t.Error("profile written")
				}
			}},
		{"profile write fails", func(fr *fullRig) {
			fr.e.kit.profileWrite = func(string, full.ProfileVars, time.Time) (full.ProfileResult, error) {
				return full.ProfileResult{}, full.ErrProfileChanged
			}
		}, api.ChangeProfile, "", keyProfileWriteFailed, func(t *testing.T, fr *fullRig, res api.ConnectResult) {
			if id, _ := fr.f.shellToken(fr.e.shellTokenName()); id != "" {
				t.Error("the terminal token was not taken back")
			}
			for _, j := range entriesOf(fr.rig, kindToken) {
				if j.Target == shellTarget && !j.Undone {
					t.Error("the terminal token entry is still active")
				}
			}
			if i := rowAt(res.Changes, api.ChangeToken, shellTarget); res.Changes[i].Error != keyTokenRolledBack {
				t.Errorf("token row %q", res.Changes[i].Error)
			}
		}},
		{"tar stream breaks", func(fr *fullRig) { fr.breakTar.Store(true) },
			api.ChangeWorkdir, "", keyWorkdirFetch, func(t *testing.T, fr *fullRig, _ api.ConnectResult) {
				if _, err := os.Lstat(fr.workdir()); err == nil {
					t.Error("the half-fetched folder made in this run is still there")
				}
				if len(entriesOf(fr.rig, kindWorkdir)) != 0 {
					t.Error("workdir journalled")
				}
			}},
		{"configuration too big", func(fr *fullRig) {
			fr.e.kit.untar = func(r io.Reader, dest string, _ int64) (full.UntarStats, error) { return full.Untar(r, dest, 1024) }
		}, api.ChangeWorkdir, "", keyWorkdirTooBig, func(t *testing.T, fr *fullRig, _ api.ConnectResult) {
			if !fileGone(fr.workdir()) {
				t.Error("the folder made in this run is still there")
			}
		}},
		{"tar stream breaks, folder was there", func(fr *fullRig) {
			fr.breakTar.Store(true)
			_ = os.MkdirAll(fr.workdir(), 0o700)
		}, api.ChangeWorkdir, "", keyWorkdirFetch + keyWorkdirKeptSuffix, func(t *testing.T, fr *fullRig, _ api.ConnectResult) {
			if fi, err := os.Lstat(fr.workdir()); err != nil || !fi.IsDir() {
				t.Error("a folder the program did not make was removed")
			}
		}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			fr := newFullRig(t)
			c.setup(fr)
			start := time.Now()
			res, err := fr.apply(fullReq())
			if err != nil {
				t.Fatalf("apply: %v", err)
			}
			if d := time.Since(start); d > 3*time.Second {
				t.Errorf("took %v", d)
			}
			i := rowAt(res.Changes, c.kind, c.target)
			failedAt(t, res.Changes, i, c.key)
			// what was done before the failure is journalled
			for k := 0; k < i; k++ {
				ch := res.Changes[k]
				if ch.Kind == api.ChangeSSHKey && len(activeOf(fr.rig, kindSSHKey)) != 1 {
					t.Error("key not journalled")
				}
			}
			if fr.e.State().Steps[api.StepConnect] == api.StatusDone {
				t.Error("connect done after a failure")
			}
			if c.check != nil {
				c.check(t, fr, res)
			}
		})
	}
}

// A row that made something and then could not journal it takes it back.
func TestFullJournalFailureTakesBack(t *testing.T) {
	cases := []struct {
		kind  string
		row   api.ChangeKind
		check func(t *testing.T, fr *fullRig)
	}{
		{kindSSHKey, api.ChangeSSHKey, func(t *testing.T, fr *fullRig) {
			if !fileGone(filepath.Join(fr.sshDir(), "ha")) || !fileGone(filepath.Join(fr.sshDir(), "ha.pub")) {
				t.Error("the key files stayed")
			}
		}},
		{kindSSHApp, api.ChangeSSHApp, func(t *testing.T, fr *fullRig) {
			if fr.f.appSnapshot().installed {
				t.Error("the app stayed installed")
			}
		}},
		{kindProfile, api.ChangeProfile, func(t *testing.T, fr *fullRig) {
			if !fileGone(fr.profilePath()) {
				t.Error("the profile stayed")
			}
			if id, _ := fr.f.shellToken(fr.e.shellTokenName()); id != "" {
				t.Error("the terminal token stayed")
			}
		}},
		{kindWorkdir, api.ChangeWorkdir, func(t *testing.T, fr *fullRig) {
			if !fileGone(fr.workdir()) {
				t.Error("the working folder stayed")
			}
		}},
	}
	for _, c := range cases {
		t.Run(c.kind, func(t *testing.T) {
			fr := newFullRig(t)
			fr.e.failAppend = func(k string) bool { return k == c.kind }
			res := must(fr.apply(fullReq()))
			failedAt(t, res.Changes, rowAt(res.Changes, c.row, ""), keyStateReverted)
			if len(entriesOf(fr.rig, c.kind)) != 0 {
				t.Error("journalled anyway")
			}
			c.check(t, fr)
		})
	}
}

// An existing app: our line is added and the app restarted; the new key
// works only after the restart (as measured), so the first login is retried.
func TestFullExistingAppGetsOneLineAndARestart(t *testing.T) {
	fr := newFullRig(t)
	user := userKeyLine(t, "anne@pc")
	fr.f.app = installedApp(user)
	res := must(fr.apply(fullReq()))
	for _, c := range res.Changes {
		if !c.OK {
			t.Fatalf("%s: %s", c.Kind, c.Error)
		}
	}
	a := fr.f.appSnapshot()
	if ks := appKeys(a.options); len(ks) != 2 || ks[0] != user || ks[1] != ourLine(t, fr.rig, "ha") {
		t.Errorf("keys %q", ks)
	}
	if appUser(a.options) != "hassio" || a.restarts != 1 || a.installs != 0 || a.watchdog {
		t.Errorf("user %q restarts %d installs %d watchdog %v", appUser(a.options), a.restarts, a.installs, a.watchdog)
	}
	if b := a.bodies[0]; len(b) != 1 {
		t.Errorf("the request changed more than the options: %v", kindsOfMap(b))
	}
	if !strings.Contains(string(fr.readFile(fr.profilePath())), "hassio@$HA_HOST") {
		t.Error("ha_ssh does not use the app's own user")
	}
}

func kindsOfMap(m map[string]any) []string {
	var out []string
	for k := range m {
		out = append(out, k)
	}
	slices.Sort(out)
	return out
}

// The first login retries a key refused right after a (re)start, bounded.
func TestFullFirstLoginRetriesBriefly(t *testing.T) {
	fr := newFullRig(t)
	fr.refuseAll.Store(true)
	go func() {
		time.Sleep(40 * time.Millisecond)
		fr.refuseAll.Store(false)
	}()
	res := must(fr.apply(fullReq()))
	if i := rowAt(res.Changes, api.ChangeSSHLogin, ""); !res.Changes[i].OK {
		t.Fatalf("login: %s", res.Changes[i].Error)
	}
}

// ---------------------------------------------------------------- step 5: undo

func TestFullUndoAll(t *testing.T) {
	fr := newFullRig(t)
	ctx := context.Background()
	orig := []byte("# my profile\r\nexport PATH=$PATH:/opt/bin")
	_ = os.WriteFile(fr.profilePath(), orig, 0o644)
	must(fr.apply(fullReq()))
	tid, _ := fr.f.shellToken(fr.e.shellTokenName())
	wdBefore := snapshot(t, fr.workdir())
	out := must(fr.e.Undo(ctx, nil))
	for _, r := range out.Results {
		if !r.OK {
			t.Errorf("undo %s: %s", r.ID, r.Error)
		}
	}
	if got := fr.readFile(fr.profilePath()); !bytes.Equal(got, orig) {
		t.Errorf("profile not byte-identical: %q", got)
	}
	if _, ok := fr.f.tokens[tid]; ok {
		t.Error("terminal token still there")
	}
	if a := fr.f.appSnapshot(); a.installed || a.uninstalls != 1 {
		t.Error("the app this program installed was not uninstalled")
	}
	if !fileGone(filepath.Join(fr.sshDir(), "ha")) || !fileGone(filepath.Join(fr.sshDir(), "ha.pub")) {
		t.Error("key files stayed")
	}
	if !fileGone(fr.sshDir()) {
		t.Error("the .ssh folder the program made stayed, empty")
	}
	sameSnapshot(t, wdBefore, snapshot(t, fr.workdir()))
	wj := entriesOf(fr.rig, kindWorkdir)
	if len(wj) != 1 || wj[0].Undone {
		t.Fatal("the workdir entry must stay listed as kept")
	}
	if stepStatus(fr.e.store.Get(), api.StepConnect) != api.StatusTodo {
		for _, j := range fr.e.store.Get().Journal {
			t.Logf("%s %s undone=%v", j.Kind, j.Target, j.Undone)
		}
		t.Error("connect not back to todo")
	}
	// asked for explicitly, the folder is still kept
	r := must(fr.e.Undo(ctx, []string{wj[0].ID}))
	if len(r.Results) != 1 || r.Results[0].Error != keyUndoWorkdir {
		t.Errorf("explicit workdir undo: %+v", r.Results)
	}
	if fileGone(fr.workdir()) {
		t.Error("undo deleted the working folder")
	}
}

func TestFullUndoCreatedProfileIsDeleted(t *testing.T) {
	fr := newFullRig(t)
	must(fr.apply(fullReq()))
	must(fr.e.Undo(context.Background(), nil))
	if !fileGone(fr.profilePath()) {
		t.Error("the profile this program created is still there")
	}
}

func TestFullUndoExistingAppKeepsIt(t *testing.T) {
	fr := newFullRig(t)
	user := userKeyLine(t, "anne@pc")
	fr.f.app = installedApp(user)
	must(fr.apply(fullReq()))
	restarts := fr.f.appSnapshot().restarts
	must(fr.e.Undo(context.Background(), nil))
	a := fr.f.appSnapshot()
	if !a.installed || a.uninstalls != 0 {
		t.Fatal("the user's app was uninstalled")
	}
	if ks := appKeys(a.options); len(ks) != 1 || ks[0] != user {
		t.Errorf("keys %q", ks)
	}
	if a.restarts != restarts+1 {
		t.Error("not restarted after the key was removed")
	}
	if j := entriesOf(fr.rig, kindSSHApp)[0]; !j.Undone || j.Params["undo_note"] != noteSSHAppExisting {
		t.Errorf("entry %+v", j)
	}
}

func TestFullUndoAppWithAnotherKeyKeepsIt(t *testing.T) {
	fr := newFullRig(t)
	must(fr.apply(fullReq()))
	user := userKeyLine(t, "anne@pc")
	fr.f.mu.Lock()
	fr.f.app.options = withKeys(fr.f.app.options, append(appKeys(fr.f.app.options), user))
	fr.f.mu.Unlock()
	must(fr.e.Undo(context.Background(), nil))
	a := fr.f.appSnapshot()
	if !a.installed {
		t.Fatal("uninstalled although someone added a key")
	}
	if ks := appKeys(a.options); len(ks) != 1 || ks[0] != user {
		t.Errorf("keys %q", ks)
	}
	if j := entriesOf(fr.rig, kindSSHApp)[0]; j.Params["undo_note"] != noteSSHAppOtherKeys {
		t.Errorf("note %q", j.Params["undo_note"])
	}
}

func TestFullUndoEditedProfileIsLeftAlone(t *testing.T) {
	fr := newFullRig(t)
	must(fr.apply(fullReq()))
	_, tok := fr.f.shellToken(fr.e.shellTokenName())
	edited := strings.Replace(string(fr.readFile(fr.profilePath())), tok, "mytoken", 1)
	_ = os.WriteFile(fr.profilePath(), []byte(edited), 0o600)
	out := must(fr.e.Undo(context.Background(), nil))
	pj := entriesOf(fr.rig, kindProfile)[0]
	var got string
	for _, r := range out.Results {
		if r.ID == pj.ID {
			got = r.Error
		}
	}
	if got != keyUndoSkipped || pj.Params["undo_note"] != keyUndoSkipped {
		t.Errorf("profile undo %q note %q", got, pj.Params["undo_note"])
	}
	if string(fr.readFile(fr.profilePath())) != edited {
		t.Error("the edited block was changed")
	}
}

func TestFullUndoSignedOut(t *testing.T) {
	fr := newFullRig(t)
	must(fr.apply(fullReq()))
	fr.e.dropSession()
	out := must(fr.e.Undo(context.Background(), nil))
	byKind := map[string]api.UndoResult{}
	ids := map[string]state.Entry{}
	for _, j := range fr.e.store.Get().Journal {
		ids[j.ID] = j
	}
	for _, r := range out.Results {
		j := ids[r.ID]
		k := j.Kind
		if k == kindToken && j.Target == shellTarget {
			k = "shell"
		}
		byKind[k] = r
	}
	for _, k := range []string{kindSSHKey, kindProfile} {
		if !byKind[k].OK {
			t.Errorf("%s: %s", k, byKind[k].Error)
		}
	}
	for _, k := range []string{kindSSHApp, "shell"} {
		if byKind[k].Error != keyNotSignedIn {
			t.Errorf("%s: %+v", k, byKind[k])
		}
	}
	if !fileGone(filepath.Join(fr.sshDir(), "ha")) || !fileGone(fr.profilePath()) {
		t.Error("file kinds not undone")
	}
}

func TestFullUndoOtherHost(t *testing.T) {
	fr := newFullRig(t)
	must(fr.apply(fullReq()))
	const other = "http://192.168.1.21:8123"
	_ = fr.e.store.Update(func(d *state.Data) { d.BaseURL = other })
	fr.f.base = other
	out := must(fr.e.Undo(context.Background(), nil))
	appJ := entriesOf(fr.rig, kindSSHApp)[0]
	for _, r := range out.Results {
		if r.ID == appJ.ID && r.Error != keyUndoOtherHost {
			t.Errorf("app: %+v", r)
		}
	}
	if !fr.f.appSnapshot().installed || appJ.Undone {
		t.Error("the app of another Home Assistant was touched")
	}
	// the files of the other Home Assistant are left too, and reported as other-host
	if fileGone(filepath.Join(fr.sshDir(), "ha")) || fileGone(filepath.Join(fr.sshDir(), "ha.pub")) || fileGone(fr.profilePath()) {
		t.Error("the other Home Assistant's key or profile block was removed")
	}
	for _, k := range []string{kindSSHKey, kindProfile} {
		j := entriesOf(fr.rig, k)[0]
		if j.Undone {
			t.Errorf("%s entry of another Home Assistant marked undone", k)
		}
		var seen bool
		for _, r := range out.Results {
			if r.ID == j.ID {
				seen = true
				if r.Error != keyUndoOtherHost {
					t.Errorf("%s: %+v", k, r)
				}
			}
		}
		if !seen {
			t.Errorf("%s entry not in the results", k)
		}
	}
}

func TestFullKindsAreFileKinds(t *testing.T) {
	for _, k := range []string{kindSSHKey, kindProfile, kindWorkdir, kindConfigFile} {
		if needsHA(k) {
			t.Errorf("needsHA(%s)", k)
		}
	}
	for _, k := range []string{kindSSHApp, kindToken} {
		if !needsHA(k) {
			t.Errorf("!needsHA(%s)", k)
		}
	}
	if undoable[kindWorkdir] {
		t.Error("workdir must never be undone")
	}
}

// The step reset counts the Full kinds: with a Full entry still active the
// connect step stays done.
func TestFullStepResetCountsFullKinds(t *testing.T) {
	fr := newFullRig(t)
	must(fr.apply(fullReq()))
	var control []string
	for _, j := range fr.e.store.Get().Journal {
		switch j.Kind {
		case kindMcpEntry, kindMcpScope, kindExpose, kindConfigFile:
			control = append(control, j.ID)
		case kindToken: // the terminal's token too: only ssh_key, ssh_app, profile stay
			control = append(control, j.ID)
		}
	}
	must(fr.e.Undo(context.Background(), control))
	if fr.e.State().Steps[api.StepConnect] != api.StatusDone {
		t.Error("connect reset while Full entries are active")
	}
}

// ---------------------------------------------------------------- step 6: second run

func TestFullSecondRunCreatesNothing(t *testing.T) {
	fr := newFullRig(t)
	ctx := context.Background()
	must(fr.apply(fullReq()))
	prof := fr.readFile(fr.profilePath())
	key := fr.readFile(filepath.Join(fr.sshDir(), "ha"))
	n := len(fr.e.store.Get().Journal)
	p := must(fr.e.ConnectPlan(ctx, fullReq()))
	if got := kindsOf(p.Changes); !slices.Equal(got, []string{"ssh_login", "workdir"}) {
		t.Fatalf("second plan %v", got)
	}
	res := must(fr.apply(fullReq()))
	for _, c := range res.Changes {
		if !c.OK {
			t.Fatalf("%s: %s", c.Kind, c.Error)
		}
	}
	if !bytes.Equal(fr.readFile(fr.profilePath()), prof) || !bytes.Equal(fr.readFile(filepath.Join(fr.sshDir(), "ha")), key) {
		t.Error("profile or key changed")
	}
	if len(fr.e.store.Get().Journal) != n {
		t.Error("new journal entries")
	}
	if ks := appKeys(fr.f.appSnapshot().options); len(ks) != 1 {
		t.Errorf("%d keys in the app", len(ks))
	}
	if !fileGone(filepath.Join(fr.sshDir(), "plainhome-ai-connector")) {
		t.Error("a second key")
	}
}

func TestFullAfterControl(t *testing.T) {
	fr := newFullRig(t)
	ctx := context.Background()
	must(fr.apply(fullRequest()))
	p := must(fr.e.ConnectPlan(ctx, fullReq()))
	want := []string{"ssh_key", "ssh_app", "ssh_login", "token", "profile", "workdir", "workdir"}
	if got := kindsOf(p.Changes); !slices.Equal(got, want) {
		t.Fatalf("plan %v, want only the Full rows", got)
	}
	res := must(fr.apply(fullReq()))
	for _, c := range res.Changes {
		if !c.OK {
			t.Fatalf("%s: %s", c.Kind, c.Error)
		}
	}
	for id, v := range res.Verify {
		if !v.OK {
			t.Errorf("verify %s: %s", id, v.Error)
		}
	}
}

// A replaced block (edited token) on a second run: new token, old one gone.
func TestFullSecondRunReplacesEditedToken(t *testing.T) {
	fr := newFullRig(t)
	must(fr.apply(fullReq()))
	oldID, tok := fr.f.shellToken(fr.e.shellTokenName())
	_ = os.WriteFile(fr.profilePath(), []byte(strings.Replace(string(fr.readFile(fr.profilePath())), tok, "mytoken", 1)), 0o600)
	rows := fullRows(must(fr.e.ConnectPlan(context.Background(), fullReq())).Changes)
	if got := kindsOf(rows); !slices.Equal(got, []string{"ssh_login", "token", "profile", "workdir"}) {
		t.Fatalf("rows %v", got)
	}
	if rows[1].Text != "change.token.shell.replace.plan" || rows[2].Text != "change.profile.update.plan" {
		t.Errorf("texts %q %q", rows[1].Text, rows[2].Text)
	}
	must(fr.apply(fullReq()))
	newID, newTok := fr.f.shellToken(fr.e.shellTokenName())
	if newID == oldID || newID == "" {
		t.Fatal("token not replaced")
	}
	if !strings.Contains(string(fr.readFile(fr.profilePath())), newTok) {
		t.Error("profile lacks the new token")
	}
	if len(activeOf(fr.rig, kindProfile)) != 1 {
		t.Error("more than one active profile entry")
	}
	if old := entriesOf(fr.rig, kindProfile)[0]; old.Params["undo_note"] != noteProfileRewritten {
		t.Errorf("the earlier profile entry's note %q", old.Params["undo_note"])
	}
	// undo still takes the block out completely (the file was created by us)
	must(fr.e.Undo(context.Background(), nil))
	if !fileGone(fr.profilePath()) {
		t.Error("profile left after undo")
	}
}

// ---------------------------------------------------------------- step 7

func TestFullTimeLimit(t *testing.T) {
	if applyTimeout != 20*time.Minute {
		t.Errorf("applyTimeout %v", applyTimeout)
	}
	if d := defaultWaits(); d.appMax != 2*time.Minute || d.appPoll != 2*time.Second || d.sshMax != 30*time.Second {
		t.Errorf("waits %+v", d)
	}
}

func TestFreshAppBodyIsOneCompleteRequest(t *testing.T) {
	b, err := freshAppBody(defaultAppOptions(), "ssh-ed25519 AAAA plainhome-ai-connector-0a1b2c3d", 22)
	if err != nil {
		t.Fatal(err)
	}
	if got := kindsOfMap(b); !slices.Equal(got, []string{"boot", "network", "options", "watchdog"}) {
		t.Errorf("body keys %v", got)
	}
	o := b["options"].(map[string]any)
	if got := kindsOfMap(o); !slices.Equal(got, []string{"init_commands", "packages", "share_sessions", "ssh", "zsh"}) {
		t.Errorf("options %v", got)
	}
	if appUser(o) != "root" || len(appKeys(o)) != 1 {
		t.Error("login fields")
	}
	if n := b["network"].(map[string]any); len(n) != 1 || n["22/tcp"] != 22 {
		t.Errorf("network %v", n)
	}
	if b2, _ := freshAppBody(defaultAppOptions(), "ssh-ed25519 AAAA x", 2222); b2["network"].(map[string]any)["22/tcp"] != 2222 {
		t.Errorf("network %v", b2["network"])
	}
	if _, ok := defaultAppOptions()["ssh"].(map[string]any)["sftp"]; !ok {
		t.Fatal("fixture")
	}
}

// ---------------------------------------------------------------- fix round 1

// item 1: the user uninstalled and reinstalled the app by hand; undo leaves it.
func TestFullUndoLeavesReinstalledApp(t *testing.T) {
	fr := newFullRig(t)
	must(fr.apply(fullReq()))
	fr.f.mu.Lock()
	fr.f.app.options = defaultAppOptions() // a fresh install: no keys
	fr.f.mu.Unlock()
	must(fr.e.Undo(context.Background(), nil))
	if a := fr.f.appSnapshot(); !a.installed || a.uninstalls != 0 {
		t.Fatal("undo uninstalled an app without our key line")
	}
	if j := entriesOf(fr.rig, kindSSHApp)[0]; !j.Undone || j.Params["undo_note"] != noteSSHAppKeyGone {
		t.Errorf("entry %+v", j)
	}
}

// item 2a: the install took effect but the reply was lost: journalled.
func TestFullInstallLostReplyIsJournalled(t *testing.T) {
	fr := newFullRig(t)
	fr.f.lostAfter = map[string]bool{"AddonInstall": true}
	res := must(fr.apply(fullReq()))
	failedAt(t, res.Changes, rowAt(res.Changes, api.ChangeSSHApp, ""), keyConnectionLost)
	a := activeOf(fr.rig, kindSSHApp)
	if len(a) != 1 || a[0].Undo["installed"] != "true" {
		t.Fatalf("app entries %+v", a)
	}
	must(fr.e.Undo(context.Background(), nil))
	if fr.f.appSnapshot().installed {
		t.Error("undo could not reach the installed app")
	}
}

// item 2b: an existing app's options took effect but the reply was lost.
func TestFullConfigureLostReplyIsJournalled(t *testing.T) {
	fr := newFullRig(t)
	user := userKeyLine(t, "anne@pc")
	fr.f.app = installedApp(user)
	fr.f.lostAfter = map[string]bool{"AddonConfigure": true}
	res := must(fr.apply(fullReq()))
	failedAt(t, res.Changes, rowAt(res.Changes, api.ChangeSSHApp, ""), keyConnectionLost)
	if len(activeOf(fr.rig, kindSSHApp)) != 1 {
		t.Fatal("the key line in the app is not journalled")
	}
	must(fr.e.Undo(context.Background(), nil))
	if ks := appKeys(fr.f.appSnapshot().options); len(ks) != 1 || ks[0] != user {
		t.Errorf("keys after undo %q", ks)
	}
}

// item 2c: the terminal token was made but the reply was lost. As for an
// assistant's token: nothing is journalled; the next plan finds the token
// by its name and replaces it.
func TestFullShellTokenLostReplyIsReplacedNextRun(t *testing.T) {
	fr := newFullRig(t)
	fr.f.lostAfter = map[string]bool{"CreateToken": true}
	res := must(fr.apply(fullReq()))
	failedAt(t, res.Changes, rowAt(res.Changes, api.ChangeToken, shellTarget), keyConnectionLost)
	fr.f.lostAfter = nil
	rows := fullRows(must(fr.e.ConnectPlan(context.Background(), fullReq())).Changes)
	i := slices.IndexFunc(rows, func(c api.Change) bool { return c.Kind == api.ChangeToken })
	if i < 0 || rows[i].Text != "change.token.shell.replace.plan" {
		t.Fatalf("rows %v", kindsOf(rows))
	}
}

// toConnectAt signs in to another Home Assistant f at addr and walks to Connect.
func (r *rig) toConnectAt(addr string, f *fakeHA) {
	r.t.Helper()
	ctx := context.Background()
	r.f = f
	must(r.e.Goto(api.StepFind))
	must(r.e.Connect(ctx, addr))
	must(r.e.SignInComplete(ctx, "good-state", "code"))
	if res := must(r.e.Check(ctx)); !res.OK {
		r.t.Fatalf("check: %+v", res.Problems)
	}
	must(r.e.Goto(api.StepBackup))
	must(r.e.BackupStart(ctx))
	r.waitBackup(api.BackupDone)
	must(r.e.Goto(api.StepAssistants))
	must(r.e.Goto(api.StepAccess))
	must(r.e.Goto(api.StepConnect))
}

// item 3: a second Home Assistant gets its own folder, ha-config-<suffix>. The
// other_host row stays reachable only when the plain suffix "" is stored for
// the second one and our folder belongs to the first.
func TestFullWorkdirOfAnotherHA(t *testing.T) {
	fr := newFullRig(t)
	must(fr.apply(fullReq()))
	b := newFakeHAOS()
	b.base = "http://192.0.2.21:8123"
	fr.toConnectAt("192.0.2.21", b)
	rows := fullRows(must(fr.e.ConnectPlan(context.Background(), fullReq())).Changes)
	w := rows[len(rows)-1]
	if w.Kind != api.ChangeWorkdir || w.Text == "change.workdir.other_host.plan" || w.Params["folder"] != filepath.Join(fr.home, "ha-config-2") {
		t.Fatalf("workdir row %+v", w)
	}
	// a forced plain suffix for the second Home Assistant (no journal behind it) is re-checked:
	// the plain folder is the first one's, so the second still gets its own folder
	must(struct{}{}, fr.e.store.Update(func(d *state.Data) { d.Suffixes["http://192.0.2.21:8123"] = "" }))
	rows = fullRows(must(fr.e.ConnectPlan(context.Background(), fullReq())).Changes)
	w = rows[len(rows)-1]
	if w.Kind != api.ChangeWorkdir || w.Text == "change.workdir.other_host.plan" || w.Params["folder"] == fr.workdir() || w.Params["folder"] != filepath.Join(fr.home, "ha-config-2") {
		t.Fatalf("workdir row %+v", w)
	}
}

// item 11: Full is decided on the Home Assistant signed in now.
func TestFullStaleSupervisorFactsCannotAllowB(t *testing.T) {
	fr := newFullRig(t)
	ctx := context.Background()
	b := newFakeHAOS()
	b.base = "http://192.168.1.21:8123"
	b.facts.HasSupervisor = false // Container-like facts, but the app calls would answer
	fr.f = b
	must(fr.e.Goto(api.StepFind))
	must(fr.e.Connect(ctx, "192.168.1.21"))
	must(fr.e.SignInComplete(ctx, "good-state", "code"))
	s := must(fr.e.session())
	if err := fr.e.fullAllowed(ctx, s, fullReq()); keyOf(err) != keyFullNeedsSupervisor {
		t.Fatalf("fullAllowed on B: %q", keyOf(err))
	}
}

// Home Assistant refuses a second token with the same name, so the old terminal
// token goes first; when the block cannot be written the new token is taken back.
func TestFullProfileWriteFailureTakesTheNewTokenBack(t *testing.T) {
	fr := newFullRig(t)
	must(fr.apply(fullReq()))
	oldID, _ := fr.f.shellToken(fr.e.shellTokenName())
	fr.f.mu.Lock()
	fr.f.app.network = map[string]any{"22/tcp": float64(2222)} // the block must be written again
	fr.f.uniqueNames = true
	fr.f.mu.Unlock()
	fr.e.kit.profileWrite = func(string, full.ProfileVars, time.Time) (full.ProfileResult, error) {
		return full.ProfileResult{}, full.ErrProfileChanged
	}
	res := must(fr.apply(fullReq()))
	failedAt(t, res.Changes, rowAt(res.Changes, api.ChangeProfile, ""), keyProfileWriteFailedGone)
	if _, ok := fr.f.tokens[oldID]; ok {
		t.Error("the old terminal token is still there")
	}
	if id, _ := fr.f.shellToken(fr.e.shellTokenName()); id != "" {
		t.Error("the new token was not taken back")
	}
}

// item 4: on success the old token is gone and the block has the new one.
func TestFullProfileRewriteDeletesOldTokenAfterWrite(t *testing.T) {
	fr := newFullRig(t)
	must(fr.apply(fullReq()))
	oldID, _ := fr.f.shellToken(fr.e.shellTokenName())
	fr.f.mu.Lock()
	fr.f.app.network = map[string]any{"22/tcp": float64(2222)}
	fr.f.mu.Unlock()
	res := must(fr.apply(fullReq()))
	for _, c := range res.Changes {
		if !c.OK {
			t.Fatalf("%s: %s", c.Kind, c.Error)
		}
	}
	if _, ok := fr.f.tokens[oldID]; ok {
		t.Error("old token still there")
	}
	for _, j := range entriesOf(fr.rig, kindToken) {
		if j.Undo["refresh_token_id"] == oldID && (!j.Undone || j.Params["undo_note"] != noteReplaced) {
			t.Errorf("old token entry %+v", j)
		}
	}
	if !strings.Contains(string(fr.readFile(fr.profilePath())), "-p 2222") {
		t.Error("block not rewritten")
	}
}

// item 5: a user's key whose comment merely contains ours is not ours.
func TestFullUndoKeepsUserKeyWithOurCommentInside(t *testing.T) {
	fr := newFullRig(t)
	user := userKeyLine(t, "anne@pc")
	fr.f.app = installedApp(user)
	must(fr.apply(fullReq()))
	comment := activeOf(fr.rig, kindSSHKey)[0].Undo["comment"]
	lookalike := userKeyLine(t, "work laptop "+comment)
	fr.f.mu.Lock()
	fr.f.app.options = withKeys(fr.f.app.options, append(appKeys(fr.f.app.options), lookalike))
	fr.f.mu.Unlock()
	must(fr.e.Undo(context.Background(), nil))
	ks := appKeys(fr.f.appSnapshot().options)
	if len(ks) != 2 || ks[0] != user || ks[1] != lookalike {
		t.Errorf("keys %q", ks)
	}
}

// item 7: starting an existing app that already has our key is journalled.
func TestFullExistingAppStartOnlyIsJournalled(t *testing.T) {
	fr := newFullRig(t)
	must(fr.apply(fullReq()))
	fr.f.mu.Lock()
	fr.f.app.state = "stopped"
	fr.f.mu.Unlock()
	res := must(fr.apply(fullReq()))
	i := rowAt(res.Changes, api.ChangeSSHApp, "")
	if i < 0 || !res.Changes[i].OK || res.Changes[i].JournalID == "" {
		t.Fatalf("start row %+v", res.Changes)
	}
	a := activeOf(fr.rig, kindSSHApp)
	if len(a) != 2 || a[1].Undo["key_added"] != "false" {
		t.Fatalf("entries %+v", a)
	}
	for _, k := range []string{"started", "port_set"} {
		if _, ok := a[1].Undo[k]; ok {
			t.Errorf("unread field %s journalled", k)
		}
	}
	// undoing only the start entry leaves the key line (the earlier entry owns it)
	must(fr.e.Undo(context.Background(), []string{a[1].ID}))
	if len(appKeys(fr.f.appSnapshot().options)) != 1 {
		t.Error("the start entry's undo removed the key line")
	}
}

// item 7 and 12: journal failure on the existing-app path restores options and network.
func TestFullExistingAppJournalFailureRestores(t *testing.T) {
	fr := newFullRig(t)
	user := userKeyLine(t, "anne@pc")
	fr.f.app = installedApp(user)
	fr.f.app.network = map[string]any{"22/tcp": nil}
	fr.e.failAppend = func(k string) bool { return k == kindSSHApp }
	res := must(fr.apply(fullReq()))
	failedAt(t, res.Changes, rowAt(res.Changes, api.ChangeSSHApp, ""), keyStateReverted)
	a := fr.f.appSnapshot()
	if ks := appKeys(a.options); len(ks) != 1 || ks[0] != user {
		t.Errorf("keys %q", ks)
	}
	if appPort(a.network) != 0 {
		t.Errorf("port %d was not taken back", appPort(a.network))
	}
	if a.restarts != 0 {
		t.Error("restarted")
	}
}

// A journal write that fails for the key takes the key back, and the empty .ssh folder the program
// had just made with it.
func TestFullSSHKeyTakesBackTheFolderItMadeWhenTheJournalFails(t *testing.T) {
	fr := newFullRig(t)
	fr.e.failAppend = func(k string) bool { return k == kindSSHKey }
	res := must(fr.apply(fullReq()))
	failedAt(t, res.Changes, rowAt(res.Changes, api.ChangeSSHKey, ""), keyStateReverted)
	if !fileGone(filepath.Join(fr.sshDir(), "ha")) {
		t.Error("the key file stayed")
	}
	if !fileGone(fr.sshDir()) {
		t.Error("the empty .ssh folder the program made stayed")
	}
}

// item 12: journal failure of the terminal token takes the token back.
func TestFullShellTokenJournalFailure(t *testing.T) {
	fr := newFullRig(t)
	must(fr.apply(fullRequest())) // Control first: its tokens are kept below
	fr.e.failAppend = func(k string) bool { return k == kindToken }
	res := must(fr.apply(fullReq()))
	failedAt(t, res.Changes, rowAt(res.Changes, api.ChangeToken, shellTarget), keyStateReverted)
	if id, _ := fr.f.shellToken(fr.e.shellTokenName()); id != "" {
		t.Error("the terminal token stayed")
	}
}

// item 12: a pre-existing empty folder and a journal write that fails: the
// copy is there, only not recorded, and the text says so.
func TestFullWorkdirJournalFailureInExistingFolder(t *testing.T) {
	fr := newFullRig(t)
	_ = os.MkdirAll(fr.workdir(), 0o700)
	fr.e.failAppend = func(k string) bool { return k == kindWorkdir }
	res := must(fr.apply(fullReq()))
	failedAt(t, res.Changes, rowAt(res.Changes, api.ChangeWorkdir, ""), keyWorkdirUnrecorded)
	if _, err := os.Stat(filepath.Join(fr.workdir(), "configuration.yaml")); err != nil {
		t.Error("the copy is not there")
	}
}

// item 8: undo against a Home Assistant without a Supervisor.
func TestFullUndoWithoutSupervisor(t *testing.T) {
	fr := newFullRig(t)
	must(fr.apply(fullReq()))
	fr.f.app = nil
	out := must(fr.e.Undo(context.Background(), nil))
	appJ := entriesOf(fr.rig, kindSSHApp)[0]
	for _, r := range out.Results {
		if r.ID == appJ.ID && r.Error != keyUndoNoSupervisor {
			t.Errorf("app undo %q", r.Error)
		}
	}
}

// item 10: an existing app whose user is not root says so.
func TestFullPlanExistingAppNotRoot(t *testing.T) {
	fr := newFullRig(t)
	fr.f.app = installedApp(userKeyLine(t, "anne@pc"))
	rows := fullRows(must(fr.e.ConnectPlan(context.Background(), fullReq())).Changes)
	if rows[1].Text != "change.ssh_app.existing.key.user.plan" || rows[1].Params["user"] != "hassio" {
		t.Fatalf("app row %+v", rows[1])
	}
	fr2 := newFullRig(t)
	fr2.f.app = installedApp()
	fr2.f.app.options["ssh"].(map[string]any)["username"] = "root"
	rows = fullRows(must(fr2.e.ConnectPlan(context.Background(), fullReq())).Changes)
	if rows[1].Text != "change.ssh_app.existing.key.plan" {
		t.Fatalf("root app row %q", rows[1].Text)
	}
}

// items 1 and 2: an app installed by this program whose options were never
// set (no line of ours yet) is still taken away by undo while it is a fresh
// install.
func TestFullUndoUninstallsUnconfiguredInstall(t *testing.T) {
	fr := newFullRig(t)
	fr.f.fail["AddonConfigure"] = &haws.Error{Code: "home_assistant_error"}
	res := must(fr.apply(fullReq()))
	failedAt(t, res.Changes, rowAt(res.Changes, api.ChangeSSHApp, ""), keySSHAppConfig)
	delete(fr.f.fail, "AddonConfigure")
	if j := activeOf(fr.rig, kindSSHApp); len(j) != 1 || j[0].Undo["configured"] == "true" {
		t.Fatalf("entry %+v", j)
	}
	must(fr.e.Undo(context.Background(), nil))
	if fr.f.appSnapshot().installed {
		t.Error("the fresh install was left behind")
	}
}

// ---------------------------------------------------------------- fix round 2

func (fr *fullRig) knownHostsPath() string { return filepath.Join(fr.sshDir(), "ha_known_hosts") }

// acceptsHostKey: does the program's known_hosts file accept key for the real host and port 22?
func (fr *fullRig) acceptsHostKey(t *testing.T, key ssh.PublicKey) bool {
	t.Helper()
	cb, err := knownhosts.New(fr.knownHostsPath())
	if err != nil {
		t.Fatalf("known_hosts file: %v", err)
	}
	return cb("192.168.1.20:22", &net.TCPAddr{IP: net.ParseIP("192.168.1.20"), Port: 22}, key) == nil
}

func TestFullKnownHostsFileIsWrittenAndUndone(t *testing.T) {
	fr := newFullRig(t)
	p := must(fr.e.ConnectPlan(context.Background(), fullReq()))
	login := fullRows(p.Changes)[2]
	if login.Text != "change.ssh_login.plan" || login.Params["known_hosts_file"] != fr.knownHostsPath() {
		t.Fatalf("login row %+v", login)
	}
	must(fr.apply(fullReq()))
	raw := string(fr.readFile(fr.knownHostsPath()))
	if !strings.HasPrefix(raw, "192.168.1.20 ssh-") || strings.Count(raw, "\n") != 1 {
		t.Fatalf("known_hosts content %q", raw)
	}
	if !fr.acceptsHostKey(t, fr.srv.HostKey) {
		t.Error("the file does not accept the server's host key")
	}
	other, _, _ := ed25519.GenerateKey(rand.Reader)
	otherKey, _ := ssh.NewPublicKey(other)
	if fr.acceptsHostKey(t, otherKey) {
		t.Error("the file accepts another key")
	}
	prof := string(fr.readFile(fr.profilePath()))
	for _, want := range []string{`-o "UserKnownHostsFile=\"$HOME/.ssh/ha_known_hosts\""`, "-o StrictHostKeyChecking=yes"} {
		if !strings.Contains(prof, want) {
			t.Errorf("profile lacks %q", want)
		}
	}
	if strings.Contains(prof, "accept-new") {
		t.Error("profile still says accept-new")
	}
	if kj := activeOf(fr.rig, kindSSHKey); len(kj) != 1 || kj[0].Undo["known_hosts_path"] != fr.knownHostsPath() {
		t.Fatalf("key entry %+v", kj)
	}
	for _, r := range must(fr.e.Undo(context.Background(), nil)).Results {
		if !r.OK {
			t.Errorf("undo %s: %s", r.ID, r.Error)
		}
	}
	if !fileGone(fr.knownHostsPath()) {
		t.Error("undo left the known_hosts file")
	}
}

func TestFullKnownHostsRepairedAfterReinstall(t *testing.T) {
	fr := newFullRig(t)
	must(fr.apply(fullReq()))
	old := fr.srv.CurrentHostKey()
	fr.srv.Rotate() // the app was reinstalled: a new host key
	res := must(fr.apply(fullReq()))
	for _, c := range res.Changes {
		if !c.OK {
			t.Fatalf("%s: %s", c.Kind, c.Error)
		}
	}
	if !fr.acceptsHostKey(t, fr.srv.CurrentHostKey()) || fr.acceptsHostKey(t, old) {
		t.Error("the file does not hold exactly the new key")
	}
	if n := strings.Count(string(fr.readFile(fr.knownHostsPath())), "\n"); n != 1 {
		t.Errorf("%d lines", n)
	}
}

func TestFullKnownHostsOfTheUserIsNeverReplaced(t *testing.T) {
	fr := newFullRig(t)
	if err := os.MkdirAll(fr.sshDir(), 0o700); err != nil {
		t.Fatal(err)
	}
	mine := "github.com ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIOMqqnkVzrm0SdG6UOoqKLsabgH5C9okWi0dh2l9GKJl\nexample.org ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIOMqqnkVzrm0SdG6UOoqKLsabgH5C9okWi0dh2l9GKJl\n"
	if err := os.WriteFile(fr.knownHostsPath(), []byte(mine), 0o644); err != nil {
		t.Fatal(err)
	}
	res := must(fr.apply(fullReq()))
	failedAt(t, res.Changes, rowAt(res.Changes, api.ChangeSSHLogin, ""), keyKnownHostsInTheWay)
	if string(fr.readFile(fr.knownHostsPath())) != mine {
		t.Fatal("the user's file was changed")
	}
	out := must(fr.e.Undo(context.Background(), nil))
	skipped := false
	for _, r := range out.Results {
		skipped = skipped || r.Error == keyUndoSkipped
	}
	if !skipped {
		t.Errorf("undo results %+v", out.Results)
	}
	if string(fr.readFile(fr.knownHostsPath())) != mine {
		t.Fatal("undo changed the user's file")
	}
}

// a home prepared by the previous build: accept-new block, a key entry without a known_hosts path
func TestFullOldProfileBlockIsRewritten(t *testing.T) {
	fr := newFullRig(t)
	must(fr.apply(fullReq()))
	_ = os.Remove(fr.knownHostsPath())
	cur := string(fr.readFile(fr.profilePath()))
	oldBlock := strings.Replace(cur, ` -o "UserKnownHostsFile=\"$HOME/.ssh/ha_known_hosts\"" -o StrictHostKeyChecking=yes`, ` -o StrictHostKeyChecking=accept-new`, 1)
	if oldBlock == cur {
		t.Fatal("could not build the old block")
	}
	if err := os.WriteFile(fr.profilePath(), []byte(oldBlock), 0o600); err != nil {
		t.Fatal(err)
	}
	info, err := full.ProfileInspect(fr.profilePath())
	if err != nil {
		t.Fatal(err)
	}
	must(struct{}{}, fr.e.store.Update(func(d *state.Data) {
		for i := range d.Journal {
			switch d.Journal[i].Kind {
			case kindProfile:
				d.Journal[i].Undo["block_fp"] = info.BlockFingerprint
				delete(d.Journal[i].Undo, "known_hosts")
			case kindSSHKey:
				delete(d.Journal[i].Undo, "known_hosts_path")
			}
		}
	}))
	rows := fullRows(must(fr.e.ConnectPlan(context.Background(), fullReq())).Changes)
	var texts []string
	for _, r := range rows {
		texts = append(texts, r.Text)
	}
	if !slices.Contains(texts, "change.profile.update.plan") {
		t.Fatalf("no update row: %v", texts)
	}
	res := must(fr.apply(fullReq()))
	for _, c := range res.Changes {
		if !c.OK {
			t.Fatalf("%s: %s", c.Kind, c.Error)
		}
	}
	now := string(fr.readFile(fr.profilePath()))
	if strings.Contains(now, "accept-new") || !strings.Contains(now, "ha_known_hosts") {
		t.Errorf("block not rewritten:\n%s", strings.ReplaceAll(now, "HA_TOKEN", "T"))
	}
	if !fr.acceptsHostKey(t, fr.srv.HostKey) {
		t.Error("known_hosts not written")
	}
	// the old key entry now knows the file, so undo removes it
	if kj := activeOf(fr.rig, kindSSHKey); len(kj) != 1 || kj[0].Undo["known_hosts_path"] != fr.knownHostsPath() {
		t.Errorf("key entry %+v", kj)
	}
	must(fr.e.Undo(context.Background(), nil))
	if !fileGone(fr.knownHostsPath()) {
		t.Error("undo left the known_hosts file")
	}
}

func TestFullWorkdirFromAnEarlierRunHasARow(t *testing.T) {
	ctx := context.Background()
	check := func(t *testing.T, fr *fullRig) {
		t.Helper()
		rows := fullRows(must(fr.e.ConnectPlan(ctx, fullReq())).Changes)
		w := rows[len(rows)-1]
		if w.Kind != api.ChangeWorkdir || w.Text != "change.workdir.earlier.plan" || w.Params["folder"] != fr.workdir() {
			t.Fatalf("last row %+v", w)
		}
	}
	t.Run("after undo", func(t *testing.T) {
		fr := newFullRig(t)
		must(fr.apply(fullReq()))
		must(fr.e.Undo(ctx, nil))
		check(t, fr)
	})
	t.Run("second apply", func(t *testing.T) {
		fr := newFullRig(t)
		must(fr.apply(fullReq()))
		check(t, fr)
		res := must(fr.apply(fullReq()))
		i := rowAt(res.Changes, api.ChangeWorkdir, "")
		if i < 0 || !res.Changes[i].OK || res.Changes[i].Text != "change.workdir.earlier.done" {
			t.Fatalf("workdir result %+v", res.Changes)
		}
		check(t, fr)
	})
}

// A token with the program's name that the notes do not know (state lost):
// the plan says it will be replaced, the apply removes it first and records the new one.
func TestFullTokenOfAnEarlierRunUnknownToTheNotesIsReplaced(t *testing.T) {
	fr := newFullRig(t)
	fr.f.mu.Lock()
	fr.f.uniqueNames = true
	fr.f.tokens["aaaaaaaaaaaaaaaa"] = tokenInfo{ID: "aaaaaaaaaaaaaaaa", ClientName: fr.e.shellTokenName(), Type: typeLongLived}
	fr.f.mu.Unlock()
	rows := fullRows(must(fr.e.ConnectPlan(context.Background(), fullReq())).Changes)
	i := planRowAt(rows, api.ChangeToken, shellTarget)
	if i < 0 || rows[i].Text != "change.token.shell.replace.plan" {
		t.Fatalf("plan rows %+v", rows)
	}
	res := must(fr.apply(fullReq()))
	for _, c := range res.Changes {
		if !c.OK {
			t.Fatalf("%s: %s", c.Kind, c.Error)
		}
	}
	if _, ok := fr.f.tokens["aaaaaaaaaaaaaaaa"]; ok {
		t.Error("old token still there")
	}
	id, _ := fr.f.shellToken(fr.e.shellTokenName())
	found := false
	for _, j := range activeOf(fr.rig, kindToken) {
		if j.Target == shellTarget && j.Undo["refresh_token_id"] == id {
			found = true
		}
	}
	if id == "" || !found {
		t.Errorf("new token %q not recorded", id)
	}
}

func TestFullTokenRemovalRefusedSaysWhereToDeleteIt(t *testing.T) {
	fr := newFullRig(t)
	fr.f.mu.Lock()
	fr.f.tokens["aaaaaaaaaaaaaaaa"] = tokenInfo{ID: "aaaaaaaaaaaaaaaa", ClientName: fr.e.shellTokenName(), Type: typeLongLived}
	fr.f.fail = map[string]error{"DeleteToken": &haws.Error{Code: "home_assistant_error", Message: "x"}}
	fr.f.mu.Unlock()
	res := must(fr.apply(fullReq()))
	i := rowAt(res.Changes, api.ChangeToken, shellTarget)
	failedAt(t, res.Changes, i, keyTokenDeleteRefused)
	if res.Changes[i].Params["name"] != fr.e.shellTokenName() {
		t.Errorf("params %+v", res.Changes[i].Params)
	}
	if _, ok := fr.f.tokens["aaaaaaaaaaaaaaaa"]; !ok {
		t.Error("token vanished")
	}
	for _, c := range res.Changes[i+1:] {
		if c.OK {
			t.Errorf("a row after the failure ran: %s", c.Kind)
		}
	}
}

// A block of the program's own shape that the notes do not know, for THIS Home
// Assistant, is replaced (a dated copy is kept); the rest of the file stays. For
// another address it is taken: never replaced (see the next test).
func TestFullProfileBlockOfTheProgramsShapeIsReplaced(t *testing.T) {
	fr := newFullRig(t)
	b, err := full.ProfileBlock(full.ProfileVars{Host: testAddr, URL: testBase, Token: "abc", KeyPath: "$HOME/.ssh/ha", KnownHostsPath: "$HOME/.ssh/ha_known_hosts", User: "root", Port: 22})
	if err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(fr.profilePath(), []byte("export A=1\n"+b+"export B=2\n"), 0o600)
	rows := fullRows(must(fr.e.ConnectPlan(context.Background(), fullReq())).Changes)
	i := planRowAt(rows, api.ChangeProfile, "")
	if i < 0 || rows[i].Text != "change.profile.replace_earlier.plan" {
		t.Fatalf("plan rows %+v", rows)
	}
	res := must(fr.apply(fullReq()))
	for _, c := range res.Changes {
		if !c.OK {
			t.Fatalf("%s: %s", c.Kind, c.Error)
		}
	}
	got := string(fr.readFile(fr.profilePath()))
	if !strings.HasPrefix(got, "export A=1\n") || !strings.HasSuffix(got, "export B=2\n") || strings.Contains(got, "\"abc\"") || strings.Count(got, "# >>> plainhome-ai-connector") != 1 {
		t.Errorf("profile %q", got)
	}
	baks, _ := filepath.Glob(fr.profilePath() + ".plainhome-ai-connector-*.bak")
	if len(baks) != 1 {
		t.Errorf("copies %v", baks)
	}
}

func TestFullUnjournalledOwnShapeBlockOfAnotherAddressIsNeverReplaced(t *testing.T) {
	fr := newFullRig(t)
	b, err := full.ProfileBlock(full.ProfileVars{Host: "192.0.2.77", URL: "http://192.0.2.77:8123", Token: "abc", KeyPath: "$HOME/.ssh/ha", KnownHostsPath: "$HOME/.ssh/ha_known_hosts", User: "root", Port: 22})
	if err != nil {
		t.Fatal(err)
	}
	orig := "export A=1\n" + b + "export B=2\n"
	_ = os.WriteFile(fr.profilePath(), []byte(orig), 0o600)
	rows := fullRows(must(fr.e.ConnectPlan(context.Background(), fullReq())).Changes)
	if i := planRowAt(rows, api.ChangeProfile, ""); i < 0 || strings.Contains(rows[i].Text, "replace_earlier") {
		t.Fatalf("plan rows %+v", rows)
	}
	mustApplyOK(t, fr, fullReq())
	if got := string(fr.readFile(fr.profilePath())); !strings.HasPrefix(got, orig) || !strings.Contains(got, "192.0.2.77") {
		t.Errorf("the other address's block changed:\n%s", strings.ReplaceAll(got, "HA_TOKEN", "T"))
	}
}

func TestFullRulesOfAnEarlierRun(t *testing.T) {
	ctx := context.Background()
	newRules := func(fr *fullRig) {
		fr.e.opts.Rules = func(lang string, p map[string]string) string { return "# New rules\nFolder: " + p["folder"] + "\n" }
	}
	agents := func(fr *fullRig) string { return filepath.Join(fr.workdir(), "AGENTS.md") }
	last := func(fr *fullRig) api.Change {
		rows := fullRows(must(fr.e.ConnectPlan(ctx, fullReq())).Changes)
		return rows[len(rows)-1]
	}
	t.Run("unchanged file of ours is replaced", func(t *testing.T) {
		fr := newFullRig(t)
		must(fr.apply(fullReq()))
		newRules(fr)
		if w := last(fr); w.Text != "change.workdir.rules_replace.plan" {
			t.Fatalf("row %+v", w)
		}
		res := must(fr.apply(fullReq()))
		i := rowAt(res.Changes, api.ChangeWorkdir, "")
		if !res.Changes[i].OK || res.Changes[i].Text != "change.workdir.rules_replace.done" {
			t.Fatalf("result %+v", res.Changes[i])
		}
		if got := string(fr.readFile(agents(fr))); !strings.HasPrefix(got, "# New rules") {
			t.Errorf("AGENTS.md %q", got)
		}
		if _, err := os.Stat(filepath.Join(fr.workdir(), "AGENTS.new.md")); err == nil {
			t.Error("side file made")
		}
		// and now it is current: the plain row again
		if w := last(fr); w.Text != "change.workdir.earlier.plan" {
			t.Fatalf("after: %+v", w)
		}
	})
	t.Run("a file the person changed is never overwritten", func(t *testing.T) {
		fr := newFullRig(t)
		must(fr.apply(fullReq()))
		mine := "# my own rules\n"
		_ = os.WriteFile(agents(fr), []byte(mine), 0o644)
		newRules(fr)
		// changed 2026-11-26 (owner's decision): a file of ours the person edited is
		// kept as the person's rules: rules_kept_edited instead of rules_side
		if w := last(fr); !strings.Contains(w.Text, "kept_edited") || !strings.HasSuffix(w.Text, ".plan") {
			t.Fatalf("row %+v", w)
		}
		res := must(fr.apply(fullReq()))
		i := rowAt(res.Changes, api.ChangeWorkdir, "")
		if !res.Changes[i].OK || !strings.Contains(res.Changes[i].Text, "kept_edited") || !strings.HasSuffix(res.Changes[i].Text, ".done") {
			t.Fatalf("result %+v", res.Changes[i])
		}
		if string(fr.readFile(agents(fr))) != mine {
			t.Error("the person's file was changed")
		}
		if got := string(fr.readFile(filepath.Join(fr.workdir(), "AGENTS.new.md"))); !strings.HasPrefix(got, "# New rules") {
			t.Errorf("side file %q", got)
		}
		if wj := activeOf(fr.rig, kindWorkdir); len(wj) != 1 || !strings.Contains(wj[0].Text, "kept_edited") {
			t.Errorf("journal %+v", wj)
		}
	})
	t.Run("a folder with no fingerprint recorded gets a side file", func(t *testing.T) {
		fr := newFullRig(t)
		must(fr.apply(fullReq()))
		_ = fr.e.store.Update(func(d *state.Data) {
			for i := range d.Journal {
				delete(d.Journal[i].Undo, "rules_fp")
			}
		})
		newRules(fr)
		before := string(fr.readFile(agents(fr)))
		must(fr.apply(fullReq()))
		if string(fr.readFile(agents(fr))) != before {
			t.Error("AGENTS.md changed")
		}
		if _, err := os.Stat(filepath.Join(fr.workdir(), "AGENTS.new.md")); err != nil {
			t.Error("no side file")
		}
	})
}

func planRowAt(rows []api.Change, kind api.ChangeKind, target string) int {
	for i, c := range rows {
		if c.Kind == kind && (target == "" || c.Target == target) {
			return i
		}
	}
	return -1
}

// After the earlier key is removed, a failure to make the new one says so plainly.
func TestFullTokenCreationFailsAfterRemovalSaysTheKeyIsGone(t *testing.T) {
	fr := newFullRig(t)
	fr.f.mu.Lock()
	fr.f.tokens["aaaaaaaaaaaaaaaa"] = tokenInfo{ID: "aaaaaaaaaaaaaaaa", ClientName: fr.e.shellTokenName(), Type: typeLongLived}
	fr.f.failTokenName = "terminal"
	fr.f.mu.Unlock()
	res := must(fr.apply(fullReq()))
	failedAt(t, res.Changes, rowAt(res.Changes, api.ChangeToken, shellTarget), keyTokenFailedGone)
}

// The words of the two failure texts reach the person, in both languages.
func TestKeyRemovedFailureTextsSayTheShortcutDoesNotWork(t *testing.T) {
	for lang, want := range map[string]string{"en": "already cancelled", "da": "allerede spærret"} {
		raw, err := os.ReadFile("../../catalog/locales/" + lang + "/engine.json")
		if err != nil {
			t.Fatal(err)
		}
		var m map[string]string
		if err := json.Unmarshal(raw, &m); err != nil {
			t.Fatal(err)
		}
		for _, k := range []string{keyTokenFailedGone, keyProfileWriteFailedGone} {
			if !strings.Contains(m[k], want) || !strings.Contains(m[k], "{file}") == (k == keyProfileWriteFailedGone) {
				t.Errorf("%s %s: %q", lang, k, m[k])
			}
		}
	}
}

// Every plan the builder can make for the profile and token rows has words, on
// every system (with and without a program that runs commands).
func TestFullPlanRowsAlwaysHaveText(t *testing.T) {
	ctx := context.Background()
	blockOf := func(t *testing.T) string {
		b, err := full.ProfileBlock(full.ProfileVars{Host: "h", URL: "http://h:8123", Token: "abc", KeyPath: "$HOME/.ssh/ha", KnownHostsPath: "$HOME/.ssh/ha_known_hosts", User: "root", Port: 22})
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	profiles := map[string]func(*testing.T, *fullRig){
		"no profile":        func(*testing.T, *fullRig) {},
		"profile no block":  func(t *testing.T, fr *fullRig) { _ = os.WriteFile(fr.profilePath(), []byte("export A=1\n"), 0o600) },
		"earlier own block": func(t *testing.T, fr *fullRig) { _ = os.WriteFile(fr.profilePath(), []byte(blockOf(t)), 0o600) },
		"after an apply": func(t *testing.T, fr *fullRig) {
			must(fr.apply(fullReq()))
			fr.f.mu.Lock()
			fr.f.app.network = map[string]any{"22/tcp": float64(2222)}
			fr.f.mu.Unlock()
		},
	}
	tokensOf := map[string]func(*fullRig){
		"no token": func(*fullRig) {},
		"token with id": func(fr *fullRig) {
			fr.f.tokens["a1"] = tokenInfo{ID: "a1", ClientName: fr.e.shellTokenName(), Type: typeLongLived}
		},
		"token without id": func(fr *fullRig) {
			fr.f.tokens["a2"] = tokenInfo{ID: "a2", ClientName: fr.e.legacyShellTokenName(), Type: typeLongLived}
		},
		"two tokens": func(fr *fullRig) {
			fr.f.tokens["a3"] = tokenInfo{ID: "a3", ClientName: fr.e.shellTokenName(), Type: typeLongLived}
			fr.f.tokens["a4"] = tokenInfo{ID: "a4", ClientName: fr.e.shellTokenName(), Type: typeLongLived}
		},
	}
	for pn, pf := range profiles {
		for tn, tf := range tokensOf {
			for _, noShell := range []bool{false, true} {
				t.Run(pn+"/"+tn+"/noShell="+boolStr(noShell), func(t *testing.T) {
					fr := newFullRig(t)
					pf(t, fr)
					tf(fr)
					fr.e.forceNoShell = noShell
					res, err := fr.e.ConnectPlan(ctx, fullReq())
					if err != nil {
						t.Fatal("refused: " + keyOf(err))
					}
					for i, c := range res.Changes {
						if strings.TrimSpace(c.Text) == "" {
							t.Errorf("row %d (%s) has no text", i, c.Kind)
						}
					}
				})
			}
		}
	}
}

func TestFullTokenOfAnotherInstallWithTheSameComputerNameIsLeftAlone(t *testing.T) {
	fr := newFullRig(t)
	other := "PlainHome AI Connector: terminal on anne-laptop (zzzzzz)"
	fr.f.mu.Lock()
	fr.f.uniqueNames = true
	fr.f.tokens["bbbbbbbbbbbbbbbb"] = tokenInfo{ID: "bbbbbbbbbbbbbbbb", ClientName: other, Type: typeLongLived}
	fr.f.mu.Unlock()
	rows := fullRows(must(fr.e.ConnectPlan(context.Background(), fullReq())).Changes)
	if i := planRowAt(rows, api.ChangeToken, shellTarget); i < 0 || rows[i].Text != "change.token.shell.plan" {
		t.Fatalf("plan rows %+v", rows)
	}
	must(fr.apply(fullReq()))
	if _, ok := fr.f.tokens["bbbbbbbbbbbbbbbb"]; !ok {
		t.Error("another installation's key was removed")
	}
	if a, b := fr.e.installID(), fr.e.installID(); a != b || len(a) != 6 {
		t.Errorf("install id %q %q", a, b)
	}
}

func TestFullTokenWithoutIdFromAnOlderBuildIsRecognisedAndWarned(t *testing.T) {
	fr := newFullRig(t)
	fr.f.mu.Lock()
	fr.f.uniqueNames = true
	fr.f.tokens["cccccccccccccccc"] = tokenInfo{ID: "cccccccccccccccc", ClientName: fr.e.legacyShellTokenName(), Type: typeLongLived}
	fr.f.mu.Unlock()
	rows := fullRows(must(fr.e.ConnectPlan(context.Background(), fullReq())).Changes)
	i := planRowAt(rows, api.ChangeToken, shellTarget)
	if i < 0 || rows[i].Text != "change.token.shell.replace_legacy_shared.plan" || rows[i].Params["name"] != fr.e.legacyShellTokenName() {
		t.Fatalf("plan rows %+v", rows)
	}
	res := must(fr.apply(fullReq()))
	for _, c := range res.Changes {
		if !c.OK {
			t.Fatalf("%s: %s", c.Kind, c.Error)
		}
	}
	if _, ok := fr.f.tokens["cccccccccccccccc"]; ok {
		t.Error("old key still there")
	}
}

func TestFullRulesFromEarlierBuilds(t *testing.T) {
	ctx := context.Background()
	oldText := func(fr *fullRig, base string) string {
		return "# Old shipped rules\nFolder: " + fr.workdir() + "\nHome Assistant: " + base + "\n"
	}
	legacy := func(fr *fullRig) {
		fr.e.opts.LegacyRules = func(p map[string]string) []string {
			return []string{"# Old shipped rules\nFolder: " + p["folder"] + "\nHome Assistant: " + p["ha_url"] + "\n"}
		}
		fr.e.opts.Rules = func(lang string, p map[string]string) string { return "# New rules\nFolder: " + p["folder"] + "\n" }
	}
	noFP := func(fr *fullRig) {
		_ = fr.e.store.Update(func(d *state.Data) {
			for i := range d.Journal {
				delete(d.Journal[i].Undo, "rules_fp")
			}
		})
	}
	t.Run("unchanged old version is replaced", func(t *testing.T) {
		fr := newFullRig(t)
		must(fr.apply(fullReq()))
		noFP(fr)
		legacy(fr)
		_ = os.WriteFile(filepath.Join(fr.workdir(), "AGENTS.md"), []byte(oldText(fr, testBase)), 0o644)
		res := must(fr.apply(fullReq()))
		i := rowAt(res.Changes, api.ChangeWorkdir, "")
		if res.Changes[i].Text != "change.workdir.rules_replace.done" {
			t.Fatalf("%+v", res.Changes[i])
		}
		if got := string(fr.readFile(filepath.Join(fr.workdir(), "AGENTS.md"))); !strings.HasPrefix(got, "# New rules") {
			t.Errorf("AGENTS.md %q", got)
		}
	})
	t.Run("old version with one character changed gets a side file", func(t *testing.T) {
		fr := newFullRig(t)
		must(fr.apply(fullReq()))
		noFP(fr)
		legacy(fr)
		mine := strings.Replace(oldText(fr, testBase), "Old", "Odd", 1)
		_ = os.WriteFile(filepath.Join(fr.workdir(), "AGENTS.md"), []byte(mine), 0o644)
		must(fr.apply(fullReq()))
		if string(fr.readFile(filepath.Join(fr.workdir(), "AGENTS.md"))) != mine {
			t.Error("changed file overwritten")
		}
		if _, err := os.Stat(filepath.Join(fr.workdir(), "AGENTS.new.md")); err != nil {
			t.Error("no side file")
		}
	})
	t.Run("a person's AGENTS.new.md is not overwritten and the real name is shown", func(t *testing.T) {
		fr := newFullRig(t)
		must(fr.apply(fullReq()))
		noFP(fr)
		legacy(fr)
		_ = os.WriteFile(filepath.Join(fr.workdir(), "AGENTS.md"), []byte("mine\n"), 0o644)
		_ = os.WriteFile(filepath.Join(fr.workdir(), "AGENTS.new.md"), []byte("theirs\n"), 0o644)
		rows := fullRows(must(fr.e.ConnectPlan(ctx, fullReq())).Changes)
		if w := rows[len(rows)-1]; w.Params["side"] != "AGENTS.new-2.md" {
			t.Fatalf("plan row %+v", w)
		}
		must(fr.apply(fullReq()))
		if string(fr.readFile(filepath.Join(fr.workdir(), "AGENTS.new.md"))) != "theirs\n" {
			t.Error("overwritten")
		}
		if wj := activeOf(fr.rig, kindWorkdir); len(wj) != 1 || wj[0].Params["side"] != "AGENTS.new-2.md" {
			t.Errorf("journal %+v", wj)
		}
	})
	t.Run("an unchanged current file without a fingerprint is recorded", func(t *testing.T) {
		fr := newFullRig(t)
		must(fr.apply(fullReq()))
		noFP(fr)
		must(fr.apply(fullReq())) // same rules: the plain row
		if wj := activeOf(fr.rig, kindWorkdir); len(wj) != 1 || wj[0].Undo["rules_fp"] == "" {
			t.Fatalf("not recorded: %+v", wj)
		}
		fr.e.opts.Rules = func(lang string, p map[string]string) string { return "# Newer\nFolder: " + p["folder"] + "\n" }
		must(fr.apply(fullReq()))
		if _, err := os.Stat(filepath.Join(fr.workdir(), "AGENTS.new.md")); err == nil {
			t.Error("side file made for an unchanged file")
		}
		if got := string(fr.readFile(filepath.Join(fr.workdir(), "AGENTS.md"))); !strings.HasPrefix(got, "# Newer") {
			t.Errorf("not replaced: %q", got)
		}
	})
}

// A lost connection after the earlier key was removed says the same as any other failure there:
// the earlier key is already removed and the shortcut waits for this step.
func TestFullLostConnectionAfterKeyRemovalSaysTheKeyIsGone(t *testing.T) {
	fr := newFullRig(t)
	fr.f.mu.Lock()
	fr.f.tokens["aaaaaaaaaaaaaaaa"] = tokenInfo{ID: "aaaaaaaaaaaaaaaa", ClientName: fr.e.shellTokenName(), Type: typeLongLived}
	fr.f.lostAfter = map[string]bool{"CreateToken": true}
	fr.f.mu.Unlock()
	res := must(fr.apply(fullReq()))
	failedAt(t, res.Changes, rowAt(res.Changes, api.ChangeToken, shellTarget), keyTokenFailedGone)
}

// A working Full setup from a build before the per-installation id: the key under this computer's
// bare name is known to the journal and the profile block is intact, so nothing is replaced.
func TestFullWorkingSetupFromBeforeTheInstallIdKeepsItsKey(t *testing.T) {
	fr := newFullRig(t)
	for _, c := range must(fr.apply(fullReq())).Changes {
		if !c.OK {
			t.Fatalf("%s: %s", c.Kind, c.Error)
		}
	}
	// what an older build left: the same key, named without the id
	fr.f.mu.Lock()
	n := 0
	for id, tk := range fr.f.tokens {
		if tk.ClientName == fr.e.shellTokenName() {
			tk.ClientName = fr.e.legacyShellTokenName()
			fr.f.tokens[id] = tk
			n++
		}
	}
	fr.f.mu.Unlock()
	if n != 1 {
		t.Fatalf("%d terminal keys", n)
	}
	rows := fullRows(must(fr.e.ConnectPlan(context.Background(), fullReq())).Changes)
	if i := planRowAt(rows, api.ChangeToken, shellTarget); i >= 0 {
		t.Errorf("the key would be replaced: %+v", rows[i])
	}
	if i := planRowAt(rows, api.ChangeProfile, ""); i >= 0 {
		t.Errorf("the profile block would be rewritten: %+v", rows[i])
	}
}

// The key names carry the program's name; the name of an older build's terminal
// key stays as those builds made it, or it would match nothing.
func TestKeyNamesCarryTheProgramName(t *testing.T) {
	fr := newFullRig(t)
	h := fr.e.host
	if got, want := fr.e.clientName("claude_code"), "PlainHome AI Connector: Claude Code on "+h; got != want {
		t.Errorf("assistant key %q, want %q", got, want)
	}
	if got, want := fr.e.shellTokenName(), "PlainHome AI Connector: terminal on "+h+" ("+fr.e.installID()+")"; got != want {
		t.Errorf("terminal key %q, want %q", got, want)
	}
	if got, want := fr.e.legacyShellTokenName(), "AI setup: terminal on "+h; got != want {
		t.Errorf("older build's terminal key %q, want %q", got, want)
	}
}
