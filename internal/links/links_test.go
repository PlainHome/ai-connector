package links

import "testing"

var testTable = []entry{
	{ver{2026, 2}, map[string]string{"x": "/old"}},
	{ver{2026, 8}, map[string]string{"x": "/mid"}},
	{ver{2026, 11}, map[string]string{"x": "/new"}},
}

func TestLinksPickVersion(t *testing.T) {
	cases := []struct{ v, want string }{
		{"2026.2", "/old"}, {"2026.2.3", "/old"}, {"2026.7", "/old"},
		{"2026.8", "/mid"}, {"2026.10.4", "/mid"},
		{"2026.11", "/new"}, // numeric: 11 > 2, not string order
		{"2026.12.0b1", "/new"}, {"2027.1", "/new"},
		{"2025.12", "/old"}, // older than first entry
		{"", "/new"}, {"garbage", "/new"}, {"2026", "/new"}, {"2026.x", "/new"},
	}
	for _, c := range cases {
		if got := pick(testTable, c.v)["x"]; got != c.want {
			t.Errorf("pick(%q) = %q, want %q", c.v, got, c.want)
		}
	}
}

func TestRealTableHasNeededNames(t *testing.T) {
	for _, v := range []string{"2026.2", "2026.8", "2026.11", "", "bogus"} {
		m := For(v)
		for _, k := range []string{"profile_security", "integrations", "add_mcp_server", "add_onedrive", "add_google_drive", "expose", "backup_settings", "backup_overview", "updates"} {
			if m[k] == "" || m[k][0] != '/' {
				t.Errorf("version %q: name %s missing or not a path: %q", v, k, m[k])
			}
		}
	}
}

func TestForReturnsCopy(t *testing.T) {
	a := For("2026.11")
	a["expose"] = "mutated"
	if For("2026.11")["expose"] == "mutated" {
		t.Fatal("table was mutated")
	}
}

func TestResolve(t *testing.T) {
	for _, base := range []string{"http://ha.local:8123", "http://ha.local:8123/"} {
		got := Resolve(base, "2026.11")["add_mcp_server"]
		if want := "http://ha.local:8123/config/integrations/dashboard/add?domain=mcp_server"; got != want {
			t.Errorf("got %q", got)
		}
	}
}
