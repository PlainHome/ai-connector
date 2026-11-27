package assistants

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

// ---- Critical 1: hostile TOML shapes ----

func TestTOML_hostile_shapes(t *testing.T) {
	marker := "# >>> plainhome-ai-connector (managed, remove with the wizard's undo)"
	endm := "# <<< plainhome-ai-connector"
	const (
		write   = "write"
		foreign = KeyForeignEntry
		shape   = KeyUnsupportedShape
		marks   = KeyUnexpectedMarkers
	)
	cases := []struct{ name, in, want string }{
		{"comments", "# top\nmodel = \"o3\" # trailing\n\n[mcp_servers.other]\ncommand = \"x\"\n", write},
		{"ml_string_fake_header", "x = \"\"\"\n[mcp_servers.homeassistant]\n\"\"\"\n", write},
		{"ml_string_fake_marker", "x = '''\n" + marker + "\n'''\n", write},
		{"ml_string_both_markers", "x = '''\n" + marker + "\n[mcp_servers.homeassistant]\n" + endm + "\n'''\n", write},
		{"ml_basic_both_markers_escapes", "x = \"\"\"\na \\\"\"\" b\n" + marker + "\n" + endm + "\n\"\"\"\ny = 1\n", write},
		{"aot_last", "[mcp_servers.other]\ncommand = \"x\"\n\n[[profiles]]\nname = \"a\"\n", write},
		{"inline_mcp", "mcp_servers = { other = { command = \"x\" } }\n", shape},
		{"inline_mcp_multiline", "mcp_servers = {\n  other = { command = \"x\" } }\n", shape},
		{"dotted_ha", "mcp_servers.homeassistant.url = \"http://x\"\n", shape},
		{"dotted_other", "mcp_servers.other.command = \"x\"\n", shape},
		{"quoted_root_inline", "\"mcp_servers\" = { homeassistant = { url = \"x\" } }\n", shape},
		{"quoted_root_dotted", "\"mcp_servers\".homeassistant.url = \"x\"\n", shape},
		{"literal_root_dotted", "'mcp_servers'.other = 1\n", shape},
		{"table_other_inline", "[mcp_servers]\nother = { command = \"x\" }\n", write},
		{"table_inline_ha", "[mcp_servers]\nhomeassistant = { url = \"http://x\" }\n", foreign},
		{"table_dotted_ha", "[mcp_servers]\nhomeassistant.url = \"x\"\n", foreign},
		{"quoted_header", "[mcp_servers.\"homeassistant\"]\nurl = \"x\"\n", foreign},
		{"spaced_header", "[ mcp_servers . 'homeassistant' ]\nurl = \"x\"\n", foreign},
		{"escaped_header", "[mcp_servers.\"home\\u0061ssistant\"]\nurl = \"x\"\n", foreign},
		{"escaped_mcp_header", "[\"mcp\\u005fservers\".homeassistant]\nurl = \"x\"\n", foreign},
		{"commented_header", "# [mcp_servers.homeassistant]\na = 1\n", write},
		{"marker_once", marker + "\na=1\n", marks},
		{"markers_reversed", endm + "\n" + marker + "\n", marks},
		{"markers_twice", marker + "\n" + endm + "\n" + marker + "\n" + endm + "\n", marks},
		{"marker_in_string", "a = \"" + marker + "\"\n", write},
		{"marker_indented", "  " + marker + "\n", write},
		{"crlf", "a = 1\r\n[t]\r\nb = 2\r\n", write},
		{"no_final_nl", "a = 1", write},
		{"empty", "", write},
		{"only_comments", "# a\n# b\n", write},
		{"trailing_blank", "a = 1\n\n", write},
		{"last_table_other", "[mcp_servers.other]\ncommand = \"x\"\n\n[unrelated]\nk = 1\n", write},
		{"ml_array_bracket_line", "[mcp_servers]\nx = [\n  [\"y\"]\n]\nhomeassistant = { url = \"z\" }\n", foreign},
		{"array_of_tables_mcp", "[[mcp_servers]]\nname = \"x\"\n", shape},
		{"ha_subtable_only", "[mcp_servers.homeassistant.env]\nA = \"1\"\n", foreign},
		{"bom", "\ufeffa = 1\n", write},
		{"bare_cr", "a = 1\rb = 2\r", shape},
		{"bare_cr_in_crlf_file", "a = 1\r\nb = 2\rc = 3\r\n", shape},
		{"open_string", "a = \"abc\n", shape},
		{"open_bracket", "a = [1,\n2,\n", shape},
		{"open_ml_string", "x = \"\"\"\nabc\n", shape},
		{"open_ml_literal", "x = '''\nabc\n", shape},
		{"open_brace", "x = { a = 1,\n", shape},
		{"unparsable_header", "[mcp_servers.\n", shape},
		{"short_unicode_escape", "[\"a\\u00\"]\n", shape},
		{"unicode_escape_nonhex", "[\"a\\uZZZZ\"]\n", shape},
		{"bad_escape_in_header", "[mcp_servers.\"a\\qb\"]\n", shape},
		{"other_profile_mcp", "[profiles.p.mcp_servers.homeassistant]\nurl = \"x\"\n", write},
		{"value_with_hash_and_brackets", "a = \"x # [mcp_servers.homeassistant]\" # c [d]\nb = [ \"]\", \"[\" ]\n", write},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			a := setup(t, Codex, []byte(c.in), 0o600)
			dir := filepath.Dir(a.ConfigPath)
			before := dirNames(t, dir)
			res, err := Write(a, testEntry, WriteOptions{Now: testNow})
			switch c.want {
			case write:
				if err != nil {
					t.Fatalf("refused: %v", err)
				}
				if perr := parseErr(Codex, a.ConfigPath); perr != nil && !errors.Is(perr, errNoTOMLChecker) {
					t.Fatalf("output does not parse: %v", perr)
				}
				if c.name == "ml_string_both_markers" || c.name == "ml_basic_both_markers_escapes" {
					if !strings.Contains(string(read(t, a.ConfigPath)), c.in) {
						t.Error("user's string content was not preserved")
					}
				}
				if st, err := Inspect(a); err != nil || !st.Present || st.URL != testEntry.URL {
					t.Errorf("inspect after write: %+v %v", st, err)
				}
				changed, err := Remove(a, RemoveOptions{Now: testNow})
				if err != nil || !changed {
					t.Fatal(changed, err)
				}
				if got := string(read(t, a.ConfigPath)); got != c.in {
					t.Errorf("not restored\n got: %q\nwant: %q", got, c.in)
				}
				_ = res
			default:
				if errKey(err) != c.want {
					t.Fatalf("want %s, got %v", c.want, err)
				}
				if string(read(t, a.ConfigPath)) != c.in || strings.Join(dirNames(t, dir), ",") != strings.Join(before, ",") {
					t.Error("a refusal changed the directory")
				}
			}
		})
	}
}

func TestTOML_inspect_url(t *testing.T) {
	a := setup(t, Codex, []byte("[mcp_servers.homeassistant]\nurl = \"http://u/api/mcp\" # c\n"), 0o600)
	if i, err := Inspect(a); err != nil || !i.Present || i.URL != "http://u/api/mcp" {
		t.Errorf("%+v %v", i, err)
	}
	a = setup(t, Codex, []byte("[mcp_servers]\nhomeassistant = { url = \"x\" }\n"), 0o600)
	if i, err := Inspect(a); err != nil || !i.Present || i.URL != "" {
		t.Errorf("%+v %v", i, err)
	}
	a = setup(t, Codex, []byte("mcp_servers = {}\n"), 0o600)
	if _, err := Inspect(a); errKey(err) != KeyUnsupportedShape {
		t.Errorf("err %v", err)
	}
}

// ---- Critical 2: the user's own entry survives an undo ----

const usersOwnJSON = `{"mcpServers":{"homeassistant":{"url":"http://other/api/mcp","headers":{"Authorization":"Bearer USERS_OWN"}}}}`

func TestJSON_users_own_entry_survives_undo(t *testing.T) {
	for _, id := range []string{ClaudeCode, Antigravity} {
		a := setup(t, id, []byte(usersOwnJSON), 0o640)
		dir := filepath.Dir(a.ConfigPath)
		before := dirNames(t, dir)
		_, err := Write(a, testEntry, WriteOptions{Now: testNow})
		if errKey(err) != KeyForeignEntry {
			t.Fatalf("%s: err %v", id, err)
		}
		if strings.Contains(err.Error(), "USERS_OWN") || strings.Join(dirNames(t, dir), ",") != strings.Join(before, ",") {
			t.Error("error leaks or directory changed")
		}
		res, err := Write(a, testEntry, WriteOptions{Replace: true, KeepPrevious: true, Now: testNow})
		if err != nil {
			t.Fatal(err)
		}
		wantSide := filepath.Base(a.ConfigPath) + ".plainhome-ai-connector-previous-20261121-231507.json"
		if filepath.Base(res.PreviousPath) != wantSide || filepath.Dir(res.PreviousPath) != dir {
			t.Fatalf("sidecar %q", res.PreviousPath)
		}
		if runtime.GOOS != "windows" {
			if fi, _ := os.Stat(res.PreviousPath); fi.Mode().Perm() != 0o600 {
				t.Errorf("sidecar mode %v", fi.Mode().Perm())
			}
		}
		if string(read(t, res.PreviousPath)) != `{"url":"http://other/api/mcp","headers":{"Authorization":"Bearer USERS_OWN"}}` {
			t.Errorf("sidecar content %q", read(t, res.PreviousPath))
		}
		if res.CreatedContainer {
			t.Error("container existed")
		}
		changed, err := Remove(a, RemoveOptions{RestoreFrom: res.PreviousPath, Now: testNow.Add(time.Minute)})
		if err != nil || !changed {
			t.Fatal(changed, err)
		}
		if string(read(t, a.ConfigPath)) != usersOwnJSON {
			t.Errorf("not restored: %q", read(t, a.ConfigPath))
		}
		if _, err := os.Stat(res.PreviousPath); err == nil {
			t.Error("sidecar not deleted")
		}
	}
}

func TestJSON_keep_previous_pretty_roundtrip_exact(t *testing.T) {
	in := "{\n\t\"a\": 1,\n\t\"mcpServers\": {\n\t\t\"x\": {},\n\t\t\"homeassistant\": {\n\t\t\t\"command\":   \"npx\"\n\t\t},\n\t\t\"y\": 2\n\t}\n}"
	a := setup(t, ClaudeCode, []byte(in), 0o600)
	res, err := Write(a, testEntry, WriteOptions{Replace: true, KeepPrevious: true, Now: testNow})
	if err != nil {
		t.Fatal(err)
	}
	mustParse(a)
	if _, err := Remove(a, RemoveOptions{RestoreFrom: res.PreviousPath, Now: testNow}); err != nil {
		t.Fatal(err)
	}
	if string(read(t, a.ConfigPath)) != in {
		t.Errorf("got %q", read(t, a.ConfigPath))
	}
}

func TestTOML_users_own_table_survives_undo(t *testing.T) {
	ins := map[string]string{
		"plain":      "a = 1\n\n[mcp_servers.homeassistant]\nurl = \"http://other/api/mcp\"\nhttp_headers = { Authorization = \"Bearer USERS_OWN\" }\n\n[z]\nk = 2\n",
		"at_eof":     "a = 1\n[mcp_servers.homeassistant]\nurl = \"http://other/api/mcp\"\n",
		"no_final":   "a = 1\n[mcp_servers.homeassistant]\nurl = \"http://other/api/mcp\"",
		"with_sub":   "[mcp_servers.homeassistant]\nurl = \"u\"\n\n[mcp_servers.homeassistant.env]\nK = \"v\"\n# about z\n[z]\n",
		"crlf":       "a = 1\r\n[mcp_servers.homeassistant]\r\nurl = \"u\"\r\n\r\n[z]\r\n",
		"quoted_hdr": "[mcp_servers.\"homeassistant\"]\nurl = \"u\"\n",
	}
	for name, in := range ins {
		t.Run(name, func(t *testing.T) {
			a := setup(t, Codex, []byte(in), 0o644)
			dir := filepath.Dir(a.ConfigPath)
			before := dirNames(t, dir)
			if _, err := Write(a, testEntry, WriteOptions{Now: testNow}); errKey(err) != KeyForeignEntry {
				t.Fatalf("err %v", err)
			}
			if strings.Join(dirNames(t, dir), ",") != strings.Join(before, ",") {
				t.Error("refusal changed the directory")
			}
			res, err := Write(a, testEntry, WriteOptions{Replace: true, KeepPrevious: true, Now: testNow})
			if err != nil {
				t.Fatal(err)
			}
			mustParse(a)
			if !strings.HasSuffix(res.PreviousPath, ".plainhome-ai-connector-previous-20261121-231507.toml") {
				t.Errorf("sidecar %q", res.PreviousPath)
			}
			if runtime.GOOS != "windows" {
				if fi, _ := os.Stat(res.PreviousPath); fi.Mode().Perm() != 0o600 {
					t.Errorf("sidecar mode %v", fi.Mode().Perm())
				}
			}
			if strings.Contains(string(read(t, a.ConfigPath)), "USERS_OWN") {
				t.Error("old entry still in file")
			}
			changed, err := Remove(a, RemoveOptions{RestoreFrom: res.PreviousPath, Now: testNow})
			if err != nil || !changed {
				t.Fatal(changed, err)
			}
			if got := string(read(t, a.ConfigPath)); got != in {
				t.Errorf("not restored\n got: %q\nwant: %q", got, in)
			}
			if _, err := os.Stat(res.PreviousPath); err == nil {
				t.Error("sidecar not deleted")
			}
		})
	}
}

func TestRestore_sidecar_missing_changes_nothing(t *testing.T) {
	for _, id := range []string{ClaudeCode, Codex} {
		in := `{"mcpServers":{"homeassistant":{"url":"http://h/api/mcp"}}}`
		if id == Codex {
			in = "[mcp_servers.homeassistant]\nurl = \"x\"\n"
		}
		a := setup(t, id, []byte(in), 0o600)
		dir := filepath.Dir(a.ConfigPath)
		before := dirNames(t, dir)
		for _, bad := range []string{filepath.Join(dir, "nope.json"), dir} {
			_, err := Remove(a, RemoveOptions{RestoreFrom: bad, Now: testNow})
			if errKey(err) != KeyPreviousMissing {
				t.Errorf("%s: err %v", id, err)
			}
		}
		empty := filepath.Join(t.TempDir(), "empty")
		os.WriteFile(empty, nil, 0o600)
		before = append(before, "")
		if _, err := Remove(a, RemoveOptions{RestoreFrom: empty, Now: testNow}); errKey(err) != KeyPreviousMissing {
			t.Errorf("%s: empty sidecar err %v", id, err)
		}
		if string(read(t, a.ConfigPath)) != in || len(dirNames(t, dir)) != len(before)-1 {
			t.Error("changed")
		}
	}
}

func TestPrevious_content_never_in_errors(t *testing.T) {
	a := setup(t, ClaudeCode, []byte(usersOwnJSON), 0o600)
	side := filepath.Join(t.TempDir(), "side.json")
	os.WriteFile(side, []byte(`{"broken":SECRET_PREV`), 0o600)
	_, err := Remove(a, RemoveOptions{RestoreFrom: side, Now: testNow})
	if errKey(err) != KeyPreviousMissing || strings.Contains(err.Error(), "SECRET_PREV") {
		t.Errorf("err %v", err)
	}
}

// ---- Important 1: concurrent change ----

func TestChangedDuringWrite_aborts_and_cleans_up(t *testing.T) {
	notRoot(t)
	defer func() { beforeCommit = nil }()
	mods := map[string]func(p string){
		"rewritten": func(p string) { os.WriteFile(p, []byte(`{"other":"program wrote this"}`), 0o600) },
		"replaced":  func(p string) { os.Remove(p); os.WriteFile(p, []byte("{}"), 0o600) },
		"deleted":   func(p string) { os.Remove(p) },
		"chmod":     func(p string) { os.Chmod(p, 0o666) },
	}
	for name, mod := range mods {
		t.Run(name, func(t *testing.T) {
			a := setup(t, ClaudeCode, []byte("{}"), 0o600)
			dir := filepath.Dir(a.ConfigPath)
			beforeCommit = func() { mod(a.ConfigPath) }
			_, err := Write(a, testEntry, WriteOptions{Now: testNow})
			if errKey(err) != KeyChangedDuringWrite {
				t.Fatalf("err %v", err)
			}
			names := dirNames(t, dir)
			for _, n := range names {
				if n != filepath.Base(a.ConfigPath) {
					t.Errorf("leftover %s", n)
				}
			}
			if name == "rewritten" && string(read(t, a.ConfigPath)) != `{"other":"program wrote this"}` {
				t.Error("the other program's write was lost")
			}
		})
	}
	t.Run("appeared", func(t *testing.T) {
		a, _ := assistantAt(t, ClaudeCode)
		a.Installed = true
		os.MkdirAll(filepath.Dir(a.ConfigPath), 0o755)
		beforeCommit = func() { os.WriteFile(a.ConfigPath, []byte(`{"x":1}`), 0o600) }
		_, err := Write(a, testEntry, WriteOptions{Now: testNow})
		if errKey(err) != KeyChangedDuringWrite {
			t.Fatalf("err %v", err)
		}
		if string(read(t, a.ConfigPath)) != `{"x":1}` || len(dirNames(t, filepath.Dir(a.ConfigPath))) != 1 {
			t.Error("not clean")
		}
	})
	t.Run("sidecar_removed_too", func(t *testing.T) {
		a := setup(t, ClaudeCode, []byte(usersOwnJSON), 0o600)
		dir := filepath.Dir(a.ConfigPath)
		beforeCommit = func() { os.WriteFile(a.ConfigPath, []byte(usersOwnJSON+"\n"), 0o600) }
		_, err := Write(a, testEntry, WriteOptions{Replace: true, KeepPrevious: true, Now: testNow})
		if errKey(err) != KeyChangedDuringWrite || len(dirNames(t, dir)) != 1 {
			t.Fatalf("err %v files %v", err, dirNames(t, dir))
		}
	})
	t.Run("remove_too", func(t *testing.T) {
		a := setup(t, ClaudeCode, []byte(usersOwnJSON), 0o600)
		beforeCommit = func() { os.WriteFile(a.ConfigPath, []byte("{}"), 0o600) }
		_, err := Remove(a, RemoveOptions{Now: testNow})
		if errKey(err) != KeyChangedDuringWrite || len(dirNames(t, filepath.Dir(a.ConfigPath))) != 1 {
			t.Fatalf("err %v", err)
		}
	})
}

// ---- Important 2: rooted and relative paths ----

func TestPaths_unusable_homes_give_no_path(t *testing.T) {
	none := func(string) string { return "" }
	envs := map[string]Env{
		"linux_empty_home":    {GOOS: "linux", Home: "", Getenv: none},
		"linux_root_home":     {GOOS: "linux", Home: "/", Getenv: none},
		"linux_relative_home": {GOOS: "linux", Home: "home/u", Getenv: none},
		"darwin_empty":        {GOOS: "darwin", Home: "", Getenv: none},
		"win_empty":           {GOOS: "windows", Home: "", Getenv: none},
		"win_drive_root":      {GOOS: "windows", Home: `C:\`, Getenv: none},
		"win_no_drive":        {GOOS: "windows", Home: `\Users\u`, Getenv: none},
		"win_relative":        {GOOS: "windows", Home: `Users\u`, Getenv: none},
		"win_empty_profile":   {GOOS: "windows", Home: "", Getenv: func(k string) string { return map[string]string{"USERPROFILE": ""}[k] }},
	}
	for n, env := range envs {
		env.LookPath = func(string) (string, error) { return "/bin/x", nil } // even with commands on PATH
		for _, a := range All(env) {
			if a.ConfigPath != "" || a.Installed {
				t.Errorf("%s %s: path %q installed %v", n, a.ID, a.ConfigPath, a.Installed)
			}
		}
	}
	// codex: a relative CODEX_HOME is ignored in favour of the default; an absolute one is used
	env := Env{GOOS: "linux", Home: "/home/u", Getenv: func(k string) string { return map[string]string{"CODEX_HOME": "rel/dir"}[k] }}
	for _, a := range All(env) {
		if a.ID == Codex && a.ConfigPath != "/home/u/.codex/config.toml" {
			t.Errorf("relative CODEX_HOME: %q", a.ConfigPath)
		}
	}
	env = Env{GOOS: "linux", Home: "", Getenv: func(k string) string { return map[string]string{"CODEX_HOME": "/opt/c"}[k] }}
	for _, a := range All(env) {
		switch a.ID {
		case Codex:
			if a.ConfigPath != "/opt/c/config.toml" {
				t.Errorf("codex %q", a.ConfigPath)
			}
		default:
			if a.ConfigPath != "" {
				t.Errorf("%s %q", a.ID, a.ConfigPath)
			}
		}
	}
	env = Env{GOOS: "windows", Home: "", Getenv: func(k string) string {
		return map[string]string{"CODEX_HOME": `rel\x`, "APPDATA": `\\srv\share\Roaming`}[k]
	}}
	for _, a := range All(env) {
		switch a.ID {
		default:
			if a.ConfigPath != "" {
				t.Errorf("%s %q", a.ID, a.ConfigPath)
			}
		}
	}
}

func TestPaths_guard_in_write_remove_inspect(t *testing.T) {
	wd, _ := os.Getwd()
	d := t.TempDir()
	os.Chdir(d)
	defer os.Chdir(wd)
	for _, p := range []string{"", "rel/config.toml", "config.toml"} {
		a := Assistant{ID: Codex, Supported: true, Installed: true, ConfigPath: p}
		if _, err := Write(a, testEntry, WriteOptions{Now: testNow}); errKey(err) != KeyNotWritable {
			t.Errorf("write %q: %v", p, err)
		}
		if _, err := Remove(a, RemoveOptions{Now: testNow}); errKey(err) != KeyNotWritable {
			t.Errorf("remove %q: %v", p, err)
		}
		if i, err := Inspect(a); err != nil || i.Present {
			t.Errorf("inspect %q: %+v %v", p, i, err)
		}
	}
	if len(dirNames(t, d)) != 0 {
		t.Errorf("files created in cwd: %v", dirNames(t, d))
	}
}

// ---- Important 3 and minors: empty containers, pretty insertion ----

func TestJSON_empty_container_roundtrip(t *testing.T) {
	cases := map[string]string{
		"compact":      `{"mcpServers":{}}`,
		"spaced":       `{ "mcpServers" : { } }`,
		"middle":       "{\n  \"a\": 1,\n  \"mcpServers\": {},\n  \"b\": 2\n}\n",
		"last":         "{\n  \"a\": 1,\n  \"mcpServers\": {}\n}\n",
		"first":        "{\n  \"mcpServers\": {},\n  \"a\": 1\n}\n",
		"pretty_inner": "{\n  \"a\": 1,\n  \"mcpServers\": {\n  }\n}\n",
		"crlf_inner":   "{\r\n  \"mcpServers\": {\r\n  }\r\n}\r\n",
		"tabs_compact": "{\n\t\"x\": 1,\n\t\"mcpServers\": {}\n}",
		"bom":          "\ufeff{\"mcpServers\": {}}",
	}
	for name, in := range cases {
		for _, id := range []string{ClaudeCode, Antigravity} {
			t.Run(name+"/"+id, func(t *testing.T) {
				a := setup(t, id, []byte(in), 0o600)
				res, err := Write(a, testEntry, WriteOptions{Now: testNow})
				if err != nil {
					t.Fatal(err)
				}
				mustParse(a)
				if res.CreatedContainer {
					t.Error("container existed already")
				}
				// the caller passes CreatedContainer (false): the empty object stays as it was
				if _, err := Remove(a, RemoveOptions{DropContainer: res.CreatedContainer, Now: testNow}); err != nil {
					t.Fatal(err)
				}
				if got := string(read(t, a.ConfigPath)); got != in {
					t.Errorf("not restored\n got: %q\nwant: %q", got, in)
				}
			})
		}
	}
}

func TestJSON_created_container_dropped_on_request(t *testing.T) {
	inputs := []string{"{}", "{\n}\n", `{"a":1}`, "{\n  \"a\": 1\n}\n", "{\r\n\t\"a\": 1\r\n}", "{\n  \"a\": {}\n}\n"}
	for _, in := range inputs {
		a := setup(t, ClaudeCode, []byte(in), 0o600)
		res, err := Write(a, testEntry, WriteOptions{Now: testNow})
		if err != nil || !res.CreatedContainer {
			t.Fatalf("%q: %+v %v", in, res, err)
		}
		// without the flag the (now empty) object stays
		b := setup(t, ClaudeCode, []byte(in), 0o600)
		Write(b, testEntry, WriteOptions{Now: testNow})
		Remove(b, RemoveOptions{Now: testNow})
		if !strings.Contains(string(read(t, b.ConfigPath)), `"mcpServers"`) {
			t.Errorf("%q: container dropped without being asked", in)
		}
		if _, err := Remove(a, RemoveOptions{DropContainer: true, Now: testNow}); err != nil {
			t.Fatal(err)
		}
		if got := string(read(t, a.ConfigPath)); got != in {
			t.Errorf("not restored\n got: %q\nwant: %q", got, in)
		}
	}
	// DropContainer never drops a container that still has other servers
	a := setup(t, ClaudeCode, []byte(`{"mcpServers":{"o":{}}}`), 0o600)
	Write(a, testEntry, WriteOptions{Now: testNow})
	Remove(a, RemoveOptions{DropContainer: true, Now: testNow})
	if string(read(t, a.ConfigPath)) != `{"mcpServers":{"o":{}}}` {
		t.Errorf("got %q", read(t, a.ConfigPath))
	}
}

func TestJSON_pretty_file_with_compact_empty_object_gets_pretty_entry(t *testing.T) {
	in := "{\n  \"a\": 1,\n  \"mcpServers\": {}\n}\n"
	a := setup(t, ClaudeCode, []byte(in), 0o600)
	if _, err := Write(a, testEntry, WriteOptions{Now: testNow}); err != nil {
		t.Fatal(err)
	}
	got := string(read(t, a.ConfigPath))
	if !strings.Contains(got, "\n    \"homeassistant\": {\n      \"type\": \"http\",\n") {
		t.Errorf("entry is not pretty:\n%s", got)
	}
	mustParse(a)
}

func TestHardLink_refused(t *testing.T) {
	notRoot(t)
	a := setup(t, ClaudeCode, []byte("{}"), 0o600)
	link := filepath.Join(filepath.Dir(a.ConfigPath), "other-name")
	if err := os.Link(a.ConfigPath, link); err != nil {
		t.Skip(err)
	}
	before := dirNames(t, filepath.Dir(a.ConfigPath))
	if _, err := Write(a, testEntry, WriteOptions{Now: testNow}); errKey(err) != KeyNotWritable {
		t.Errorf("write: %v", err)
	}
	if _, err := Remove(a, RemoveOptions{Now: testNow}); errKey(err) != KeyNotWritable {
		t.Errorf("remove: %v", err)
	}
	if strings.Join(dirNames(t, filepath.Dir(a.ConfigPath)), ",") != strings.Join(before, ",") || !bytes.Equal(read(t, a.ConfigPath), []byte("{}")) {
		t.Error("changed")
	}
}

func TestRemove_uses_now_from_options(t *testing.T) {
	a := setup(t, ClaudeCode, []byte(usersOwnJSON), 0o600)
	if _, err := Remove(a, RemoveOptions{Now: testNow}); err != nil {
		t.Fatal(err)
	}
	want := filepath.Base(a.ConfigPath) + ".plainhome-ai-connector-20261121-231507.bak"
	found := false
	for _, n := range dirNames(t, filepath.Dir(a.ConfigPath)) {
		found = found || n == want
	}
	if !found {
		t.Errorf("no %s in %v", want, dirNames(t, filepath.Dir(a.ConfigPath)))
	}
}

func TestErrorTypeIsTyped(t *testing.T) {
	var e *Error
	if !errors.As(&Error{KeyNotWritable, "p"}, &e) || e.Error() != "config.not_writable p" {
		t.Error("format")
	}
}
