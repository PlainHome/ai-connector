package assistants

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"
)

func writeThenRemove(t *testing.T, id string, content []byte) (Assistant, WriteResult, RemoveResult) {
	t.Helper()
	a := setup(t, id, content, 0o600)
	a.Installed = true
	if err := os.MkdirAll(filepath.Dir(a.ConfigPath), 0o700); err != nil {
		t.Fatal(err)
	}
	wr, err := Write(a, Entry{URL: "http://h:8123/api/mcp", Token: "tok-Abc-123"}, WriteOptions{Now: time.Now()})
	if err != nil {
		t.Fatal(err)
	}
	rr, err := RemoveWithResult(a, RemoveOptions{Now: time.Now().Add(time.Second)})
	if err != nil {
		t.Fatal(err)
	}
	return a, wr, rr
}

func TestRemoveReportsItsCopy(t *testing.T) {
	_, wr, rr := writeThenRemove(t, ClaudeCode, []byte("{\n  \"a\": 1\n}\n"))
	if !rr.Changed || rr.BackupPath == "" || rr.BackupPath == wr.BackupPath {
		t.Fatalf("remove result %+v (write copy %q)", rr, wr.BackupPath)
	}
	if _, err := os.Stat(rr.BackupPath); err != nil {
		t.Fatal("reported copy does not exist")
	}
}

func TestDeleteOwnCopy(t *testing.T) {
	a, wr, rr := writeThenRemove(t, Codex, []byte("model = \"x\"\n"))
	for _, p := range []string{wr.BackupPath, rr.BackupPath} {
		if err := DeleteOwnCopy(a, p); err != nil {
			t.Fatalf("own copy %s: %v", filepath.Base(p), err)
		}
		if _, err := os.Stat(p); !os.IsNotExist(err) {
			t.Fatal("not deleted")
		}
	}
	dir := filepath.Dir(a.ConfigPath)
	base := filepath.Base(a.ConfigPath)
	mk := func(name string) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
		return p
	}
	refuse := map[string]string{
		"the config itself": a.ConfigPath,
		"a sidecar":         mk(base + ".plainhome-ai-connector-previous-20261122-083000.toml"),
		"another name":      mk(base + ".bak"),
		"relative":          base + ".plainhome-ai-connector-20261122-083000.bak",
		"other directory":   filepath.Join(t.TempDir(), base+".plainhome-ai-connector-20261122-083000.bak"),
	}
	for what, p := range refuse {
		if err := DeleteOwnCopy(a, p); err == nil {
			t.Errorf("%s: deleted", what)
		}
	}
	if runtime.GOOS != "windows" {
		target := mk("victim.txt")
		link := filepath.Join(dir, base+".plainhome-ai-connector-20261122-090000.bak")
		if err := os.Symlink(target, link); err != nil {
			t.Fatal(err)
		}
		if err := DeleteOwnCopy(a, link); err == nil {
			t.Error("symlink deleted")
		}
		if _, err := os.Stat(target); err != nil {
			t.Error("symlink target touched")
		}
		hard := mk(base + ".plainhome-ai-connector-20261122-091000.bak")
		if err := os.Link(hard, filepath.Join(dir, "second-name")); err != nil {
			t.Fatal(err)
		}
		if err := DeleteOwnCopy(a, hard); err == nil {
			t.Error("file with two links deleted")
		}
	}
}
