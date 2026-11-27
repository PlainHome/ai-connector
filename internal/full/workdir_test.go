package full

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestWorkdirState(t *testing.T) {
	base := t.TempDir()
	if s, err := WorkdirState(filepath.Join(base, "none")); err != nil || s != DirAbsent {
		t.Fatal(s, err)
	}
	e := filepath.Join(base, "empty")
	os.Mkdir(e, 0o755)
	if s, err := WorkdirState(e); err != nil || s != DirEmpty {
		t.Fatal(s, err)
	}
	os.WriteFile(filepath.Join(e, ".DS_Store"), nil, 0o644)
	if s, err := WorkdirState(e); err != nil || s != DirInUse {
		t.Fatal(s, err)
	}
	f := filepath.Join(base, "file")
	os.WriteFile(f, nil, 0o644)
	if s, _ := WorkdirState(f); s != DirInUse {
		t.Fatal("a file is not a free folder")
	}
	if runtime.GOOS != "windows" {
		emptyTarget := filepath.Join(base, "et")
		os.Mkdir(emptyTarget, 0o755)
		l := filepath.Join(base, "lnk")
		os.Symlink(emptyTarget, l)
		if s, _ := WorkdirState(l); s != DirInUse {
			t.Fatal("a link to an empty folder is not ours to fill")
		}
	}
}

func TestWriteGitignore(t *testing.T) {
	d := t.TempDir()
	if err := WriteGitignore(d); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(filepath.Join(d, ".gitignore"))
	want := []string{".storage/", ".ssh/", "secrets.yaml", "*.db*", "*.log*", "deps/", "tts/", "backups/", ".cloud/", "zigbee2mqtt/log/", ".ha_run.lock"} // the guide's list, plus Home Assistant's own lock file
	if strings.Join(strings.Fields(string(b)), ",") != strings.Join(want, ",") {
		t.Fatalf("%q", b)
	}
	if err := WriteGitignore(d); !errors.Is(err, ErrExists) {
		t.Fatalf("second: %v", err)
	}
}

func TestWriteRules(t *testing.T) {
	d := t.TempDir()
	if err := WriteRules(d, "rules", true); err != nil {
		t.Fatal(err)
	}
	a, _ := os.ReadFile(filepath.Join(d, "AGENTS.md"))
	c, _ := os.ReadFile(filepath.Join(d, "CLAUDE.md"))
	if string(a) != "rules\n" || string(c) != "@AGENTS.md\n" {
		t.Fatalf("%q %q", a, c)
	}
	if err := WriteRules(d, "other", false); !errors.Is(err, ErrExists) {
		t.Fatalf("overwrite: %v", err)
	}
	if b, _ := os.ReadFile(filepath.Join(d, "AGENTS.md")); string(b) != "rules\n" {
		t.Fatal("overwritten")
	}
	// without Claude: no CLAUDE.md
	d2 := t.TempDir()
	if err := WriteRules(d2, "x\n", false); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(d2, "CLAUDE.md")); err == nil {
		t.Fatal("CLAUDE.md written")
	}
	// CLAUDE.md in the way: nothing is written
	d3 := t.TempDir()
	os.WriteFile(filepath.Join(d3, "CLAUDE.md"), []byte("mine"), 0o644)
	if err := WriteRules(d3, "x", true); !errors.Is(err, ErrExists) {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(d3, "AGENTS.md")); err == nil {
		t.Fatal("AGENTS.md left behind")
	}
}

func git(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	cmd.Env = append(os.Environ(), "GIT_CONFIG_NOSYSTEM=1")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v: %s", args, err, out)
	}
	return string(out)
}

func TestGitCommitNoIdentity(t *testing.T) {
	gp, err := exec.LookPath("git")
	if err != nil {
		t.Skip("git not on PATH")
	}
	home := t.TempDir() // empty: no global configuration
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, "xdg"))
	t.Setenv("GIT_CONFIG_GLOBAL", filepath.Join(home, "none"))
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	for _, k := range []string{"GIT_AUTHOR_NAME", "GIT_AUTHOR_EMAIL", "GIT_COMMITTER_NAME", "GIT_COMMITTER_EMAIL", "EMAIL"} {
		t.Setenv(k, "")
		os.Unsetenv(k)
	}
	d := t.TempDir()
	os.WriteFile(filepath.Join(d, "configuration.yaml"), []byte("a: 1\n"), 0o644)
	os.Mkdir(filepath.Join(d, ".storage"), 0o755)
	os.WriteFile(filepath.Join(d, ".storage", "auth"), []byte("secret"), 0o644)
	WriteGitignore(d)
	WriteRules(d, "r", true)
	if err := GitCommit(context.Background(), gp, d, "Starting point from Home Assistant"); err != nil {
		t.Fatal(err)
	}
	if n := strings.TrimSpace(git(t, d, "rev-list", "--count", "HEAD")); n != "1" {
		t.Fatalf("commits %s", n)
	}
	if s := git(t, d, "status", "--porcelain"); s != "" {
		t.Fatalf("not clean: %s", s)
	}
	if b := strings.TrimSpace(git(t, d, "branch", "--show-current")); b != "main" {
		t.Fatalf("branch %s", b)
	}
	files := git(t, d, "ls-files")
	if strings.Contains(files, ".storage") || !strings.Contains(files, "configuration.yaml") || !strings.Contains(files, "CLAUDE.md") {
		t.Fatalf("tracked: %s", files)
	}
	if _, err := os.Stat(filepath.Join(home, ".gitconfig")); err == nil {
		t.Fatal("a global git configuration was written")
	}
	if ents, _ := os.ReadDir(home); len(ents) != 0 {
		t.Fatalf("home touched: %v", ents)
	}
}

func TestGitCommitKeepsConfiguredIdentity(t *testing.T) {
	gp, err := exec.LookPath("git")
	if err != nil {
		t.Skip("git not on PATH")
	}
	home := t.TempDir()
	cfg := filepath.Join(home, "gc")
	os.WriteFile(cfg, []byte("[user]\n\tname = Some One\n\temail = some@example.org\n"), 0o644)
	t.Setenv("GIT_CONFIG_GLOBAL", cfg)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	d := t.TempDir()
	os.WriteFile(filepath.Join(d, "a"), []byte("1"), 0o644)
	if err := GitCommit(context.Background(), gp, d, "m"); err != nil {
		t.Fatal(err)
	}
	if a := strings.TrimSpace(git(t, d, "log", "-1", "--format=%an <%ae>")); a != "Some One <some@example.org>" {
		t.Fatalf("author %s", a)
	}
}

func TestGitArgsPinHooksAndFsmonitor(t *testing.T) {
	a := gitArgs("/d", "/empty", "commit", "-c", "user.name=x")
	want := []string{"-C", "/d", "-c", "core.hooksPath=/empty", "-c", "core.fsmonitor=false", "commit", "-c", "user.name=x"}
	if strings.Join(a, "\x00") != strings.Join(want, "\x00") {
		t.Fatalf("%v", a)
	}
}

func TestGitCommitRefusesExistingGitDir(t *testing.T) {
	gp, err := exec.LookPath("git")
	if err != nil {
		t.Skip("git not on PATH")
	}
	d := t.TempDir()
	os.MkdirAll(filepath.Join(d, ".git", "hooks"), 0o755)
	marker := filepath.Join(t.TempDir(), "ran")
	os.WriteFile(filepath.Join(d, ".git", "hooks", "post-commit"), []byte("#!/bin/sh\ntouch "+marker+"\n"), 0o755)
	os.WriteFile(filepath.Join(d, "a"), []byte("1"), 0o644)
	if err := GitCommit(context.Background(), gp, d, "m"); err == nil {
		t.Fatal("accepted")
	}
	if _, err := os.Stat(marker); err == nil {
		t.Fatal("hook ran")
	}
	if _, err := os.Stat(filepath.Join(d, ".git", "HEAD")); err == nil {
		t.Fatal("init ran")
	}
	// a link named .git is refused too
	if runtime.GOOS != "windows" {
		d2 := t.TempDir()
		os.Symlink(d, filepath.Join(d2, ".git"))
		if err := GitCommit(context.Background(), gp, d2, "m"); err == nil {
			t.Fatal("link accepted")
		}
	}
}

func TestGitCommitIgnoresHooksFromTemplate(t *testing.T) {
	gp, err := exec.LookPath("git")
	if err != nil || runtime.GOOS == "windows" {
		t.Skip("git or POSIX shell missing")
	}
	tpl := t.TempDir()
	marker := filepath.Join(t.TempDir(), "ran")
	os.MkdirAll(filepath.Join(tpl, "hooks"), 0o755)
	for _, h := range []string{"post-commit", "pre-commit", "commit-msg", "post-checkout", "reference-transaction"} {
		os.WriteFile(filepath.Join(tpl, "hooks", h), []byte("#!/bin/sh\ntouch "+marker+"\n"), 0o755)
	}
	os.WriteFile(filepath.Join(tpl, "config"), []byte("[core]\n\tfsmonitor = /bin/false\n"), 0o644)
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("GIT_CONFIG_GLOBAL", filepath.Join(home, "none"))
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	t.Setenv("GIT_TEMPLATE_DIR", tpl)
	d := t.TempDir()
	os.WriteFile(filepath.Join(d, "a"), []byte("1"), 0o644)
	if err := GitCommit(context.Background(), gp, d, "m"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(marker); err == nil {
		t.Fatal("a hook from the template ran")
	}
	if b, _ := os.ReadFile(filepath.Join(d, ".git", "config")); strings.Contains(string(b), "fsmonitor") {
		t.Fatal("the template's config was used")
	}
}

// Fix round 1 item 6: a fetched configuration with its own .gitignore still
// gets the program's list through .git/info/exclude; the fetched file is not
// touched.
func TestGitCommitAppliesProgramListOverOwnGitignore(t *testing.T) {
	gp, err := exec.LookPath("git")
	if err != nil {
		t.Skip("git not on PATH")
	}
	d := t.TempDir()
	own := "node_modules/\n"
	os.WriteFile(filepath.Join(d, ".gitignore"), []byte(own), 0o644)
	os.WriteFile(filepath.Join(d, "secrets.yaml"), []byte("pw: x\n"), 0o600)
	os.WriteFile(filepath.Join(d, "configuration.yaml"), []byte("a: 1\n"), 0o644)
	if err := WriteGitignore(d); !errors.Is(err, ErrExists) {
		t.Fatalf("WriteGitignore over an own file: %v", err)
	}
	if err := GitCommit(context.Background(), gp, d, "start"); err != nil {
		t.Fatal(err)
	}
	files := git(t, d, "ls-files")
	if strings.Contains(files, "secrets.yaml") || !strings.Contains(files, "configuration.yaml") {
		t.Fatalf("tracked: %s", files)
	}
	if b, _ := os.ReadFile(filepath.Join(d, ".gitignore")); string(b) != own {
		t.Fatalf("the fetched .gitignore was changed: %q", b)
	}
}

func TestRulesApply(t *testing.T) {
	const newText = "new rules\n"
	oldFP := RulesFingerprint("old rules")
	write := func(d, name, c string) { os.WriteFile(filepath.Join(d, name), []byte(c), 0o644) }
	read := func(d, name string) string { b, _ := os.ReadFile(filepath.Join(d, name)); return string(b) }

	t.Run("unchanged file of ours is replaced", func(t *testing.T) {
		d := t.TempDir()
		write(d, "AGENTS.md", "old rules\n")
		if a, _ := RulesPlan(d, newText, oldFP, nil); a != RulesReplace {
			t.Fatal(a)
		}
		if a, _, err := RulesApply(d, newText, oldFP, nil, true); a != RulesReplace || err != nil {
			t.Fatal(a, err)
		}
		if read(d, "AGENTS.md") != newText || read(d, "CLAUDE.md") != "@AGENTS.md\n" {
			t.Fatal("not written")
		}
		if _, err := os.Stat(filepath.Join(d, RulesSideName)); err == nil {
			t.Fatal("side file made")
		}
	})
	t.Run("a changed file is never overwritten", func(t *testing.T) {
		d := t.TempDir()
		write(d, "AGENTS.md", "old rules\nmy own line\n")
		// changed 2026-11-26 (owner's decision): a file of ours the person edited is
		// kept as the person's rules (RulesKeepEdited), no longer RulesSideFile; the
		// side file is still written
		if a, _, err := RulesApply(d, newText, oldFP, nil, false); a != RulesKeepEdited || err != nil {
			t.Fatal(a, err)
		}
		if read(d, "AGENTS.md") != "old rules\nmy own line\n" || read(d, RulesSideName) != newText {
			t.Fatal("wrong files")
		}
	})
	t.Run("no fingerprint recorded: never replaced", func(t *testing.T) {
		d := t.TempDir()
		write(d, "AGENTS.md", "old rules\n")
		if a, _, err := RulesApply(d, newText, "", nil, false); a != RulesSideFile || err != nil {
			t.Fatal(a, err)
		}
		if read(d, "AGENTS.md") != "old rules\n" {
			t.Fatal("overwritten")
		}
	})
	t.Run("current text: nothing", func(t *testing.T) {
		d := t.TempDir()
		write(d, "AGENTS.md", newText)
		if a, _, err := RulesApply(d, newText, "", nil, true); a != RulesKeep || err != nil {
			t.Fatal(a, err)
		}
		if _, err := os.Stat(filepath.Join(d, "CLAUDE.md")); err == nil {
			t.Fatal("touched")
		}
	})
	t.Run("missing file is added", func(t *testing.T) {
		d := t.TempDir()
		if a, _, err := RulesApply(d, "new rules", "", nil, false); a != RulesAdd || err != nil || read(d, "AGENTS.md") != newText {
			t.Fatal(a, err)
		}
	})
	t.Run("a file named AGENTS.new.md that is not ours is never overwritten", func(t *testing.T) {
		d := t.TempDir()
		write(d, "AGENTS.md", "mine\n")
		write(d, RulesSideName, "the person's own notes\n")
		a, side, err := RulesApply(d, newText, "", nil, false)
		if err != nil || a != RulesSideFile || side != "AGENTS.new-2.md" {
			t.Fatal(a, side, err)
		}
		if read(d, RulesSideName) != "the person's own notes\n" || read(d, "AGENTS.new-2.md") != newText || read(d, "AGENTS.md") != "mine\n" {
			t.Fatal("wrong files")
		}
		// again: the identical file is found, no -3
		if _, side, err := RulesApply(d, newText, "", nil, false); err != nil || side != "AGENTS.new-2.md" {
			t.Fatal(side, err)
		}
		if _, err := os.Stat(filepath.Join(d, "AGENTS.new-3.md")); err == nil {
			t.Fatal("-3 made")
		}
	})
	t.Run("a link named AGENTS.new.md is never written through", func(t *testing.T) {
		if runtime.GOOS == "windows" {
			t.Skip("links")
		}
		d := t.TempDir()
		target := filepath.Join(t.TempDir(), "elsewhere")
		os.WriteFile(target, []byte(newText), 0o644) // even identical: a link is not shown to be ours
		os.Symlink(target, filepath.Join(d, RulesSideName))
		write(d, "AGENTS.md", "mine\n")
		_, side, err := RulesApply(d, newText, "", nil, false)
		if err != nil || side != "AGENTS.new-2.md" || read(d, "AGENTS.new-2.md") != newText {
			t.Fatal(side, err)
		}
	})
	t.Run("AGENTS.md as a link gets a side file", func(t *testing.T) {
		if runtime.GOOS == "windows" {
			t.Skip("links")
		}
		d := t.TempDir()
		target := filepath.Join(t.TempDir(), "real")
		os.WriteFile(target, []byte("old rules\n"), 0o644)
		os.Symlink(target, filepath.Join(d, "AGENTS.md"))
		a, _, err := RulesApply(d, newText, oldFP, nil, false)
		if err != nil || a != RulesSideFile {
			t.Fatal(a, err)
		}
		if b, _ := os.ReadFile(target); string(b) != "old rules\n" {
			t.Fatal("written through the link")
		}
	})
	t.Run("the earlier text with Windows line endings is the program's own", func(t *testing.T) {
		d := t.TempDir()
		write(d, "AGENTS.md", "old rules\r\nline\r\n")
		a, _, err := RulesApply(d, newText, "", []string{"old rules\nline\n"}, false)
		if err != nil || a != RulesReplace || read(d, "AGENTS.md") != newText {
			t.Fatal(a, err)
		}
	})
	t.Run("a known earlier text is replaced; one changed character is not", func(t *testing.T) {
		known := []string{"earlier rules for /f\n"}
		d := t.TempDir()
		write(d, "AGENTS.md", "earlier rules for /f\n")
		if a, _, err := RulesApply(d, newText, "", known, false); err != nil || a != RulesReplace || read(d, "AGENTS.md") != newText {
			t.Fatal(a, err)
		}
		d2 := t.TempDir()
		write(d2, "AGENTS.md", "earlier rules for /g\n")
		if a, side, err := RulesApply(d2, newText, "", known, false); err != nil || a != RulesSideFile || side != RulesSideName || read(d2, "AGENTS.md") != "earlier rules for /g\n" {
			t.Fatal(a, side, err)
		}
	})
}
