package catalog

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

// Audit, Task 5b: the program shows where it comes from. The address is data in one
// place; the program never connects to it; the promise lists it as a page that opens
// in the person's browser; the README's first screen names it.
//
// Contract:
//   - one Go string literal in non-test code holds the address (served as `origin` by /api/catalog)
//   - catalog/promise.json: links group "project_origin", hosts ["github.com"]
//   - texts: ui.origin.link, ui.promise.origin.text, ui.promise.origin.click,
//     ui.promise.link.project_origin.{name,who,when}

const originURL = "https://github.com/PlainHome/ai-connector"

// The address is held in exactly one Go string literal outside the tests.
func TestOriginAddressIsInOneGoPlace(t *testing.T) {
	var where []string
	for _, top := range []string{"internal", "cmd", "catalog"} {
		_ = filepath.WalkDir(filepath.Join(repoRoot, top), func(p string, d fs.DirEntry, err error) error {
			if err != nil {
				return nil
			}
			if d.IsDir() {
				if d.Name() == "testdata" || d.Name() == "node_modules" || d.Name() == "dist" {
					return fs.SkipDir
				}
				return nil
			}
			if !strings.HasSuffix(p, ".go") || strings.HasSuffix(p, "_test.go") {
				return nil
			}
			f, err := parser.ParseFile(token.NewFileSet(), p, nil, 0)
			if err != nil {
				t.Fatal(err)
			}
			ast.Inspect(f, func(n ast.Node) bool {
				if lit, ok := n.(*ast.BasicLit); ok && lit.Kind == token.STRING {
					if s, err := strconv.Unquote(lit.Value); err == nil && strings.Contains(s, "github.com/PlainHome") {
						rel, _ := filepath.Rel(repoRoot, p)
						where = append(where, rel+": "+s)
					}
				}
				return true
			})
			return nil
		})
	}
	if len(where) != 1 {
		t.Fatalf("the origin address must be held in exactly one Go string literal outside the tests; found %d: %v", len(where), where)
	}
	if !strings.HasSuffix(where[0], ": "+originURL) {
		t.Errorf("the one literal must be exactly %s, got %s", originURL, where[0])
	}
}

// No data file or locale text holds a github.com address at all: texts hold no address,
// and the promise's lists hold hosts only.
func TestOriginAddressIsNotInTextsOrData(t *testing.T) {
	roots := []string{filepath.Join(repoRoot, "catalog", "locales"), filepath.Join(repoRoot, "catalog", "promise.json"),
		filepath.Join(repoRoot, "catalog", "assistants.json"), filepath.Join(repoRoot, "catalog", "steps.json"),
		filepath.Join(repoRoot, "catalog", "ideas.json")}
	for _, root := range roots {
		_ = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() || !strings.HasSuffix(p, ".json") {
				return nil
			}
			b, _ := os.ReadFile(p)
			if strings.Contains(string(b), "github.com/") {
				t.Errorf("%s contains a github.com address; the origin address lives in one place (and texts say it through the link, never literally)", p)
			}
			return nil
		})
	}
}

// The promise lists the page as a link that opens in the browser, never as a connection.
func TestOriginIsAListedBrowserLinkNotAConnection(t *testing.T) {
	p := mustPromise(t)
	connects, links := p.KnownHosts()
	if connects["github.com"] {
		t.Error("github.com is a destination the program connects to; the program must never connect to the origin")
	}
	if !links["github.com"] {
		t.Error(`catalog/promise.json has no links group with host "github.com"`)
	}
	var found bool
	for _, l := range p.Links {
		if l.ID == "project_origin" {
			found = true
			if len(l.Hosts) != 1 || l.Hosts[0] != "github.com" {
				t.Errorf("project_origin hosts = %v, want exactly [github.com]", l.Hosts)
			}
		}
	}
	if !found {
		t.Error(`catalog/promise.json links has no group "project_origin"`)
	}
	for _, d := range p.Destinations {
		for _, h := range append(append([]string{}, d.Hosts...), d.Names...) {
			if strings.Contains(strings.ToLower(h), "github") {
				t.Errorf("destination %s lists %q: the program must not connect to GitHub", d.ID, h)
			}
		}
	}
}

// The English texts exist, are plain, and the promise page's link group has its three texts.
func TestOriginTextsExist(t *testing.T) {
	en := mustLoad(t).Texts("en")
	label := en["ui.origin.link"]
	text := en["ui.promise.origin.text"]
	click := en["ui.promise.origin.click"]
	for k, v := range map[string]string{
		"ui.origin.link": label, "ui.promise.origin.text": text, "ui.promise.origin.click": click,
		"ui.promise.link.project_origin.name": en["ui.promise.link.project_origin.name"],
		"ui.promise.link.project_origin.who":  en["ui.promise.link.project_origin.who"],
		"ui.promise.link.project_origin.when": en["ui.promise.link.project_origin.when"],
	} {
		if strings.TrimSpace(v) == "" {
			t.Errorf("missing English text %s", k)
		}
		if strings.Contains(v, "http") || strings.Contains(v, "github.com") || strings.Contains(v, "://") {
			t.Errorf("%s holds an address: %q", k, v)
		}
		if strings.Contains(v, "{") && k != "ui.promise.origin.text" {
			t.Errorf("%s has a placeholder, not expected: %q", k, v)
		}
	}
	if n := len(strings.Fields(label)); n == 0 || n > 6 {
		t.Errorf("ui.origin.link is %d words; a label of at most 6 words is wanted: %q", n, label)
	}
	if n := len(strings.Fields(text)) + len(strings.Fields(click)); n > 45 {
		t.Errorf("the privacy page's origin sentences are %d words; at most 45", n)
	}
	// the click sentence says that the person's browser opens it, and the text says the program contacts nothing there
	if !regexp.MustCompile(`(?i)browser`).MatchString(click) {
		t.Errorf("ui.promise.origin.click must say the link opens in the person's browser: %q", click)
	}
	if !regexp.MustCompile(`(?i)(does not|never) (contact|connect)`).MatchString(text + " " + click) {
		t.Errorf("the origin sentences must say the program itself contacts nothing there: %q %q", text, click)
	}
	for _, w := range []string{"repository", "repo", "URL", "HTTP", "API", "commit"} {
		if regexp.MustCompile(`\b` + w + `\b`).MatchString(label + " " + text + " " + click) {
			t.Errorf("origin texts use the technical word %q", w)
		}
	}
}

// The README's first screen (the lines before the promise section) names the origin.
func TestOriginIsInTheReadmeTop(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join(repoRoot, "README.md"))
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(string(raw), "\n")
	if len(lines) > 25 {
		lines = lines[:25]
	}
	top := strings.Join(lines, "\n")
	if strings.Index(top, originURL) < 0 {
		t.Errorf("README.md's first 25 lines do not contain %s", originURL)
	}
	if bi := strings.Index(string(raw), readmeBegin); bi >= 0 && strings.Index(string(raw), originURL) > bi {
		t.Error("the README names the origin only after the promise section; it belongs in the top")
	}
	// the generated promise section lists the link group, so it agrees with promise.json
	en := mustLoad(t).Texts("en")
	if name := en["ui.promise.link.project_origin.name"]; name == "" || !strings.Contains(string(raw), name) {
		t.Errorf("README's promise section does not show the link group %q", name)
	}
}
