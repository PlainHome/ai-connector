package assistants

// Verifier finding G1: a NAMED entry that already exists is refused without Replace,
// like the plain name (an entry may appear between plan and apply).

import (
	"os"
	"testing"
)

const (
	jsonHasNamed = `{
  "mcpServers": {
    "homeassistant-cabin": {"type": "http", "url": "http://198.51.100.1:8123/api/mcp", "headers": {"Authorization": "Bearer theirs"}},
    "other": {"command": "x"}
  }
}
`
	tomlHasNamed = "[mcp_servers.other]\ncommand = \"x\"\n\n[mcp_servers.homeassistant-cabin]\nurl = \"http://198.51.100.1:8123/api/mcp\"\n"
)

func TestG1_NamedEntryThatExistsIsRefusedWithoutReplace(t *testing.T) {
	cases := []struct {
		name string
		id   string
		body string
	}{
		{"json", ClaudeCode, jsonHasNamed},
		{"toml", Codex, tomlHasNamed},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			a := setup(t, c.id, []byte(c.body), 0o600)
			_, err := Write(a, namedEntry(), WriteOptions{Now: testNow})
			if errKey(err) != KeyForeignEntry {
				t.Fatalf("Write over an existing %s: %v, want %s", beside, err, KeyForeignEntry)
			}
			if got := string(read(t, a.ConfigPath)); got != c.body {
				t.Errorf("the file changed:\n%s", got)
			}
			ents, _ := os.ReadDir(a.ConfigPath[:len(a.ConfigPath)-len(baseName(a.ConfigPath))])
			for _, e := range ents {
				if len(e.Name()) > len(baseName(a.ConfigPath)) && e.Name()[:len(baseName(a.ConfigPath))] == baseName(a.ConfigPath) {
					t.Errorf("a copy was made: %s", e.Name())
				}
			}
			// with Replace it goes through
			if _, err := Write(a, namedEntry(), WriteOptions{Replace: true, Now: testNow}); err != nil {
				t.Fatalf("Write with Replace: %v", err)
			}
		})
	}
}

func baseName(p string) string {
	for i := len(p) - 1; i >= 0; i-- {
		if p[i] == '/' || p[i] == '\\' {
			return p[i+1:]
		}
	}
	return p
}
