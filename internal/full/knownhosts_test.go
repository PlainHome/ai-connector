package full

import (
	"crypto/ed25519"
	"crypto/rand"
	"errors"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"

	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/knownhosts"
)

func testPub(t *testing.T) ssh.PublicKey {
	t.Helper()
	pub, _, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	k, err := ssh.NewPublicKey(pub)
	if err != nil {
		t.Fatal(err)
	}
	return k
}

func TestWriteKnownHostsContent(t *testing.T) {
	for _, c := range []struct {
		host string
		port int
		want string
	}{{"ha.local", 22, "ha.local "}, {"192.168.1.20", 2222, "[192.168.1.20]:2222 "}} {
		path := filepath.Join(t.TempDir(), "ha_known_hosts")
		key, other := testPub(t), testPub(t)
		if err := WriteKnownHosts(path, c.host, c.port, key); err != nil {
			t.Fatal(err)
		}
		raw, _ := os.ReadFile(path)
		if !strings.HasPrefix(string(raw), c.want) || !strings.HasSuffix(string(raw), "\n") || strings.Count(string(raw), "\n") != 1 || strings.Contains(string(raw), "\r") {
			t.Fatalf("content %q", raw)
		}
		if runtime.GOOS != "windows" {
			if fi, _ := os.Stat(path); fi.Mode().Perm() != 0o644 {
				t.Errorf("mode %o", fi.Mode().Perm())
			}
		}
		cb, err := knownhosts.New(path)
		if err != nil {
			t.Fatal(err)
		}
		addr := &net.TCPAddr{IP: net.ParseIP("192.168.1.20"), Port: c.port}
		remote := net.JoinHostPort(c.host, itoa(c.port))
		if err := cb(remote, addr, key); err != nil {
			t.Errorf("own key refused: %v", err)
		}
		if err := cb(remote, addr, other); err == nil {
			t.Error("another key accepted")
		}
	}
}

func itoa(n int) string { return strconv.Itoa(n) }

func TestWriteKnownHostsReplacesOwnFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "ha_known_hosts")
	k1, k2 := testPub(t), testPub(t)
	if err := WriteKnownHosts(path, "ha.local", 22, k1); err != nil {
		t.Fatal(err)
	}
	if err := WriteKnownHosts(path, "ha.local", 22, k2); err != nil {
		t.Fatal(err)
	}
	cb, _ := knownhosts.New(path)
	addr := &net.TCPAddr{IP: net.ParseIP("10.0.0.1"), Port: 22}
	if cb("ha.local:22", addr, k2) != nil || cb("ha.local:22", addr, k1) == nil {
		t.Error("the file does not hold exactly the new key")
	}
	if left, _ := filepath.Glob(filepath.Join(filepath.Dir(path), ".plainhome-ai-connector-*")); len(left) != 0 {
		t.Errorf("temp files left: %v", left)
	}
}

func TestWriteKnownHostsRefusesOthersFile(t *testing.T) {
	for name, content := range map[string]string{
		"two lines": "a.example " + string(ssh.MarshalAuthorizedKey(testPub(t))) + "b.example " + string(ssh.MarshalAuthorizedKey(testPub(t))),
		"text":      "my notes\n",
		"empty":     "",
		"comment":   "# mine\n",
	} {
		path := filepath.Join(t.TempDir(), "ha_known_hosts")
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
		err := WriteKnownHosts(path, "ha.local", 22, testPub(t))
		if err == nil {
			t.Errorf("%s: no error", name)
		}
		if got, _ := os.ReadFile(path); string(got) != content {
			t.Errorf("%s: file changed", name)
		}
		if err := RemoveKnownHosts(path); !errors.Is(err, ErrChanged) {
			t.Errorf("%s: remove gave %v", name, err)
		}
		if got, _ := os.ReadFile(path); string(got) != content {
			t.Errorf("%s: remove changed the file", name)
		}
	}
}

func TestRemoveKnownHosts(t *testing.T) {
	path := filepath.Join(t.TempDir(), "ha_known_hosts")
	if err := RemoveKnownHosts(path); err != nil {
		t.Fatalf("missing: %v", err)
	}
	if err := WriteKnownHosts(path, "ha.local", 22, testPub(t)); err != nil {
		t.Fatal(err)
	}
	if err := RemoveKnownHosts(path); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(path); !errors.Is(err, os.ErrNotExist) {
		t.Error("file stayed")
	}
}

func TestKnownHostsRefusesLink(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("links")
	}
	dir := t.TempDir()
	target := filepath.Join(dir, "target")
	_ = os.WriteFile(target, []byte("x\n"), 0o644)
	path := filepath.Join(dir, "ha_known_hosts")
	if err := os.Symlink(target, path); err != nil {
		t.Fatal(err)
	}
	if WriteKnownHosts(path, "ha.local", 22, testPub(t)) == nil {
		t.Error("wrote through a link")
	}
	if !errors.Is(RemoveKnownHosts(path), ErrChanged) {
		t.Error("removed a link")
	}
}
