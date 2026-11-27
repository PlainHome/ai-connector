package imager

import (
	"errors"
	"os"
	"strings"
	"syscall"
	"time"
)

// Env is the environment the program behaves in. Nothing here reads
// runtime.GOOS, so a test can ask what Windows or macOS would do.
type Env struct {
	GOOS     string
	Home     string
	Getenv   func(string) string
	LookPath func(string) (string, error)
	// ProgramFiles is the system's Program Files folder (Windows: the known
	// folder, never the %ProgramFiles% variable); "" means C:\Program Files.
	ProgramFiles string
}

// WithSystemFolders fills in what only the running system can say (the
// Program Files known folder on Windows) when the caller left it empty.
func (e Env) WithSystemFolders() Env {
	if e.ProgramFiles == "" {
		e.ProgramFiles = knownProgramFiles()
	}
	return e
}

func (e Env) getenv(k string) string {
	if e.Getenv == nil {
		return ""
	}
	return e.Getenv(k)
}

// Found is the Imager on this computer: the program, or on macOS the bundle.
type Found struct{ Path string }

// ErrDeclined means the user answered no to the system's own question (the
// Windows permission prompt the Imager's manifest causes).
var ErrDeclined = errors.New("the system's question about starting the Imager was answered with no")

const (
	// PageURL is the Imager's download page: the fallback link.
	PageURL = "https://www.raspberrypi.com/software/"

	macBundle   = "Raspberry Pi Imager.app"
	macOpen     = "/usr/bin/open"
	imagerExe   = "rpi-imager.exe"
	imagerLinux = "rpi-imager"
	// macOpenTimeout: a first start of a freshly downloaded Imager waits for
	// the person's answer to macOS's question, so `open` gets time.
	macOpenTimeout = 90 * time.Second
	winProgFiles   = `C:\Program Files`
)

// DownloadURL is the direct download for goos, or "" where there is none (the
// page is the only link). The program fetches nothing from it; the user clicks.
func DownloadURL(goos string) string {
	switch goos {
	case "windows":
		return "https://downloads.raspberrypi.com/imager/imager_latest.exe"
	case "darwin":
		return "https://downloads.raspberrypi.com/imager/imager_latest.dmg"
	}
	return ""
}

// Replaced in tests.
var (
	// fileExists reports whether p is an existing regular file; a folder
	// counts only when dirOK is set (the macOS bundle).
	fileExists = func(p string, dirOK bool) bool {
		st, err := os.Stat(p)
		return err == nil && (st.Mode().IsRegular() || dirOK && st.IsDir())
	}
	// registryAppPath is the default value of the Windows App Paths key for the
	// Imager, or "" (find_windows.go; empty elsewhere).
	registryAppPath = registryAppPathSystem
)

// Find looks for the Imager in the places the system puts it. Windows: the
// App Paths registry key, then the Program Files folder. macOS: the system and
// the user's Applications folder. Elsewhere: the search path.
func Find(env Env) (Found, bool) {
	var cands []string
	switch env.GOOS {
	case "windows":
		if p := strings.TrimSpace(registryAppPath()); plainWindowsExe(p) {
			cands = append(cands, p)
		}
		pf := env.ProgramFiles
		if pf == "" {
			pf = winProgFiles
		}
		cands = append(cands, strings.TrimRight(pf, `\/`)+`\Raspberry Pi Ltd\Imager\`+imagerExe)
	case "darwin":
		cands = append(cands, "/Applications/"+macBundle)
		if env.Home != "" {
			cands = append(cands, strings.TrimRight(env.Home, "/")+"/Applications/"+macBundle)
		}
	default:
		if env.LookPath != nil {
			if p, err := env.LookPath(imagerLinux); err == nil && p != "" && fileExists(p, false) {
				return Found{Path: p}, true
			}
		}
		return Found{}, false
	}
	for _, c := range cands {
		if fileExists(c, env.GOOS == "darwin") {
			return Found{Path: c}, true
		}
	}
	return Found{}, false
}

// plainWindowsExe accepts a registry value only when it is an absolute path
// with a drive letter (X:\...), no UNC path, no quote anywhere (so no
// arguments can ride along) and rpi-imager.exe as its last element.
func plainWindowsExe(p string) bool {
	if len(p) < 3 || strings.HasPrefix(p, `\\`) || strings.ContainsAny(p, "\"\r\n\x00") {
		return false
	}
	c := p[0]
	if !(c >= 'A' && c <= 'Z' || c >= 'a' && c <= 'z') || p[1] != ':' || (p[2] != '\\' && p[2] != '/') {
		return false
	}
	return strings.EqualFold(winBase(p), imagerExe)
}

func winBase(p string) string {
	return p[strings.LastIndexAny(p, `\/`)+1:]
}

// Running reports whether an Imager is already open. A second one would
// ignore the list it is given (measured on Windows with Imager 2.0.12).
func Running(env Env) bool { return running(env) }

// startArgs: the list is the only thing the program hands over, and
// telemetry stays off for this start.
func startArgs(listPath string) []string {
	return []string{"--repo", listPath, "--disable-telemetry"}
}

// windowsArgs is the argument string for ShellExecute: the path is quoted,
// it can hold spaces.
func windowsArgs(listPath string) string {
	return `--repo "` + listPath + `" --disable-telemetry`
}

// startCommand is the program and arguments for macOS and the rest (Windows
// goes through ShellExecute and has no command line of its own).
func startCommand(goos string, f Found, listPath string) (string, []string) {
	if goos == "darwin" {
		return macOpen, append([]string{"-n", "-a", f.Path, "--args"}, startArgs(listPath)...)
	}
	return f.Path, startArgs(listPath)
}

// mapStartError turns the system's "cancelled by the user" (error 1223, the
// answer no to Windows' question) into ErrDeclined.
func mapStartError(err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, errno(1223)) {
		return ErrDeclined
	}
	return err
}

// checkListPath: the Imager exits without a word for a path that does not
// exist or for a file:// address, so only a plain absolute path is handed over.
func checkListPath(goos, p string) error {
	bad := errors.New("the list path is not a plain absolute path")
	if p == "" || strings.Contains(p, "://") || strings.ContainsAny(p, "\"\r\n\x00") {
		return bad
	}
	if goos == "windows" {
		if len(p) < 3 || !(p[0] >= 'A' && p[0] <= 'Z' || p[0] >= 'a' && p[0] <= 'z') || p[1] != ':' || (p[2] != '\\' && p[2] != '/') {
			return bad
		}
		return nil
	}
	if !strings.HasPrefix(p, "/") {
		return bad
	}
	return nil
}

// statList is replaced in tests.
var statList = func(p string) bool {
	st, err := os.Stat(p)
	return err == nil && st.Mode().IsRegular()
}

// Start opens the Imager with the list at listPath, a file that has just been
// written and closed. It returns ErrDeclined when the user said no to the
// system's question. It does not wait for the Imager to end.
func Start(env Env, f Found, listPath string) error {
	if err := checkListPath(env.GOOS, listPath); err != nil {
		return err
	}
	if !statList(listPath) {
		return errors.New("the list file is not there")
	}
	if f.Path == "" {
		return errors.New("the Imager was not found")
	}
	return mapStartError(startSystem(env, f, listPath))
}

func errno(n int) error { return syscall.Errno(n) }

// isImagerProcess recognises the Windows program in a process list: the exact
// file name, any case (rpi-imager-cli.cmd and the callback relay are other
// programs).
func isImagerProcess(name string) bool { return strings.EqualFold(name, imagerExe) }
