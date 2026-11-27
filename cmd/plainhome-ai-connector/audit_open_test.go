package main

import (
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"
)

// zombieChildren counts the children of this process that have ended and not been waited for.
func zombieChildren(t *testing.T) int {
	t.Helper()
	ents, err := os.ReadDir("/proc")
	if err != nil {
		t.Skip("no /proc")
	}
	me := os.Getpid()
	n := 0
	for _, e := range ents {
		if _, err := strconv.Atoi(e.Name()); err != nil {
			continue
		}
		b, err := os.ReadFile("/proc/" + e.Name() + "/stat")
		if err != nil {
			continue
		}
		s := string(b)
		i := strings.LastIndex(s, ")")
		if i < 0 {
			continue
		}
		f := strings.Fields(s[i+1:]) // state, ppid, ...
		if len(f) < 2 {
			continue
		}
		if ppid, _ := strconv.Atoi(f[1]); ppid == me && f[0] == "Z" {
			n++
		}
	}
	return n
}

// Audit MED-05: the program that opens the browser is started and never waited for,
// so on Linux and macOS it stays in the process table as a zombie until this program ends.
// Linux only; the same code runs on macOS.
func TestOpenBrowserDoesNotLeaveAZombie(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("reads /proc")
	}
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "xdg-open"), []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	before := zombieChildren(t)
	if err := openBrowser("http://127.0.0.1:1/"); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(3 * time.Second)
	for {
		if zombieChildren(t) <= before {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("the finished helper program is still a zombie child (%d before the call, %d now)", before, zombieChildren(t))
		}
		time.Sleep(50 * time.Millisecond)
	}
}

// Guard: a helper program that cannot be started is still reported.
func TestOpenBrowserReportsAMissingHelper(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("xdg-open is the Linux helper")
	}
	t.Setenv("PATH", t.TempDir())
	if err := openBrowser("http://127.0.0.1:1/"); err == nil {
		t.Fatal("no error although there is no helper program")
	}
}
