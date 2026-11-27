package full

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func cfgVars(user string) SSHConfigVars {
	return SSHConfigVars{Host: "192.168.1.20", User: "root", Port: 2222,
		KeyPath:        `C:\Users\` + user + `\.ssh\ha`,
		KnownHostsPath: `C:\Users\` + user + `\.ssh\ha_known_hosts`}
}

func TestSSHConfigTextShape(t *testing.T) {
	s, err := SSHConfigText(cfgVars(`O'Brien and Søren 100%`))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"Host plainhome-ai-connector-helper\n", "  HostName 192.168.1.20\n", "  Port 2222\n", "  User root\n",
		`  IdentityFile "C:/Users/O'Brien and Søren 100%%/.ssh/ha"` + "\n",
		`  UserKnownHostsFile "C:/Users/O'Brien and Søren 100%%/.ssh/ha_known_hosts"` + "\n",
		"  StrictHostKeyChecking yes\n", "  IdentitiesOnly yes\n", "  BatchMode yes\n", "  Ciphers aes256-gcm@openssh.com\n",
	} {
		if !strings.Contains(s, want) {
			t.Errorf("missing %q in\n%s", want, s)
		}
	}
	if !ownSSHConfig([]byte(s)) || !ownSSHConfig([]byte(strings.ReplaceAll(s, "\n", "\r\n"))) {
		t.Error("the program's own text is not recognised")
	}
	for _, bad := range []SSHConfigVars{
		{Host: "a b", User: "root", Port: 22, KeyPath: `C:\k`, KnownHostsPath: `C:\k`},
		{Host: "h", User: "Root;x", Port: 22, KeyPath: `C:\k`, KnownHostsPath: `C:\k`},
		{Host: "h", User: "root", Port: 0, KeyPath: `C:\k`, KnownHostsPath: `C:\k`},
		{Host: "h", User: "root", Port: 22, KeyPath: `C:\k"x`, KnownHostsPath: `C:\k`},
		{Host: "h", User: "root", Port: 22, KeyPath: "C:\\k\nProxyCommand calc", KnownHostsPath: `C:\k`},
		{Host: "h", User: "root", Port: 22, KeyPath: `relative`, KnownHostsPath: `C:\k`},
	} {
		if _, err := SSHConfigText(bad); err == nil {
			t.Errorf("accepted %+v", bad)
		}
	}
}

// What ssh would really receive: the generated file is read by the real ssh
// client (`ssh -G` prints the settings it would use), with a space, an
// apostrophe and a non-ASCII letter in the user's folder name. The Windows
// path form is checked on its own text above; this checks the quoting rules
// with paths this system accepts.
func TestSSHConfigIsReadByRealSSH(t *testing.T) {
	ssh, err := exec.LookPath("ssh")
	if err != nil || runtime.GOOS == "windows" {
		t.Skip("no ssh client to ask")
	}
	for _, user := range []string{"plain", "A B", "O'Brien", "Søren Ø", `100%`, "A B's Ø"} {
		dir := filepath.Join(t.TempDir(), user, ".ssh")
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		v := SSHConfigVars{Host: "192.0.2.10", User: "root", Port: 2223, KeyPath: filepath.Join(dir, "ha"), KnownHostsPath: filepath.Join(dir, "ha_known_hosts")}
		cfg := filepath.Join(dir, "ha_ssh_config")
		if err := WriteSSHConfig(cfg, v); err != nil {
			t.Fatal(err)
		}
		// the argument vector of ha_ssh.ps1: -F <file> -- <alias>, and then the remote command
		out, err := exec.Command(ssh, "-G", "-F", cfg, "--", SSHConfigAlias, "ls /config").CombinedOutput()
		if err != nil {
			t.Fatalf("%q: %v\n%s", user, err, out)
		}
		got := map[string]string{}
		for _, l := range strings.Split(string(out), "\n") {
			if k, val, ok := strings.Cut(l, " "); ok && got[k] == "" {
				got[k] = val
			}
		}
		for k, want := range map[string]string{
			"hostname": "192.0.2.10", "port": "2223", "user": "root", "identityfile": v.KeyPath, "userknownhostsfile": v.KnownHostsPath,
			"stricthostkeychecking": "true", "identitiesonly": "yes", "batchmode": "yes", "ciphers": "aes256-gcm@openssh.com",
		} {
			g := got[k]
			if k == "identityfile" {
				g = strings.ReplaceAll(g, "%%", "%") // ssh -G shows the file name before it expands %-tokens
			}
			if k == "identitiesonly" || k == "batchmode" {
				g = strings.ToLower(g)
				if g == "true" {
					g = "yes"
				}
			}
			if g != want {
				t.Errorf("%q: %s = %q, want %q", user, k, g, want)
			}
		}
		if got["proxycommand"] != "" {
			t.Errorf("%q: a proxy command appeared: %q", user, got["proxycommand"])
		}
	}
}

// With `--` before the destination nothing after it is read as an ssh option:
// -oProxyCommand, -E and -L stay plain words of the remote command.
func TestSSHOptionsAfterTheDestinationAreNotOptions(t *testing.T) {
	ssh, err := exec.LookPath("ssh")
	if err != nil || runtime.GOOS == "windows" {
		t.Skip("no ssh client to ask")
	}
	dir := t.TempDir()
	cfg := filepath.Join(dir, "cfg")
	v := SSHConfigVars{Host: "192.0.2.10", User: "root", Port: 22, KeyPath: filepath.Join(dir, "k"), KnownHostsPath: filepath.Join(dir, "kh")}
	if err := WriteSSHConfig(cfg, v); err != nil {
		t.Fatal(err)
	}
	for _, extra := range [][]string{{"-oProxyCommand=touch " + filepath.Join(dir, "pwned")}, {"-E", filepath.Join(dir, "log")}, {"-L", "9999:127.0.0.1:1"}} {
		args := append([]string{"-G", "-F", cfg, "--", SSHConfigAlias}, extra...)
		out, err := exec.Command(ssh, args...).CombinedOutput()
		if err != nil {
			t.Fatalf("%v: %v\n%s", extra, err, out)
		}
		s := strings.ToLower(string(out))
		if strings.Contains(s, "\nproxycommand ") || strings.Contains(s, "\nlocalforward ") || strings.Contains(s, "pwned") {
			t.Errorf("%v was read as an option:\n%s", extra, out)
		}
		if _, err := os.Stat(filepath.Join(dir, "log")); err == nil {
			t.Errorf("%v made a log file", extra)
		}
	}
	// and without `--` the same words WOULD be options: the test proves that it matters
	out, _ := exec.Command(ssh, "-G", "-F", cfg, SSHConfigAlias, "-oProxyCommand=x").CombinedOutput()
	if !strings.Contains(string(out), "proxycommand x") {
		t.Skip("this ssh reads no options after the destination; the guard cannot be shown here")
	}
}

func TestSSHConfigOwnership(t *testing.T) {
	dir := t.TempDir()
	cfg := filepath.Join(dir, "ha_ssh_config")
	v := cfgVars("anne")
	if err := WriteSSHConfig(cfg, v); err != nil {
		t.Fatal(err)
	}
	if fi, _ := os.Stat(cfg); runtime.GOOS != "windows" && fi.Mode().Perm() != 0o600 {
		t.Errorf("mode %v", fi.Mode())
	}
	// written again with new values: replaced (the file is the program's)
	v.Port = 22
	if err := WriteSSHConfig(cfg, v); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(cfg); !strings.Contains(string(b), "Port 22\n") {
		t.Fatal("not rewritten")
	}
	if err := RemoveSSHConfig(cfg); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(cfg); err == nil {
		t.Fatal("not removed")
	}
	// a file that is not ours is never replaced and never removed; an edited one neither
	for _, content := range []string{"Host *\n  ProxyCommand evil\n", func() string { s, _ := SSHConfigText(cfgVars("anne")); return s + "  ProxyCommand evil\n" }()} {
		os.WriteFile(cfg, []byte(content), 0o600)
		if err := WriteSSHConfig(cfg, v); err == nil || !strings.Contains(err.Error(), "in the way") {
			t.Fatalf("replaced a foreign file: %v", err)
		}
		if err := RemoveSSHConfig(cfg); err != ErrChanged {
			t.Fatalf("removed a foreign file: %v", err)
		}
		if b, _ := os.ReadFile(cfg); string(b) != content {
			t.Fatal("a foreign file was changed")
		}
	}
	if runtime.GOOS != "windows" {
		target := filepath.Join(dir, "elsewhere")
		os.WriteFile(target, []byte("x"), 0o600)
		l := filepath.Join(dir, "link")
		if os.Symlink(target, l) == nil {
			if err := WriteSSHConfig(l, v); err == nil {
				t.Error("wrote through a link")
			}
			if b, _ := os.ReadFile(target); string(b) != "x" {
				t.Error("the link target changed")
			}
		}
	}
	// a missing file is no error to remove
	if err := RemoveSSHConfig(filepath.Join(dir, "none")); err != nil {
		t.Fatal(err)
	}
}
