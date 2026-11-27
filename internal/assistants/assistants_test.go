package assistants

import (
	"bytes"
	"errors"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

var (
	testEntry = Entry{URL: "http://ha.local:8123/api/mcp", Token: "abc"}
	testNow   = time.Date(2026, 11, 21, 23, 15, 7, 0, time.Local)
)

func golden(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func assistantAt(t *testing.T, id string) (Assistant, string) {
	t.Helper()
	if id == Codex { // every Codex test checks TOML output; say so visibly instead of checking nothing
		if r := tomlCheckerReason(); r != "" {
			t.Skip("TOML syntax check unavailable: " + r)
		}
	}
	home := t.TempDir()
	env := Env{GOOS: runtime.GOOS, Home: home, Getenv: func(string) string { return "" }}
	for _, a := range All(env) {
		if a.ID == id {
			return a, home
		}
	}
	t.Fatal("no such assistant")
	return Assistant{}, ""
}

// setup places content at the assistant's config path (nil = no file).
func setup(t *testing.T, id string, content []byte, mode os.FileMode) Assistant {
	t.Helper()
	a, _ := assistantAt(t, id)
	if content != nil {
		if err := os.MkdirAll(filepath.Dir(a.ConfigPath), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(a.ConfigPath, content, mode); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(a.ConfigPath, mode); err != nil {
			t.Fatal(err)
		}
		a, _ = refresh(a)
	}
	return a
}

func refresh(a Assistant) (Assistant, error) {
	if _, err := os.Stat(filepath.Dir(a.ConfigPath)); err == nil {
		a.Installed = true
	}
	return a, nil
}

func read(t *testing.T, p string) []byte {
	t.Helper()
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func errKey(err error) string {
	var e *Error
	if errors.As(err, &e) {
		return e.Key
	}
	return ""
}

func dirNames(t *testing.T, dir string) []string {
	t.Helper()
	es, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, e := range es {
		out = append(out, e.Name())
	}
	return out
}

func notRoot(t *testing.T) {
	t.Helper()
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("permission tests need a non-root Unix user")
	}
}

// ---- JSON golden files ----

var jsonCases = []string{"two_space", "tabs_nonewline", "crlf_bom", "compact", "compact_nomcp", "empty_obj", "empty_obj_nl"}

func TestJSON_golden_adds_and_creates(t *testing.T) {
	for _, c := range append(jsonCases, "ours_old", "foreign") {
		for _, id := range []string{ClaudeCode, Antigravity} {
			want, err := os.ReadFile(filepath.Join("testdata", "json", c+"."+id+".out"))
			if err != nil {
				continue // no golden for this combination
			}
			t.Run(c+"/"+id, func(t *testing.T) {
				a := setup(t, id, golden(t, "json/"+c+".in"), 0o600)
				res, err := wr(a, testEntry, c == "foreign" || c == "ours_old", testNow)
				if err != nil {
					t.Fatal(err)
				}
				if got := read(t, a.ConfigPath); !bytes.Equal(got, want) {
					t.Errorf("output differs\n got: %q\nwant: %q", got, want)
				}
				if res.BackupPath == "" {
					t.Error("no backup path")
				}
			})
		}
	}
}

func TestJSON_creates_new_file(t *testing.T) {
	for _, id := range []string{ClaudeCode, Antigravity} {
		t.Run(id, func(t *testing.T) {
			a, _ := assistantAt(t, id)
			a.Installed = true // pretend the program is on PATH
			res, err := wr(a, testEntry, false, testNow)
			if err != nil {
				t.Fatal(err)
			}
			if !res.Created || res.BackupPath != "" {
				t.Errorf("result %+v", res)
			}
			want := `{
  "mcpServers": {
    "homeassistant": {
      "type": "http",
      "url": "http://ha.local:8123/api/mcp",
      "headers": {
        "Authorization": "Bearer abc"
      }
    }
  }
}
`
			if id == Antigravity {
				want = strings.Replace(want, `"type": "http",`, "", 1)
				want = strings.Replace(want, `"url"`, `"serverUrl"`, 1)
				want = strings.Replace(want, "\n      \n", "\n", 1)
			}
			if got := string(read(t, a.ConfigPath)); got != want {
				t.Errorf("got:\n%s\nwant:\n%s", got, want)
			}
			if runtime.GOOS != "windows" {
				fi, _ := os.Stat(a.ConfigPath)
				if fi.Mode().Perm() != 0o600 {
					t.Errorf("mode %v", fi.Mode().Perm())
				}
			}
		})
	}
}

func TestJSON_not_installed_missing_dir_refused(t *testing.T) {
	a, home := assistantAt(t, Antigravity)
	a.Installed = false
	_, err := wr(a, testEntry, false, testNow)
	if errKey(err) != KeyNotInstalled {
		t.Fatalf("err %v", err)
	}
	if _, err := os.Stat(filepath.Join(home, ".gemini")); err == nil {
		t.Error("directory was created")
	}
}

func TestJSON_creates_missing_dir_when_installed(t *testing.T) {
	a, _ := assistantAt(t, Antigravity)
	a.Installed = true
	if _, err := wr(a, testEntry, false, testNow); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(a.ConfigPath); err != nil {
		t.Fatal(err)
	}
}

func TestJSON_write_then_remove_restores_original_bytes(t *testing.T) {
	inputs := map[string][]byte{}
	for _, c := range jsonCases {
		inputs[c] = golden(t, "json/"+c+".in")
	}
	inputs["four_space"] = []byte("{\n    \"b\": 1,\n    \"a\": {\n        \"k\": [1,\n            2]\n    }\n}\n")
	inputs["mcp_other_only"] = []byte("{\n\t\"mcpServers\": {\n\t\t\"a\": {}\n\t},\n\t\"z\": 1\n}")
	inputs["mcp_first_key"] = []byte("{\"mcpServers\":{\"a\":1},\"z\":2}\n")
	inputs["spaced_colons"] = []byte("{ \"a\" : 1 ,\n  \"b\" : 2 }\n")
	inputs["crlf_no_final"] = []byte("{\r\n  \"a\": 1\r\n}")
	inputs["bom_compact"] = append([]byte{0xEF, 0xBB, 0xBF}, []byte(`{"a":"é\u00e9\"}"}`)...)
	inputs["unicode_keys"] = []byte("{\n  \"ö\": \"</script> & <\",\n  \"n\": 1.5e3\n}\n")
	for name, in := range inputs {
		for _, id := range []string{ClaudeCode, Antigravity} {
			t.Run(name+"/"+id, func(t *testing.T) {
				a := setup(t, id, in, 0o640)
				if _, err := wr(a, testEntry, false, testNow); err != nil {
					t.Fatal(err)
				}
				if st, err := inspectState(a); err != nil || st != "present" {
					t.Fatalf("inspect %q %v", st, err)
				}
				changed, err := rm(a)
				if err != nil || !changed {
					t.Fatalf("remove %v %v", changed, err)
				}
				if got := read(t, a.ConfigPath); !bytes.Equal(got, in) {
					t.Errorf("not restored\n got: %q\nwant: %q", got, in)
				}
			})
		}
	}
}

func TestJSON_remove_leaves_rest_byte_identical(t *testing.T) {
	in := []byte("{\n  \"theme\": \"dark\",\n  \"mcpServers\": {\n    \"a\": {\"command\": \"x\"},\n    \"homeassistant\": {\n      \"type\": \"http\",\n      \"url\": \"http://h/api/mcp\"\n    },\n    \"b\": {}\n  },\n  \"zz\": [1,2]\n}\n")
	want := []byte("{\n  \"theme\": \"dark\",\n  \"mcpServers\": {\n    \"a\": {\"command\": \"x\"},\n    \"b\": {}\n  },\n  \"zz\": [1,2]\n}\n")
	a := setup(t, ClaudeCode, in, 0o600)
	changed, err := rm(a)
	if err != nil || !changed {
		t.Fatal(changed, err)
	}
	if got := read(t, a.ConfigPath); !bytes.Equal(got, want) {
		t.Errorf("got %q", got)
	}
	// first-member removal
	in2 := []byte("{\n  \"mcpServers\": {\n    \"homeassistant\": {\"url\": \"http://h/api/mcp\"},\n    \"b\": 1\n  }\n}\n")
	want2 := []byte("{\n  \"mcpServers\": {\n    \"b\": 1\n  }\n}\n")
	a = setup(t, ClaudeCode, in2, 0o600)
	if _, err := rm(a); err != nil {
		t.Fatal(err)
	}
	if got := read(t, a.ConfigPath); !bytes.Equal(got, want2) {
		t.Errorf("got %q", got)
	}
}

func TestJSON_remove_takes_any_entry_named_homeassistant_and_ignores_absent(t *testing.T) {
	// ownership is the caller's journal now: Remove removes whatever sits at mcpServers.homeassistant
	in := golden(t, "json/foreign.in")
	a := setup(t, ClaudeCode, in, 0o600)
	changed, err := rmd(a, false)
	if err != nil || !changed {
		t.Fatal(changed, err)
	}
	if got := string(read(t, a.ConfigPath)); got != "{\n  \"mcpServers\": {\n  }\n}\n" {
		t.Errorf("got %q", got)
	}
	// absent entry: (false, nil), nothing touched, no extra files
	in = []byte("{\"mcpServers\":{\"x\":1}}")
	a = setup(t, ClaudeCode, in, 0o600)
	if changed, err := rm(a); err != nil || changed {
		t.Fatal(changed, err)
	}
	if !bytes.Equal(read(t, a.ConfigPath), in) || len(dirNames(t, filepath.Dir(a.ConfigPath))) != 1 {
		t.Error("changed")
	}
	b, _ := assistantAt(t, ClaudeCode)
	if changed, err := rm(b); err != nil || changed {
		t.Fatal(changed, err)
	}
}

func TestJSON_refuses_foreign_entry(t *testing.T) {
	in := golden(t, "json/foreign.in")
	a := setup(t, ClaudeCode, in, 0o600)
	if st, _ := inspectState(a); st != "present" {
		t.Errorf("state %q", st)
	}
	_, err := wr(a, testEntry, false, testNow)
	if errKey(err) != KeyForeignEntry {
		t.Fatalf("err %v", err)
	}
	if !bytes.Equal(read(t, a.ConfigPath), in) || len(dirNames(t, filepath.Dir(a.ConfigPath))) != 1 {
		t.Error("a refusal changed the directory")
	}
}

func TestJSON_replaces_foreign_when_told(t *testing.T) {
	in := golden(t, "json/foreign.in")
	a := setup(t, ClaudeCode, in, 0o600)
	res, err := wr(a, testEntry, true, testNow)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(read(t, res.BackupPath), in) {
		t.Error("backup differs from original")
	}
	if st, _ := inspectState(a); st != "present" {
		t.Errorf("state %q", st)
	}
}

func TestJSON_refuses_invalid(t *testing.T) {
	bad := map[string]string{
		"garbage":      "not json",
		"array":        "[1,2]",
		"string":       `"x"`,
		"comment":      "{ // hi\n}",
		"trailing":     `{"a":1,}`,
		"two_values":   `{} {}`,
		"mcp_array":    `{"mcpServers":[]}`,
		"dup_mcp":      `{"mcpServers":{},"mcpServers":{}}`,
		"dup_ha":       `{"mcpServers":{"homeassistant":{},"homeassistant":{}}}`,
		"unterminated": `{"a":`,
	}
	for name, content := range bad {
		t.Run(name, func(t *testing.T) {
			a := setup(t, ClaudeCode, []byte(content), 0o600)
			if _, err := inspectState(a); errKey(err) != KeyInvalidJSON {
				t.Errorf("inspect err %v", err)
			}
			_, err := wr(a, testEntry, true, testNow)
			if errKey(err) != KeyInvalidJSON {
				t.Errorf("write err %v", err)
			}
			if _, err := rm(a); errKey(err) != KeyInvalidJSON {
				t.Errorf("remove err %v", err)
			}
			if string(read(t, a.ConfigPath)) != content || len(dirNames(t, filepath.Dir(a.ConfigPath))) != 1 {
				t.Error("refusal changed the directory")
			}
		})
	}
}

func TestJSON_blank_file_written_as_empty_object(t *testing.T) {
	for _, content := range []string{"", "  \n\t\n"} {
		a := setup(t, ClaudeCode, []byte(content), 0o600)
		if st, err := inspectState(a); err != nil || st != "absent" {
			t.Fatalf("inspect %q %v", st, err)
		}
		res, err := wr(a, testEntry, false, testNow)
		if err != nil {
			t.Fatal(err)
		}
		if string(read(t, res.BackupPath)) != content {
			t.Error("backup differs")
		}
		if st, _ := inspectState(a); st != "present" {
			t.Errorf("state %q", st)
		}
	}
}

func TestJSON_special_characters_are_encoded(t *testing.T) {
	a := setup(t, ClaudeCode, []byte("{}"), 0o600)
	e := Entry{URL: "http://h/api/mcp?a=\"b\"&c=<d>\\", Token: "t\"o\\k\nen"}
	if _, err := wr(a, e, false, testNow); err != nil {
		t.Fatal(err)
	}
	got := string(read(t, a.ConfigPath))
	want := `{"mcpServers":{"homeassistant":{"type":"http","url":"http://h/api/mcp?a=\"b\"&c=<d>\\","headers":{"Authorization":"Bearer t\"o\\k\nen"}}}}`
	if got != want {
		t.Errorf("got %s", got)
	}
}

func TestJSON_inspect_info(t *testing.T) {
	cases := map[string]EntryInfo{
		`{}`:                {},
		`{"mcpServers":{}}`: {},
		`{"mcpServers":{"x":{"url":"http://h/api/mcp"}}}`:                                {},
		`{"projects":{"p":{"mcpServers":{"homeassistant":{"url":"http://n/api/mcp"}}}}}`: {},
		`{"mcpServers":{"homeassistant":{"url":"http://h:8123/api/mcp"}}}`:               {true, "http://h:8123/api/mcp", ""},
		`{"mcpServers":{"homeassistant":{"serverUrl":"http://h:8123/api/mcp"}}}`:         {true, "http://h:8123/api/mcp", ""},
		`{"mcpServers":{"homeassistant":{"url":"http://h/other"}}}`:                      {true, "http://h/other", ""},
		`{"mcpServers":{"homeassistant":{"command":"npx"}}}`:                             {true, "", ""},
		`{"mcpServers":{"homeassistant":"x"}}`:                                           {true, "", ""},
	}
	for in, want := range cases {
		a := setup(t, ClaudeCode, []byte(in), 0o600)
		if got, err := Inspect(a); err != nil || got != want {
			t.Errorf("%s: got %+v %v want %+v", in, got, err, want)
		}
	}
	a, _ := assistantAt(t, ClaudeCode)
	if got, err := Inspect(a); err != nil || got.Present {
		t.Errorf("missing file: %+v %v", got, err)
	}
}

func TestIdempotent_second_write_changes_nothing(t *testing.T) {
	a := setup(t, ClaudeCode, golden(t, "json/two_space.in"), 0o600)
	if _, err := wr(a, testEntry, false, testNow); err != nil {
		t.Fatal(err)
	}
	first := read(t, a.ConfigPath)
	res, err := wr(a, testEntry, true, testNow.Add(time.Hour))
	if err != nil || res.BackupPath != "" {
		t.Fatalf("%+v %v", res, err)
	}
	if !bytes.Equal(first, read(t, a.ConfigPath)) {
		t.Error("changed")
	}
}

// ---- TOML ----

func TestTOML_golden(t *testing.T) {
	for _, c := range []string{"comments", "crlf", "nofinal", "ours_old", "foreign_replaced"} {
		t.Run(c, func(t *testing.T) {
			a := setup(t, Codex, golden(t, "toml/"+c+".in"), 0o600)
			_, err := wr(a, testEntry, c == "foreign_replaced" || c == "ours_old", testNow)
			if err != nil {
				t.Fatal(err)
			}
			if got, want := read(t, a.ConfigPath), golden(t, "toml/"+c+".out"); !bytes.Equal(got, want) {
				t.Errorf("differs\n got: %q\nwant: %q", got, want)
			}
		})
	}
}

func TestTOML_creates_new_file(t *testing.T) {
	a, _ := assistantAt(t, Codex)
	a.Installed = true
	res, err := wr(a, testEntry, false, testNow)
	if err != nil || !res.Created {
		t.Fatal(res, err)
	}
	want := BeginMarker + "\n[mcp_servers.homeassistant]\nurl = \"http://ha.local:8123/api/mcp\"\nhttp_headers = { Authorization = \"Bearer abc\" }\n" + EndMarker + "\n"
	if got := string(read(t, a.ConfigPath)); got != want {
		t.Errorf("got %q", got)
	}
}

func TestTOML_preserves_comments_and_order_on_remove(t *testing.T) {
	in := golden(t, "toml/comments.in")
	a := setup(t, Codex, in, 0o600)
	if _, err := wr(a, testEntry, false, testNow); err != nil {
		t.Fatal(err)
	}
	if _, err := rm(a); err != nil {
		t.Fatal(err)
	}
	if got := read(t, a.ConfigPath); !bytes.Equal(got, in) {
		t.Errorf("got %q", got)
	}
}

func TestTOML_write_then_remove_restores_original_bytes(t *testing.T) {
	inputs := map[string]string{
		"empty":          "",
		"lf":             "a = 1\n",
		"no_final":       "a = 1",
		"crlf":           "a = 1\r\n[t]\r\nb = 2\r\n",
		"crlf_no_final":  "a = 1\r\nb = 2",
		"blank_end":      "a = 1\n\n\n",
		"ws_last":        "a = 1\n  ",
		"bom":            "\xEF\xBB\xBFa = 1\n",
		"commented_ha":   "# [mcp_servers.homeassistant]\n# url = \"x\"\n",
		"other_server":   "[mcp_servers.other]\nurl = \"http://x\"\n",
		"homeassistant2": "[mcp_servers.homeassistant2]\nurl = \"http://x\"\n",
	}
	for name, in := range inputs {
		t.Run(name, func(t *testing.T) {
			var a Assistant
			if in == "" {
				a = setup(t, Codex, []byte{}, 0o600)
			} else {
				a = setup(t, Codex, []byte(in), 0o600)
			}
			if _, err := wr(a, testEntry, false, testNow); err != nil {
				t.Fatal(err)
			}
			if st, err := inspectState(a); err != nil || st != "present" {
				t.Fatalf("inspect %q %v", st, err)
			}
			// a second write must not duplicate the block
			if _, err := wr(a, Entry{URL: "http://new/api/mcp", Token: "t2"}, true, testNow.Add(time.Second)); err != nil {
				t.Fatal(err)
			}
			if n := strings.Count(string(read(t, a.ConfigPath)), BeginMarker); n != 1 {
				t.Fatalf("%d blocks", n)
			}
			if changed, err := rm(a); err != nil || !changed {
				t.Fatal(changed, err)
			}
			if got := read(t, a.ConfigPath); string(got) != in {
				t.Errorf("not restored\n got: %q\nwant: %q", got, in)
			}
		})
	}
}

func TestTOML_foreign(t *testing.T) {
	forms := map[string]string{
		"table":         "[mcp_servers.homeassistant]\ncommand = \"npx\"\n",
		"quoted":        "[mcp_servers.\"homeassistant\"]\ncommand = \"npx\"\n",
		"spaced":        "  [ mcp_servers . homeassistant ]  # mine\ncommand = \"npx\"\n",
		"literal":       "[mcp_servers.'homeassistant']\ncommand = \"npx\"\n",
		"escaped":       "[mcp_servers.\"home\\u0061ssistant\"]\ncommand = \"npx\"\n",
		"subtable":      "[mcp_servers.homeassistant.env]\nK = \"v\"\n",
		"in_mcp_table":  "[mcp_servers]\nhomeassistant = { url = \"http://x\" }\n",
		"in_mcp_dotted": "[mcp_servers]\nhomeassistant.url = \"http://x\"\n",
		"after_array":   "[mcp_servers]\nx = [\n  [\"y\"]\n]\nhomeassistant = { url = \"z\" }\n",
	}
	for name, in := range forms {
		t.Run(name, func(t *testing.T) {
			a := setup(t, Codex, []byte(in), 0o600)
			if st, err := inspectState(a); err != nil || st != "present" {
				t.Fatalf("inspect %q %v", st, err)
			}
			_, err := wr(a, testEntry, false, testNow)
			if errKey(err) != KeyForeignEntry {
				t.Fatalf("err %v", err)
			}
			if string(read(t, a.ConfigPath)) != in || len(dirNames(t, filepath.Dir(a.ConfigPath))) != 1 {
				t.Error("refusal changed the directory")
			}
			if changed, err := rm(a); err != nil || changed {
				t.Errorf("remove %v %v", changed, err)
			}
		})
	}
	// entries we cannot edit are refused even when told to replace
	for _, name := range []string{"in_mcp_table", "in_mcp_dotted", "after_array"} {
		a := setup(t, Codex, []byte(forms[name]), 0o600)
		if _, err := wr(a, testEntry, true, testNow); errKey(err) != KeyUnsupportedShape {
			t.Errorf("%s: err %v", name, err)
		}
	}
	// the foreign table is replaced in place when told to
	for _, name := range []string{"table", "quoted", "spaced", "literal", "escaped", "subtable"} {
		a := setup(t, Codex, []byte(forms[name]), 0o600)
		if _, err := wr(a, testEntry, true, testNow); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestTOML_replaces_foreign_when_told_makes_copy(t *testing.T) {
	in := golden(t, "toml/foreign_replaced.in")
	a := setup(t, Codex, in, 0o600)
	res, err := wr(a, testEntry, true, testNow)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(read(t, res.BackupPath), in) {
		t.Error("backup differs")
	}
}

func TestTOML_unexpected_markers(t *testing.T) {
	good := BeginMarker + "\n[mcp_servers.homeassistant]\n" + EndMarker + "\n"
	bad := map[string]string{
		"only_begin": BeginMarker + "\n[x]\n",
		"only_end":   "[x]\n" + EndMarker + "\n",
		"two_blocks": good + good,
		"reversed":   EndMarker + "\n" + BeginMarker + "\n",
		"two_begins": BeginMarker + "\n" + good,
	}
	for name, in := range bad {
		t.Run(name, func(t *testing.T) {
			a := setup(t, Codex, []byte(in), 0o600)
			if _, err := wr(a, testEntry, true, testNow); errKey(err) != KeyUnexpectedMarkers {
				t.Errorf("write err %v", err)
			}
			if _, err := inspectState(a); errKey(err) != KeyUnexpectedMarkers {
				t.Errorf("inspect err %v", err)
			}
			if _, err := rm(a); errKey(err) != KeyUnexpectedMarkers {
				t.Errorf("remove err %v", err)
			}
			if string(read(t, a.ConfigPath)) != in || len(dirNames(t, filepath.Dir(a.ConfigPath))) != 1 {
				t.Error("refusal changed the directory")
			}
		})
	}
}

func TestTOML_escaping(t *testing.T) {
	a := setup(t, Codex, []byte("a = 1\n"), 0o600)
	e := Entry{URL: "http://h/api/mcp?x=\"y\"\\z", Token: "q\"\\\n\tr\x01\x7f"}
	if _, err := wr(a, e, false, testNow); err != nil {
		t.Fatal(err)
	}
	got := string(read(t, a.ConfigPath))
	for _, want := range []string{
		`url = "http://h/api/mcp?x=\"y\"\\z"`,
		`http_headers = { Authorization = "Bearer q\"\\\n\tr\u0001\u007F" }`,
	} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %s in\n%s", want, got)
		}
	}
	// exactly four lines of block between the markers: nothing broke out
	if n := strings.Count(got, "\n"); n != 1+1+5 {
		t.Errorf("unexpected line count %d", n)
	}
}

// ---- common behaviour ----

func TestBackup_copy_made_with_name_and_mode(t *testing.T) {
	for _, id := range []string{ClaudeCode, Codex} {
		t.Run(id, func(t *testing.T) {
			in := []byte("{}")
			if id == Codex {
				in = []byte("a = 1\n")
			}
			a := setup(t, id, in, 0o640)
			res, err := wr(a, testEntry, false, testNow)
			if err != nil {
				t.Fatal(err)
			}
			wantName := filepath.Base(a.ConfigPath) + ".plainhome-ai-connector-20261121-231507.bak"
			if filepath.Base(res.BackupPath) != wantName || filepath.Dir(res.BackupPath) != filepath.Dir(a.ConfigPath) {
				t.Errorf("backup %s", res.BackupPath)
			}
			if !bytes.Equal(read(t, res.BackupPath), in) {
				t.Error("backup content differs")
			}
			// second copy in the same second gets a suffix (Remove's own copy took -2)
			if _, err := rm(a); err != nil {
				t.Fatal(err)
			}
			res2, err := wr(a, testEntry, false, testNow)
			if err != nil {
				t.Fatal(err)
			}
			if filepath.Base(res2.BackupPath) != strings.TrimSuffix(wantName, ".bak")+"-3.bak" {
				t.Errorf("second backup %s", res2.BackupPath)
			}
			if runtime.GOOS != "windows" {
				for _, p := range []string{res.BackupPath, a.ConfigPath} {
					fi, _ := os.Stat(p)
					if fi.Mode().Perm() != 0o640 {
						t.Errorf("%s mode %v", p, fi.Mode().Perm())
					}
				}
			}
			// no temp files left over
			for _, n := range dirNames(t, filepath.Dir(a.ConfigPath)) {
				if strings.HasSuffix(n, ".tmp") {
					t.Errorf("leftover %s", n)
				}
			}
		})
	}
}

func TestFile_mode_kept(t *testing.T) {
	notRoot(t)
	for _, mode := range []os.FileMode{0o600, 0o644, 0o660} {
		a := setup(t, ClaudeCode, []byte("{}"), mode)
		if _, err := wr(a, testEntry, false, testNow); err != nil {
			t.Fatal(err)
		}
		fi, _ := os.Stat(a.ConfigPath)
		if fi.Mode().Perm() != mode {
			t.Errorf("want %v got %v", mode, fi.Mode().Perm())
		}
	}
}

func TestRefuses_symlink(t *testing.T) {
	notRoot(t)
	for _, id := range []string{ClaudeCode, Codex} {
		a, _ := assistantAt(t, id)
		a.Installed = true
		dir := filepath.Dir(a.ConfigPath)
		os.MkdirAll(dir, 0o755)
		target := filepath.Join(t.TempDir(), "real")
		os.WriteFile(target, []byte("{}"), 0o600)
		if err := os.Symlink(target, a.ConfigPath); err != nil {
			t.Skip(err)
		}
		before := dirNames(t, dir)
		if _, err := wr(a, testEntry, true, testNow); errKey(err) != KeyIsSymlink {
			t.Errorf("write err %v", err)
		}
		if _, err := inspectState(a); errKey(err) != KeyIsSymlink {
			t.Errorf("inspect err %v", err)
		}
		if _, err := rm(a); errKey(err) != KeyIsSymlink {
			t.Errorf("remove err %v", err)
		}
		if fi, _ := os.Lstat(a.ConfigPath); fi.Mode()&os.ModeSymlink == 0 {
			t.Error("symlink was replaced")
		}
		if string(read(t, target)) != "{}" || strings.Join(dirNames(t, dir), ",") != strings.Join(before, ",") {
			t.Error("something changed")
		}
	}
}

func TestRefuses_read_only_file_and_dir_leaving_no_new_files(t *testing.T) {
	notRoot(t)
	a := setup(t, ClaudeCode, []byte("{}"), 0o444)
	dir := filepath.Dir(a.ConfigPath)
	before := dirNames(t, dir)
	if _, err := wr(a, testEntry, false, testNow); errKey(err) != KeyNotWritable {
		t.Fatalf("read-only file: err %v", err)
	}
	if got := dirNames(t, dir); strings.Join(got, ",") != strings.Join(before, ",") {
		t.Errorf("files changed: %v", got)
	}
	if string(read(t, a.ConfigPath)) != "{}" {
		t.Error("content changed")
	}

	b := setup(t, Codex, []byte("a = 1\n"), 0o600)
	d := filepath.Dir(b.ConfigPath)
	before = dirNames(t, d)
	if err := os.Chmod(d, 0o555); err != nil {
		t.Fatal(err)
	}
	defer os.Chmod(d, 0o755)
	if _, err := wr(b, testEntry, false, testNow); errKey(err) != KeyNotWritable {
		t.Fatalf("read-only dir: err %v", err)
	}
	if got := dirNames(t, d); strings.Join(got, ",") != strings.Join(before, ",") {
		t.Errorf("files changed: %v", got)
	}
}

func TestError_has_no_token_or_url(t *testing.T) {
	secret := Entry{URL: "http://SECRETHOST/api/mcp", Token: "SECRETTOKEN"}
	cases := []struct {
		id      string
		content string
		replace bool
	}{
		{ClaudeCode, "not json", false},
		{ClaudeCode, `{"mcpServers":{"homeassistant":{"command":"x"}}}`, false},
		{Codex, "[mcp_servers.homeassistant]\n", false},
		{Codex, BeginMarker + "\n", false},
	}
	for _, c := range cases {
		a := setup(t, c.id, []byte(c.content), 0o600)
		_, err := wr(a, secret, c.replace, testNow)
		if err == nil {
			t.Fatalf("%s: no error", c.id)
		}
		var e *Error
		if !errors.As(err, &e) {
			t.Fatalf("%s: untyped error %T", c.id, err)
		}
		if strings.Contains(err.Error(), "SECRET") || strings.Contains(e.Key+e.Path, "SECRET") {
			t.Errorf("secret in error: %v", err)
		}
		if err.Error() != e.Key+" "+e.Path {
			t.Errorf("unexpected format %q", err.Error())
		}
	}
}

func TestUnsupported_assistant_is_refused_everywhere(t *testing.T) {
	a := setup(t, ClaudeCode, []byte("{}"), 0o600)
	a.Supported = false
	if _, err := wr(a, testEntry, false, testNow); errKey(err) != KeyNotSupported {
		t.Errorf("write %v", err)
	}
	if _, err := rm(a); errKey(err) != KeyNotSupported {
		t.Errorf("remove %v", err)
	}
	if _, err := inspectState(a); errKey(err) != KeyNotSupported {
		t.Errorf("inspect %v", err)
	}
	if string(read(t, a.ConfigPath)) != "{}" || len(dirNames(t, filepath.Dir(a.ConfigPath))) != 1 {
		t.Error("changed")
	}
}

func TestWrite_rejects_empty_url(t *testing.T) {
	a := setup(t, ClaudeCode, []byte("{}"), 0o600)
	if _, err := wr(a, Entry{Token: "t"}, false, testNow); errKey(err) != KeyInvalidEntry {
		t.Errorf("err %v", err)
	}
}

// ---- detection and paths ----

func TestPaths_per_os(t *testing.T) {
	type tc struct {
		goos string
		home string
		env  map[string]string
		want map[string]string
	}
	cases := []tc{
		{"windows", `C:\Users\anna`, map[string]string{"USERPROFILE": `C:\Users\anna`, "APPDATA": `C:\Users\anna\AppData\Roaming`, "LOCALAPPDATA": `C:\Users\anna\AppData\Local`}, map[string]string{
			ClaudeCode:  `C:\Users\anna\.claude.json`,
			Antigravity: `C:\Users\anna\.gemini\config\mcp_config.json`,
			Codex:       `C:\Users\anna\.codex\config.toml`,
		}},
		{"windows", ``, map[string]string{"USERPROFILE": `D:\u`, "CODEX_HOME": `D:\codex`}, map[string]string{
			ClaudeCode: `D:\u\.claude.json`,
			Codex:      `D:\codex\config.toml`,
		}},
		{"darwin", "/Users/anna", nil, map[string]string{
			ClaudeCode:  "/Users/anna/.claude.json",
			Antigravity: "/Users/anna/.gemini/config/mcp_config.json",
			Codex:       "/Users/anna/.codex/config.toml",
		}},
		{"linux", "/home/anna", map[string]string{"CODEX_HOME": "/opt/codex"}, map[string]string{
			ClaudeCode:  "/home/anna/.claude.json",
			Antigravity: "/home/anna/.gemini/config/mcp_config.json",
			Codex:       "/opt/codex/config.toml",
		}},
	}
	for _, c := range cases {
		env := Env{GOOS: c.goos, Home: c.home, Getenv: func(k string) string { return c.env[k] }, LookPath: func(string) (string, error) { return "", errors.New("no") }}
		got := map[string]Assistant{}
		for _, a := range All(env) {
			got[a.ID] = a
		}
		if len(got) != 3 {
			t.Fatalf("%d assistants", len(got))
		}
		for id, want := range c.want {
			if got[id].ConfigPath != want {
				t.Errorf("%s %s: got %q want %q", c.goos, id, got[id].ConfigPath, want)
			}
		}
		for id, a := range got {
			if !a.Supported {
				t.Errorf("%s supported %v", id, a.Supported)
			}
		}
	}
}

func TestDetect_installed(t *testing.T) {
	home := t.TempDir()
	noPath := func(string) (string, error) { return "", errors.New("no") }
	env := Env{GOOS: runtime.GOOS, Home: home, Getenv: func(string) string { return "" }, LookPath: noPath}
	installed := func(env Env) map[string]bool {
		m := map[string]bool{}
		for _, a := range All(env) {
			m[a.ID] = a.Installed
		}
		return m
	}
	for id, v := range installed(env) {
		if v {
			t.Errorf("%s installed on an empty home", id)
		}
	}
	// by directory / file
	os.MkdirAll(filepath.Join(home, ".codex"), 0o755)
	os.WriteFile(filepath.Join(home, ".claude.json"), []byte("{}"), 0o600)
	got := installed(env)
	if !got[Codex] || !got[ClaudeCode] || got[Antigravity] {
		t.Errorf("by path: %v", got)
	}
	// by command on PATH
	env.LookPath = func(c string) (string, error) {
		if c == "agy" {
			return "/usr/bin/agy", nil
		}
		return "", errors.New("no")
	}
	if !installed(env)[Antigravity] {
		t.Error("agy on PATH not detected")
	}
}

// ---- how an assistant is found: app, command-line tool, settings ----

func fakeGlob(existing ...string) func(string) ([]string, error) {
	return func(pattern string) ([]string, error) {
		var out []string
		for _, e := range existing {
			if ok, _ := path.Match(strings.ReplaceAll(pattern, `\`, "/"), strings.ReplaceAll(e, `\`, "/")); ok {
				out = append(out, e)
			}
		}
		return out, nil
	}
}

func foundMap(env Env) map[string]string {
	m := map[string]string{}
	for _, a := range All(env) {
		if a.Installed != (a.Found != "") {
			panic("Installed and Found disagree for " + a.ID)
		}
		m[a.ID] = a.Found
	}
	return m
}

var noCmd = func(string) (string, error) { return "", errors.New("no") }

func TestFound_windows_apps(t *testing.T) {
	const local = `C:\Users\anna\AppData\Local`
	getenv := func(k string) string {
		return map[string]string{"USERPROFILE": `C:\Users\anna`, "LOCALAPPDATA": local, "ProgramFiles": `C:\Program Files`}[k]
	}
	base := Env{GOOS: "windows", Home: `C:\Users\anna`, Getenv: getenv, LookPath: noCmd}
	cases := []struct {
		name     string
		existing []string
		want     map[string]string
	}{
		{"nothing", nil, map[string]string{ClaudeCode: "", Codex: "", Antigravity: ""}},
		{"claude app", []string{local + `\AnthropicClaude\app-6.28899.6\claude.exe`}, map[string]string{ClaudeCode: FoundApp}},
		{"claude store package", []string{local + `\Packages\Claude_pzs8sxrjxfjjc`}, map[string]string{ClaudeCode: FoundApp}},
		{"another publisher's claude package", []string{local + `\Packages\Claude_other`}, map[string]string{ClaudeCode: ""}},
		{"claude folder without the program", []string{local + `\AnthropicClaude`}, map[string]string{ClaudeCode: ""}},
		{"codex store data folder", []string{local + `\Packages\OpenAI.Codex_2p2nqsd0c76g0`}, map[string]string{Codex: FoundApp}},
		{"codex store package folder", []string{`C:\Program Files\WindowsApps\OpenAI.Codex_26.1117.4957.0_x64__2p2nqsd0c76g0`}, map[string]string{Codex: FoundApp}},
		{"another publisher's package is not codex", []string{`C:\Program Files\WindowsApps\OpenAI.Codex_26.1_x64__other`}, map[string]string{Codex: ""}},
		{"antigravity app", []string{local + `\Programs\antigravity`}, map[string]string{Antigravity: FoundApp}},
	}
	for _, c := range cases {
		env := base
		env.Glob = fakeGlob(c.existing...)
		got := foundMap(env)
		for id, want := range c.want {
			if got[id] != want {
				t.Errorf("%s: %s found %q, want %q", c.name, id, got[id], want)
			}
		}
	}
}

func TestFound_mac_bundles(t *testing.T) {
	env := Env{GOOS: "darwin", Home: "/Users/anna", Getenv: func(string) string { return "" }, LookPath: noCmd}
	cases := []struct {
		existing string
		id       string
	}{
		{"/Applications/Claude.app", ClaudeCode},
		{"/Users/anna/Applications/Claude.app", ClaudeCode},
		{"/Applications/ChatGPT.app", Codex},
		{"/Applications/Codex.app", Codex},
		{"/Applications/Antigravity.app", Antigravity},
	}
	for _, c := range cases {
		env.Glob = fakeGlob(c.existing)
		got := foundMap(env)
		if got[c.id] != FoundApp {
			t.Errorf("%s: %s found %q", c.existing, c.id, got[c.id])
		}
		for id, f := range got {
			if id != c.id && f != "" {
				t.Errorf("%s also found %s", c.existing, id)
			}
		}
	}
	env.Glob = fakeGlob("/Applications/Safari.app")
	for id, f := range foundMap(env) {
		if f != "" {
			t.Errorf("%s found on a Mac with no assistant", id)
		}
	}
}

func TestFound_order_app_then_cli_then_settings(t *testing.T) {
	home := t.TempDir()
	os.MkdirAll(filepath.Join(home, ".codex"), 0o755)
	env := Env{GOOS: runtime.GOOS, Home: home, Getenv: func(string) string { return "" }, LookPath: noCmd}
	if runtime.GOOS == "linux" {
		env.Glob = fakeGlob()
	}
	if got := foundMap(env)[Codex]; got != FoundSettings {
		t.Errorf("settings folder only: %q", got)
	}
	env.LookPath = func(c string) (string, error) {
		if c == "codex" {
			return "/usr/bin/codex", nil
		}
		return "", errors.New("no")
	}
	if got := foundMap(env)[Codex]; got != FoundCLI {
		t.Errorf("tool on PATH and settings: %q", got)
	}
	if runtime.GOOS == "darwin" {
		env.Glob = fakeGlob("/Applications/ChatGPT.app")
		if got := foundMap(env)[Codex]; got != FoundApp {
			t.Errorf("app wins: %q", got)
		}
	}
	// the Claude desktop settings folder alone no longer means anything
	os.MkdirAll(filepath.Join(home, ".config", "Claude"), 0o755)
	os.MkdirAll(filepath.Join(home, "AppData", "Roaming", "Claude"), 0o755)
	env.LookPath = noCmd
	if got := foundMap(env)[ClaudeCode]; got != "" {
		t.Errorf("the old Claude desktop folder made Claude count as found: %q", got)
	}
}

func TestNoClaudeDesktopAssistant(t *testing.T) {
	env := Env{GOOS: runtime.GOOS, Home: t.TempDir(), Getenv: func(string) string { return "" }, LookPath: noCmd}
	for _, a := range All(env) {
		if a.ID == "claude_desktop" || strings.Contains(a.ConfigPath, "claude_desktop_config") {
			t.Errorf("claude desktop is back: %+v", a)
		}
	}
}

func TestAppLaunch_fixed_targets(t *testing.T) {
	const local = `C:\Users\anna\AppData\Local`
	win := Env{GOOS: "windows", Home: `C:\Users\anna`, LookPath: noCmd, Getenv: func(k string) string {
		return map[string]string{"USERPROFILE": `C:\Users\anna`, "LOCALAPPDATA": local, "ProgramFiles": `C:\Program Files`}[k]
	}}
	cases := []struct {
		id       string
		existing []string
		want     string // the application id of a Store app
		wantExe  string // the executable of any other app
	}{
		{ClaudeCode, []string{local + `\AnthropicClaude\app-6.1\claude.exe`}, "", local + `\AnthropicClaude\app-6.1\claude.exe`},
		{ClaudeCode, []string{local + `\Packages\Claude_pzs8sxrjxfjjc`}, "Claude_pzs8sxrjxfjjc!Claude", ""},
		{ClaudeCode, []string{local + `\AnthropicClaude\app-6.1\claude.exe`, local + `\AnthropicClaude\app-6.2\claude.exe`, local + `\Packages\Claude_pzs8sxrjxfjjc`}, "", local + `\AnthropicClaude\app-6.2\claude.exe`},
		// the highest VERSION wins, not the last in text order: 6.28899 is newer than 6.9999 and 6.10 than 6.9
		{ClaudeCode, []string{local + `\AnthropicClaude\app-6.9999\claude.exe`, local + `\AnthropicClaude\app-6.28899\claude.exe`}, "", local + `\AnthropicClaude\app-6.28899\claude.exe`},
		{ClaudeCode, []string{local + `\AnthropicClaude\app-6.9\claude.exe`, local + `\AnthropicClaude\app-6.10\claude.exe`, local + `\AnthropicClaude\app-6.2\claude.exe`}, "", local + `\AnthropicClaude\app-6.10\claude.exe`},
		{ClaudeCode, []string{local + `\AnthropicClaude\app-1.0.9\claude.exe`, local + `\AnthropicClaude\app-1.0.10\claude.exe`, local + `\AnthropicClaude\app-0.99.99\claude.exe`}, "", local + `\AnthropicClaude\app-1.0.10\claude.exe`},
		{Codex, []string{local + `\Packages\OpenAI.Codex_2p2nqsd0c76g0`}, "OpenAI.Codex_2p2nqsd0c76g0!App", ""},
		{Antigravity, []string{local + `\Programs\antigravity\Antigravity.exe`}, "", local + `\Programs\antigravity\Antigravity.exe`},
	}
	for _, c := range cases {
		env := win
		env.Glob = fakeGlob(c.existing...)
		l, ok := AppLaunch(env, c.id)
		if !ok || l.AUMID != c.want || l.Exe != c.wantExe || l.MacApp != "" {
			t.Errorf("%s %v: %+v %v, want %q / %q", c.id, c.existing, l, ok, c.want, c.wantExe)
		}
	}
	// Found by a folder is not enough to start: the app's folder without its
	// executable, or Codex under WindowsApps only, is not launchable.
	for _, c := range []struct {
		id       string
		existing []string
	}{
		{Antigravity, []string{local + `\Programs\antigravity`}},
		{Codex, []string{`C:\Program Files\WindowsApps\OpenAI.Codex_1_x64__2p2nqsd0c76g0`}},
	} {
		env := win
		env.Glob = fakeGlob(c.existing...)
		if l, ok := AppLaunch(env, c.id); ok {
			t.Errorf("%s: launchable without proof: %+v", c.id, l)
		}
	}
	env := win
	env.Glob = fakeGlob()
	for _, id := range []string{ClaudeCode, Codex, Antigravity, "claude_desktop", "../x"} {
		if _, ok := AppLaunch(env, id); ok {
			t.Errorf("%s launched with nothing installed", id)
		}
		if err := StartApp(env, id); !errors.Is(err, ErrAppNotFound) {
			t.Errorf("%s: %v", id, err)
		}
	}
	mac := Env{GOOS: "darwin", Home: "/Users/anna", Getenv: func(string) string { return "" }, LookPath: noCmd, Glob: fakeGlob("/Users/anna/Applications/Claude.app", "/Applications/Codex.app")}
	if l, ok := AppLaunch(mac, ClaudeCode); !ok || l.MacApp != "/Users/anna/Applications/Claude.app" || l.AUMID != "" {
		t.Errorf("mac claude: %+v", l)
	}
	if l, ok := AppLaunch(mac, Codex); !ok || l.MacApp != "/Applications/Codex.app" {
		t.Errorf("mac codex: %+v", l)
	}
	lin := Env{GOOS: "linux", Home: "/home/anna", Getenv: func(string) string { return "" }, Glob: fakeGlob("/Applications/Claude.app")}
	if _, ok := AppLaunch(lin, ClaudeCode); ok {
		t.Error("linux has no app launch")
	}
}
