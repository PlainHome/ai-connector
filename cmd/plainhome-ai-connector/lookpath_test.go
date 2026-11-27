package main

import (
	"errors"
	"os"
	"reflect"
	"testing"
)

func TestWidePath(t *testing.T) {
	mac := []string{"/Users/a/.local/bin", "/Users/a/bin", "/opt/homebrew/bin", "/usr/local/bin", "/Users/a/.npm-global/bin",
		"/Users/a/.bun/bin", "/Users/a/.cargo/bin", "/Users/a/.claude/local", "/Applications/Antigravity.app/Contents/Resources/app/bin"}
	if got := widePath("darwin", "/Users/a"); !reflect.DeepEqual(got, mac) {
		t.Errorf("darwin: %q", got)
	}
	lin := []string{"/home/a/.local/bin", "/home/a/bin", "/opt/homebrew/bin", "/usr/local/bin", "/home/a/.npm-global/bin"}
	if got := widePath("linux", "/home/a"); !reflect.DeepEqual(got, lin) {
		t.Errorf("linux: %q", got)
	}
	if got := widePath("windows", `C:\Users\a`); len(got) != 0 {
		t.Errorf("windows: %q", got)
	}
	// no home folder: only the fixed system folders
	if got := widePath("darwin", ""); !reflect.DeepEqual(got, []string{"/opt/homebrew/bin", "/usr/local/bin", "/Applications/Antigravity.app/Contents/Resources/app/bin"}) {
		t.Errorf("no home: %q", got)
	}
}

func TestLookPathWide(t *testing.T) {
	notFound := func(string) (string, error) { return "", errors.New("not found") }
	files := map[string]bool{}
	var statted []string
	stat := func(p string) bool { statted = append(statted, p); return files[p] }

	files["/opt/homebrew/bin/claude"] = true
	files["/usr/local/bin/claude"] = true
	files["/Users/a/.local/bin/codex"] = true
	lp := lookPathWide("darwin", "/Users/a", notFound, stat)
	if p, err := lp("claude"); err != nil || p != "/opt/homebrew/bin/claude" {
		t.Errorf("order: %q %v", p, err)
	}
	if p, err := lp("codex"); err != nil || p != "/Users/a/.local/bin/codex" {
		t.Errorf("home folder: %q %v", p, err)
	}
	if _, err := lp("nothing"); err == nil {
		t.Error("found a program that is not there")
	}

	// the plain search wins and nothing else is looked at
	statted = nil
	plain := func(n string) (string, error) { return "/usr/bin/" + n, nil }
	lp = lookPathWide("darwin", "/Users/a", plain, stat)
	if p, err := lp("claude"); err != nil || p != "/usr/bin/claude" || len(statted) != 0 {
		t.Errorf("plain: %q %v %q", p, err, statted)
	}

	// Windows is unchanged: the plain function itself
	statted = nil
	lp = lookPathWide("windows", `C:\u`, notFound, stat)
	if _, err := lp("claude"); err == nil || len(statted) != 0 {
		t.Errorf("windows looked wider: %q %v", statted, err)
	}

	// a name with a separator is never joined to a folder
	statted = nil
	lp = lookPathWide("darwin", "/Users/a", notFound, func(p string) bool { statted = append(statted, p); return true })
	for _, n := range []string{"../../tmp/evil", "sub/claude", "/bin/sh", `a\b`, "", ".", ".."} {
		if p, err := lp(n); err == nil {
			t.Errorf("%q accepted: %q", n, p)
		}
	}
	if len(statted) != 0 {
		t.Errorf("looked at %q", statted)
	}
}

func TestRegularExecutable(t *testing.T) {
	dir := t.TempDir()
	if regularExecutable(dir) {
		t.Error("a folder counts")
	}
	if regularExecutable(dir + "/missing") {
		t.Error("a missing file counts")
	}
	mk := func(name string, mode uint32) string {
		p := dir + "/" + name
		if err := writeMode(p, mode); err != nil {
			t.Fatal(err)
		}
		return p
	}
	if !regularExecutable(mk("ok", 0o755)) {
		t.Error("an executable does not count")
	}
	if regularExecutable(mk("noexec", 0o644)) {
		t.Error("a file without the executable bit counts")
	}
	if regularExecutable(mk("ww", 0o777)) {
		t.Error("a world-writable file counts")
	}
}

func writeMode(p string, mode uint32) error {
	if err := os.WriteFile(p, []byte("#!/bin/sh\n"), 0o600); err != nil {
		return err
	}
	return os.Chmod(p, os.FileMode(mode))
}

func TestLookPathReportSaysWhoFound(t *testing.T) {
	notFound := func(string) (string, error) { return "", errors.New("not found") }
	plainHit := func(n string) (string, error) { return "/usr/bin/" + n, nil }
	stat := func(p string) bool { return p == "/opt/homebrew/bin/claude" }
	if p, wide, err := lookPathReport("darwin", "/Users/a", plainHit, stat)("claude"); err != nil || wide || p != "/usr/bin/claude" {
		t.Errorf("plain: %q %v %v", p, wide, err)
	}
	if p, wide, err := lookPathReport("darwin", "/Users/a", notFound, stat)("claude"); err != nil || !wide || p != "/opt/homebrew/bin/claude" {
		t.Errorf("wide: %q %v %v", p, wide, err)
	}
	if _, wide, err := lookPathReport("darwin", "/Users/a", notFound, stat)("zzz"); err == nil || wide {
		t.Errorf("nothing: %v %v", wide, err)
	}
	if _, wide, err := lookPathReport("windows", `C:\u`, plainHit, stat)("claude"); err != nil || wide {
		t.Errorf("windows: %v %v", wide, err)
	}
}
