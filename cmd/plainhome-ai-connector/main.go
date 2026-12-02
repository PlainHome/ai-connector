// Command plainhome-ai-connector is the PlainHome AI Connector wizard.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	neturl "net/url"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/plainhome/ai-connector/catalog"
	"github.com/plainhome/ai-connector/internal/api"
	"github.com/plainhome/ai-connector/internal/assistants"
	"github.com/plainhome/ai-connector/internal/discover"
	"github.com/plainhome/ai-connector/internal/engine"
	"github.com/plainhome/ai-connector/internal/server"
	"github.com/plainhome/ai-connector/internal/trail"
	"github.com/plainhome/ai-connector/internal/webui"
	"github.com/plainhome/ai-connector/internal/window"
)

// version is set at build time: -ldflags "-X main.version=1.2.3".
var version = "dev"

// errReported: the problem has already been shown to the person.
var errReported = errors.New("already reported")

func main() {
	// First: on Windows this attaches to a parent terminal if there is one
	// (see console_windows.go); a double-click has nothing to print to.
	hasConsole := attachConsole()
	rep := &reporter{box: useMessageBox(runtime.GOOS, hasConsole), texts: map[string]string{}, errw: os.Stderr,
		msg: func(title, text string) { showWithFallback(showMessageBox, nil, os.Stderr, title, text) }}
	if cat, err := catalog.Load(); err == nil {
		rep.texts = cat.Texts("en")
	}
	args := dropPsnArgs(os.Args[1:])
	cmd := "serve"
	if len(args) > 0 && (args[0] == "--version" || args[0] == "-version") {
		args = []string{"version"}
	}
	if len(args) > 0 && len(args[0]) > 0 && args[0][0] != '-' {
		cmd, args = args[0], args[1:]
	}
	switch cmd {
	case "version":
		printJSON(map[string]string{"version": version})
	case "window-selftest":
		// hidden: checks the window package's struct passing on this machine
		// without showing a window (macOS); exit 0 when it holds
		msg, err := window.SelfTest()
		if err != nil {
			fmt.Println("SELFTEST FAILED:", err, msg)
			os.Exit(1)
		}
		fmt.Println("SELFTEST OK", msg)
	case "serve":
		if err := serve(args, rep); err != nil {
			if !errors.Is(err, errReported) {
				rep.fail("server.error.start_failed", err.Error())
			}
			os.Exit(1)
		}
	default:
		fmt.Fprintln(os.Stderr, "unknown command:", cmd)
		os.Exit(2)
	}
}

// dropPsnArgs removes the "-psn_0_NNNN" argument that Finder on some macOS
// versions passes to a started app. It runs first in main, on every system,
// before the command is chosen and before any detach, so neither the flag
// parser nor the detached copy ever sees it.
func dropPsnArgs(args []string) []string {
	out := make([]string, 0, len(args))
	for _, a := range args {
		if strings.HasPrefix(a, "-psn_") {
			continue
		}
		out = append(out, a)
	}
	return out
}

func printJSON(v any) {
	b, _ := json.Marshal(v)
	fmt.Println(string(b))
}

// resolveDirs fills in the defaults and makes both directories absolute. A
// directory that was given but is empty, or a --home that is not an existing
// directory, is an error.
func resolveDirs(stateDir string, stateSet bool, homeDir string, homeSet bool) (string, string, error) {
	if stateSet && stateDir == "" {
		return "", "", errors.New("--state-dir is empty")
	}
	if homeSet && homeDir == "" {
		return "", "", errors.New("--home is empty")
	}
	if stateDir == "" {
		d, err := defaultStateDir(runtime.GOOS, os.Getenv, os.UserConfigDir)
		if err != nil {
			return "", "", errors.New("no config directory; pass --state-dir")
		}
		stateDir = d
	}
	if homeDir == "" {
		h, err := os.UserHomeDir()
		if err != nil {
			return "", "", errors.New("no home directory; pass --home")
		}
		homeDir = h
	}
	var err error
	if stateDir, err = filepath.Abs(stateDir); err != nil {
		return "", "", errors.New("--state-dir is not a usable path")
	}
	if homeDir, err = filepath.Abs(homeDir); err != nil {
		return "", "", errors.New("--home is not a usable path")
	}
	if st, err := os.Stat(homeDir); err != nil || !st.IsDir() {
		return "", "", errors.New("--home is not an existing directory")
	}
	return stateDir, homeDir, nil
}

func serve(args []string, rep *reporter) error {
	var err error
	fs := flag.NewFlagSet("serve", flag.ContinueOnError)
	noBrowser := fs.Bool("no-browser", false, "show nothing: no window and no browser (scripts and tests read the start address)")
	browserFlag := fs.Bool("browser", false, "show the wizard in the default browser instead of a window of its own")
	// macOS only: without a terminal the program normally starts a copy of itself
	// and ends (detach.go); this keeps it in place. A no-op on other systems.
	fs.Bool("foreground", false, "macOS: do not hand over to a copy without a terminal")
	noDiscovery := fs.Bool("no-discovery", false, "do not listen for Home Assistant on the local network")
	stateDir := fs.String("state-dir", "", "where the program keeps its state (default: the user config directory)")
	homeDir := fs.String("home", "", "the user's home directory, where the assistants' config files are (default: the real one)")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	set := map[string]bool{}
	fs.Visit(func(f *flag.Flag) { set[f.Name] = true })
	*stateDir, *homeDir, err = resolveDirs(*stateDir, set["state-dir"], *homeDir, set["home"])
	if err != nil {
		return err
	}
	host, _ := os.Hostname()

	// What happened at start, and why the program stopped, goes in a small log
	// in the state folder; without a console, also what a crash prints.
	lg := openLog(*stateDir, version)
	rep.logf = lg.Printf
	if lg != nil && rep.box {
		crashOutputTo(lg.f)
	}
	lg.Printf("start (browser: %v, search: %v)", !*noBrowser, !*noDiscovery)
	// Every line the engine and the server write passes through one cleaning
	// function; in a build whose version contains "dev" they also write the full trail.
	tr := trail.New(lg.Printf, detailedTrail(version))
	lg.Printf("detailed trail: %v", tr.Detailed())
	shell, why := chooseShell(shellGOOS, *browserFlag, *noBrowser)
	lg.Printf("shell: %s (%s)", shell, why)
	if rep.box {
		rep.msg = func(title, text string) {
			lg.Printf("a dialog is shown to the person")
			showWithFallback(showMessageBox, lg.Printf, os.Stderr, title, text)
		}
	}
	open := func(u string) error {
		err := browserOpen(u)
		if err != nil {
			lg.Printf("the browser could not be started: %v", err)
		} else {
			lg.Printf("asked the system to open the wizard in the default browser")
		}
		return err
	}

	// A link (not the wizard itself) goes to the browser through this one: its own log
	// line says what happened, without the address's query string.
	openLink := func(u string) error {
		err := browserOpen(u)
		if err != nil {
			lg.Printf("the browser could not be started: %v", err)
		}
		return err
	}

	// One program at a time per state folder. A second start of the same
	// version gets a fresh start address from the running one and opens the
	// tab; another version takes over.
	lock, err := acquireInstance(*stateDir)
	if errors.Is(err, errLocked) {
		lg.Printf("another copy of the program holds the folder")
		if *noBrowser { // a script needs a start URL of its own program
			rep.fail("server.error.in_use", "")
			return errReported
		}
		var manual string
		lock, manual, err = newHandover(*stateDir, version, open, lg.Printf).run()
		if errors.Is(err, errCopyRunning) {
			rep.fail("server.error.copy_running", "")
			return errReported
		}
		if errors.Is(err, errNotAnswering) {
			rep.fail("server.error.not_answering", "")
			return errReported
		}
		if err == nil && lock == nil {
			if manual != "" {
				rep.manual(manual)
			}
			return nil
		}
	}
	if err != nil {
		return fmt.Errorf("state folder %s: %w", *stateDir, err)
	}
	// Only the program that holds the folder may touch its files: trimming the
	// log and looking at (or consuming) the window marker come after the lock, so
	// a second start never disturbs a first one that is still starting.
	defer func() { lock.Release() }() // lock may be replaced below
	lg.Trim()
	// macOS from Finder, for the browser: go on as a copy of ourselves (see
	// detach.go). This copy takes no folder lock and ends; the copy does
	// everything else. Not when a window will be tried: a windowed app must stay
	// the process Finder started, because Launch Services ties the Dock icon,
	// the activation and Quit to that process, and on a second double-click it
	// activates the running app and sends it a reopen event, which brings the
	// window to the front. A copy would leave the app without a Launch Services
	// record. (If the window then fails, the browser path runs in this process.)
	noConsole := rep.box || testNoConsole
	// A window attempt that never ended (the marker is there): on macOS this start behaves as
	// --browser from the very beginning, so that it hands over to a copy as before. The
	// browser served from the process Finder started would have a Dock icon that does not
	// answer, no way to quit and no sign-out on Force Quit. The marker is consumed here.
	handArgs := args
	if shell == shellWindow && shellGOOS == "darwin" && windowMarkerPresent(*stateDir) {
		beginWindowAttempt(*stateDir, lg.Printf) // logs the reason and removes the marker
		shell, why = shellBrowser, "the last start did not get its window on screen"
		handArgs = append(append([]string(nil), args...), "--browser")
		lg.Printf("shell: %s (%s)", shell, why)
	}
	// The copy must find the folder free, so the lock goes before it starts; if it
	// cannot start, this process takes the lock again and goes on in place.
	var lostFolder error
	startFn := func(exe string, a, env []string) error {
		lock.Release()
		if serr := startDetachedFn(exe, a, env); serr != nil {
			l2, aerr := acquireInstance(*stateDir)
			if aerr != nil {
				lostFolder = aerr
				return fmt.Errorf("%v; and the folder could not be taken again: %w", serr, aerr)
			}
			lock = l2
			return serr
		}
		return nil
	}
	if shell != shellWindow {
		if done, derr := detachIfNeeded(shellGOOS, !noConsole, handArgs, startFn); derr != nil {
			if lostFolder != nil { // no copy, and the folder is not ours any more: going on would be two programs
				return fmt.Errorf("state folder %s: %w", *stateDir, lostFolder)
			}
			lg.Printf("could not hand over to a copy without a terminal; running in place: %v", derr)
		} else if done {
			lg.Printf("handed over to a copy without a terminal; this process ends")
			return nil
		}
	}
	lg.Printf("this copy runs the wizard")

	hub := server.NewHub()
	opts := engine.Options{
		StateDir: *stateDir,
		HomeDir:  *homeDir,
		Notify:   hub.Publish,
		Now:      time.Now,
		Hostname: host,
		// the log and the report a person can save for a helper
		Trail:   tr,
		LogPath: filepath.Join(*stateDir, logName),
		Version: version,
		// the house rules written into the Full level's working folder
		Rules: func(lang string, params map[string]string) string {
			cat, err := catalog.Load()
			if err != nil {
				return ""
			}
			return cat.Rules(lang, params)
		},
		LegacyRules: func(params map[string]string) []string {
			cat, err := catalog.Load()
			if err != nil {
				return nil
			}
			return cat.LegacyRules(params)
		},
		// the short note added to each connected assistant's own instructions file
		GlobalNote: func(lang string, params map[string]string) string {
			cat, err := catalog.Load()
			if err != nil {
				return ""
			}
			return cat.GlobalNote(lang, params)
		},
		GlobalNoteTemplates: func() []string {
			cat, err := catalog.Load()
			if err != nil {
				return nil
			}
			return cat.GlobalNoteTemplates()
		},
	}
	if addr, ok := testSSHAddr(os.Getenv("PLAINHOME_AI_CONNECTOR_TEST_SSH_ADDR")); ok && devBuild(version) {
		// test hook (ruling 7): reach the SSH app through a forward; nothing else changes
		lg.Printf("SSH address taken from PLAINHOME_AI_CONNECTOR_TEST_SSH_ADDR")
		opts.SSHAddr = func(string, int) string { return addr }
	}
	if !*noDiscovery {
		opts.Discover = func(ctx context.Context) ([]api.Instance, error) {
			return discover.Browse(ctx, 3*time.Second)
		}
		// The standard names homeassistant.local and homeassistant, through
		// the system resolver (only with discovery on).
		opts.NameResolve = func(ctx context.Context, host string) ([]net.IP, error) {
			addrs, err := net.DefaultResolver.LookupIPAddr(ctx, host)
			var ips []net.IP
			for _, a := range addrs {
				ips = append(ips, a.IP)
			}
			return ips, err
		}
	}
	eng, err := engine.New(opts)
	if err != nil {
		return err
	}
	if cat, cerr := catalog.Load(); cerr == nil {
		rep.texts = cat.Texts(eng.State().Lang) // the stored language, else English
	}
	eng.SetEnv(assistants.Env{GOOS: runtime.GOOS, Home: *homeDir, Getenv: os.Getenv, LookPath: loggedLookPath(runtime.GOOS, *homeDir, lg.Printf)})
	s, err := server.New(webui.FS(), eng)
	if err != nil {
		return err
	}
	s.SetHub(hub)
	s.SetVersion(version)
	s.SetTrail(tr)
	if lg != nil {
		s.SetLogFile(filepath.Join(*stateDir, logName))
	}
	// The first signal starts the orderly quit (it waits for a running change
	// to finish); a second one exits at once, so nobody is ever trapped.
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	sigc := make(chan os.Signal, 2)
	// SIGHUP: the terminal window was closed (macOS, Linux). On Windows, Go
	// delivers a console close, logoff or shutdown as syscall.SIGTERM; Windows
	// then ends the process after about 5 s, so the quit sequence (which
	// revokes the sign-in) has to be quick there.
	signal.Notify(sigc, syscall.SIGINT, syscall.SIGTERM, syscall.SIGHUP)
	defer signal.Stop(sigc)
	go func() {
		<-sigc
		cancel()
		<-sigc
		lg.Printf("a second signal: leaving at once")
		clearThenRelease(*stateDir, lock.Release)()
		os.Exit(130)
	}()
	url, startURL, err := s.Listen()
	if err != nil {
		return err
	}
	u, perr := neturl.Parse(url)
	if perr != nil {
		return perr
	}
	port, _ := strconv.Atoi(u.Port())
	key, err := lock.Publish(port, version)
	if err != nil {
		return fmt.Errorf("state folder %s: %w", *stateDir, err)
	}
	s.SetInstanceKey(key)
	lg.Printf("listening on 127.0.0.1 port %d", port)
	var box func(string, string)
	if rep.box {
		box = rep.msg
	}
	// One start line on stdout per run: the window path prints it at start, so
	// after a fallback the browser path prints only what a person at a terminal
	// reads (and never a second JSON line).
	announce := func(startURL string, out io.Writer) {
		announceStart(out, stdoutIsTerminal(), *noBrowser, url, startURL, rep.texts, open, box)
	}
	// A window that was tried before and never got on screen (the process ended
	// without a word) is not tried again at once: this start uses the browser.
	attempt := shell == shellWindow && beginWindowAttempt(*stateDir, lg.Printf)
	handOver := false // macOS from Finder: the window failed, a detached copy serves the browser
	if attempt {
		defer clearWindowMarker(*stateDir) // every orderly end; the forced exits clear it themselves
		announceWindow(os.Stdout, stdoutIsTerminal(), url, startURL, rep.texts)
		texts := func() map[string]string {
			if cat, cerr := catalog.Load(); cerr == nil {
				return cat.Texts(eng.State().Lang)
			}
			return rep.texts
		}
		err = runWindowedFn(ctx, s, withAttemptMarker(theWindow, *stateDir, lg.Printf), window.Options{
			Title:         texts()["server.window.title"],
			URL:           startURL,
			DataDir:       filepath.Join(*stateDir, "webview"),
			Logf:          lg.Printf,
			OpenExternal:  externalOpener(openLink, lg.Printf),
			WebViewArgs:   webViewArgsHook(os.LookupEnv, version),
			AllowNavigate: makeAllowNavigate(url, func() string { return eng.State().BaseURL }),
			CanClose:      makeCanCloseKind(s.BusyKind, askYesNo, texts, lg.Printf),
			OnStuck: func() {
				stuckQuit(func() { s.Quit("window") }, clearThenRelease(*stateDir, lock.Release), os.Exit,
					8*time.Second, 4*time.Second, windowRunReturned.Load, lg.Printf)
			},
		}, lg.Printf, func(u string) {
			if detachWanted(shellGOOS, !noConsole, args) {
				// Not the browser from this process (see above): end this server, then start
				// a copy without a terminal with --browser once the lock is free.
				handOver = true
				lg.Printf("no window; a copy without a terminal will serve the browser")
				s.Quit("window-failed")
				return
			}
			out := io.Writer(os.Stdout)
			if !stdoutIsTerminal() {
				out = io.Discard
			}
			announce(u, out)
		})
	} else {
		announce(startURL, os.Stdout)
		err = s.Serve(ctx)
	}
	if handOver {
		clearWindowMarker(*stateDir) // first, then the lock: the copy must keep its own marker
		lock.Release()
		lg.Printf("stopped (reason: %q, error: %v)", s.StopReason(), err)
		qctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		_ = eng.Quit(qctx)
		cancel()
		if _, derr := detachIfNeeded(shellGOOS, false, append(append([]string(nil), args...), "--browser"), startDetachedFn); derr != nil {
			return fmt.Errorf("the window failed and the browser copy could not be started: %w", derr)
		}
		lg.Printf("handed over to a copy without a terminal, for the browser; this process ends")
		return nil
	}
	lg.Printf("stopped (reason: %q, error: %v)", s.StopReason(), err)
	// POST /api/quit has already done this; after a signal it is the first time.
	qctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = eng.Quit(qctx)
	return err
}

// browserOpen is replaced in tests.
var browserOpen = openBrowser

func openBrowser(u string) error {
	var c *exec.Cmd
	switch runtime.GOOS {
	case "darwin":
		c = exec.Command("/usr/bin/open", u)
	case "windows":
		// System32 by its full path: a bare name is looked for in the program's own folder first
		c = exec.Command(filepath.Join(windowsSystem32(), "rundll32.exe"), "url.dll,FileProtocolHandler", u)
	default:
		c = exec.Command("xdg-open", u)
	}
	if err := c.Start(); err != nil {
		return err
	}
	go func() { _ = c.Wait() }() // reap the helper: no zombie after it has finished
	return nil
}

// windowsSystem32 is the system folder (only used on Windows).
func windowsSystem32() string {
	root := os.Getenv("SystemRoot")
	if root == "" {
		root = `C:\Windows`
	}
	return filepath.Join(root, "System32")
}

// testSSHAddr accepts PLAINHOME_AI_CONNECTOR_TEST_SSH_ADDR only in the form host:port
// with a port from 1 to 65535.
func testSSHAddr(v string) (string, bool) {
	if v == "" {
		return "", false
	}
	h, p, err := net.SplitHostPort(v)
	if err != nil || h == "" {
		return "", false
	}
	n, err := strconv.Atoi(p)
	if err != nil || n < 1 || n > 65535 {
		return "", false
	}
	return v, true
}

// loggedLookPath is the plain program search with the extra folders of
// lookpath.go behind it. It writes one line, once per program, when only the
// extra folders found something (the folder, never more).
func loggedLookPath(goos, home string, logf func(string, ...any)) func(string) (string, error) {
	wide := lookPathReport(goos, home, exec.LookPath, regularExecutable)
	var seen sync.Map
	return func(name string) (string, error) {
		p, viaWide, err := wide(name)
		if err == nil && viaWide {
			if _, dup := seen.LoadOrStore(name, true); !dup {
				logf("the wide search found %s in %s; the plain search did not", name, filepath.Dir(p))
			}
		}
		return p, err
	}
}
