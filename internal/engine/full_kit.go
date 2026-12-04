package engine

import (
	"context"
	"io"
	"net"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"

	"golang.org/x/crypto/ssh"

	"github.com/plainhome/ai-connector/internal/full"
	"github.com/plainhome/ai-connector/internal/sshx"
)

// sshClient is the part of *sshx.Client the engine uses.
type sshClient interface {
	Run(ctx context.Context, cmd string, maxOut int) (string, int, error)
	Stream(ctx context.Context, cmd string, read func(io.Reader) error) (int, error)
	HostKey() ssh.PublicKey
	Close() error
}

// fullKit is the seam between the engine and the computer-side work of the
// Full helper level (internal/full, internal/sshx). The real kit calls the
// packages; tests replace single functions to inject failures.
type fullKit struct {
	createKey        func(sshDir, name, comment string) (full.Key, error)
	loadKey          func(privatePath string) (full.Key, ssh.Signer, error)
	removeKey        func(k full.Key) error
	writeKnownHosts  func(path, host string, port int, key ssh.PublicKey) error
	removeKnownHosts func(path string) error
	profileInspect   func(path, suffix string) (full.ProfileInfo, error)
	profileWrite     func(path string, v full.ProfileVars, now time.Time) (full.ProfileResult, error)
	profileRemove    func(path, suffix string, deleteIfEmpty bool, expect string, now time.Time) (bool, error)
	workdirState     func(path string) (full.DirState, error)
	untar            func(r io.Reader, dest string, maxBytes int64) (full.UntarStats, error)
	writeGitignore   func(dir string) error
	writeRules       func(dir, text string, withClaude bool) error
	gitCommit        func(ctx context.Context, gitPath, dir, message string) error
	filePlan         func(dir, name, text, recordedFP string) (full.RulesAction, error)
	fileApply        func(dir, name, text, recordedFP string) (full.RulesAction, string, error)
	fileExists       func(path string) bool
	writeSSHConfig   func(path string, v full.SSHConfigVars) error
	removeSSHConfig  func(path string) error
	renameFolder     func(from, to string) error
	removeFolder     func(path string) error
	instrWritable    func(path string) bool
	instrInspect     func(path, suffix string, templates []string) (full.InstructionsInfo, error)
	instrWrite       func(path, body string, now time.Time) (full.InstructionsResult, error)
	instrRemove      func(path, suffix string, deleteIfEmpty bool, expect string, templates []string, now time.Time) (bool, error)
	dial             func(ctx context.Context, o sshx.DialOptions) (sshClient, error)
	// xcodeSelect succeeds when the command line developer tools are
	// installed (macOS only; git is then the real one, not the shim)
	xcodeSelect func(ctx context.Context) error
}

func realKit() fullKit {
	return fullKit{
		createKey:        full.CreateKey,
		loadKey:          full.LoadKey,
		removeKey:        full.RemoveKey,
		writeKnownHosts:  full.WriteKnownHosts,
		removeKnownHosts: full.RemoveKnownHosts,
		profileInspect:   full.ProfileInspectFor,
		profileWrite:     full.ProfileWrite,
		profileRemove:    full.ProfileRemoveFor,
		workdirState:     full.WorkdirState,
		untar:            full.Untar,
		writeGitignore:   full.WriteGitignore,
		writeRules:       full.WriteRules,
		gitCommit:        full.GitCommit,
		filePlan:         full.FolderFilePlan,
		fileApply:        full.FolderFileApply,
		fileExists:       func(p string) bool { _, err := os.Stat(p); return err == nil },
		writeSSHConfig:   full.WriteSSHConfig,
		removeSSHConfig:  full.RemoveSSHConfig,
		renameFolder:     os.Rename,
		removeFolder:     removeFolderClearingReadOnly,
		instrWritable:    full.InstructionsWritable,
		instrInspect:     full.InstructionsInspectFor,
		instrWrite:       full.InstructionsWrite,
		instrRemove:      full.InstructionsRemoveFor,
		xcodeSelect:      xcodeSelectP,
		dial: func(ctx context.Context, o sshx.DialOptions) (sshClient, error) {
			c, err := sshx.Dial(ctx, o)
			if err != nil {
				return nil, err // never a typed nil in the interface
			}
			return c, nil
		},
	}
}

// xcodeSelectP runs `xcode-select -p`, 5 seconds at most: exit 0 means the
// developer tools (and with them a real git) are installed.
func xcodeSelectP(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	return exec.CommandContext(ctx, "xcode-select", "-p").Run()
}

// fullWaits bound the waits of a Full apply; tests shorten them.
type fullWaits struct {
	appPoll time.Duration // between two reads of the app's state
	appMax  time.Duration // until the app must be "started"
	sshStep time.Duration // between two first-login attempts
	sshMax  time.Duration // first login: retry dial and handshake failures this long
	authMax time.Duration // first login after a (re)start: retry a refused key this long
}

func defaultWaits() fullWaits {
	return fullWaits{appPoll: 2 * time.Second, appMax: 2 * time.Minute, sshStep: time.Second,
		sshMax: 30 * time.Second, authMax: 15 * time.Second}
}

// sshDialer is how SSH connections reach the network: Options.SSHDial, else a
// plain dialer whose every address goes into the engine's dial log.
func (e *Engine) sshDialer() func(ctx context.Context, network, addr string) (net.Conn, error) {
	return func(ctx context.Context, network, addr string) (net.Conn, error) {
		e.dials.addSSH(addr) // what the engine asked for, before any test hook redirects it
		host, port := hostPortOf(addr)
		if net.ParseIP(strings.Trim(host, "[]")) == nil {
			e.dials.addName(host)
		}
		// the same guard as for the web connections: a found Home Assistant's name
		// is checked now and the checked address is used
		addrs, err := e.checkHome(ctx, host)
		if err != nil {
			return nil, err
		}
		if e.opts.SSHDial != nil {
			return e.opts.SSHDial(ctx, network, addr)
		}
		if addrs != nil {
			return e.dialHome(ctx, network, port, addrs)
		}
		return e.rawDial(ctx, network, addr)
	}
}

// sshAddr is host:port of the SSH app, or what Options.SSHAddr says.
func (e *Engine) sshAddr(host string, port int) string {
	if e.opts.SSHAddr != nil {
		return e.opts.SSHAddr(host, port)
	}
	return net.JoinHostPort(host, strconv.Itoa(port))
}
