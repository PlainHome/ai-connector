package assistants

import (
	"errors"
	"path/filepath"
	"sort"
	"strings"
)

// ErrAppNotFound means the desktop app of the assistant was not found, or this
// system has no way to start it from here.
var ErrAppNotFound = errors.New("the app was not found")

// Launch is what starting an assistant's app means on this system. It comes
// from a fixed table keyed by the assistant id and the app found on disk;
// nothing in it comes from the wizard.
type Launch struct {
	// AUMID is the Windows application id of a Store package: the shell opens
	// shell:AppsFolder\<AUMID>. It is set only when the package folder under
	// %LOCALAPPDATA%\Packages exists.
	AUMID string
	// Exe is the full path of the executable of a Windows app that is not a
	// Store package (it exists when this is set); started by that path.
	Exe string
	// MacApp is the bundle path on macOS, started with open -a.
	MacApp string
}

// Windows application ids, measured on a Windows 11 machine on 2026-11-23 for
// Claude (per-user installer), ChatGPT/Codex and Antigravity. The Claude Store
// id is from installer logs in public bug reports (not verified here).
const (
	aumidClaudeStore = "Claude_" + claudeStoreFamily + "!Claude"
	aumidCodex       = "OpenAI.Codex_" + codexFamily + "!App"
)

// AppLaunch says how to start id's desktop app, or false when it is not
// found. Windows with both a Store and an installer copy of Claude: the
// installer's.
func AppLaunch(env Env, id string) (Launch, bool) {
	switch env.GOOS {
	case "windows":
		local := getenv(env, "LOCALAPPDATA")
		if local == "" || !isAbs("windows", local) {
			local = underHome(env, "AppData", "Local")
		}
		if local == "" {
			return Launch{}, false
		}
		switch id {
		case ClaudeCode:
			if exe := lastMatch(env, join(env, local, "AnthropicClaude", "app-*", "claude.exe")); exe != "" {
				return Launch{Exe: exe}, true
			}
			if anyExists(env, []string{join(env, local, "Packages", "Claude_"+claudeStoreFamily)}) {
				return Launch{AUMID: aumidClaudeStore}, true
			}
		case Codex:
			// Only the package folder under Packages proves the Store app
			// can be started by its id (a WindowsApps folder alone does not).
			if anyExists(env, []string{join(env, local, "Packages", "OpenAI.Codex_"+codexFamily)}) {
				return Launch{AUMID: aumidCodex}, true
			}
		case Antigravity:
			if exe := lastMatch(env, join(env, local, "Programs", "antigravity", "Antigravity.exe")); exe != "" {
				return Launch{Exe: exe}, true
			}
		}
	case "darwin":
		for _, p := range appPaths(env, id) {
			if anyExists(env, []string{p}) {
				return Launch{MacApp: p}, true
			}
		}
	}
	return Launch{}, false
}

// StartApp starts the desktop app of assistant id. It never takes anything
// from the caller but the id.
func StartApp(env Env, id string) error {
	l, ok := AppLaunch(env, id)
	if !ok {
		return ErrAppNotFound
	}
	return startLaunch(l)
}

// lastMatch is the last (highest) path that matches pattern, or "".
func lastMatch(env Env, pattern string) string {
	glob := env.Glob
	if glob == nil {
		glob = filepath.Glob
	}
	m, err := glob(pattern)
	if err != nil || len(m) == 0 {
		return ""
	}
	sort.Slice(m, func(i, j int) bool { return naturalLess(m[i], m[j]) })
	return m[len(m)-1]
}

// naturalLess compares two paths so that runs of digits compare as numbers:
// app-6.28899 comes after app-6.9999 (plain text order puts it before).
func naturalLess(a, b string) bool {
	for a != "" && b != "" {
		da, db := digitRun(a), digitRun(b)
		if da != "" && db != "" {
			ta, tb := strings.TrimLeft(da, "0"), strings.TrimLeft(db, "0")
			if len(ta) != len(tb) {
				return len(ta) < len(tb)
			}
			if ta != tb {
				return ta < tb
			}
			a, b = a[len(da):], b[len(db):]
			continue
		}
		if a[0] != b[0] {
			return a[0] < b[0]
		}
		a, b = a[1:], b[1:]
	}
	return len(a) < len(b)
}

func digitRun(s string) string {
	n := 0
	for n < len(s) && s[n] >= '0' && s[n] <= '9' {
		n++
	}
	return s[:n]
}

// OpenFolder shows dir in the system's file manager (Explorer, Finder). The
// caller passes a folder the program itself made; nothing here comes from the
// wizard's page. It fails when dir is not an absolute folder path.
func OpenFolder(env Env, dir string) error {
	if dir == "" || !isAbs(env.GOOS, dir) {
		return ErrAppNotFound
	}
	return openFolder(dir)
}
