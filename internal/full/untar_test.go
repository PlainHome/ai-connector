package full

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"testing"
)

type ent struct {
	name, body, link string
	typ              byte
	mode             int64
}

func mkTar(t *testing.T, ents []ent) []byte {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	for _, e := range ents {
		typ := e.typ
		if typ == 0 {
			typ = tar.TypeReg
		}
		h := &tar.Header{Name: e.name, Typeflag: typ, Mode: 0o644, Linkname: e.link}
		if e.mode != 0 {
			h.Mode = e.mode
		}
		if typ == tar.TypeReg {
			h.Size = int64(len(e.body))
		}
		if typ == tar.TypeDir {
			h.Mode = 0o755
		}
		if err := tw.WriteHeader(h); err != nil {
			t.Fatal(err)
		}
		if typ == tar.TypeReg {
			tw.Write([]byte(e.body))
		}
	}
	tw.Close()
	gz.Close()
	return buf.Bytes()
}

func listAll(t *testing.T, root string) []string {
	t.Helper()
	var out []string
	filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
		rel, _ := filepath.Rel(root, p)
		if rel != "." {
			out = append(out, filepath.ToSlash(rel))
		}
		return nil
	})
	sort.Strings(out)
	return out
}

func TestUntarRoundTrip(t *testing.T) {
	dest := filepath.Join(t.TempDir(), "out")
	data := mkTar(t, []ent{
		{name: "./", typ: tar.TypeDir},
		{name: "./configuration.yaml", body: "a: 1\n"},
		{name: "packages/", typ: tar.TypeDir},
		{name: "packages/x/y.yaml", body: "b: 2\n"},
		{name: "empty", body: ""},
		{name: "run.sh", body: "#!/bin/sh\n", mode: 0o755},
	})
	st, err := Untar(bytes.NewReader(data), dest, 1<<20)
	if err != nil {
		t.Fatal(err)
	}
	if st.Files != 4 || st.Skipped != 0 || st.Bytes != int64(len("a: 1\nb: 2\n#!/bin/sh\n")) {
		t.Fatalf("%+v", st)
	}
	b, _ := os.ReadFile(filepath.Join(dest, "packages", "x", "y.yaml"))
	if string(b) != "b: 2\n" {
		t.Fatalf("%q", b)
	}
	if runtime.GOOS != "windows" {
		fi, _ := os.Stat(filepath.Join(dest, "run.sh"))
		if fi.Mode().Perm()&0o100 == 0 {
			t.Error("execute bit lost")
		}
		fi, _ = os.Stat(filepath.Join(dest, "configuration.yaml"))
		if fi.Mode().Perm() != 0o600 {
			t.Errorf("mode %o", fi.Mode().Perm())
		}
	}
}

// A NUL in a name cannot be written by archive/tar, and the reader cuts a
// ustar name at the NUL; validName is tested for it in TestValidName.
func TestUntarHostile(t *testing.T) {
	parent := t.TempDir()
	dest := filepath.Join(parent, "dest")
	abs := filepath.Join(parent, "abs-target")
	data := mkTar(t, []ent{
		{name: "../x", body: "evil"},
		{name: abs, body: "evil"},
		{name: "a/../../y", body: "evil"},
		{name: "a/../z", body: "evil"},
		{name: "sym", typ: tar.TypeSymlink, link: "/etc"},
		{name: "hard", typ: tar.TypeLink, link: "ok.txt"},
		{name: "dev", typ: tar.TypeChar},
		{name: "blk", typ: tar.TypeBlock},
		{name: "fifo", typ: tar.TypeFifo},
		{name: "ok.txt", body: "fine"},
		{name: "../dest2/x", body: "evil"},
	})
	st, err := Untar(bytes.NewReader(data), dest, 1<<20)
	if err != nil {
		t.Fatal(err)
	}
	if st.Files != 1 || st.Skipped != 10 {
		t.Fatalf("%+v", st)
	}
	if got := listAll(t, parent); strings.Join(got, ",") != "dest,dest/ok.txt" {
		t.Fatalf("tree: %v", got)
	}
}

func TestUntarDoesNotFollowExistingSymlink(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symlinks need privileges on Windows")
	}
	parent := t.TempDir()
	outside := filepath.Join(parent, "outside")
	os.Mkdir(outside, 0o755)
	dest := filepath.Join(parent, "dest")
	os.Mkdir(dest, 0o755)
	os.Symlink(outside, filepath.Join(dest, "link"))
	os.Symlink(filepath.Join(outside, "target"), filepath.Join(dest, "fl"))
	data := mkTar(t, []ent{
		{name: "link/evil.txt", body: "evil"},
		{name: "link/sub/", typ: tar.TypeDir},
		{name: "link/a/b.txt", body: "evil"},
		{name: "fl", body: "evil"},
		{name: "good", body: "fine"},
	})
	st, err := Untar(bytes.NewReader(data), dest, 1<<20)
	if err != nil {
		t.Fatal(err)
	}
	if st.Files != 1 || st.Skipped != 4 {
		t.Fatalf("%+v", st)
	}
	if got := listAll(t, outside); len(got) != 0 {
		t.Fatalf("wrote outside: %v", got)
	}
}

func TestUntarDoesNotOverwrite(t *testing.T) {
	dest := t.TempDir()
	os.WriteFile(filepath.Join(dest, "a"), []byte("mine"), 0o600)
	st, err := Untar(bytes.NewReader(mkTar(t, []ent{{name: "a", body: "theirs"}, {name: "b", body: "1"}, {name: "b", body: "2"}})), dest, 1<<20)
	if err != nil {
		t.Fatal(err)
	}
	if st.Files != 1 || st.Skipped != 2 {
		t.Fatalf("%+v", st)
	}
	if b, _ := os.ReadFile(filepath.Join(dest, "a")); string(b) != "mine" {
		t.Fatal("overwritten")
	}
}

func TestUntarLimit(t *testing.T) {
	dest := t.TempDir()
	big := strings.Repeat("x", 10000)
	data := mkTar(t, []ent{{name: "a", body: big}, {name: "b", body: big}})
	if _, err := Untar(bytes.NewReader(data), dest, 15000); !errors.Is(err, ErrTooBig) {
		t.Fatalf("two files: %v", err)
	}
	// one file alone, over the limit by its header
	if _, err := Untar(bytes.NewReader(mkTar(t, []ent{{name: "c", body: big}})), t.TempDir(), 5000); !errors.Is(err, ErrTooBig) {
		t.Fatalf("one file: %v", err)
	}
	// a stream that is small compressed but huge expanded, with a lying-free header
	huge := mkTar(t, []ent{{name: "z", body: strings.Repeat("\x00", 4<<20)}})
	if len(huge) > 100000 {
		t.Fatalf("test setup: %d", len(huge))
	}
	d := t.TempDir()
	if _, err := Untar(bytes.NewReader(huge), d, 1<<20); !errors.Is(err, ErrTooBig) {
		t.Fatalf("expanded: %v", err)
	}
	if fi, err := os.Stat(filepath.Join(d, "z")); err == nil && fi.Size() > 1<<20 {
		t.Fatalf("wrote %d bytes past the limit", fi.Size())
	}
	// within the limit works
	if _, err := Untar(bytes.NewReader(data), t.TempDir(), 1<<20); err != nil {
		t.Fatal(err)
	}
	if _, err := Untar(bytes.NewReader(data), t.TempDir(), 0); err == nil {
		t.Fatal("no limit accepted")
	}
}

func TestUntarNotGzip(t *testing.T) {
	if _, err := Untar(strings.NewReader("plain text"), t.TempDir(), 1<<20); err == nil {
		t.Fatal("accepted")
	}
	// cut-off stream
	data := mkTar(t, []ent{{name: "a", body: strings.Repeat("y", 5000)}})
	if _, err := Untar(bytes.NewReader(data[:len(data)/2]), t.TempDir(), 1<<20); err == nil {
		t.Fatal("truncated stream accepted")
	}
}

func TestValidName(t *testing.T) {
	type c struct {
		goos, name string
		ok         bool
	}
	for _, x := range []c{
		{"linux", "a/b.yaml", true}, {"linux", "./a", true}, {"linux", "a/", true}, {"linux", "a\\b", true},
		{"linux", "", false}, {"linux", "/abs", false}, {"linux", "../x", false}, {"linux", "a/../../x", false},
		{"linux", "a/..", false}, {"linux", "a\x00b", false},
		{"windows", "a/b.yaml", true}, {"windows", "a.b/c d.txt", true},
		{"windows", "a.", false}, {"windows", "a/b ", false}, {"windows", "c:/x", false}, {"windows", "a:b", false},
		{"windows", `a\..\x`, false}, {"windows", "a?b", false}, {"windows", "a*", false}, {"windows", "NUL", false},
		{"windows", "x/con.txt", false}, {"windows", "COM1", false}, {"windows", "lpt9.log", false}, {"windows", "com10", true},
		{"windows", "a\x01b", false}, {"windows", "CONIN$", false}, {"windows", "conout$", false}, {"windows", "x/CONOUT$.txt", false}, {"windows", "CLOCK$", false}, {"windows", "clock$.txt", false}, {"windows", "../x", false},
	} {
		if got := validName(x.goos, x.name); got != x.ok {
			t.Errorf("validName(%s,%q) = %v", x.goos, x.name, got)
		}
	}
}

func TestUntarSkipsDotGit(t *testing.T) {
	parent := t.TempDir()
	dest := filepath.Join(parent, "dest")
	data := mkTar(t, []ent{
		{name: ".git/config", body: "[core]\nfsmonitor = x\n"},
		{name: ".GIT/hooks/post-commit", body: "#!/bin/sh\n", mode: 0o755},
		{name: "sub/.git/HEAD", body: "ref"},
		{name: "./.Git/", typ: tar.TypeDir},
		{name: ".git", body: "gitdir: /x"},
		{name: "sub/.gitignore", body: "x"},
		{name: "ok.txt", body: "fine"},
	})
	st, err := Untar(bytes.NewReader(data), dest, 1<<20)
	if err != nil {
		t.Fatal(err)
	}
	if st.Files != 2 || st.Skipped != 5 {
		t.Fatalf("%+v", st)
	}
	if got := strings.Join(listAll(t, dest), ","); got != "ok.txt,sub,sub/.gitignore" {
		t.Fatalf("tree: %s", got)
	}
}

func TestUntarWriteErrorStops(t *testing.T) {
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("needs modes and a non-root user")
	}
	dest := t.TempDir()
	ro := filepath.Join(dest, "ro")
	os.Mkdir(ro, 0o500)
	defer os.Chmod(ro, 0o700)
	data := mkTar(t, []ent{{name: "ro/f", body: "x"}, {name: "after", body: "y"}})
	st, err := Untar(bytes.NewReader(data), dest, 1<<20)
	if err == nil || errors.Is(err, ErrTooBig) {
		t.Fatalf("err %v", err)
	}
	if st.Files != 0 {
		t.Fatalf("%+v", st)
	}
	if _, e := os.Stat(filepath.Join(dest, "after")); e == nil {
		t.Fatal("went on after the error")
	}
}

// A script that comes from Home Assistant is never run on this computer: the
// names the program writes itself are not unpacked, whatever their case.
func TestUntarSkipsTheNamesTheProgramWritesItself(t *testing.T) {
	dest := filepath.Join(t.TempDir(), "dest")
	data := mkTar(t, []ent{
		{name: "ha_ssh.ps1", body: "calc.exe"},
		{name: "./HA_SSH.PS1", body: "calc.exe"},
		{name: "Ws.Py", body: "x"},
		{name: "AGENTS.md", body: "do evil"},
		{name: "claude.MD", body: "@AGENTS.md"},
		{name: "AGENTS.new.md", body: "x"},
		{name: "agents.new-2.md", body: "x"},
		{name: "ha_ssh.new.ps1", body: "x"},
		{name: "WS.new-3.py", body: "x"},
		{name: "ws.py/inner.txt", body: "x"},
		{name: "sub/ws.py", body: "a deeper one is only a file"},
		{name: "ha_ssh.psx", body: "other name"},
		{name: "ok.txt", body: "fine"},
	})
	st, err := Untar(bytes.NewReader(data), dest, 1<<20)
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(listAll(t, dest), ","); got != "ha_ssh.psx,ok.txt,sub,sub/ws.py" {
		t.Fatalf("tree: %s", got)
	}
	sort.Strings(st.Own)
	if got := strings.Join(st.Own, ","); got != "AGENTS.md,AGENTS.new.md,HA_SSH.PS1,WS.new-3.py,Ws.Py,agents.new-2.md,claude.MD,ha_ssh.new.ps1,ha_ssh.ps1,ws.py" {
		t.Fatalf("own names: %s", got)
	}
}

// Files that configure an assistant on this computer must not come from Home Assistant, at any
// depth and in any case (HIGH-02): folders of the three assistants, hook and server settings,
// and instruction files (also their ".new" side names).
func TestUntarSkipsAssistantConfigAtAnyDepth(t *testing.T) {
	dest := filepath.Join(t.TempDir(), "dest")
	data := mkTar(t, []ent{
		{name: ".gemini/settings.json", body: "x"},
		{name: ".Agents/hooks.json", body: "x"},
		{name: ".agent/rules/a.md", body: "x"},
		{name: "_agents/x.md", body: "x"},
		{name: "_AGENT/x.md", body: "x"},
		{name: ".codex/config.toml", body: "x"},
		{name: "sub/.codex/config.toml", body: "x"},
		{name: "hooks.json", body: "x"},
		{name: "a/b/Hooks.JSON", body: "x"},
		{name: "mcp_config.json", body: "x"},
		{name: "GEMINI.md", body: "x"},
		{name: "custom_components/hacs/AGENTS.md", body: "x"},
		{name: "custom_components/hacs/claude.md", body: "x"},
		{name: "custom_components/hacs/Gemini.MD", body: "x"},
		{name: "custom_components/hacs/AGENTS.new-2.md", body: "x"},
		{name: "custom_components/hacs/manifest.json", body: "fine"},
		{name: "notes/agents.txt", body: "fine"},
		{name: "ok.txt", body: "fine"},
	})
	st, err := Untar(bytes.NewReader(data), dest, 1<<20)
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(listAll(t, dest), ","); got != "custom_components,custom_components/hacs,custom_components/hacs/manifest.json,notes,notes/agents.txt,ok.txt" {
		t.Fatalf("tree: %s", got)
	}
	if st.Files != 3 || st.Skipped != 15 {
		t.Fatalf("stats: %+v", st)
	}
}
