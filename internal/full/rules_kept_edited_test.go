package full

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

// The owner's decision (2026-11-26): people must be able to change their house
// rules and keep them. An AGENTS.md the program wrote earlier (its fingerprint
// is recorded) that the person then edited is the person's file now: it is kept
// as it is AND it stays the file the assistants are told to read. The
// program's current rules are saved beside it as AGENTS.new.md, for comparison.
//
// Expected new name (the fixer adds it): a RulesAction value RulesKeepEdited.
// These tests do not name it, so they compile today; they assert that the
// decision is none of the four existing values and describe the behaviour.
// A file with no record (it was there before the program's first run, or an
// older build wrote it) keeps today's behaviour: RulesSideFile.
//
// The helper scripts (ws.py, ha_ssh.ps1) share fileDecide but are NOT part of
// this decision: a changed helper still gets RulesSideFile (see
// folderfile_test.go and engine TestFolderHelperChangedFileIsNeverOverwritten).

func keRead(t *testing.T, d, name string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(d, name))
	if err != nil {
		t.Fatalf("%s: %v", name, err)
	}
	return string(b)
}

func keIsKeptEdited(a RulesAction) bool {
	return a != RulesKeep && a != RulesAdd && a != RulesReplace && a != RulesSideFile
}

const (
	keWritten = "# rules the program wrote\n1. one\n"
	keEdited  = keWritten + "13. My own rule.\n"
	keCurrent = "# the program's current rules\n1. one\n"
)

func TestRulesEditedByThePersonAreKept(t *testing.T) {
	for _, tc := range []struct{ name, current string }{
		{"rules unchanged since", keWritten},
		{"newer rules since", keCurrent},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d := t.TempDir()
			os.WriteFile(filepath.Join(d, RulesName), []byte(keEdited), 0o644)
			rec := RulesFingerprint(keWritten)

			a, err := RulesPlan(d, tc.current, rec, nil)
			if err != nil || !keIsKeptEdited(a) {
				t.Fatalf("plan: %v %v (want the new value RulesKeepEdited)", a, err)
			}
			a, side, err := RulesApply(d, tc.current, rec, nil, true)
			if err != nil || !keIsKeptEdited(a) {
				t.Fatalf("apply: %v %v (want the new value RulesKeepEdited)", a, err)
			}
			if got := keRead(t, d, RulesName); got != keEdited {
				t.Fatalf("the person's AGENTS.md changed: %q", got)
			}
			if side != RulesSideName {
				t.Fatalf("side %q, want %q", side, RulesSideName)
			}
			if got := keRead(t, d, RulesSideName); got != tc.current {
				t.Fatalf("AGENTS.new.md %q, want the program's current rules", got)
			}
			// a second time, nothing changed: the same decision, no -2
			a2, side2, err := RulesApply(d, tc.current, rec, nil, true)
			if err != nil || a2 != a || side2 != RulesSideName {
				t.Fatalf("again: %v %q %v", a2, side2, err)
			}
			if _, err := os.Lstat(filepath.Join(d, "AGENTS.new-2.md")); err == nil {
				t.Fatal("AGENTS.new-2.md made")
			}
			if keRead(t, d, RulesName) != keEdited || keRead(t, d, RulesSideName) != tc.current {
				t.Fatal("files changed on the second run")
			}
		})
	}
}

// The control: a file the program has no record of keeps today's rule.
func TestRulesWithoutARecordStillGetASideFile(t *testing.T) {
	d := t.TempDir()
	os.WriteFile(filepath.Join(d, RulesName), []byte(keEdited), 0o644)
	a, side, err := RulesApply(d, keCurrent, "", nil, false)
	if err != nil || a != RulesSideFile || side != RulesSideName {
		t.Fatalf("%v %q %v", a, side, err)
	}
	if keRead(t, d, RulesName) != keEdited || keRead(t, d, RulesSideName) != keCurrent {
		t.Fatal("wrong files")
	}
}

// A link named AGENTS.md is never followed or replaced, even with a record.
func TestRulesLinkWithARecordIsNeverFollowed(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("links")
	}
	rec := RulesFingerprint(keWritten)
	t.Run("symlink", func(t *testing.T) {
		d := t.TempDir()
		target := filepath.Join(t.TempDir(), "real")
		os.WriteFile(target, []byte(keEdited), 0o644)
		if err := os.Symlink(target, filepath.Join(d, RulesName)); err != nil {
			t.Skip(err)
		}
		a, _, err := RulesApply(d, keCurrent, rec, nil, false)
		if err != nil || a != RulesSideFile {
			t.Fatalf("%v %v", a, err)
		}
		if b, _ := os.ReadFile(target); string(b) != keEdited {
			t.Fatal("written through the link")
		}
		if fi, err := os.Lstat(filepath.Join(d, RulesName)); err != nil || fi.Mode()&os.ModeSymlink == 0 {
			t.Fatal("the link was replaced")
		}
	})
	t.Run("hard link", func(t *testing.T) {
		d := t.TempDir()
		other := filepath.Join(t.TempDir(), "other")
		os.WriteFile(filepath.Join(d, RulesName), []byte(keEdited), 0o644)
		if err := os.Link(filepath.Join(d, RulesName), other); err != nil {
			t.Skip(err)
		}
		a, _, err := RulesApply(d, keCurrent, rec, nil, false)
		if err != nil || a != RulesSideFile {
			t.Fatalf("%v %v", a, err)
		}
		if b, _ := os.ReadFile(other); string(b) != keEdited {
			t.Fatal("written through the hard link")
		}
	})
}

// Review round (final-review.md, Minor 1): after a kept edit, the side file
// AGENTS.new.md that is byte-identical to an EARLIER text of the program (a known,
// shipped text, or the text whose fingerprint is recorded) is the program's own:
// it is replaced by the current text, and no AGENTS.new-2.md appears. An
// AGENTS.new.md the person edited is still never overwritten (then -2 is right).
func TestRulesSideFileOfAnEarlierTextIsReplaced(t *testing.T) {
	const v2 = "# the program's rules, version 2\n1. one\n"
	const v3 = "# the program's rules, version 3\n1. one\n"
	rec := RulesFingerprint(keWritten)
	for _, tc := range []struct {
		name, side string
		known      []string
	}{
		{"a known earlier text", v2, []string{v2}},
		{"a known earlier text with other line endings", "# the program's rules, version 2\r\n1. one\r\n", []string{v2}},
		{"the recorded text", keWritten, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d := t.TempDir()
			os.WriteFile(filepath.Join(d, RulesName), []byte(keEdited), 0o644)
			os.WriteFile(filepath.Join(d, RulesSideName), []byte(tc.side), 0o644)
			a, side, err := RulesApply(d, v3, rec, tc.known, false)
			if err != nil || !keIsKeptEdited(a) {
				t.Fatalf("%v %v", a, err)
			}
			if side != RulesSideName {
				t.Fatalf("side %q, want %q (the earlier text is the program's own)", side, RulesSideName)
			}
			if got := keRead(t, d, RulesSideName); got != v3 {
				t.Fatalf("AGENTS.new.md %q, want the current text", got)
			}
			if _, err := os.Lstat(filepath.Join(d, "AGENTS.new-2.md")); err == nil {
				t.Fatal("AGENTS.new-2.md made")
			}
			if keRead(t, d, RulesName) != keEdited {
				t.Fatal("the person's AGENTS.md changed")
			}
		})
	}
	t.Run("a side file the person edited is never overwritten", func(t *testing.T) {
		d := t.TempDir()
		mineSide := v2 + "my note\n"
		os.WriteFile(filepath.Join(d, RulesName), []byte(keEdited), 0o644)
		os.WriteFile(filepath.Join(d, RulesSideName), []byte(mineSide), 0o644)
		a, side, err := RulesApply(d, v3, rec, []string{v2}, false)
		if err != nil || !keIsKeptEdited(a) || side != "AGENTS.new-2.md" {
			t.Fatalf("%v %q %v", a, side, err)
		}
		if keRead(t, d, RulesSideName) != mineSide || keRead(t, d, "AGENTS.new-2.md") != v3 {
			t.Fatal("wrong files")
		}
	})
	t.Run("a side file that is a link is never written through", func(t *testing.T) {
		if runtime.GOOS == "windows" {
			t.Skip("links")
		}
		d := t.TempDir()
		target := filepath.Join(t.TempDir(), "elsewhere")
		os.WriteFile(target, []byte(v2), 0o644) // an earlier text, but behind a link
		os.WriteFile(filepath.Join(d, RulesName), []byte(keEdited), 0o644)
		if err := os.Symlink(target, filepath.Join(d, RulesSideName)); err != nil {
			t.Skip(err)
		}
		_, side, err := RulesApply(d, v3, rec, []string{v2}, false)
		if err != nil || side != "AGENTS.new-2.md" {
			t.Fatalf("%q %v", side, err)
		}
		if b, _ := os.ReadFile(target); string(b) != v2 {
			t.Fatal("written through the link")
		}
	})
}
