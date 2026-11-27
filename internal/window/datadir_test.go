package window

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPrepareDataDir(t *testing.T) {
	root := t.TempDir()
	if err := prepareDataDir(filepath.Join(root, "a", "b")); err != nil {
		t.Fatal(err)
	}
	if ents, _ := os.ReadDir(filepath.Join(root, "a", "b")); len(ents) != 0 {
		t.Fatalf("the probe file stayed: %v", ents)
	}
	file := filepath.Join(root, "webview")
	if err := os.WriteFile(file, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	err := prepareDataDir(file)
	if err == nil || !strings.Contains(err.Error(), "as a file") {
		t.Fatalf("a file where the folder should be: %v", err)
	}
	if err := prepareDataDir(filepath.Join(file, "sub")); err == nil || !strings.Contains(err.Error(), "may be a file") {
		t.Fatalf("a file in the path: %v", err)
	}
	if prepareDataDir("") == nil {
		t.Fatal("empty path accepted")
	}
}
