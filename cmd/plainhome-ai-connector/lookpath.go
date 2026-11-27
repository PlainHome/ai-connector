package main

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
)

// widePath: a program Finder starts gets PATH=/usr/bin:/bin:/usr/sbin:/sbin,
// so the assistants (Homebrew, npm, the vendors' own installers) are not on it.
// These fixed, well-known folders are looked at after the plain search. Never
// the current directory, never anything from the environment.
func widePath(goos, home string) []string {
	if goos != "darwin" && goos != "linux" {
		return nil
	}
	var out []string
	under := func(rel ...string) {
		if home != "" {
			out = append(out, filepath.Join(append([]string{home}, rel...)...))
		}
	}
	under(".local", "bin")
	under("bin")
	out = append(out, "/opt/homebrew/bin", "/usr/local/bin")
	under(".npm-global", "bin")
	if goos == "darwin" {
		under(".bun", "bin")
		under(".cargo", "bin")
		under(".claude", "local")
		out = append(out, "/Applications/Antigravity.app/Contents/Resources/app/bin")
	}
	return out
}

// lookPathWide is the plain search first, then each widePath folder for a
// regular executable file of that name. A name with a path separator is never
// joined to a folder.
func lookPathWide(goos, home string, plain func(string) (string, error), stat func(string) bool) func(string) (string, error) {
	rep := lookPathReport(goos, home, plain, stat)
	return func(name string) (string, error) {
		p, _, err := rep(name)
		return p, err
	}
}

// lookPathReport is lookPathWide that also says whether only the extra folders
// found it (so the plain search is not run a second time just to find out).
func lookPathReport(goos, home string, plain func(string) (string, error), stat func(string) bool) func(string) (string, bool, error) {
	dirs := widePath(goos, home)
	if len(dirs) == 0 {
		return func(name string) (string, bool, error) {
			p, err := plain(name)
			return p, false, err
		}
	}
	return func(name string) (string, bool, error) {
		if p, err := plain(name); err == nil {
			return p, false, nil
		}
		if name == "" || name == "." || name == ".." || strings.ContainsAny(name, `/\`) {
			return "", false, errors.New("not found")
		}
		for _, d := range dirs {
			if p := filepath.Join(d, name); stat(p) {
				return p, true, nil
			}
		}
		return "", false, errors.New("not found")
	}
}

// regularExecutable: a regular file (symlinks followed) that can be run and
// that, like its folder, nobody but its owner and group can change.
func regularExecutable(p string) bool {
	fi, err := os.Stat(p)
	if err != nil || !fi.Mode().IsRegular() || fi.Mode().Perm()&0o111 == 0 || fi.Mode().Perm()&0o002 != 0 {
		return false
	}
	di, err := os.Stat(filepath.Dir(p))
	return err == nil && (di.Mode().Perm()&0o002 == 0)
}
