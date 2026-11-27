package catalog

import (
	"io/fs"
	"reflect"
	"sort"
	"strings"
	"testing"
)

func placeholders(s string) []string {
	seen := map[string]bool{}
	for _, m := range placeholder.FindAllStringSubmatch(s, -1) {
		seen[m[1]] = true
	}
	var out []string
	for k := range seen {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// ownRules is true for a language that has its own house-rules file.
func ownRules(code string) bool {
	_, err := fs.Stat(files, "rules/"+code+"/AGENTS.md")
	return err == nil
}

// ruleLang is the language whose words the rules of code are written in: its
// own, or English for a language that has no rules file.
func ruleLang(code string) string {
	if ownRules(code) {
		return code
	}
	return "en"
}

// A language without rules of its own is given the English rules and one line
// on top that names the language to answer in; English and Danish get none.
func TestRulesWithoutOwnFileAreEnglishPlusOneLine(t *testing.T) {
	c := mustLoad(t)
	p := map[string]string{"folder": "/x", "ha_url": "http://ha", "helper": "ha_ssh.ps1", "ws": "ws.py"}
	en := c.Rules("en", p)
	n := 0
	for _, l := range c.Languages() {
		got := c.Rules(l.Code, p)
		if ownRules(l.Code) {
			if strings.HasPrefix(got, "Answer the person in") {
				t.Errorf("%s has its own rules and must not get the line", l.Code)
			}
			continue
		}
		n++
		line := "Answer the person in " + l.EnglishName + ".\n\n"
		if l.EnglishName == "" || !strings.HasPrefix(got, line) || got != line+en {
			t.Errorf("%s: want the English rules under %q", l.Code, line)
		}
		if strings.Count(strings.SplitN(got, "\n\n", 2)[0], "\n") != 0 {
			t.Errorf("%s: the added part is more than one line", l.Code)
		}
	}
	if n == 0 {
		t.Error("no language without rules of its own was tested")
	}
}

func TestRulesEveryLanguageHasTheSamePlaceholders(t *testing.T) {
	c := mustLoad(t)
	en, err := fs.ReadFile(files, "rules/en/AGENTS.md")
	if err != nil {
		t.Fatal(err)
	}
	want := placeholders(string(en))
	if !reflect.DeepEqual(want, []string{"folder", "ha_url", "helper", "ws"}) {
		t.Fatalf("English placeholders: %v", want)
	}
	for _, l := range c.Languages() {
		if !ownRules(l.Code) {
			continue // the English rules are used, with one line on top: TestRulesWithoutOwnFileAreEnglishPlusOneLine
		}
		b, err := fs.ReadFile(files, "rules/"+l.Code+"/AGENTS.md")
		if err != nil {
			t.Errorf("%s: %v", l.Code, err)
			continue
		}
		if got := placeholders(string(b)); !reflect.DeepEqual(got, want) {
			t.Errorf("%s placeholders %v want %v", l.Code, got, want)
		}
	}
}

func TestRulesFillsAndFallsBack(t *testing.T) {
	c := mustLoad(t)
	p := map[string]string{"folder": "/home/x/ha-config", "ha_url": "http://ha.local:8123", "helper": "ha_ssh.ps1", "ws": "ws.py"}
	got := c.Rules("en", p)
	if !strings.Contains(got, "/home/x/ha-config") || !strings.Contains(got, "http://ha.local:8123") || strings.Contains(got, "{folder}") || strings.Contains(got, "{ha_url}") {
		t.Fatalf("not filled:\n%s", got)
	}
	for _, must := range []string{"ha core check", "ha core restart", "tar xzf - -C /config", "Never print a value from `~/.profile`", "homeassistant", "7. ", "config_entries/flow/progress", "When the person does not know where to start"} {
		if !strings.Contains(got, must) {
			t.Errorf("missing %q", must)
		}
	}
	if c.Rules("xx", p) != got {
		t.Error("unknown language does not fall back to English")
	}
	if c.Rules("../en", p) != got {
		t.Error("path-like language not refused")
	}
}

func TestRulesStartingIdeasInEveryLanguage(t *testing.T) {
	c := mustLoad(t)
	p := map[string]string{"folder": "/x", "ha_url": "http://ha", "helper": "ha_ssh.ps1", "ws": "ws.py"}
	for _, l := range c.Languages() {
		got := c.Rules(l.Code, p)
		if !strings.Contains(got, "config_entries/flow/progress") {
			t.Errorf("%s: the discovered-integrations idea is missing", l.Code)
		}
		// Home Assistant answers a read of that REST address with 405: the rules must not name it.
		if strings.Contains(got, "/api/config/config_entries/flow") {
			t.Errorf("%s: the rules name the REST address that Home Assistant refuses", l.Code)
		}
		if !strings.Contains(got, "8. ") {
			t.Errorf("%s: the say-before-you-change rule is missing", l.Code)
		}
		// the verified script, verbatim (lab proof v0.4-window-windows-2, way b): pinned by its distinctive line
		for _, line := range []string{
			`rx();tx({"type":"auth","access_token":os.environ["SUPERVISOR_TOKEN"]});print(rx())`,
			`s=socket.create_connection(("supervisor",80))`,
			`tx({"id":1,"type":"config_entries/flow/progress"});print(rx())`,
			`ha_ssh 'python3 -' < ws.py`,
		} {
			if !strings.Contains(got, line) {
				t.Errorf("%s: the rules lack the verified script line %q", l.Code, line)
			}
		}
		// nothing that promises a later example, and nothing that assumes the app asks
		for _, bad := range []string{"will be added", "kommer her", "the app will ask", "appen spørger"} {
			if strings.Contains(got, bad) {
				t.Errorf("%s: the rules still contain %q", l.Code, bad)
			}
		}
	}
}

func TestLegacyRulesAreEmbeddedAndFilled(t *testing.T) {
	c := mustLoad(t)
	got := c.LegacyRules(map[string]string{"folder": "/h/ha-config", "ha_url": "http://ha:8123"})
	if len(got) < 20 {
		t.Fatalf("%d legacy texts", len(got))
	}
	for i, g := range got {
		if strings.Contains(g, "{folder}") || strings.Contains(g, "{ha_url}") || !strings.Contains(g, "http://ha:8123") {
			t.Fatalf("text %d not filled", i)
		}
	}
}

// The Windows part (lab proof v0.4-gitbash-windows, section 5): PowerShell and
// the folder's own helper first, the permission to run outside the app's
// sandbox, never ssh.exe directly, Git Bash only as the second way, and no
// REST sentence that was not tried.
func TestRulesWindowsPowerShellFirst(t *testing.T) {
	c := mustLoad(t)
	p := map[string]string{"folder": `C:\Users\anne\ha-config`, "ha_url": "http://ha:8123", "helper": "ha_ssh.ps1", "ws": "ws.py"}
	sandbox := map[string]string{"en": "sandbox", "da": "sandkasse"}
	for _, l := range c.Languages() {
		got := c.Rules(l.Code, p)
		for _, must := range []string{`.\ha_ssh.ps1 'ls /config'`, `.\ha_ssh.ps1 -File ws.py`, "ssh.exe", "Corrupted MAC on input", "NtCreateDirectoryObject", `ha_ssh 'python3 -' < ws.py`, "Allow once", "ws.py"} {
			if l.Code == "da" && must == "Allow once" {
				must = "Tillad én gang"
			}
			if !strings.Contains(got, must) {
				t.Errorf("%s: the Windows part lacks %q", l.Code, must)
			}
		}
		if !strings.Contains(got, sandbox[ruleLang(l.Code)]) {
			t.Errorf("%s: the sandbox sentence is missing", l.Code)
		}
		for _, bad := range []string{"Invoke-RestMethod", "curl.exe", "ClientWebSocket"} {
			if strings.Contains(got, bad) {
				t.Errorf("%s: the rules still contain %q, which was not tried as a way for the assistant", l.Code, bad)
			}
		}
		// PowerShell is named before Git Bash
		ps, gb := strings.Index(got, "ha_ssh.ps1"), strings.Index(got, "Git Bash")
		if ps < 0 || gb < 0 || ps > gb {
			t.Errorf("%s: PowerShell must come before Git Bash (%d, %d)", l.Code, ps, gb)
		}
	}
}

// The text of the earlier build is kept as a legacy text, so that a folder
// written by it is upgraded instead of being given a side file.
func TestLegacyRulesHoldTheTextBeforeThePowerShellWay(t *testing.T) {
	c := mustLoad(t)
	got := c.LegacyRules(map[string]string{"folder": "/h/ha-config", "ha_url": "http://ha:8123"})
	for _, l := range []string{"ClientWebSocket"} {
		n := 0
		for _, g := range got {
			if strings.Contains(g, l) && strings.Contains(g, "On Windows") {
				n++
			}
		}
		if n == 0 {
			t.Errorf("no legacy text holds the Git Bash-only Windows part")
		}
	}
	cur := c.Rules("en", map[string]string{"folder": "/h/ha-config", "ha_url": "http://ha:8123", "helper": "ha_ssh.ps1", "ws": "ws.py"})
	for _, g := range got {
		if g == cur {
			t.Error("the current text is also a legacy text")
		}
	}
}

func TestGlobalNote(t *testing.T) {
	c := mustLoad(t)
	for _, l := range c.Languages() {
		n := c.GlobalNote(l.Code, map[string]string{"folder": `C:\a b\ha-config`, "rules": "AGENTS.new.md"})
		if !strings.Contains(n, `C:\a b\ha-config`) || !strings.Contains(n, "AGENTS.new.md") || strings.Contains(n, "{folder}") || strings.Contains(n, "{rules}") {
			t.Errorf("%s: %q", l.Code, n)
		}
		if lines := strings.Count(strings.TrimRight(n, "\n"), "\n") + 1; lines != 2 {
			t.Errorf("%s: %d lines", l.Code, lines)
		}
	}
	if c.GlobalNote("xx", map[string]string{"folder": "/f", "rules": "AGENTS.md"}) != c.GlobalNote("en", map[string]string{"folder": "/f", "rules": "AGENTS.md"}) {
		t.Error("no fallback to English")
	}
	tpl := c.GlobalNoteTemplates()
	own := 0
	for _, l := range c.Languages() {
		if _, err := fs.Stat(files, "rules/"+l.Code+"/GLOBAL.md"); err == nil {
			own++
		}
	}
	if len(tpl) != own || own < 2 {
		t.Fatalf("%d templates for %d languages with a note", len(tpl), own)
	}
	for _, x := range tpl {
		if !strings.Contains(x, "{folder}") {
			t.Errorf("template without a placeholder: %q", x)
		}
	}
}

// The rules only ever point at what the program wrote: the helper and ws.py
// under the names they really got, and no PowerShell way when none was written.
func TestRulesNameTheRealHelpersAndNeverAnother(t *testing.T) {
	c := mustLoad(t)
	for _, l := range c.Languages() {
		side := c.Rules(l.Code, map[string]string{"folder": "/f", "ha_url": "http://ha", "helper": "ha_ssh.new.ps1", "ws": "ws.new.py"})
		for _, must := range []string{`.\ha_ssh.new.ps1 'ls /config'`, `.\ha_ssh.new.ps1 -File ws.new.py`, `.\ha_ssh.new.ps1 -Check`, `ha_ssh 'python3 -' < ws.new.py`} {
			if !strings.Contains(side, must) {
				t.Errorf("%s: side names: missing %q", l.Code, must)
			}
		}
		if strings.Contains(side, "ha_ssh.ps1") || strings.Contains(side, " ws.py") || strings.Contains(side, "<!--") {
			t.Errorf("%s: the rules name a file that was not written, or leave a marker", l.Code)
		}
		none := c.Rules(l.Code, map[string]string{"folder": "/f", "ha_url": "http://ha", "helper": "", "ws": "ws.py"})
		for _, bad := range []string{".ps1", "-Check", "ExecutionPolicy", "<!--", "{helper}"} {
			if strings.Contains(none, bad) {
				t.Errorf("%s: no helper was written, but the rules contain %q", l.Code, bad)
			}
		}
		if !strings.Contains(none, "NtCreateDirectoryObject") || !strings.Contains(none, "ha_ssh") {
			t.Errorf("%s: no helper: the Git Bash way is missing", l.Code)
		}
	}
}

// Lab proof v0.4-gitbash-windows and the review: execution policy, the safe key check, the
// sandbox sentence for every system, and never reading the profile file for the key.
func TestRulesWindowsPolicyCheckAndSandbox(t *testing.T) {
	c := mustLoad(t)
	for _, l := range c.Languages() {
		got := c.Rules(l.Code, map[string]string{"folder": "/f", "ha_url": "http://ha", "helper": "ha_ssh.ps1", "ws": "ws.py"})
		for _, must := range []string{
			`powershell -NoProfile -ExecutionPolicy Bypass -File .\ha_ssh.ps1 'ls /config'`,
			`.\ha_ssh.ps1 -Check`, "access key: works", "access key: refused", "access key: no answer",
			"~/.profile",
		} {
			if !strings.Contains(got, must) {
				t.Errorf("%s: missing %q", l.Code, must)
			}
		}
		// the sandbox sentence is in the part for every system, before the Windows part
		sb := map[string]string{"en": "sandbox", "da": "sandkasse"}[ruleLang(l.Code)]
		win := strings.Index(got, map[string]string{"en": "## On Windows", "da": "## På Windows"}[ruleLang(l.Code)])
		first := strings.Index(got, sb)
		if first < 0 || first > win {
			t.Errorf("%s: the sandbox sentence is not in the part for every system (%d, %d)", l.Code, first, win)
		}
	}
}

// Files to and from Home Assistant on Windows go as bytes with -Put and -Get, never as PowerShell text.
func TestRulesWindowsCopyFilesWithPutAndGet(t *testing.T) {
	c := mustLoad(t)
	for _, l := range c.Languages() {
		got := c.Rules(l.Code, map[string]string{"folder": "/f", "ha_url": "http://ha", "helper": "ha_ssh.ps1", "ws": "ws.py"})
		for _, must := range []string{`.\ha_ssh.ps1 -Put <`, `.\ha_ssh.ps1 -Get /config/<`, "-Put", "-Get", "Get-Content", "Out-File", ".storage", "secrets.yaml"} {
			if !strings.Contains(got, must) {
				t.Errorf("%s: missing %q", l.Code, must)
			}
		}
		none := c.Rules(l.Code, map[string]string{"folder": "/f", "ha_url": "http://ha", "helper": "", "ws": "ws.py"})
		if strings.Contains(none, "-Put") || strings.Contains(none, "-Get") {
			t.Errorf("%s: no helper was written, but the rules name -Put or -Get", l.Code)
		}
	}
}

// An assistant told nothing reports a change that did not happen: it reads the line -Put and -Get
// print, and a bash-first section sends a Windows assistant to the Windows part first.
func TestRulesSayToReadTheOKOrFAILEDLine(t *testing.T) {
	c := mustLoad(t)
	for _, l := range c.Languages() {
		got := c.Rules(l.Code, map[string]string{"folder": "/f", "ha_url": "http://ha", "helper": "ha_ssh.ps1", "ws": "ws.py"})
		for _, must := range []string{"`OK:`", "`FAILED:`", "SHA-256", "9. "} {
			if !strings.Contains(got, must) {
				t.Errorf("%s: missing %q", l.Code, must)
			}
		}
		win := map[string]string{"en": "## On Windows", "da": "## På Windows"}[ruleLang(l.Code)]
		carry := map[string]string{"en": "## How to carry a change through", "da": "## Sådan gennemfører du en ændring"}[ruleLang(l.Code)]
		before := map[string]string{"en": "## Before you copy anything", "da": "## Før du kopierer noget"}[ruleLang(l.Code)]
		hint := map[string]string{"en": `read "On Windows" below first`, "da": `læs først "På Windows" nedenfor`}[ruleLang(l.Code)]
		for _, sec := range []string{before, carry} {
			i := strings.Index(got, sec)
			if i < 0 {
				t.Fatalf("%s: no section %q", l.Code, sec)
			}
			// the hint stands at the top of the bash sections (the first of them carries it for both)
			if sec == before && !strings.Contains(got[i:i+300], hint) {
				t.Errorf("%s: the bash sections do not say at their top to see the Windows part first", l.Code)
			}
		}
		if strings.Index(got, win) < 0 {
			t.Errorf("%s: no Windows part", l.Code)
		}
	}
}

// The house rules of the test builds that shipped before "fetch the current file first" and "run Home
// Assistant's own check" are legacy templates: a folder written by one of them (with or without the
// PowerShell helper, in either language) is recognised as the program's own and upgraded.
func TestLegacyRulesHoldTheTextsBeforeFetchAndCheck(t *testing.T) {
	c := mustLoad(t)
	p := map[string]string{"folder": `C:\Users\anne\ha-config`, "ha_url": "http://ha:8123"}
	got := c.LegacyRules(p)
	cur := map[string]bool{}
	for _, l := range c.Languages() {
		for _, ps := range []string{"ha_ssh.ps1", ""} {
			cur[c.Rules(l.Code, map[string]string{"folder": p["folder"], "ha_url": p["ha_url"], "helper": ps, "ws": "ws.py"})] = true
		}
	}
	for _, g := range got {
		if cur[g] {
			t.Error("a current text is also a legacy text")
		}
		if strings.Contains(g, "{helper}") || strings.Contains(g, "{ws}") || strings.Contains(g, "<!--") {
			t.Errorf("a legacy text is not filled: %.80s", g)
		}
	}
	for _, c := range []struct{ name, old, ps string }{
		{"en with the helper", "Fetch the newest copy from Home Assistant before you edit it.", "On Windows in PowerShell the way in is `ha_ssh.ps1`"},
		{"en without it", "Fetch the newest copy from Home Assistant before you edit it.", "On Windows, see \"On Windows\" below."},
		{"da with the helper", "Hent den nyeste kopi fra Home Assistant, før du retter i den.", "På Windows i PowerShell er vejen ind `ha_ssh.ps1`"},
		{"da without it", "Hent den nyeste kopi fra Home Assistant, før du retter i den.", "På Windows: se \"På Windows\" nedenfor."},
	} {
		n := 0
		for _, g := range got {
			if strings.Contains(g, c.old) && strings.Contains(g, c.ps) && strings.Contains(g, "(and run `ha core check`)") == strings.HasPrefix(c.name, "en") {
				n++
			}
		}
		if n == 0 {
			t.Errorf("%s: no legacy text of the build before this change", c.name)
		}
	}
	// the new rules say it
	en := c.Rules("en", map[string]string{"folder": "/f", "ha_url": "http://ha", "helper": "ha_ssh.ps1", "ws": "ws.py"})
	for _, must := range []string{"fetch the current one from Home Assistant", `.\ha_ssh.ps1 -Get /config/<path> <local file>`, "run Home Assistant's own configuration", "Propose a restart only when the check passed"} {
		if !strings.Contains(en, must) {
			t.Errorf("the English rules lack %q", must)
		}
	}
	da := c.Rules("da", map[string]string{"folder": "/f", "ha_url": "http://ha", "helper": "ha_ssh.ps1", "ws": "ws.py"})
	for _, must := range []string{"hent den nuværende fra Home Assistant", "Home Assistants egen", "Foreslå kun en genstart, når kontrollen er"} {
		if !strings.Contains(da, must) {
			t.Errorf("the Danish rules lack %q", must)
		}
	}
	nops := c.Rules("en", map[string]string{"folder": "/f", "ha_url": "http://ha", "helper": "", "ws": "ws.py"})
	if strings.Contains(nops, "-Get") {
		t.Error("no helper was written but the rules name -Get")
	}
}
