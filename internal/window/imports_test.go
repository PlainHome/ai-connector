package window

import (
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The binding's pkg/webview2 panics at program start on amd64 (a handler with a
// string parameter, "compileCallback: argument size is larger than uintptr"): merely
// importing it kills a windowsgui exe before main, without a message. Only pkg/edge
// may be used. This test reads every Go file of the repository.
func TestNoFileImportsTheBindingsWebview2Package(t *testing.T) {
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(root, "go.mod")); err != nil {
		t.Fatalf("not the repository root: %v", err)
	}
	if _, err := os.Stat(filepath.Join(root, "third_party", "go-webview2", "pkg", "webview2")); err == nil {
		t.Error("third_party/go-webview2/pkg/webview2 is vendored: delete it")
	}
	n := 0
	err = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			switch d.Name() {
			case ".git", "node_modules", "dist":
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(p, ".go") {
			return nil
		}
		f, perr := parser.ParseFile(token.NewFileSet(), p, nil, parser.ImportsOnly)
		if perr != nil {
			return nil // a fixture that is not valid Go is not an import
		}
		n++
		for _, im := range f.Imports {
			path := strings.Trim(im.Path.Value, `"`)
			if strings.HasPrefix(path, "github.com/wailsapp/go-webview2/pkg/webview2") {
				t.Errorf("%s imports %s", p, path)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if n < 50 {
		t.Fatalf("only %d Go files were read: the walk is broken", n)
	}
}

func TestPrivacyLine(t *testing.T) {
	cases := []struct {
		smart, pw bool
		want      string
	}{
		{true, true, "window: page checks by Microsoft (SmartScreen) off, password saving off"},
		{true, false, "window: page checks by Microsoft (SmartScreen) off"},
		{false, true, "window: password saving off"},
		{false, false, "window: no privacy switch of the web view could be set"},
	}
	for _, c := range cases {
		if got := privacyLine(c.smart, c.pw); got != c.want {
			t.Errorf("%v %v: %q", c.smart, c.pw, got)
		}
	}
}

func TestHTTPAddress(t *testing.T) {
	for raw, want := range map[string]bool{
		"http://127.0.0.1:1/": true, "https://example.org/x": true,
		"javascript:alert(1)": false, "file:///c:/x": false, "http://": false, "": false, "%zz": false,
	} {
		if got := httpAddress(raw); got != want {
			t.Errorf("%q: %v", raw, got)
		}
	}
}
