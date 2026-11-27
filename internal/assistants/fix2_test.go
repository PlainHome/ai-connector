package assistants

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// sidecarFor makes a config with the user's own entry, replaces it with
// KeepPrevious and returns the assistant, the config bytes after the write and
// the valid sidecar path.
func sidecarFor(t *testing.T, id string) (Assistant, []byte, string) {
	t.Helper()
	in := usersOwnJSON
	if id == Codex {
		in = "a = 1\n\n[mcp_servers.homeassistant]\nurl = \"http://other/api/mcp\"\n\n[z]\nk = 2\n"
	}
	a := setup(t, id, []byte(in), 0o600)
	res, err := Write(a, testEntry, WriteOptions{Replace: true, KeepPrevious: true, Now: testNow})
	if err != nil {
		t.Fatal(err)
	}
	return a, read(t, a.ConfigPath), res.PreviousPath
}

func snapshot(t *testing.T, dir string) string {
	t.Helper()
	var sb strings.Builder
	for _, n := range dirNames(t, dir) {
		b, _ := os.ReadFile(filepath.Join(dir, n))
		sb.WriteString(n + "=" + string(b) + "\x00")
	}
	return sb.String()
}

func TestRestoreFrom_path_is_validated(t *testing.T) {
	notRoot(t)
	for _, id := range []string{ClaudeCode, Codex} {
		t.Run(id, func(t *testing.T) {
			a, _, good := sidecarFor(t, id)
			dir := filepath.Dir(a.ConfigPath)
			goodBytes := read(t, good)
			ext := filepath.Ext(good)
			other := t.TempDir()
			victim := filepath.Join(other, "id_rsa")
			os.WriteFile(victim, []byte("-----BEGIN PRIVATE KEY-----\nSECRETKEY\n"), 0o600)
			prefix := filepath.Base(a.ConfigPath) + ".plainhome-ai-connector-previous-"
			put := func(name string, content []byte) string {
				p := filepath.Join(dir, name)
				os.WriteFile(p, content, 0o600)
				return p
			}
			link := filepath.Join(dir, prefix+"link"+ext)
			os.Symlink(victim, link)
			hard := filepath.Join(dir, prefix+"hard"+ext)
			os.Link(good, hard)
			cases := map[string]string{
				"private_key_elsewhere": victim,
				"same_dir_wrong_prefix": put("id_rsa"+ext, goodBytes),
				"wrong_extension":       put(prefix+"x.txt", goodBytes),
				"the_config_itself":     a.ConfigPath,
				"other_dir_right_name": func() string {
					p := filepath.Join(other, filepath.Base(good))
					os.WriteFile(p, goodBytes, 0o600)
					return p
				}(),
				"symlink":   link,
				"hard_link": hard,
				"relative":  filepath.Base(good),
				"directory": func() string { p := filepath.Join(dir, prefix+"dir"+ext); os.Mkdir(p, 0o700); return p }(),
			}
			for name, rf := range cases {
				before := snapshot(t, dir)
				otherBefore := snapshot(t, other)
				_, err := Remove(a, RemoveOptions{RestoreFrom: rf, Now: testNow})
				if errKey(err) != KeyPreviousMissing {
					t.Errorf("%s: err %v", name, err)
				}
				if snapshot(t, dir) != before || snapshot(t, other) != otherBefore {
					t.Errorf("%s: something changed on disk", name)
				}
				if _, err := os.Stat(victim); err != nil {
					t.Errorf("%s: victim file deleted", name)
				}
				if err != nil && strings.Contains(err.Error(), "SECRETKEY") {
					t.Errorf("%s: leak", name)
				}
			}
			// the genuine sidecar still works afterwards (once the extra hard link is gone)
			os.Remove(hard)
			if changed, err := Remove(a, RemoveOptions{RestoreFrom: good, Now: testNow}); err != nil || !changed {
				t.Fatalf("genuine sidecar: %v %v", changed, err)
			}
			if _, err := os.Stat(good); err == nil {
				t.Error("sidecar not deleted after success")
			}
		})
	}
}

func TestRestoreFrom_toml_content_is_validated(t *testing.T) {
	bad := map[string]string{
		"junk":                "this is [[[ not toml\n",
		"unterminated_string": "[mcp_servers.homeassistant]\nurl = \"abc\n",
		"two_runs":            "[mcp_servers.homeassistant]\nurl = \"a\"\n\n[other]\nx = 1\n\n[mcp_servers.homeassistant.env]\nK = \"v\"\n",
		"other_table":         "[other]\nx = 1\n",
		"root_key_first":      "x = 1\n[mcp_servers.homeassistant]\nurl = \"a\"\n",
		"mcp_servers_inline":  "mcp_servers = {}\n",
		"markers":             "[mcp_servers.homeassistant]\n" + BeginMarker + "\n",
		"array_of_tables":     "[[mcp_servers.homeassistant]]\nurl = \"a\"\n",
		"conflict_with_file":  "[mcp_servers.homeassistant]\nurl = \"a\"\n[z]\nk = 3\n[z]\n",
	}
	for name, content := range bad {
		t.Run(name, func(t *testing.T) {
			a, _, good := sidecarFor(t, Codex)
			if err := os.WriteFile(good, []byte(content), 0o600); err != nil {
				t.Fatal(err)
			}
			dir := filepath.Dir(a.ConfigPath)
			before := snapshot(t, dir)
			_, err := Remove(a, RemoveOptions{RestoreFrom: good, Now: testNow})
			if errKey(err) != KeyPreviousMissing {
				t.Fatalf("err %v", err)
			}
			if snapshot(t, dir) != before {
				t.Error("config or sidecar touched")
			}
		})
	}
}

func TestRestoreFrom_json_content_is_validated(t *testing.T) {
	notRoot(t)
	for name, content := range map[string]string{"two": `{} {}`, "junk": `{"a":`} {
		t.Run(name, func(t *testing.T) {
			a, _, good := sidecarFor(t, ClaudeCode)
			os.WriteFile(good, []byte(content), 0o600)
			before := snapshot(t, filepath.Dir(a.ConfigPath))
			if _, err := Remove(a, RemoveOptions{RestoreFrom: good, Now: testNow}); errKey(err) != KeyPreviousMissing {
				t.Fatalf("err %v", err)
			}
			if snapshot(t, filepath.Dir(a.ConfigPath)) != before {
				t.Error("touched")
			}
		})
	}
}

func TestRestore_absent_entry_leaves_sidecar(t *testing.T) {
	a, _, good := sidecarFor(t, ClaudeCode)
	if _, err := Remove(a, RemoveOptions{Now: testNow}); err != nil { // entry gone
		t.Fatal(err)
	}
	changed, err := Remove(a, RemoveOptions{RestoreFrom: good, Now: testNow})
	if err != nil || changed {
		t.Fatalf("%v %v", changed, err)
	}
	if _, err := os.Stat(good); err != nil {
		t.Error("sidecar deleted although nothing was restored")
	}
}

// ---- Important 2: key/value lines that belong to our table ----

func TestTOML_stray_keys_next_to_our_block(t *testing.T) {
	blk := func(extraBefore, extraAfter string) string {
		return "[t]\nk = 1\n\n" + BeginMarker + "\n" + extraBefore + "[mcp_servers.homeassistant]\nurl = \"http://h/api/mcp\"\n" + EndMarker + "\n" + extraAfter
	}
	cases := map[string]string{
		"kv_after_end":           blk("", "extra = 1\n[z]\nq = 2\n"),
		"kv_after_end_eof":       blk("", "extra = 1\n"),
		"kv_after_comment_blank": blk("", "\n# c\n\nextra = 1\n[z]\n"),
		"kv_before_header":       blk("foo = 1\n", "[z]\n"),
		"multiline_kv_after":     blk("", "extra = [\n 1,\n]\n"),
	}
	for name, in := range cases {
		t.Run(name, func(t *testing.T) {
			a := setup(t, Codex, []byte(in), 0o600)
			dir := filepath.Dir(a.ConfigPath)
			info, err := Inspect(a)
			if err != nil || !info.Present {
				t.Fatalf("inspect %+v %v", info, err)
			}
			before := snapshot(t, dir)
			if _, err := Write(a, testEntry, WriteOptions{Replace: true, Now: testNow}); errKey(err) != KeyUnexpectedMarkers {
				t.Errorf("write: %v", err)
			}
			if _, err := Remove(a, RemoveOptions{Now: testNow}); errKey(err) != KeyUnexpectedMarkers {
				t.Errorf("remove: %v", err)
			}
			if snapshot(t, dir) != before {
				t.Error("file or directory changed")
			}
		})
	}
	// comments and blank lines next to the block are fine
	in := blk("# note\n\n", "\n# c\n[z]\nq = 2\n")
	a := setup(t, Codex, []byte(in), 0o600)
	if _, err := Write(a, testEntry, WriteOptions{Replace: true, Now: testNow}); err != nil {
		t.Fatal(err)
	}
	if _, err := Remove(a, RemoveOptions{Now: testNow}); err != nil {
		t.Fatal(err)
	}
	mustParse(a)
}

// ---- Minor a: root detection cleans the path ----

func TestPaths_disguised_roots_are_roots(t *testing.T) {
	none := func(string) string { return "" }
	homes := map[string][]string{
		"linux":   {"/./", "/a/..", "/a/../", "//", "/./.", "/../.."},
		"darwin":  {"/./", "/a/.."},
		"windows": {`C:\..`, `C:\.`, `C:\a\..`, `\\?\C:\`, `\\.\C:\`, `\\?\C:`, `c:/`, `C:\\`, `\\srv\share`, `\\srv\share\`},
	}
	for goos, hs := range homes {
		for _, h := range hs {
			env := Env{GOOS: goos, Home: h, Getenv: none}
			for _, a := range All(env) {
				if a.ConfigPath != "" {
					t.Errorf("%s home %q: %s path %q", goos, h, a.ID, a.ConfigPath)
				}
			}
		}
	}
	// real homes stay usable
	for goos, h := range map[string]string{"linux": "/home/u", "windows": `C:\Users\u`, "darwin": "/Users/u"} {
		env := Env{GOOS: goos, Home: h, Getenv: none}
		if All(env)[0].ConfigPath == "" {
			t.Errorf("%s %q refused", goos, h)
		}
	}
	_ = runtime.GOOS
}
