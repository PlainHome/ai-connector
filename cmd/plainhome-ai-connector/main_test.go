package main

import (
	"bufio"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"syscall"
	"testing"
	"time"
)

func TestResolveDirs(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "afile")
	if err := os.WriteFile(file, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(dir, "home"), 0o700); err != nil {
		t.Fatal(err)
	}
	wd, _ := os.Getwd()
	defer os.Chdir(wd)
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	st, home, err := resolveDirs("state", true, "home", true)
	if err != nil {
		t.Fatal(err)
	}
	if !filepath.IsAbs(st) || !filepath.IsAbs(home) {
		t.Fatalf("not absolute: %q %q", st, home)
	}
	for name, c := range map[string][2]string{
		"empty home":   {"state", ""},
		"missing home": {"state", "nope"},
		"file as home": {"state", "afile"},
		"empty state":  {"", "home"},
	} {
		_, _, err := resolveDirs(c[0], true, c[1], true)
		if err == nil {
			t.Errorf("%s: no error", name)
		}
	}
}

func TestServeBadHomeFailsBeforeAnything(t *testing.T) {
	if err := serve([]string{"--no-browser", "--home", "/definitely/not/here"}, testRep()); err == nil {
		t.Fatal("no error for a missing --home")
	}
	if err := serve([]string{"--home", ""}, testRep()); err == nil {
		t.Fatal("no error for an empty --home")
	}
}

func TestHelpIsNotAnError(t *testing.T) {
	for _, a := range [][]string{{"-h"}, {"--help"}} {
		if err := serve(a, testRep()); err != nil {
			t.Errorf("%v: %v", a, err)
		}
	}
}

// A closed terminal window (SIGHUP) must run the quit sequence and exit 0.
func TestSighupQuitsCleanly(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("no SIGHUP on Windows; its console close arrives as SIGTERM")
	}
	goBin, err := exec.LookPath("go")
	if err != nil {
		t.Skip("go not on PATH")
	}
	tmp := t.TempDir()
	bin := filepath.Join(tmp, "has")
	if out, err := exec.Command(goBin, "build", "-o", bin, ".").CombinedOutput(); err != nil {
		t.Fatalf("build: %v\n%s", err, out)
	}
	home := filepath.Join(tmp, "home")
	if err := os.Mkdir(home, 0o700); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(bin, "serve", "--no-browser", "--no-discovery", "--state-dir", filepath.Join(tmp, "st"), "--home", home)
	out, _ := cmd.StdoutPipe()
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer cmd.Process.Kill()
	if _, err := bufio.NewReader(out).ReadString('\n'); err != nil {
		t.Fatalf("no start line: %v", err)
	}
	if err := cmd.Process.Signal(syscall.SIGHUP); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("exit: %v", err)
		}
	case <-time.After(15 * time.Second):
		t.Fatal("SIGHUP did not stop the program")
	}
}

func testRep() *reporter { return &reporter{texts: map[string]string{}, errw: io.Discard} }

// E2: Finder's -psn_ argument never reaches the flag parser or the detached copy.
func TestE2DropPsnArgs(t *testing.T) {
	cases := []struct{ in, want []string }{
		{[]string{"-psn_0_12345"}, []string{}},
		{[]string{"-psn_0_1", "--no-browser"}, []string{"--no-browser"}},
		{[]string{"serve", "-psn_0_1", "--foreground"}, []string{"serve", "--foreground"}},
		{[]string{"--no-browser", "x-psn_"}, []string{"--no-browser", "x-psn_"}},
		{nil, []string{}},
	}
	for _, c := range cases {
		got := dropPsnArgs(c.in)
		if len(got) != len(c.want) {
			t.Fatalf("%v: got %v want %v", c.in, got, c.want)
		}
		for i := range got {
			if got[i] != c.want[i] {
				t.Fatalf("%v: got %v want %v", c.in, got, c.want)
			}
		}
	}
}
