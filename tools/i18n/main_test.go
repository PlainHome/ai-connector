package main

import (
	"os"
	"path/filepath"
	"testing"
)

func write(t *testing.T, dir, name, body string) {
	t.Helper()
	p := filepath.Join(dir, name)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func runIn(t *testing.T, dir string, args ...string) int {
	t.Helper()
	out, err := os.CreateTemp(t.TempDir(), "out")
	if err != nil {
		t.Fatal(err)
	}
	defer out.Close()
	return run(append([]string{args[0], "-dir", dir}, args[1:]...), out, out)
}

// A gate that has never refused anything is not a gate: make it refuse.
func TestCheckRefusesExtraKeysAndPlaceholderMismatchesButNotOutOfDate(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, "languages.json", `[{"code":"en","name":"English"},{"code":"xx","name":"Xish"}]`)
	write(t, dir, "locales/en/a.json", `{"a":"A {n}","b":"B"}`)
	write(t, dir, "locales/xx/a.json", `{"a":"Ax {n}","b":"Bx"}`)
	if code := runIn(t, dir, "stamp", "-all", "xx"); code != 0 {
		t.Fatalf("stamp: %d", code)
	}
	if code := runIn(t, dir, "check"); code != 0 {
		t.Fatalf("a complete, current language: check exits %d", code)
	}
	// English changes: out of date. A language that ships must be current: check fails, status does not.
	write(t, dir, "locales/en/a.json", `{"a":"A {n}","b":"B changed"}`)
	if code := runIn(t, dir, "check"); code == 0 {
		t.Fatal("an out-of-date key must fail the strict check")
	}
	if code := runIn(t, dir, "status"); code != 0 {
		t.Fatal("status only lists")
	}
	if code := runIn(t, dir, "stamp", "xx"); code == 0 {
		t.Fatal("stamp without -all or -keys must refuse")
	}
	if code := runIn(t, dir, "stamp", "-keys", "b", "xx"); code != 0 {
		t.Fatal("stamp -keys must work")
	}
	if code := runIn(t, dir, "check"); code != 0 {
		t.Fatal("current again: check passes")
	}
	// A placeholder that differs fails.
	write(t, dir, "locales/xx/a.json", `{"a":"Ax","b":"Bx"}`)
	if code := runIn(t, dir, "check"); code == 0 {
		t.Fatal("a placeholder mismatch must fail the check")
	}
	// An extra key fails.
	if code := runIn(t, dir, "stamp", "-all", "xx"); code != 0 {
		t.Fatal("stamp")
	}
	write(t, dir, "locales/xx/a.json", `{"a":"Ax {n}","b":"Bx","zzz":"extra"}`)
	if code := runIn(t, dir, "check"); code == 0 {
		t.Fatal("an extra key must fail the check")
	}
	if code := runIn(t, dir, "status"); code != 0 {
		t.Fatal("status never fails on content")
	}
	// A missing key fails, a folder without meta.json fails, an undeclared folder fails.
	write(t, dir, "locales/xx/a.json", `{"a":"Ax {n}"}`)
	if code := runIn(t, dir, "check"); code == 0 {
		t.Fatal("a missing key must fail the strict check")
	}
	write(t, dir, "locales/xx/a.json", `{"a":"Ax {n}","b":"Bx"}`)
	if err := os.Remove(filepath.Join(dir, "locales/xx/meta.json")); err != nil {
		t.Fatal(err)
	}
	if code := runIn(t, dir, "check"); code == 0 {
		t.Fatal("a folder without meta.json must fail the strict check")
	}
	if code := runIn(t, dir, "stamp", "-all", "xx"); code != 0 {
		t.Fatal("stamp")
	}
	write(t, dir, "locales/yy/a.json", `{"a":"x"}`)
	if code := runIn(t, dir, "check"); code == 0 {
		t.Fatal("a language folder that is not declared must fail the strict check")
	}
}
