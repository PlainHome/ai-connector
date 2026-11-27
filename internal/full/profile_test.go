package full

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

var t0 = time.Date(2026, 11, 22, 12, 0, 0, 0, time.UTC)

func vars(tok string) ProfileVars {
	return ProfileVars{Host: "ha.local", URL: "http://ha.local:8123", Token: tok, KeyPath: "$HOME/.ssh/ha", KnownHostsPath: "$HOME/.ssh/ha_known_hosts", User: "root", Port: 22}
}

func tok(c string) string { return "tk-" + strings.Repeat(c, 30) }

func put(t *testing.T, content string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), ".profile")
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

func get(t *testing.T, p string) string {
	t.Helper()
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestProfileBlockExact(t *testing.T) {
	got, err := ProfileBlock(vars("TOKEN"))
	if err != nil {
		t.Fatal(err)
	}
	want := "# >>> plainhome-ai-connector (managed, remove with the wizard's undo)\n" +
		"# Access to Home Assistant. Secret: never in git, never in a chat.\n" +
		"export HA_HOST=\"ha.local\"\n" +
		"export HA_URL=\"http://ha.local:8123\"\n" +
		"export HA_TOKEN=\"TOKEN\"\n" +
		"ha_ssh() { ssh -i \"$HOME/.ssh/ha\" -p 22 -o IdentitiesOnly=yes -o \"UserKnownHostsFile=\\\"$HOME/.ssh/ha_known_hosts\\\"\" -o StrictHostKeyChecking=yes \"root@$HA_HOST\" \"$@\"; }\n" +
		"# <<< plainhome-ai-connector\n"
	if got != want {
		t.Fatalf("got:\n%s", got)
	}
}

func TestProfileBlockRefusesUnsafe(t *testing.T) {
	bad := []string{`a"b`, "a$b", "a`b", `a\b`, "a b", "a\nb", "a\tb", "a!b", ""}
	for _, s := range bad {
		for _, field := range []string{"token", "host", "user", "url"} {
			v := vars(tok("a"))
			switch field {
			case "token":
				v.Token = s
			case "host":
				v.Host = s
			case "user":
				v.User = s
			case "url":
				v.URL = s
			}
			if _, err := ProfileBlock(v); err == nil {
				t.Errorf("%s %q accepted", field, s)
			}
		}
	}
	v := vars("x")
	for _, kp := range []string{"$X/.ssh/ha", `C:\a\b`, "a\"b", "/a$(b)", ""} {
		v.KeyPath = kp
		if _, err := ProfileBlock(v); err == nil {
			t.Errorf("key path %q accepted", kp)
		}
	}
	v = vars("x")
	v.Port = 0
	if _, err := ProfileBlock(v); err == nil {
		t.Error("port 0 accepted")
	}
}

func TestProfileCreate(t *testing.T) {
	p := filepath.Join(t.TempDir(), ".profile")
	res, err := ProfileWrite(p, vars(tok("a")), t0)
	if err != nil {
		t.Fatal(err)
	}
	block, _ := ProfileBlock(vars(tok("a")))
	if !res.Created || res.BackupPath != "" || get(t, p) != block {
		t.Fatalf("%+v", res)
	}
	if runtime.GOOS != "windows" {
		fi, _ := os.Stat(p)
		if fi.Mode().Perm() != 0o600 {
			t.Fatalf("mode %o", fi.Mode().Perm())
		}
	}
}

var originals = map[string]string{
	"lf":         "export PATH=\"$HOME/bin:$PATH\"\nexport HA_TOKEN=\"mine\"\n",
	"crlf":       "export A=1\r\nexport HA_TOKEN=\"mine\"\r\nha_ssh() { :; }\r\n",
	"no newline": "export A=1\nexport HA_TOKEN=\"mine\"",
	"crlf no nl": "export A=1\r\nexport B=2",
	"cr at end":  "x\r",
	"empty":      "",
	"newline":    "\n",
}

func TestProfileKeepsUserBytesAndRemovesExactly(t *testing.T) {
	for name, orig := range originals {
		t.Run(name, func(t *testing.T) {
			p := put(t, orig)
			res, err := ProfileWrite(p, vars(tok("a")), t0)
			if err != nil {
				t.Fatal(err)
			}
			after := get(t, p)
			if res.Created || !strings.Contains(after, "# >>> plainhome-ai-connector") || !strings.HasPrefix(after, orig) {
				t.Fatalf("after: %q", after)
			}
			if orig != "" && res.BackupPath == "" {
				t.Fatal("no dated copy")
			}
			if orig != "" && get(t, res.BackupPath) != orig {
				t.Fatal("copy differs from the old content")
			}
			if strings.Contains(after[len(orig):], "\r") {
				t.Fatal("block is not LF only")
			}
			// the user's lines also survive when text follows the block
			p2 := put(t, orig)
			ProfileWrite(p2, vars(tok("a")), t0)
			changed, err := ProfileRemove(p, false, "", t0)
			if err != nil || !changed {
				t.Fatalf("remove %v %v", changed, err)
			}
			if got := get(t, p); got != orig {
				t.Fatalf("after remove %q want %q", got, orig)
			}
		})
	}
}

func TestProfileSurroundedBlockReplaced(t *testing.T) {
	before := "export HA_TOKEN=\"user-before\"\r\n"
	after := "export HA_TOKEN=\"user-after\"\nha_ssh() { :; }"
	b1, _ := ProfileBlock(vars(tok("a")))
	p := put(t, before+b1+after)
	res, err := ProfileWrite(p, vars(tok("b")), t0)
	if err != nil {
		t.Fatal(err)
	}
	b2, _ := ProfileBlock(vars(tok("b")))
	if got := get(t, p); got != before+b2+after {
		t.Fatalf("got %q", got)
	}
	if strings.Count(get(t, p), "# >>> plainhome-ai-connector") != 1 {
		t.Fatal("two blocks")
	}
	if get(t, res.BackupPath) != before+b1+after {
		t.Fatal("copy is not the old content")
	}
	if _, err := ProfileRemove(p, true, "", t0); err != nil {
		t.Fatal(err)
	}
	if got := get(t, p); got != before+after {
		t.Fatalf("after remove %q", got)
	}
}

func TestProfileWriteTwice(t *testing.T) {
	p := put(t, "export A=1\n")
	ProfileWrite(p, vars(tok("a")), t0)
	res, err := ProfileWrite(p, vars(tok("b")), t0.Add(time.Second))
	if err != nil {
		t.Fatal(err)
	}
	s := get(t, p)
	if strings.Count(s, "# >>> plainhome-ai-connector") != 1 || strings.Contains(s, tok("a")) || !strings.Contains(s, tok("b")) {
		t.Fatalf("%q", s)
	}
	if res.BackupPath == "" {
		t.Fatal("no copy")
	}
	// the same values again: nothing to do, no new copy
	before, _ := filepath.Glob(p + ".plainhome-ai-connector-*")
	res, err = ProfileWrite(p, vars(tok("b")), t0.Add(2*time.Second))
	after, _ := filepath.Glob(p + ".plainhome-ai-connector-*")
	if err != nil || res.BackupPath != "" || len(before) != len(after) {
		t.Fatalf("%+v %v", res, err)
	}
}

func TestProfileSameSecondCopiesDoNotCollide(t *testing.T) {
	p := put(t, "x\n")
	r1, _ := ProfileWrite(p, vars(tok("a")), t0)
	r2, err := ProfileWrite(p, vars(tok("b")), t0)
	if err != nil || r1.BackupPath == r2.BackupPath {
		t.Fatalf("%v %q %q", err, r1.BackupPath, r2.BackupPath)
	}
}

func TestProfileRemoveDeleteIfEmpty(t *testing.T) {
	p := filepath.Join(t.TempDir(), ".profile")
	ProfileWrite(p, vars(tok("a")), t0)
	changed, err := ProfileRemove(p, true, "", t0)
	if err != nil || !changed {
		t.Fatal(changed, err)
	}
	if _, err := os.Stat(p); err == nil {
		t.Fatal("file not deleted")
	}
	// holds something else: kept
	p = put(t, "export A=1\n")
	ProfileWrite(p, vars(tok("a")), t0)
	ProfileRemove(p, true, "", t0)
	if get(t, p) != "export A=1\n" {
		t.Fatal("user's file changed")
	}
	// not there, or no block: not changed
	if c, err := ProfileRemove(filepath.Join(t.TempDir(), "none"), true, "", t0); c || err != nil {
		t.Fatal(c, err)
	}
	if c, err := ProfileRemove(p, true, "", t0); c || err != nil {
		t.Fatal(c, err)
	}
	// an empty user file is not deleted when no block is in it
	pe := put(t, "")
	if c, _ := ProfileRemove(pe, true, "", t0); c {
		t.Fatal("changed")
	}
	if _, err := os.Stat(pe); err != nil {
		t.Fatal("empty file deleted")
	}
}

func TestProfileDamagedBlockRefused(t *testing.T) {
	good, _ := ProfileBlock(vars(tok("a")))
	begin := strings.Split(good, "\n")[0] + "\n"
	cases := map[string]string{
		"begin only":       "x\n" + begin + "export HA_TOKEN=\"y\"\n",
		"end only":         "x\n# <<< plainhome-ai-connector\n",
		"end before begin": "# <<< plainhome-ai-connector\n" + begin,
		"two blocks":       good + good,
		"nested begin":     begin + begin + "# <<< plainhome-ai-connector\n",
	}
	for name, content := range cases {
		t.Run(name, func(t *testing.T) {
			p := put(t, content)
			if _, err := ProfileWrite(p, vars(tok("a")), t0); !errors.Is(err, ErrProfileDamaged) {
				t.Errorf("write: %v", err)
			}
			if _, err := ProfileRemove(p, true, "", t0); !errors.Is(err, ErrProfileDamaged) {
				t.Errorf("remove: %v", err)
			}
			if _, err := ProfileInspect(p); !errors.Is(err, ErrProfileDamaged) {
				t.Errorf("inspect: %v", err)
			}
			if get(t, p) != content {
				t.Error("file changed")
			}
			if m, _ := filepath.Glob(p + ".*"); len(m) != 0 {
				t.Errorf("leftovers %v", m)
			}
		})
	}
}

func TestProfileRefusesLinks(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("links need privileges on Windows")
	}
	dir := t.TempDir()
	target := filepath.Join(dir, "real")
	os.WriteFile(target, []byte("x\n"), 0o600)
	sym := filepath.Join(dir, "sym")
	os.Symlink(target, sym)
	hard := filepath.Join(dir, "hard")
	os.Link(target, hard)
	for _, p := range []string{sym, hard, target} { // target also has two names now
		if _, err := ProfileWrite(p, vars(tok("a")), t0); !errors.Is(err, ErrProfileLink) {
			t.Errorf("%s: %v", filepath.Base(p), err)
		}
		if _, err := ProfileRemove(p, true, "", t0); !errors.Is(err, ErrProfileLink) {
			t.Errorf("remove %s: %v", filepath.Base(p), err)
		}
		if _, err := ProfileInspect(p); err == nil {
			t.Errorf("inspect %s accepted", filepath.Base(p))
		}
	}
	if get(t, target) != "x\n" {
		t.Fatal("changed")
	}
}

func TestProfileChangedDuringWrite(t *testing.T) {
	p := put(t, "a\n")
	beforeCommit = func() { os.WriteFile(p, []byte("a\nb\n"), 0o644) }
	defer func() { beforeCommit = nil }()
	if _, err := ProfileWrite(p, vars(tok("a")), t0); !errors.Is(err, ErrProfileChanged) {
		t.Fatalf("%v", err)
	}
	if get(t, p) != "a\nb\n" {
		t.Fatal("the user's change was overwritten")
	}
	if m, _ := filepath.Glob(filepath.Dir(p) + "/.plainhome-ai-connector-*"); len(m) != 0 {
		t.Fatalf("leftovers %v", m)
	}
	if m, _ := filepath.Glob(p + ".plainhome-ai-connector-*"); len(m) != 0 {
		t.Fatalf("copy left %v", m)
	}
}

func TestProfileTightensMode(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("no modes")
	}
	p := put(t, "x\n") // 0644
	ProfileWrite(p, vars(tok("a")), t0)
	fi, _ := os.Stat(p)
	if fi.Mode().Perm() != 0o600 {
		t.Fatalf("mode %o", fi.Mode().Perm())
	}
}

func TestProfileInspect(t *testing.T) {
	info, err := ProfileInspect(filepath.Join(t.TempDir(), "none"))
	if err != nil || info != (ProfileInfo{}) {
		t.Fatal(info, err)
	}
	p := put(t, "export HA_TOKEN=\"mine\"\n")
	info, _ = ProfileInspect(p)
	if !info.Exists || info.HasBlock || info.TokenFingerprint != "" {
		t.Fatalf("%+v", info)
	}
	token := tok("z")
	ProfileWrite(p, vars(token), t0)
	info, err = ProfileInspect(p)
	s := sha256.Sum256([]byte(token)) // the algorithm of assistants' fingerprint
	if err != nil || !info.HasBlock || info.TokenFingerprint != hex.EncodeToString(s[:6]) {
		t.Fatalf("%+v %v", info, err)
	}
	// the user's own HA_TOKEN line before the block is not mistaken for ours
	if info.TokenFingerprint == fingerprint("mine") {
		t.Fatal("read the user's line")
	}
}

func TestProfileRemoveRefusesEditedBlock(t *testing.T) {
	p := put(t, "export A=1\n")
	res, err := ProfileWrite(p, vars(tok("a")), t0)
	if err != nil || len(res.BlockFingerprint) != 12 {
		t.Fatalf("%+v %v", res, err)
	}
	info, _ := ProfileInspect(p)
	if info.BlockFingerprint != res.BlockFingerprint {
		t.Fatalf("inspect %q write %q", info.BlockFingerprint, res.BlockFingerprint)
	}
	edited := strings.Replace(get(t, p), "http://ha.local:8123", "http://other.local:8123", 1)
	os.WriteFile(p, []byte(edited), 0o600)
	changed, err := ProfileRemove(p, true, res.BlockFingerprint, t0)
	if changed || !errors.Is(err, ErrChanged) {
		t.Fatalf("%v %v", changed, err)
	}
	if get(t, p) != edited {
		t.Fatal("file changed")
	}
	if m, _ := filepath.Glob(p + ".*"); len(m) != 1 { // only the copy ProfileWrite made
		t.Fatalf("leftovers %v", m)
	}
	if c, err := ProfileRemove(p, true, "", t0); !c || err != nil {
		t.Fatalf("expect empty: %v %v", c, err)
	}
	if get(t, p) != "export A=1\n" {
		t.Fatal("not removed")
	}
	// the right fingerprint removes
	p = put(t, "x\n")
	res, _ = ProfileWrite(p, vars(tok("a")), t0)
	if c, err := ProfileRemove(p, false, res.BlockFingerprint, t0); !c || err != nil {
		t.Fatal(c, err)
	}
	// a block without a trailing newline (file had none) has the same fingerprint
	p = put(t, "x")
	res2, _ := ProfileWrite(p, vars(tok("a")), t0)
	if res2.BlockFingerprint != res.BlockFingerprint {
		t.Fatal("fingerprint depends on the position")
	}
}

func TestBlockFingerprintIgnoresLineEndings(t *testing.T) {
	blk, _ := ProfileBlock(vars(tok("a")))
	crlf := strings.ReplaceAll(blk, "\n", "\r\n")
	p1, p2 := put(t, "a\n"+blk), put(t, "a\r\n"+crlf)
	i1, err1 := ProfileInspect(p1)
	i2, err2 := ProfileInspect(p2)
	if err1 != nil || err2 != nil || i1.BlockFingerprint == "" || i1.BlockFingerprint != i2.BlockFingerprint {
		t.Fatalf("%v %v %q %q", err1, err2, i1.BlockFingerprint, i2.BlockFingerprint)
	}
	if c, err := ProfileRemove(p2, true, i1.BlockFingerprint, t0); !c || err != nil {
		t.Fatal(c, err)
	}
}

func TestProfileAllowLists(t *testing.T) {
	zw := "​"
	set := map[string]func(*ProfileVars, string){
		"host":    func(v *ProfileVars, s string) { v.Host = s },
		"user":    func(v *ProfileVars, s string) { v.User = s },
		"token":   func(v *ProfileVars, s string) { v.Token = s },
		"url":     func(v *ProfileVars, s string) { v.URL = s },
		"keypath": func(v *ProfileVars, s string) { v.KeyPath = s },
		"khpath":  func(v *ProfileVars, s string) { v.KnownHostsPath = s },
	}
	good := map[string]string{"host": "ha.local", "user": "root", "token": tok("a"), "url": "http://ha.local:8123", "keypath": "$HOME/.ssh/ha", "khpath": "$HOME/.ssh/ha_known_hosts"}
	bad := map[string][]string{
		"host":    {"ha" + zw + ".local", "-oProxyCommand", "a b", "ha/x", "a;b", "é"},
		"user":    {"ro" + zw + "ot", "-root", "Root", "a b", "a@b", "1abc"},
		"token":   {"a" + zw + "b", "a b", "a'b", "a;b", "a|b", "a(b"},
		"url":     {"http://ha" + zw + ".local", "ftp://ha", "http://", "http://ha?x=1", "http://ha#f", "http://h a", "http://ha'x", "ha.local:8123"},
		"keypath": {"$HOME/a" + zw, "$HOME/", "$HOME/../x", "$HOME/a/../b", "/home/x/.ssh/ha", "$HOME/a b", "$HOME/a;b"},
		"khpath":  {"$HOME/a" + zw, "$HOME/", "$HOME/../x", "$HOME/a/../b", "/home/x/.ssh/ha_known_hosts", "$HOME/a b", ""},
	}
	for f, list := range bad {
		for _, s := range list {
			v := vars(tok("a"))
			set[f](&v, s)
			if _, err := ProfileBlock(v); err == nil {
				t.Errorf("%s %q accepted", f, s)
			}
		}
	}
	for f, s := range good {
		v := vars(tok("a"))
		set[f](&v, s)
		if _, err := ProfileBlock(v); err != nil {
			t.Errorf("%s %q refused: %v", f, s, err)
		}
	}
	for _, s := range []string{"https://ha.example.org/", "http://[fe80::1]:8123", "http://u@192.168.1.5:8123"} {
		v := vars("x")
		v.URL = s
		if _, err := ProfileBlock(v); err != nil {
			t.Errorf("url %q refused: %v", s, err)
		}
	}
	for _, s := range []string{"my_user", "a-b", "_x"} {
		v := vars("x")
		v.User = s
		if _, err := ProfileBlock(v); err != nil {
			t.Errorf("user %q refused", s)
		}
	}
}

func TestProfileInspectOwnShape(t *testing.T) {
	v := ProfileVars{Host: "ha.local", URL: "http://ha.local:8123", Token: "tok.en-1", KeyPath: "$HOME/.ssh/ha", KnownHostsPath: "$HOME/.ssh/ha_known_hosts", User: "root", Port: 22}
	block, err := ProfileBlock(v)
	if err != nil {
		t.Fatal(err)
	}
	check := func(name, content string, want bool) {
		t.Helper()
		p := filepath.Join(t.TempDir(), ".profile")
		os.WriteFile(p, []byte(content), 0o600)
		info, err := ProfileInspect(p)
		if err != nil || !info.HasBlock || info.OwnShape != want {
			t.Errorf("%s: %+v %v (want shape %v)", name, info, err, want)
		}
	}
	check("own block", "export A=1\n"+block+"echo hi\n", true)
	check("crlf", strings.ReplaceAll(block, "\n", "\r\n"), true)
	check("earlier wording of the first line", strings.Replace(block, " (managed, remove with the wizard's undo)", "", 1), true)
	check("extra line", strings.Replace(block, "export HA_URL", "rm -rf ~\nexport HA_URL", 1), false)
	check("a command in the token", strings.Replace(block, "tok.en-1", "tok$(id)", 1), false)
	check("other ssh options", strings.Replace(block, "IdentitiesOnly=yes", "ProxyCommand=x", 1), false)
	check("path with dots", strings.Replace(block, "$HOME/.ssh/ha\"", "$HOME/../x\"", 1), false)
	check("empty between markers", "# >>> plainhome-ai-connector\n# <<< plainhome-ai-connector\n", false)
}
