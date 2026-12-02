package catalog

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"testing"
)

// The scanners below read the program's own Go source (every file under
// internal/ and cmd/, whatever its build tags, tests excluded) and report
// where it opens a connection, changes the file system or starts another
// program. promise_test.go compares the result with the lists in promise.json,
// so a new place cannot appear in the code without the data being looked at.

const repoRoot = ".."

// goSources returns the non-test Go files under internal/ and cmd/ as paths
// relative to the repository root, in slash form.
func goSources(t *testing.T) []string {
	t.Helper()
	var out []string
	for _, top := range []string{"internal", "cmd"} {
		err := filepath.WalkDir(filepath.Join(repoRoot, top), func(p string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() {
				// sshtest is a fake SSH server that only tests import; it is never part of the program
				if d.Name() == "testdata" || d.Name() == "dist" || d.Name() == "node_modules" || d.Name() == "sshtest" {
					return fs.SkipDir
				}
				return nil
			}
			if strings.HasSuffix(p, ".go") && !strings.HasSuffix(p, "_test.go") {
				rel, _ := filepath.Rel(repoRoot, p)
				out = append(out, filepath.ToSlash(rel))
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	sort.Strings(out)
	return out
}

func parseSource(t *testing.T, rel string) *ast.File {
	t.Helper()
	f, err := parser.ParseFile(token.NewFileSet(), filepath.Join(repoRoot, filepath.FromSlash(rel)), nil, parser.SkipObjectResolution)
	if err != nil {
		t.Fatalf("%s: %v", rel, err)
	}
	return f
}

// callNames lists the calls in f as "pkg.Func" (a call through a package
// name) and ".Method" (a call on any value).
func callNames(f *ast.File) map[string]bool {
	out := map[string]bool{}
	ast.Inspect(f, func(n ast.Node) bool {
		call, ok := n.(*ast.CallExpr)
		if !ok {
			return true
		}
		sel, ok := call.Fun.(*ast.SelectorExpr)
		if !ok {
			return true
		}
		if id, ok := sel.X.(*ast.Ident); ok {
			out[id.Name+"."+sel.Sel.Name] = true
		}
		out["."+sel.Sel.Name] = true
		return true
	})
	return out
}

var networkCalls = []string{
	"net.Dial", "net.DialTimeout", "net.DialTCP", "net.DialUDP", "net.Listen", "net.ListenTCP", "net.ListenUDP",
	"net.ListenPacket", "net.LookupHost", "net.LookupIP", "net.LookupAddr",
	"http.Get", "http.Head", "http.Post", "http.PostForm", "http.NewRequest", "http.NewRequestWithContext",
	"http.ListenAndServe", "http.Serve", "websocket.Dial", "ssh.Dial", "ssh.NewClientConn",
	".DialContext", ".Dial", ".LookupIPAddr", ".LookupHost", ".LookupIP", ".ListenConfig", "tls.Dial", "tls.DialWithDialer",
}

var fileCalls = []string{
	"os.WriteFile", "os.Create", "os.CreateTemp", "os.Mkdir", "os.MkdirAll", "os.MkdirTemp", "os.Rename", "os.Link",
	"os.Symlink", "os.Truncate", "os.Chmod", "os.Chtimes", "os.Remove", "os.RemoveAll", "ioutil.WriteFile", "ioutil.TempFile", "windows.CreateFile", "syscall.Creat",
}

var startCalls = []string{"exec.Command", "exec.CommandContext", "syscall.StartProcess", "syscall.Exec", "os.StartProcess", "windows.CreateProcess"}

// writesFiles reports whether f changes the file system. os.OpenFile counts
// when its flags are anything but read-only.
func writesFiles(f *ast.File) bool {
	names := callNames(f)
	for _, c := range fileCalls {
		if names[c] {
			return true
		}
	}
	found := false
	ast.Inspect(f, func(n ast.Node) bool {
		call, ok := n.(*ast.CallExpr)
		if !ok {
			return true
		}
		sel, ok := call.Fun.(*ast.SelectorExpr)
		if !ok || sel.Sel.Name != "OpenFile" || len(call.Args) < 2 {
			return true
		}
		if id, ok := sel.X.(*ast.Ident); !ok || id.Name != "os" {
			return true
		}
		// Only flags that are provably read-only (os.O_RDONLY with syscall.O_NOFOLLOW
		// or O_NONBLOCK) leave a file unchanged. A variable, or any other flag, counts as a write.
		readOnly := true
		ast.Inspect(call.Args[1], func(m ast.Node) bool {
			switch x := m.(type) {
			case *ast.SelectorExpr:
				if id, ok := x.X.(*ast.Ident); !ok || (id.Name != "os" && id.Name != "syscall") ||
					(x.Sel.Name != "O_RDONLY" && x.Sel.Name != "O_NOFOLLOW" && x.Sel.Name != "O_NONBLOCK") {
					readOnly = false
				}
				return false
			case *ast.Ident:
				readOnly = false // a variable: the flags are not known
			case *ast.BasicLit:
				readOnly = false
			}
			return true
		})
		if !readOnly {
			found = true
		}
		return true
	})
	return found
}

// httpDo finds client.Do(req): a call named Do whose argument is a variable
// named req... or a request being built. (sync.Once.Do takes a function.)
func httpDo(f *ast.File) bool {
	found := false
	ast.Inspect(f, func(n ast.Node) bool {
		call, ok := n.(*ast.CallExpr)
		if !ok || len(call.Args) != 1 {
			return true
		}
		if sel, ok := call.Fun.(*ast.SelectorExpr); ok && sel.Sel.Name == "Do" {
			switch a := call.Args[0].(type) {
			case *ast.Ident:
				found = found || strings.HasPrefix(strings.ToLower(a.Name), "req")
			case *ast.CallExpr:
				found = true
			}
		}
		return true
	})
	return found
}

func importsPath(f *ast.File, part string) bool {
	for _, im := range f.Imports {
		if strings.Contains(im.Path.Value, part) {
			return true
		}
	}
	return false
}

// hasIdent reports whether any identifier in code (comments do not count)
// contains part.
func hasIdent(f *ast.File, part string) bool {
	found := false
	ast.Inspect(f, func(n ast.Node) bool {
		if id, ok := n.(*ast.Ident); ok && strings.Contains(id.Name, part) {
			found = true
		}
		return !found
	})
	return found
}

func hasAny(names map[string]bool, list []string) bool {
	for _, c := range list {
		if names[c] {
			return true
		}
	}
	return false
}

// scanSources returns, for each of the three kinds, the sorted files that do it.
func scanSources(t *testing.T) (connect, write, start []string) {
	t.Helper()
	for _, rel := range goSources(t) {
		f := parseSource(t, rel)
		names := callNames(f)
		lits := stringLiterals(f)
		// The web view is reached through a library or the system's own classes, not
		// through the calls above: a file that names it opens connections.
		if hasAny(names, networkCalls) || httpDo(f) || importsPath(f, `"crypto/tls"`) || importsPath(f, "go-webview2") || lits["WKWebView"] {
			connect = append(connect, rel)
		}
		if writesFiles(f) {
			write = append(write, rel)
		}
		// Starting a program or handing an address over also goes through the
		// Windows shell and macOS's workspace, which are not exec calls.
		if hasAny(names, startCalls) || importsPath(f, `"os/exec"`) || hasIdent(f, "ShellExecute") || lits["NSWorkspace"] || importsPath(f, "go-webview2") {
			start = append(start, rel)
		}
	}
	return
}

var hostLiteral = regexp.MustCompile(`(?i)\b(?:https?|wss?)://([A-Za-z0-9._\-\[\]:]+)`)

// hostLiterals returns every http(s)/ws(s) host written as a string literal in
// the file, with the literal it came from.
func hostLiterals(f *ast.File) map[string]string {
	out := map[string]string{}
	ast.Inspect(f, func(n ast.Node) bool {
		lit, ok := n.(*ast.BasicLit)
		if !ok || lit.Kind != token.STRING {
			return true
		}
		s, err := strconv.Unquote(lit.Value)
		if err != nil {
			return true
		}
		for _, m := range hostLiteral.FindAllStringSubmatch(s, -1) {
			h := strings.ToLower(m[1])
			if i := strings.LastIndex(h, ":"); i > 0 && !strings.HasSuffix(h, "]") {
				h = h[:i]
			}
			h = strings.TrimRight(h, ".")
			if h != "" {
				out[h] = s
			}
		}
		return true
	})
	return out
}

// stringLiterals returns the set of all string literals in the file.
func stringLiterals(f *ast.File) map[string]bool {
	out := map[string]bool{}
	ast.Inspect(f, func(n ast.Node) bool {
		if lit, ok := n.(*ast.BasicLit); ok && lit.Kind == token.STRING {
			if s, err := strconv.Unquote(lit.Value); err == nil {
				out[s] = true
			}
		}
		return true
	})
	return out
}

func firstStringLiteral(e ast.Expr) string {
	out := ""
	ast.Inspect(e, func(n ast.Node) bool {
		if out != "" {
			return false
		}
		if l, ok := n.(*ast.BasicLit); ok && l.Kind == token.STRING {
			out, _ = strconv.Unquote(l.Value)
			return false
		}
		return true
	})
	return out
}

// requestTokens lists every request the engine and the Home Assistant client
// make: websocket commands ("ws:<type>"), web paths ("http:<path>") and
// Supervisor calls ("supervisor:<endpoint> <method>"). Endpoints built at run
// time are seen only by their fixed beginning.
func requestTokens(t *testing.T) map[string]bool {
	t.Helper()
	set := map[string]bool{}
	for _, rel := range goSources(t) {
		if !strings.HasPrefix(rel, "internal/engine/") && !strings.HasPrefix(rel, "internal/ha/") && !strings.HasPrefix(rel, "internal/haws/") {
			continue
		}
		f := parseSource(t, rel)
		ast.Inspect(f, func(n ast.Node) bool {
			switch x := n.(type) {
			case *ast.KeyValueExpr:
				if k, ok := x.Key.(*ast.BasicLit); ok && k.Value == `"type"` {
					if v := firstStringLiteral(x.Value); v != "" {
						set["ws:"+v] = true
					}
				}
			case *ast.CallExpr:
				if sel, ok := x.Fun.(*ast.SelectorExpr); ok && sel.Sel.Name == "sup" && len(x.Args) >= 3 {
					set["supervisor:"+firstStringLiteral(x.Args[1])+" "+firstStringLiteral(x.Args[2])] = true
				}
			case *ast.BasicLit:
				if x.Kind == token.STRING {
					s, _ := strconv.Unquote(x.Value)
					if strings.HasPrefix(s, "/api/") || strings.HasPrefix(s, "/auth/") {
						set["http:"+s] = true
					}
				}
			}
			return true
		})
	}
	return set
}

var (
	wizardNetwork = regexp.MustCompile(`\b(fetch|XMLHttpRequest|WebSocket|EventSource|sendBeacon|importScripts|BroadcastChannel)\b\s*\(?`)
	wizardURL     = regexp.MustCompile("['\"`]((?:https?:)?//[^'\"`]+)")
	wizardStorage = regexp.MustCompile(`\b(localStorage|sessionStorage|indexedDB|document\.cookie|caches|serviceWorker|clipboard)\b`)
	// <img is not in this list: wizardEmbedProblems allows it in exactly one file, under a stricter rule.
	wizardEmbed    = regexp.MustCompile(`<(script|iframe|link|embed|object|audio|video|source)\b|new Image\(`)
	wizardImgTag   = regexp.MustCompile(`(?s)<img\b.*?/>`)
	wizardImgOK    = regexp.MustCompile("^<img\\b[^>]*?\\bsrc=\\{?\\s*[`'\"]/shots/")
	wizardImgNever = regexp.MustCompile(`(?i)https?:|//|data:|blob:|file:|\bsrcset\b|\.\./`)
)

// withoutCommentLines drops whole-line comments (// and /* ... */ blocks that
// start a line). A trailing comment after code stays, and so does every string,
// so an address in code is still seen.
func withoutCommentLines(src string) string {
	var out []string
	inBlock := false
	for _, line := range strings.Split(src, "\n") {
		tr := strings.TrimSpace(line)
		switch {
		case inBlock:
			if strings.Contains(tr, "*/") {
				inBlock = false
			}
		case strings.HasPrefix(tr, "//"):
		case strings.HasPrefix(tr, "/*"):
			if !strings.Contains(tr, "*/") {
				inBlock = true
			}
		default:
			out = append(out, line)
		}
	}
	return strings.Join(out, "\n")
}

// wizardSources returns the wizard's own non-test TypeScript, by path relative to the repository root.
func wizardSources(t *testing.T) map[string]string {
	t.Helper()
	out := map[string]string{}
	err := filepath.WalkDir(filepath.Join(repoRoot, "wizard", "src"), func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if d.Name() == "test" {
				return fs.SkipDir
			}
			return nil
		}
		if (strings.HasSuffix(p, ".ts") || strings.HasSuffix(p, ".tsx")) && !strings.Contains(d.Name(), ".test.") {
			b, err := os.ReadFile(p)
			if err != nil {
				return err
			}
			rel, _ := filepath.Rel(repoRoot, p)
			out[filepath.ToSlash(rel)] = withoutCommentLines(string(b))
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// wizardShotFile is the one file that may write an <img>.
const wizardShotFile = "wizard/src/components/shots/Shot.tsx"

// wizardEmbedProblems reports what in one wizard source file embeds a resource
// the wizard may not. Everything in wizardEmbed is refused everywhere. An <img>
// is refused everywhere except in wizardShotFile, and there only when its src
// is a relative same-origin path under /shots/ (a string or a template that
// starts with it), with no srcset, no scheme, no "//" and no data: or blob:.
func wizardEmbedProblems(file, text string) []string {
	var out []string
	if m := wizardEmbed.FindAllString(text, -1); len(m) > 0 {
		out = append(out, "embeds a script, frame or other resource by address: the wizard embeds nothing but its own pictures")
	}
	imgs := wizardImgTag.FindAllString(text, -1)
	if strings.Count(text, "<img") != len(imgs) {
		out = append(out, "has an <img that is not closed with />: the rule cannot read its source")
	}
	if len(imgs) > 0 && file != wizardShotFile {
		out = append(out, "writes an <img>: only "+wizardShotFile+" may")
		return out
	}
	for _, tag := range imgs {
		if !wizardImgOK.MatchString(tag) {
			out = append(out, "has an <img> whose src is not a relative path under /shots/: "+tag)
		}
		// the src's own "/shots/" holds no "//", so any hit is an address or an extra attribute
		if wizardImgNever.MatchString(strings.Replace(tag, "/>", "", 1)) {
			out = append(out, "has an <img> with a remote, data:, blob: or srcset source: "+tag)
		}
	}
	return out
}
