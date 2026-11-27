package main

import (
	"os"
	"strconv"
	"strings"
)

// detachedEnv marks the copy the program starts of itself, so a copy never
// starts another one.
const detachedEnv = "PLAINHOME_AI_CONNECTOR_DETACHED"

// getenvDetach is replaced in tests.
var getenvDetach = os.Getenv

// valueFlags are the program's flags that take a separate value (serve's flag set).
var valueFlags = map[string]bool{"state-dir": true, "home": true}

// boolFlagSet reports whether a boolean flag is on in args: -x, --x, -x=true.
// -x=false is off. Parsing stops at "--" or the first word that is not a flag,
// as the flag package does.
func boolFlagSet(args []string, name string) bool {
	on := false
	for i := 0; i < len(args); i++ {
		a := args[i]
		if a == "--" || !strings.HasPrefix(a, "-") || a == "-" {
			break
		}
		n, v, hasV := strings.Cut(strings.TrimLeft(a, "-"), "=")
		if !hasV && valueFlags[n] {
			i++ // the next word is this flag's value, not a flag
			continue
		}
		if n != name {
			continue
		}
		if !hasV {
			on = true
			continue
		}
		b, err := strconv.ParseBool(v)
		on = err == nil && b
	}
	return on
}

// detachWanted says whether detachIfNeeded would hand over to a copy.
func detachWanted(goos string, hasConsole bool, args []string) bool {
	if goos != "darwin" || hasConsole || getenvDetach(detachedEnv) != "" {
		return false
	}
	return !boolFlagSet(args, "no-browser") && !boolFlagSet(args, "foreground")
}

// detachIfNeeded starts a copy of the program that has no terminal, in its own
// session, and says so (detached true), but only when this is a macOS start
// without a console (Finder, `open`), for the wizard with a browser, and not
// itself that copy. Why: a program Finder has started stays "running" for as
// long as it lives, and a second double-click then only brings it to the front
// instead of starting it again, which would open the tab. A copy in its own
// session lets this one end, so every double-click reaches the program's own
// one-copy logic. --foreground and --no-browser keep it in place, and so does a
// failed start (the error is returned so it can be logged).
func detachIfNeeded(goos string, hasConsole bool, args []string, start func(exe string, args, env []string) error) (detached bool, err error) {
	if !detachWanted(goos, hasConsole, args) {
		return false, nil
	}
	// the path at this moment: never stored (a translocated one changes)
	exe, err := os.Executable()
	if err != nil {
		return false, err
	}
	env := append(os.Environ(), detachedEnv+"=1")
	if err := start(exe, args, env); err != nil {
		return false, err
	}
	return true, nil
}
