package catalog

import (
	"net/url"
	"strings"
	"testing"
	"testing/fstest"
)

func TestAssistantsLoad(t *testing.T) {
	c := mustLoad(t)
	got := map[string]AssistantInfo{}
	var order []string
	for _, a := range c.Assistants() {
		got[a.ID] = a
		order = append(order, a.ID)
	}
	if strings.Join(order, ",") != "claude_code,codex,antigravity" {
		t.Fatalf("order %v", order)
	}
	en := c.Texts("en")
	for id, a := range got {
		if a.AppName == "" || a.Maker == "" {
			t.Errorf("%s: names", id)
		}
		for _, k := range []string{a.DescriptionKey, a.Plan.NoteKey} {
			if en[k] == "" {
				t.Errorf("%s: key %s missing in English", id, k)
			}
		}
		for _, l := range c.Languages() {
			if c.Texts(l.Code)[a.Plan.NoteKey] == "" {
				t.Errorf("%s: note missing in %s", id, l.Code)
			}
		}
		for _, goos := range []string{"windows", "darwin", "linux", "plan9"} {
			if a.DownloadFor(goos) == "" {
				t.Errorf("%s: no download for %s", id, goos)
			}
		}
	}
	if p := got["claude_code"].Plan; p.NeedsPaid == nil || !*p.NeedsPaid || p.SmallestPlan != "Pro" {
		t.Errorf("claude plan %+v", p)
	}
	if p := got["antigravity"].Plan; p.NeedsPaid == nil || *p.NeedsPaid {
		t.Errorf("antigravity plan %+v", p)
	}
}

// Every URL in the shipped file is https on a pinned host; the host list
// itself is pinned here so a new host cannot slip in unnoticed.
func TestAssistantsAllowedHostsPinned(t *testing.T) {
	want := "accounts.google.com,antigravity.google,chatgpt.com,claude.ai,claude.com"
	var hosts []string
	for h := range AllowedAssistantHosts {
		hosts = append(hosts, h)
	}
	if got := sortJoin(hosts); got != want {
		t.Fatalf("allowed hosts changed: %s", got)
	}
	for _, a := range mustLoad(t).Assistants() {
		urls := []string{a.SignUpURL, a.PriceURL}
		for _, u := range a.Download {
			urls = append(urls, u)
		}
		for _, raw := range urls {
			u, err := url.Parse(raw)
			if err != nil || u.Scheme != "https" || !AllowedAssistantHosts[u.Hostname()] {
				t.Errorf("%s: %q", a.ID, raw)
			}
		}
	}
}

func sortJoin(s []string) string {
	for i := range s {
		for j := i + 1; j < len(s); j++ {
			if s[j] < s[i] {
				s[i], s[j] = s[j], s[i]
			}
		}
	}
	return strings.Join(s, ",")
}

func assistantFS(entry string) fstest.MapFS {
	m := testFS(map[string]string{
		"assistants.json":   "[" + entry + "]",
		"locales/en/a.json": `{"ui.d":"D","ui.n":"N"}`,
	})
	return m
}

func entryWith(mod func(string) string) string {
	base := `{"id":"x","app_name":"X","maker":"M","description_key":"ui.d","download":{"default":"https://claude.com/download"},` +
		`"sign_up_url":"https://claude.ai/login","price_url":"https://claude.com/pricing",` +
		`"plan":{"needs_paid":false,"smallest_plan":"","checked":"2026-11-23","note_key":"ui.n"}}`
	return mod(base)
}

func TestAssistantsRefuseBadEntries(t *testing.T) {
	if _, err := loadFS(assistantFS(entryWith(func(s string) string { return s }))); err != nil {
		t.Fatalf("the good entry must load: %v", err)
	}
	bad := map[string]func(string) string{
		"http": func(s string) string {
			return strings.Replace(s, "https://claude.ai/login", "http://claude.ai/login", 1)
		},
		"other host": func(s string) string {
			return strings.Replace(s, "https://claude.com/pricing", "https://example.com/pricing", 1)
		},
		"lookalike host": func(s string) string {
			return strings.Replace(s, "https://claude.com/download", "https://claude.com.evil.test/x", 1)
		},
		"port": func(s string) string {
			return strings.Replace(s, "https://claude.ai/login", "https://claude.ai:8443/login", 1)
		},
		"user info": func(s string) string {
			return strings.Replace(s, "https://claude.ai/login", "https://a@claude.ai/login", 1)
		},
		"no default":    func(s string) string { return strings.Replace(s, `"default"`, `"windows"`, 1) },
		"paid no plan":  func(s string) string { return strings.Replace(s, `"needs_paid":false`, `"needs_paid":true`, 1) },
		"plan not paid": func(s string) string { return strings.Replace(s, `"smallest_plan":""`, `"smallest_plan":"Pro"`, 1) },
		"unknown no plan name": func(s string) string {
			return strings.Replace(s, `"needs_paid":false,"smallest_plan":""`, `"needs_paid":null,"smallest_plan":"Pro"`, 1)
		},
		"bad date":    func(s string) string { return strings.Replace(s, "2026-11-23", "yesterday", 1) },
		"missing key": func(s string) string { return strings.Replace(s, `"ui.n"`, `"ui.nope"`, 1) },
		"no ui key":   func(s string) string { return strings.Replace(s, `"ui.d"`, `"d"`, 1) },
	}
	for name, mod := range bad {
		if _, err := loadFS(assistantFS(entryWith(mod))); err == nil {
			t.Errorf("%s: loaded", name)
		}
	}
	if _, err := loadFS(assistantFS(entryWith(func(s string) string { return s }) + "," + entryWith(func(s string) string { return s }))); err == nil {
		t.Error("duplicate id loaded")
	}
}

func TestAssistantsNotConfirmedIsAllowed(t *testing.T) {
	e := entryWith(func(s string) string { return strings.Replace(s, `"needs_paid":false`, `"needs_paid":null`, 1) })
	c, err := loadFS(assistantFS(e))
	if err != nil {
		t.Fatal(err)
	}
	if c.Assistants()[0].Plan.NeedsPaid != nil {
		t.Fatal("null must stay nil")
	}
}
