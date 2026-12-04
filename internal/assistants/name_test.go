package assistants

// Tests for named entries (design 5.18, beta.2 task 2): the program adds an
// entry of its own beside a foreign one and never touches what it did not make.

import (
	"encoding/json"
	"os"
	"reflect"
	"sort"
	"strings"
	"testing"
)

const beside = "homeassistant-cabin"

func namedEntry() Entry {
	return Entry{URL: "http://198.51.100.7:8123/api/mcp", Token: "abc", Name: beside}
}

func sortedNames(t *testing.T, a Assistant) []string {
	t.Helper()
	got, err := Names(a)
	if err != nil {
		t.Fatalf("Names: %v", err)
	}
	sort.Strings(got)
	return got
}

func jsonServers(t *testing.T, path string) map[string]any {
	t.Helper()
	var v struct {
		McpServers map[string]any `json:"mcpServers"`
	}
	if err := json.Unmarshal(read(t, path), &v); err != nil {
		t.Fatal(err)
	}
	return v.McpServers
}

const jsonTwoEntries = `{
  "mcpServers": {
    "homeassistant": {"type": "http", "url": "http://198.51.100.1:8123/api/mcp", "headers": {"Authorization": "Bearer theirs"}},
    "other": {"command": "x", "args": ["--a", "b"]}
  },
  "theme": "dark"
}
`

func TestName_JSONWriteBesideForeignLeavesItIdentical(t *testing.T) {
	a := setup(t, ClaudeCode, []byte(jsonTwoEntries), 0o600)
	before := jsonServers(t, a.ConfigPath)
	res, err := Write(a, namedEntry(), WriteOptions{Now: testNow})
	if err != nil {
		t.Fatalf("Write beside a foreign entry: %v", err)
	}
	if res.PreviousPath != "" {
		t.Errorf("a previous copy was made: %q", res.PreviousPath)
	}
	after := jsonServers(t, a.ConfigPath)
	for _, k := range []string{"homeassistant", "other"} {
		if !reflect.DeepEqual(before[k], after[k]) {
			t.Errorf("entry %q changed: %v -> %v", k, before[k], after[k])
		}
	}
	mine, ok := after[beside].(map[string]any)
	if !ok || mine["url"] != namedEntry().URL {
		t.Fatalf("named entry missing or wrong: %v", after[beside])
	}
	if got := sortedNames(t, a); !reflect.DeepEqual(got, []string{"homeassistant", beside, "other"}) {
		t.Errorf("Names = %v", got)
	}
	var top map[string]any
	_ = json.Unmarshal(read(t, a.ConfigPath), &top)
	if top["theme"] != "dark" {
		t.Errorf("rest of the file changed: %v", top)
	}
}

func TestName_JSONRemoveByNameLeavesTheRest(t *testing.T) {
	a := setup(t, ClaudeCode, []byte(jsonTwoEntries), 0o600)
	if _, err := Write(a, namedEntry(), WriteOptions{Now: testNow}); err != nil {
		t.Fatal(err)
	}
	before := jsonServers(t, a.ConfigPath)
	if _, err := Remove(a, RemoveOptions{Name: beside, Now: testNow}); err != nil {
		t.Fatalf("Remove by name: %v", err)
	}
	after := jsonServers(t, a.ConfigPath)
	if _, still := after[beside]; still {
		t.Fatal("named entry not removed")
	}
	for _, k := range []string{"homeassistant", "other"} {
		if !reflect.DeepEqual(before[k], after[k]) {
			t.Errorf("entry %q changed by removing another name", k)
		}
	}
}

func TestName_JSONEmptyNameIsServerName(t *testing.T) {
	a := setup(t, ClaudeCode, []byte("{}\n"), 0o600)
	if _, err := Write(a, Entry{URL: "http://198.51.100.7:8123/api/mcp", Token: "abc"}, WriteOptions{Now: testNow}); err != nil {
		t.Fatal(err)
	}
	if got := sortedNames(t, a); !reflect.DeepEqual(got, []string{ServerName}) {
		t.Errorf("Names = %v, want [%s]", got, ServerName)
	}
	if _, err := Remove(a, RemoveOptions{DropContainer: true, Now: testNow}); err != nil {
		t.Fatal(err)
	}
	if got := sortedNames(t, a); len(got) != 0 {
		t.Errorf("after remove Names = %v", got)
	}
}

func TestName_JSONNamesOnMissingFileOrContainer(t *testing.T) {
	a := setup(t, ClaudeCode, nil, 0)
	if got, err := Names(a); err != nil || len(got) != 0 {
		t.Errorf("missing file: %v, %v", got, err)
	}
	a = setup(t, ClaudeCode, []byte(`{"theme": "dark"}`+"\n"), 0o600)
	if got, err := Names(a); err != nil || len(got) != 0 {
		t.Errorf("no mcpServers: %v, %v", got, err)
	}
}

func TestName_JSONWriteSameNameTwiceUpdatesInPlace(t *testing.T) {
	a := setup(t, ClaudeCode, []byte(jsonTwoEntries), 0o600)
	if _, err := Write(a, namedEntry(), WriteOptions{Now: testNow}); err != nil {
		t.Fatal(err)
	}
	e2 := namedEntry()
	e2.Token = "def"
	// an existing named entry is updated only when the write says Replace (the engine
	// passes it for an entry its journal holds); without it the write refuses (TestG1)
	before := string(read(t, a.ConfigPath))
	if _, err := Write(a, e2, WriteOptions{Replace: true, Now: testNow}); err != nil {
		t.Fatalf("second write of an own named entry with Replace: %v", err)
	}
	if got := sortedNames(t, a); !reflect.DeepEqual(got, []string{"homeassistant", beside, "other"}) {
		t.Errorf("Names = %v", got)
	}
	after := string(read(t, a.ConfigPath))
	if !strings.Contains(after, "def") || strings.Contains(after, "abc") {
		t.Errorf("the entry was not updated in place:\n%s", after)
	}
	if before == after {
		t.Error("the file did not change")
	}
}

const tomlForeign = `a = 1

[mcp_servers.homeassistant]
url = "http://198.51.100.1:8123/api/mcp"

[mcp_servers.homeassistant.env]
K = "v"

# about b
[b]
z = 1
`

func TestName_TOMLWriteBesideForeignLeavesItIdentical(t *testing.T) {
	a := setup(t, Codex, []byte(tomlForeign), 0o600)
	res, err := Write(a, namedEntry(), WriteOptions{Now: testNow})
	if err != nil {
		t.Fatalf("Write beside a foreign entry: %v", err)
	}
	if res.PreviousPath != "" {
		t.Errorf("a previous copy was made: %q", res.PreviousPath)
	}
	mustParse(a)
	got := string(read(t, a.ConfigPath))
	for _, keep := range []string{
		"[mcp_servers.homeassistant]\nurl = \"http://198.51.100.1:8123/api/mcp\"\n",
		"[mcp_servers.homeassistant.env]\nK = \"v\"\n",
		"# about b\n[b]\nz = 1\n",
	} {
		if !strings.Contains(got, keep) {
			t.Errorf("foreign text changed, lost %q in:\n%s", keep, got)
		}
	}
	if !strings.Contains(got, "[mcp_servers."+beside+"]") {
		t.Errorf("no [mcp_servers.%s] in:\n%s", beside, got)
	}
	if n := sortedNames(t, a); !reflect.DeepEqual(n, []string{"homeassistant", beside}) {
		t.Errorf("Names = %v", n)
	}
}

func TestName_TOMLRemoveByNameLeavesTheRest(t *testing.T) {
	a := setup(t, Codex, []byte(tomlForeign), 0o600)
	if _, err := Write(a, namedEntry(), WriteOptions{Now: testNow}); err != nil {
		t.Fatal(err)
	}
	if _, err := Remove(a, RemoveOptions{Name: beside, Now: testNow}); err != nil {
		t.Fatalf("Remove by name: %v", err)
	}
	mustParse(a)
	if got := string(read(t, a.ConfigPath)); got != tomlForeign {
		t.Errorf("file is not back to the original:\n%s", got)
	}
}

func TestName_TOMLNames(t *testing.T) {
	a := setup(t, Codex, []byte(tomlForeign), 0o600)
	if n := sortedNames(t, a); !reflect.DeepEqual(n, []string{"homeassistant"}) {
		t.Errorf("Names = %v", n)
	}
	a = setup(t, Codex, nil, 0)
	if n, err := Names(a); err != nil || len(n) != 0 {
		t.Errorf("missing file: %v, %v", n, err)
	}
	_ = os.Remove(a.ConfigPath)
}
