package full

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

const instrTpl = "For Home Assistant on this computer: the rules are in the folder {folder}.\nRead AGENTS.md there before you act."

var instrNow = time.Date(2026, 11, 23, 12, 0, 0, 0, time.UTC)

func instrBody(folder string) string { return strings.ReplaceAll(instrTpl, "{folder}", folder) }

func TestInstructionsCreateAndRemoveExactly(t *testing.T) {
	p := filepath.Join(t.TempDir(), ".claude", "CLAUDE.md")
	res, err := InstructionsWrite(p, instrBody(`C:\Users\a b\ha-config`), instrNow)
	if err != nil || !res.Created || res.BackupPath != "" {
		t.Fatal(res, err)
	}
	b, _ := os.ReadFile(p)
	if !strings.HasPrefix(string(b), instrBegin+"\n") || !strings.HasSuffix(string(b), instrEnd+"\n") {
		t.Fatalf("shape:\n%s", b)
	}
	info, err := InstructionsInspect(p, []string{instrTpl})
	if err != nil || !info.HasBlock || !info.OwnShape || info.BlockFingerprint != res.BlockFingerprint {
		t.Fatal(info, err)
	}
	if ok, err := InstructionsRemove(p, true, res.BlockFingerprint, nil, instrNow); !ok || err != nil {
		t.Fatal(ok, err)
	}
	if _, err := os.Lstat(p); err == nil {
		t.Fatal("the file the program made is still there")
	}
}

func TestInstructionsKeepEveryOtherByte(t *testing.T) {
	for _, tail := range []string{"\n", "", "\r\n"} {
		p := filepath.Join(t.TempDir(), "AGENTS.md")
		orig := "# my notes\r\nline two" + tail
		os.WriteFile(p, []byte(orig), 0o644)
		res, err := InstructionsWrite(p, instrBody("/h/ha-config"), instrNow)
		if err != nil || res.Created || res.BackupPath == "" {
			t.Fatal(res, err)
		}
		if bk, _ := os.ReadFile(res.BackupPath); string(bk) != orig {
			t.Fatalf("the dated copy differs: %q", bk)
		}
		got, _ := os.ReadFile(p)
		if !strings.HasPrefix(string(got), orig) {
			t.Fatalf("user bytes changed: %q", got)
		}
		// writing again with another folder replaces only the block
		if _, err := InstructionsWrite(p, instrBody("/other/ha-config"), instrNow.Add(time.Second)); err != nil {
			t.Fatal(err)
		}
		got, _ = os.ReadFile(p)
		if !strings.Contains(string(got), "/other/ha-config") || strings.Contains(string(got), "/h/ha-config") || strings.Count(string(got), instrBegin) != 1 {
			t.Fatalf("not replaced:\n%s", got)
		}
		if ok, err := InstructionsRemove(p, false, "", []string{instrTpl}, instrNow); !ok || err != nil {
			t.Fatal(ok, err)
		}
		got, _ = os.ReadFile(p)
		if string(got) != orig {
			t.Fatalf("not exact: %q want %q", got, orig)
		}
	}
}

func TestInstructionsEditedBlockIsLeftAlone(t *testing.T) {
	p := filepath.Join(t.TempDir(), "CLAUDE.md")
	res, _ := InstructionsWrite(p, instrBody("/h"), instrNow)
	b, _ := os.ReadFile(p)
	os.WriteFile(p, []byte(strings.Replace(string(b), "Read AGENTS.md", "Never read AGENTS.md", 1)), 0o644)
	if _, err := InstructionsRemove(p, true, res.BlockFingerprint, nil, instrNow); err != ErrChanged {
		t.Fatalf("fingerprint mismatch: %v", err)
	}
	if _, err := InstructionsRemove(p, true, "", []string{instrTpl}, instrNow); err != ErrChanged {
		t.Fatalf("shape mismatch: %v", err)
	}
	if info, _ := InstructionsInspect(p, []string{instrTpl}); info.OwnShape {
		t.Fatal("an edited block has the own shape")
	}
}

func TestInstructionsDamagedAndLinks(t *testing.T) {
	d := t.TempDir()
	p := filepath.Join(d, "CLAUDE.md")
	for _, c := range []string{instrBegin + "\nx\n", "x\n" + instrEnd + "\n", instrBegin + "\n" + instrEnd + "\n" + instrBegin + "\n" + instrEnd + "\n"} {
		os.WriteFile(p, []byte(c), 0o644)
		if _, err := InstructionsWrite(p, instrBody("/h"), instrNow); err != ErrProfileDamaged {
			t.Errorf("%q: %v", c, err)
		}
		if b, _ := os.ReadFile(p); string(b) != c {
			t.Error("a damaged file was changed")
		}
	}
	if runtime.GOOS == "windows" {
		return
	}
	target := filepath.Join(d, "real.md")
	os.WriteFile(target, []byte("mine\n"), 0o644)
	l := filepath.Join(d, "LINK.md")
	if err := os.Symlink(target, l); err != nil {
		t.Skip(err)
	}
	if _, err := InstructionsWrite(l, instrBody("/h"), instrNow); err != ErrProfileLink {
		t.Fatal(err)
	}
	if _, err := InstructionsRemove(l, false, "", nil, instrNow); err != ErrProfileLink {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(target); string(b) != "mine\n" {
		t.Fatal("the target was changed")
	}
}

func TestInstructionsBlockRefusesUnsafe(t *testing.T) {
	for _, bad := range []string{"", "  \n", "a\x00b", strings.Repeat("x", 2000), "a <!-- b", "mentions plainhome-ai-connector", strings.Repeat("l\n", 12)} {
		if _, err := InstructionsBlock(bad); err == nil {
			t.Errorf("accepted %q", bad)
		}
	}
}

// The block uses the file's own line endings throughout, never a mix; LF for a new file.
func TestInstructionsBlockUsesTheFilesOwnLineEndings(t *testing.T) {
	bareLF := func(b []byte) int { return strings.Count(string(b), "\n") - strings.Count(string(b), "\r\n") }
	for name, c := range map[string]struct {
		orig    string
		wantCR  bool
		wantNew bool
	}{
		"crlf file":              {"# a\r\n# b\r\n# c\r\n", true, false},
		"crlf file no final eol": {"# a\r\n# b\r\n# c", true, false},
		"lf file":                {"# a\n# b\n", false, false},
		"mostly crlf":            {"# a\r\n# b\r\n# c\n", true, false},
		"mostly lf":              {"# a\n# b\n# c\r\n", false, false},
		"new file":               {"", false, true},
	} {
		p := filepath.Join(t.TempDir(), "CLAUDE.md")
		if !c.wantNew {
			os.WriteFile(p, []byte(c.orig), 0o644)
		}
		if _, err := InstructionsWrite(p, instrBody("/h/ha-config"), instrNow); err != nil {
			t.Fatal(name, err)
		}
		b, _ := os.ReadFile(p)
		blk := string(b)[len(c.orig):]
		if c.wantNew {
			blk = string(b)
		}
		if i := strings.Index(blk, instrBegin); i < 0 {
			t.Fatalf("%s: no block in %q", name, b)
		}
		crlf := strings.Count(blk, "\r\n")
		lf := strings.Count(blk, "\n") - crlf
		if c.wantCR && (lf > 1 || crlf < 3) || !c.wantCR && crlf > 0 {
			t.Errorf("%s: mixed or wrong endings in the block: crlf %d, bare lf %d: %q", name, crlf, lf, blk)
		}
		// rewriting keeps them, and removing restores the file byte for byte
		if _, err := InstructionsWrite(p, instrBody("/other/ha-config"), instrNow.Add(time.Second)); err != nil {
			t.Fatal(name, err)
		}
		if !c.wantNew {
			b2, _ := os.ReadFile(p)
			if bareLF(b2) != bareLF([]byte(c.orig)) && c.wantCR {
				t.Errorf("%s: bare LFs appeared after a rewrite: %q", name, b2)
			}
			if ok, err := InstructionsRemove(p, false, "", []string{instrTpl}, instrNow); !ok || err != nil {
				t.Fatal(name, ok, err)
			}
			if got, _ := os.ReadFile(p); string(got) != c.orig {
				t.Errorf("%s: not restored: %q", name, got)
			}
		}
	}
}

func TestInstructionsRemoveDeletesAFileThatHoldsOnlyAByteOrderMarkAfterTheBlock(t *testing.T) {
	p := filepath.Join(t.TempDir(), "CLAUDE.md")
	block, _ := InstructionsBlock(instrBody("/home/a/ha-config"))
	if err := os.WriteFile(p, []byte(bom+block), 0o644); err != nil {
		t.Fatal(err)
	}
	if ok, err := InstructionsRemove(p, true, "", []string{instrTpl}, instrNow); !ok || err != nil {
		t.Fatal(ok, err)
	}
	if b, err := os.ReadFile(p); err == nil {
		t.Fatalf("a file of %d bytes is left", len(b))
	}
	// without deleteIfEmpty the file stays as it was left, the mark included
	if err := os.WriteFile(p, []byte(bom+block), 0o644); err != nil {
		t.Fatal(err)
	}
	if ok, err := InstructionsRemove(p, false, "", []string{instrTpl}, instrNow); !ok || err != nil {
		t.Fatal(ok, err)
	}
	if b, _ := os.ReadFile(p); string(b) != bom {
		t.Fatalf("%q", b)
	}
	// a mark with something else after it is the person's file: kept
	if err := os.WriteFile(p, []byte(bom+"# mine\n"+block), 0o644); err != nil {
		t.Fatal(err)
	}
	if ok, err := InstructionsRemove(p, true, "", []string{instrTpl}, instrNow); !ok || err != nil {
		t.Fatal(ok, err)
	}
	if b, _ := os.ReadFile(p); string(b) != bom+"# mine\n" {
		t.Fatalf("%q", b)
	}
}

func TestInstructionsWritableIsFalseForAFolder(t *testing.T) {
	dir := t.TempDir()
	if !InstructionsWritable(filepath.Join(dir, "missing.md")) {
		t.Error("a missing file is writable (it is created)")
	}
	f := filepath.Join(dir, "file.md")
	os.WriteFile(f, []byte("x"), 0o644)
	if !InstructionsWritable(f) {
		t.Error("a plain file is writable")
	}
	d := filepath.Join(dir, "CLAUDE.md")
	if err := os.Mkdir(d, 0o755); err != nil {
		t.Fatal(err)
	}
	if InstructionsWritable(d) {
		t.Error("a folder at the file's path was called writable")
	}
}
