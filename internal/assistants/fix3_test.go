package assistants

import (
	"os"
	"path/filepath"
	"testing"
)

func TestRestore_non_object_values_come_back(t *testing.T) {
	for name, val := range map[string]string{
		"str": `"str"`, "null": `null`, "array": `[1,2]`, "number": `42`, "bool": `true`,
		"object": `{"command":"npx"}`, "spaced_array": `[ 1 , 2 ]`,
	} {
		for _, id := range []string{ClaudeCode, Antigravity} {
			t.Run(name+"/"+id, func(t *testing.T) {
				in := "{\n  \"mcpServers\": {\n    \"homeassistant\": " + val + ",\n    \"o\": 1\n  }\n}\n"
				a := setup(t, id, []byte(in), 0o600)
				res, err := Write(a, testEntry, WriteOptions{Replace: true, KeepPrevious: true, Now: testNow})
				if err != nil {
					t.Fatal(err)
				}
				mustParse(a)
				changed, err := Remove(a, RemoveOptions{RestoreFrom: res.PreviousPath, Now: testNow})
				if err != nil || !changed {
					t.Fatalf("%v %v", changed, err)
				}
				if got := string(read(t, a.ConfigPath)); got != in {
					t.Errorf("got %q", got)
				}
				if _, err := os.Stat(res.PreviousPath); err == nil {
					t.Error("sidecar still there")
				}
			})
		}
	}
}

func TestRestoreFrom_json_sidecar_trailing_content_or_bom_refused(t *testing.T) {
	for name, content := range map[string]string{"two": `1 2`, "trailing": `"x" y`, "bom": "\ufeff\"x\"", "junk": `{"a":`} {
		a, _, good := sidecarFor(t, ClaudeCode)
		os.WriteFile(good, []byte(content), 0o600)
		before := snapshot(t, filepath.Dir(a.ConfigPath))
		if _, err := Remove(a, RemoveOptions{RestoreFrom: good, Now: testNow}); errKey(err) != KeyPreviousMissing {
			t.Errorf("%s: %v", name, err)
		}
		if snapshot(t, filepath.Dir(a.ConfigPath)) != before {
			t.Errorf("%s: touched", name)
		}
	}
}

func TestTOML_orphan_subtable_after_our_block(t *testing.T) {
	for _, sub := range []string{"[mcp_servers.homeassistant.env]\nK = \"v\"\n", "[mcp_servers.\"homeassistant\".x.y]\nk = 1\n"} {
		in := "a = 1\n\n" + BeginMarker + "\n[mcp_servers.homeassistant]\nurl = \"http://h/api/mcp\"\n" + EndMarker + "\n\n" + sub
		a := setup(t, Codex, []byte(in), 0o600)
		dir := filepath.Dir(a.ConfigPath)
		before := snapshot(t, dir)
		if _, err := Write(a, testEntry, WriteOptions{Replace: true, Now: testNow}); errKey(err) != KeyUnsupportedShape {
			t.Errorf("write: %v", err)
		}
		if _, err := Remove(a, RemoveOptions{Now: testNow}); errKey(err) != KeyUnsupportedShape {
			t.Errorf("remove: %v", err)
		}
		if snapshot(t, dir) != before {
			t.Error("changed")
		}
		if i, err := Inspect(a); err != nil || !i.Present {
			t.Errorf("inspect %+v %v", i, err)
		}
	}
}
