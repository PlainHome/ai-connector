package full

import (
	"archive/tar"
	"bytes"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"golang.org/x/crypto/ssh"

	"github.com/plainhome/ai-connector/internal/sshx/sshtest"
)

// E2: the exact ha_ssh line. The value of UserKnownHostsFile is quoted inside
// the option, because OpenSSH splits it on white space.
func TestE2HaSSHLineQuotesTheKnownHostsValue(t *testing.T) {
	got, err := ProfileBlock(vars("TOKEN"))
	if err != nil {
		t.Fatal(err)
	}
	want := `ha_ssh() { ssh -i "$HOME/.ssh/ha" -p 22 -o IdentitiesOnly=yes -o "UserKnownHostsFile=\"$HOME/.ssh/ha_known_hosts\"" -o StrictHostKeyChecking=yes "root@$HA_HOST" "$@"; }` + "\n"
	if !strings.Contains(got, want) {
		t.Fatalf("got:\n%s", got)
	}
}

// E2: with the real ssh and bash, a home folder with a space in its name works.
func TestE2HaSSHWorksWhenHomeHasASpace(t *testing.T) {
	for _, tool := range []string{"ssh", "bash"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skipf("%s is not on PATH", tool)
		}
	}
	home := filepath.Join(t.TempDir(), "Anna Berg")
	sshDir := filepath.Join(home, ".ssh")
	if err := os.MkdirAll(sshDir, 0o700); err != nil {
		t.Fatal(err)
	}
	k, err := CreateKey(sshDir, "ha", "plainhome-ai-connector-0a1b2c3d")
	if err != nil {
		t.Fatal(err)
	}
	pk, _, _, _, err := ssh.ParseAuthorizedKey([]byte(k.AuthorizedLine))
	if err != nil {
		t.Fatal(err)
	}
	srv := sshtest.Start(t, func() []ssh.PublicKey { return []ssh.PublicKey{pk} },
		func(cmd string, w io.Writer) int { _, _ = io.WriteString(w, "hello-from-ha\n"); return 0 })
	host, portStr, _ := strings.Cut(srv.Addr, ":")
	port, _ := strconv.Atoi(portStr)
	if err := WriteKnownHosts(filepath.Join(sshDir, "ha_known_hosts"), host, port, srv.HostKey); err != nil {
		t.Fatal(err)
	}
	v := ProfileVars{Host: host, URL: "http://" + host + ":8123", Token: "tok", KeyPath: "$HOME/.ssh/ha",
		KnownHostsPath: "$HOME/.ssh/ha_known_hosts", User: "root", Port: port}
	block, err := ProfileBlock(v)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, ".profile"), []byte(block), 0o600); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("bash", "-c", `source "$HOME/.profile"; ha_ssh true`)
	cmd.Env = append(os.Environ(), "HOME="+home)
	out, err := cmd.CombinedOutput()
	if err != nil || !strings.Contains(string(out), "hello-from-ha") {
		t.Fatalf("ha_ssh failed: %v\n%s", err, out)
	}
}

// E4 and E8f: names that must never come out of a fetched archive.
func TestE4UntarSkipsSecretsAndAssistantSettings(t *testing.T) {
	dest := filepath.Join(t.TempDir(), "dest")
	data := mkTar(t, []ent{
		{name: ".ssh/id_x", body: "k"},
		{name: "./.ssh/", typ: tar.TypeDir},
		{name: "sub/.ssh/authorized_keys", body: "k"},
		{name: ".cloud/token", body: "t"},
		{name: ".claude/settings.json", body: "{}"},
		{name: "sub/.claude/x", body: "{}"},
		{name: ".mcp.json", body: "{}"},
		{name: "ok.txt", body: "fine"},
		{name: ".cloudy/ok", body: "fine"},
	})
	if _, err := Untar(bytes.NewReader(data), dest, 1<<20); err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(listAll(t, dest), ","); got != ".cloudy,.cloudy/ok,ok.txt" {
		t.Fatalf("tree: %s", got)
	}
}
