package engine

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"testing"

	"github.com/plainhome/ai-connector/catalog"
)

var placeholderRE = regexp.MustCompile(`\{(\w+)\}`)

// consts collects the string constants of the package (error keys).
func packageConsts(t *testing.T, files map[string]*ast.File) map[string]string {
	t.Helper()
	out := map[string]string{}
	for _, f := range files {
		for _, d := range f.Decls {
			gd, ok := d.(*ast.GenDecl)
			if !ok || gd.Tok != token.CONST {
				continue
			}
			for _, sp := range gd.Specs {
				vs := sp.(*ast.ValueSpec)
				for i, n := range vs.Names {
					if i < len(vs.Values) {
						if bl, ok := vs.Values[i].(*ast.BasicLit); ok && bl.Kind == token.STRING {
							if v, err := strconv.Unquote(bl.Value); err == nil {
								out[n.Name] = v
							}
						}
					}
				}
			}
		}
	}
	return out
}

// Every `&Error{Key: <known key>}` the engine builds must supply a Params
// entry for each placeholder in that key's English text; otherwise a person
// would read a literal "{host}". Covered: every Error literal in the engine
// package whose Key is a package constant or a string literal, and a Params
// map literal. Not covered (no static link between the text and its values):
// Error literals whose Key is a variable (those keys are listed below and have
// no placeholders), and the journal, change-row, stage and note texts, which
// get their values from Change.Params / journal Params built elsewhere; for
// those the wizard's text function is the net (it never shows a raw
// placeholder, and throws in tests).
// rowFilled are keys that are raised inside one row of a plan, an apply or an
// undo. The wizard shows such an error with the row's own parameters (the
// change's or the journal entry's Params, which hold file, folder, host and
// known_hosts_file for exactly these rows), so the Error itself carries none.
var rowFilled = map[string]bool{
	"engine.known_hosts_in_the_way":         true, // row params: known_hosts_file (set in full.go next to the login row)
	"engine.profile_write_failed":           true, // row params: file
	"engine.workdir_changed":                true, // row params: folder
	"engine.workdir_unrecorded":             true, // row params: folder
	"engine.undo_ssh_key_failed":            true, // journal params: file
	"engine.undo_known_hosts_failed":        true, // journal params: known_hosts_file
	"engine.undo_profile_failed":            true, // journal params: file
	"engine.undo_instructions_failed":       true, // journal params: file
	"engine.undo_config.unexpected_markers": true, // journal params: file
	"engine.undo_config.unsupported_shape":  true, // journal params: file
	"engine.undo_config.failed":             true, // journal params: file
}

func TestErrorLiteralsSupplyTheirPlaceholders(t *testing.T) {
	cat, err := catalog.Load()
	if err != nil {
		t.Fatal(err)
	}
	texts := cat.Texts("en")
	fset := token.NewFileSet()
	pkgs, err := parser.ParseDir(fset, ".", func(fi fs.FileInfo) bool { return !strings.HasSuffix(fi.Name(), "_test.go") }, 0)
	if err != nil {
		t.Fatal(err)
	}
	files := pkgs["engine"].Files
	consts := packageConsts(t, files)
	checked := 0
	var problems []string
	for name, f := range files {
		ast.Inspect(f, func(n ast.Node) bool {
			cl, ok := n.(*ast.CompositeLit)
			if !ok {
				return true
			}
			if id, ok := cl.Type.(*ast.Ident); !ok || id.Name != "Error" {
				return true
			}
			var key string
			var params ast.Expr
			for _, el := range cl.Elts {
				kv, ok := el.(*ast.KeyValueExpr)
				if !ok {
					continue
				}
				switch kv.Key.(*ast.Ident).Name {
				case "Key":
					switch k := kv.Value.(type) {
					case *ast.Ident:
						key = consts[k.Name]
					case *ast.BasicLit:
						key, _ = strconv.Unquote(k.Value)
					}
				case "Params":
					params = kv.Value
				}
			}
			text, known := texts[key]
			if !known {
				return true // variable key, or a key from another package
			}
			want := map[string]bool{}
			for _, m := range placeholderRE.FindAllStringSubmatch(text, -1) {
				want[m[1]] = true
			}
			if len(want) == 0 {
				return true
			}
			if rowFilled[key] {
				return true
			}
			checked++
			have := map[string]bool{}
			if m, ok := params.(*ast.CompositeLit); ok {
				for _, el := range m.Elts {
					if kv, ok := el.(*ast.KeyValueExpr); ok {
						if bl, ok := kv.Key.(*ast.BasicLit); ok {
							k, _ := strconv.Unquote(bl.Value)
							have[k] = true
						}
					}
				}
			} else if params != nil {
				// a call such as hostParam(...): resolved by name below
				if call, ok := params.(*ast.CallExpr); ok {
					if id, ok := call.Fun.(*ast.Ident); ok && id.Name == "hostParam" {
						have["host"] = true
					}
				}
			}
			for w := range want {
				if !have[w] {
					problems = append(problems, name+": "+fset.Position(cl.Pos()).String()+": "+key+" needs {"+w+"}")
				}
			}
			return true
		})
	}
	sort.Strings(problems)
	if len(problems) > 0 {
		t.Fatalf("an error text has a placeholder its Error does not fill:\n%s", strings.Join(problems, "\n"))
	}
	if checked < 4 {
		t.Fatalf("only %d error literals with placeholders were checked: the walk is broken", checked)
	}
}

// The registry check works: a text with a placeholder and an Error without it
// is found (the test above would fail on the ssh keys before this round).
func TestPlaceholderRegexFindsNames(t *testing.T) {
	got := placeholderRE.FindAllStringSubmatch("at {host} and {known_hosts_file}", -1)
	if len(got) != 2 || got[0][1] != "host" || got[1][1] != "known_hosts_file" {
		t.Fatal(got)
	}
}
