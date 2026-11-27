package main

import (
	"errors"
	"reflect"
	"testing"
)

type startCall struct {
	exe  string
	args []string
	env  []string
}

func TestDetachIfNeeded(t *testing.T) {
	cases := []struct {
		name       string
		goos       string
		hasConsole bool
		args       []string
		env        string
		want       bool
	}{
		{"mac from Finder", "darwin", false, nil, "", true},
		{"mac from Finder with state dir", "darwin", false, []string{"--state-dir", "/x"}, "", true},
		{"mac in a terminal", "darwin", true, nil, "", false},
		{"mac, no-browser", "darwin", false, []string{"--no-browser"}, "", false},
		{"mac, no-browser single dash", "darwin", false, []string{"-no-browser"}, "", false},
		{"mac, no-browser=true", "darwin", false, []string{"--no-browser=true"}, "", false},
		{"mac, no-browser=false still detaches", "darwin", false, []string{"--no-browser=false"}, "", true},
		{"mac, foreground", "darwin", false, []string{"--foreground"}, "", false},
		{"mac, the copy", "darwin", false, nil, "1", false},
		{"linux, no console", "linux", false, nil, "", false},
		{"windows, no console", "windows", false, nil, "", false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			defer func(old func(string) string) { getenvDetach = old }(getenvDetach)
			getenvDetach = func(k string) string {
				if k == detachedEnv {
					return c.env
				}
				return ""
			}
			var calls []startCall
			got, err := detachIfNeeded(c.goos, c.hasConsole, c.args, func(exe string, args, env []string) error {
				calls = append(calls, startCall{exe, args, env})
				return nil
			})
			if err != nil || got != c.want {
				t.Fatalf("got %v, %v want %v", got, err, c.want)
			}
			if c.want != (len(calls) == 1) {
				t.Fatalf("start called %d times", len(calls))
			}
			if c.want {
				if calls[0].exe == "" {
					t.Error("no executable")
				}
				if !reflect.DeepEqual(calls[0].args, c.args) {
					t.Errorf("args %q want %q", calls[0].args, c.args)
				}
				found := false
				for _, kv := range calls[0].env {
					if kv == detachedEnv+"=1" {
						found = true
					}
				}
				if !found {
					t.Error("the copy does not carry the marker, it could start a copy again")
				}
			}
		})
	}
}

func TestDetachFailedStartRunsInPlace(t *testing.T) {
	defer func(old func(string) string) { getenvDetach = old }(getenvDetach)
	getenvDetach = func(string) string { return "" }
	boom := errors.New("boom")
	got, err := detachIfNeeded("darwin", false, nil, func(string, []string, []string) error { return boom })
	if got || !errors.Is(err, boom) {
		t.Fatalf("got %v, %v", got, err)
	}
}

func TestDetachCopyNeverDetachesAgain(t *testing.T) {
	// what the parent hands the copy, fed back in as the copy's environment
	defer func(old func(string) string) { getenvDetach = old }(getenvDetach)
	getenvDetach = func(string) string { return "" }
	var env []string
	_, _ = detachIfNeeded("darwin", false, nil, func(_ string, _, e []string) error { env = e; return nil })
	getenvDetach = func(k string) string {
		for _, kv := range env {
			if len(kv) > len(k) && kv[:len(k)+1] == k+"=" {
				return kv[len(k)+1:]
			}
		}
		return ""
	}
	calls := 0
	got, _ := detachIfNeeded("darwin", false, nil, func(string, []string, []string) error { calls++; return nil })
	if got || calls != 0 {
		t.Fatal("the copy started a copy")
	}
}
