package engine

import (
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/plainhome/ai-connector/catalog"
	"github.com/plainhome/ai-connector/internal/assistants"
	"github.com/plainhome/ai-connector/internal/imager"
)

// The places the page shows for this computer are the places the data
// documents for this kind of computer: the data's per-system templates, with
// the home folder, the state folder and the temporary folder filled in, equal
// what the engine resolves from its own constants.
func TestPromiseViewMatchesTheDocumentedPlaces(t *testing.T) {
	cat, err := catalog.Load()
	if err != nil {
		t.Fatal(err)
	}
	for _, goos := range []string{"windows", "darwin", "linux"} {
		t.Run(goos, func(t *testing.T) {
			root := shortTemp(t)
			home := filepath.Join(root, "home")
			state := filepath.Join(root, "state")
			if err := os.MkdirAll(filepath.Join(home, "Downloads"), 0o755); err != nil {
				t.Fatal(err)
			}
			if goos == "windows" {
				home = `C:\Users\anne` // the assistants package accepts only an absolute Windows path
			}
			e, err := New(Options{StateDir: state, HomeDir: home})
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = e.Quit(t.Context()) })
			e.SetEnv(assistants.Env{GOOS: goos, Home: home, Getenv: func(string) string { return "" }})
			view := e.PromiseView(cat, "en")
			if view.System != goos {
				t.Fatalf("system %q", view.System)
			}
			slash := func(s string) string { return strings.ReplaceAll(s, `\`, "/") }
			temp := strings.TrimRight(slash(os.TempDir()), "/") // $TMPDIR on macOS ends with a slash
			expand := func(tpl string) string {
				switch goos {
				case "windows":
					tpl = strings.ReplaceAll(tpl, `%LOCALAPPDATA%\plainhome-ai-connector`, state)
					tpl = strings.ReplaceAll(tpl, `%USERPROFILE%`, home)
					tpl = strings.ReplaceAll(tpl, `%TEMP%`, temp)
				case "darwin":
					tpl = strings.ReplaceAll(tpl, "~/Library/Application Support/plainhome-ai-connector", state)
					tpl = strings.ReplaceAll(tpl, "~", home)
					tpl = strings.ReplaceAll(tpl, "$TMPDIR", temp)
				default:
					if strings.HasPrefix(tpl, "/tmp/") { // before the other expansions, so a "/tmp/" inside an expanded path is left alone
						tpl = temp + tpl[len("/tmp"):]
					}
					tpl = strings.ReplaceAll(tpl, "~/.config/plainhome-ai-connector", state)
					tpl = strings.ReplaceAll(tpl, "~", home)
				}
				return slash(tpl)
			}
			var settings []string
			byID := map[string][]string{}
			for _, f := range view.Files {
				byID[f.ID] = f.Paths
			}
			settings = byID["assistant_settings"]
			if len(settings) != 3 {
				t.Fatalf("settings files: %v", settings)
			}
			for _, f := range cat.Promise().Files {
				if (f.ID == "backup_copy" || f.ID == "report") && goos == "windows" {
					continue // the test's Windows-style home has no Downloads folder to find; darwin and linux cover the rule
				}
				var want []string
				for _, tpl := range f.Paths[goos] {
					if strings.Contains(tpl, "<settings file>") {
						for _, s := range settings {
							one := strings.ReplaceAll(expand(tpl), "<settings file>", slash(s)) // expand first: s is already a full path
							one = strings.ReplaceAll(one, "<ext>", strings.TrimPrefix(filepath.Ext(s), "."))
							want = append(want, one)
						}
						continue
					}
					want = append(want, expand(tpl))
				}
				var got []string
				for _, p := range byID[f.ID] {
					got = append(got, slash(p))
				}
				sort.Strings(want)
				sort.Strings(got)
				if strings.Join(got, "\n") != strings.Join(want, "\n") {
					t.Errorf("%s on %s:\n got  %v\n want %v", f.ID, goos, got, want)
				}
			}
			if !strings.HasSuffix(slash(view.LogFile), "/plainhome-ai-connector.log") || !strings.HasPrefix(slash(view.LogFile), slash(state)) {
				t.Errorf("log file %q", view.LogFile)
			}
			if goos == "darwin" && (view.Window.Backend != "webkit" || view.Window.Status != "not_measured" || len(view.Window.Items) != 0) {
				t.Errorf("darwin window: %+v", view.Window)
			}
			if goos == "windows" && (view.Window.Backend != "webview2" || view.Window.Status != "measured" || len(view.Window.Items) < 6) {
				t.Errorf("windows window: %+v", view.Window)
			}
			if goos == "linux" && view.Window.Backend != "none" {
				t.Errorf("linux window: %+v", view.Window)
			}
		})
	}
}

// The measured facts come in the language asked for, English as the fallback.
func TestPromiseViewWindowLanguage(t *testing.T) {
	cat, err := catalog.Load()
	if err != nil {
		t.Fatal(err)
	}
	e, err := New(Options{StateDir: shortTemp(t), HomeDir: shortTemp(t)})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = e.Quit(t.Context()) })
	e.SetEnv(assistants.Env{GOOS: "windows", Home: shortTemp(t)})
	en, da, xx := e.PromiseView(cat, "en"), e.PromiseView(cat, "da"), e.PromiseView(cat, "xx")
	if en.Window.Items[0].What == da.Window.Items[0].What || en.Window.Items[0].What != xx.Window.Items[0].What {
		t.Errorf("languages: en %q da %q xx %q", en.Window.Items[0].What, da.Window.Items[0].What, xx.Window.Items[0].What)
	}
}

// The one address the program fetches from the internet is a documented
// destination, with the port the connection really uses.
func TestImagerListAddressIsDocumented(t *testing.T) {
	cat, err := catalog.Load()
	if err != nil {
		t.Fatal(err)
	}
	u, err := url.Parse(imager.ListURL)
	if err != nil || u.Scheme != "https" || u.Port() != "" {
		t.Fatalf("list address %q must be plain https", imager.ListURL)
	}
	if !cat.Promise().AllowedDial(u.Host+":443", "10.0.0.5:8123") {
		t.Fatalf("%s is not an allowed destination in catalog/promise.json", u.Host)
	}
}
