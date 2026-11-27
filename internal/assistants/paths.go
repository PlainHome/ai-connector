package assistants

import (
	"path"
	"path/filepath"
	"regexp"
	"strings"
)

// join builds a path in the separator style of env.GOOS, so path tests for
// Windows work on any host.
func join(env Env, parts ...string) string {
	sep := "/"
	if env.GOOS == "windows" {
		sep = `\`
	}
	out := parts[0]
	for _, p := range parts[1:] {
		out = strings.TrimRight(out, `/\`) + sep + p
	}
	return out
}

func getenv(env Env, k string) string {
	if env.Getenv == nil {
		return ""
	}
	return env.Getenv(k)
}

var (
	winDriveAbs  = regexp.MustCompile(`^[A-Za-z]:[\\/]`)
	winUNCAbs    = regexp.MustCompile(`^\\\\[^\\/]+[\\/][^\\/]+`)
	winDriveBare = regexp.MustCompile(`^[A-Za-z]:[\\/]*$`)
)

// isAbs checks absoluteness for the given GOOS, whatever the build OS.
func isAbs(goos, p string) bool {
	if goos == "windows" {
		return winDriveAbs.MatchString(p) || winUNCAbs.MatchString(p)
	}
	return strings.HasPrefix(p, "/")
}

// cleanWin resolves . and .. and slashes in a Windows path, on any host. A
// verbatim or device prefix (\\?\ or \\.\) is dropped.
func cleanWin(p string) string {
	p = strings.ReplaceAll(p, "/", `\`)
	for _, pre := range []string{`\\?\`, `\\.\`} {
		p = strings.TrimPrefix(p, pre)
	}
	unc := strings.HasPrefix(p, `\\`)
	var out []string
	for _, seg := range strings.Split(p, `\`) {
		switch seg {
		case "", ".":
		case "..":
			if len(out) > 0 && !strings.HasSuffix(out[len(out)-1], ":") {
				out = out[:len(out)-1]
			}
		default:
			out = append(out, seg)
		}
	}
	res := strings.Join(out, `\`)
	if unc {
		res = `\\` + res
	}
	return res
}

// isRoot is true for "/" and "C:\" however they are spelled ("/./", "/a/..",
// "C:\..", "\\?\C:\", a bare UNC share): a home like that means the real
// home was empty somewhere.
func isRoot(goos, p string) bool {
	if goos == "windows" {
		c := cleanWin(p)
		if strings.HasPrefix(c, `\\`) { // UNC: \\server\share is a share root
			return len(strings.Split(strings.TrimPrefix(c, `\\`), `\`)) <= 2
		}
		return c == "" || winDriveBare.MatchString(c)
	}
	return path.Clean(p) == "/"
}

// homeDir returns the home directory, or "" when it is empty, relative or a
// filesystem root.
func homeDir(env Env) string {
	h := env.Home
	if env.GOOS == "windows" {
		if p := getenv(env, "USERPROFILE"); p != "" {
			h = p
		}
	}
	if h == "" || !isAbs(env.GOOS, h) || isRoot(env.GOOS, h) {
		return ""
	}
	return h
}

func underHome(env Env, parts ...string) string {
	h := homeDir(env)
	if h == "" {
		return ""
	}
	return join(env, append([]string{h}, parts...)...)
}

func codexDir(env Env) string {
	if d := getenv(env, "CODEX_HOME"); d != "" && isAbs(env.GOOS, d) {
		return d
	}
	return underHome(env, ".codex")
}

func inDir(env Env, dir, name string) string {
	if dir == "" {
		return ""
	}
	return join(env, dir, name)
}

func configPath(env Env, id string) string {
	switch id {
	case ClaudeCode:
		return underHome(env, ".claude.json")
	case Antigravity:
		return underHome(env, ".gemini", "config", "mcp_config.json")
	case Codex:
		return inDir(env, codexDir(env), "config.toml")
	}
	return ""
}

// markerPaths are the files or directories whose existence means "installed".
func markerPaths(env Env, id string) []string {
	var out []string
	add := func(p string) {
		if p != "" {
			out = append(out, p)
		}
	}
	switch id {
	case ClaudeCode:
		add(underHome(env, ".claude.json"))
		add(underHome(env, ".claude"))
	case Antigravity:
		add(underHome(env, ".gemini", "config"))
		add(underHome(env, ".gemini", "antigravity"))
	case Codex:
		add(codexDir(env))
	}
	return out
}

// commandNames are the programs whose presence on PATH means "installed".
func commandNames(id string) []string {
	switch id {
	case ClaudeCode:
		return []string{"claude"}
	case Antigravity:
		return []string{"antigravity", "agy"}
	case Codex:
		return []string{"codex"}
	}
	return nil
}

// Codex's Microsoft Store package (the app is shown as "ChatGPT").
const codexFamily = "2p2nqsd0c76g0"

// Claude's MSIX package (the Microsoft Store build and the enterprise MSIX).
// The family name comes from installer logs in public bug reports for the
// Claude desktop app, not from a Store page: Claude_pzs8sxrjxfjjc, with the
// app id "Claude". The per-user installer (Squirrel) is a different install.
const claudeStoreFamily = "pzs8sxrjxfjjc"

// appPaths are glob patterns for the desktop app of an assistant. Windows
// (Claude, the Store package of ChatGPT/Codex, Antigravity) was measured on a
// Windows 11 machine on 2026-11-23. The macOS bundle names are the usual
// places and NOT verified on a Mac (the ChatGPT/Codex app is looked for as
// both ChatGPT.app and Codex.app). Linux: no desktop app is looked for.
//
// For the Store package the folder under %ProgramFiles%\WindowsApps may not
// be listable by a normal user, so the package's data folder under
// %LOCALAPPDATA%\Packages is accepted too.
func appPaths(env Env, id string) []string {
	var out []string
	add := func(p string) {
		if p != "" {
			out = append(out, p)
		}
	}
	switch env.GOOS {
	case "windows":
		local := getenv(env, "LOCALAPPDATA")
		if local == "" || !isAbs("windows", local) {
			local = underHome(env, "AppData", "Local")
		}
		if local == "" {
			return nil
		}
		switch id {
		case ClaudeCode:
			add(join(env, local, "AnthropicClaude", "app-*", "claude.exe"))
			add(join(env, local, "Packages", "Claude_"+claudeStoreFamily))
		case Codex:
			add(join(env, local, "Packages", "OpenAI.Codex_"+codexFamily))
			if pf := getenv(env, "ProgramFiles"); pf != "" && isAbs("windows", pf) {
				add(join(env, pf, "WindowsApps", "OpenAI.Codex_*_"+codexFamily))
			}
		case Antigravity:
			add(join(env, local, "Programs", "antigravity"))
		}
	case "darwin":
		var names []string
		switch id {
		case ClaudeCode:
			names = []string{"Claude.app"}
		case Codex:
			names = []string{"ChatGPT.app", "Codex.app"}
		case Antigravity:
			names = []string{"Antigravity.app"}
		}
		for _, n := range names {
			add("/Applications/" + n)
			add(underHome(env, "Applications", n))
		}
	}
	return out
}

func anyExists(env Env, patterns []string) bool {
	glob := env.Glob
	if glob == nil {
		glob = filepath.Glob
	}
	for _, p := range patterns {
		if m, err := glob(p); err == nil && len(m) > 0 {
			return true
		}
	}
	return false
}
