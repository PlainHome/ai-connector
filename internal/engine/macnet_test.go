package engine

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"net/http"
	"net/url"
	"time"

	"golang.org/x/crypto/ssh"

	"errors"
	"fmt"
	"github.com/plainhome/ai-connector/internal/sshx"
	"net"
	"os"
	"syscall"
	"testing"

	"github.com/plainhome/ai-connector/internal/api"
	"github.com/plainhome/ai-connector/internal/ha"
)

// what the Go network stack returns when macOS refuses (or has not yet allowed)
// the connection: connect: no route to host
func noRoute() error {
	return &net.OpError{Op: "dial", Net: "tcp", Err: os.NewSyscallError("connect", syscall.EHOSTUNREACH)}
}

func setOS(r *rig, goos string) {
	env := testEnv(r.home)
	env.GOOS = goos
	r.e.SetEnv(env)
}

func TestConnectNoRouteOnMac(t *testing.T) {
	for _, c := range []struct {
		goos string
		err  error
		want string
	}{
		{"darwin", fmt.Errorf("GET /api/onboarding: %w", noRoute()), keyMacLocalNetwork},
		{"darwin", syscall.EHOSTUNREACH, keyMacLocalNetwork},
		{"linux", fmt.Errorf("GET /api/onboarding: %w", noRoute()), keyUnreachable},
		{"windows", syscall.EHOSTUNREACH, keyUnreachable},
		{"darwin", context.DeadlineExceeded, keyUnreachable},
		{"darwin", &net.OpError{Op: "dial", Err: os.NewSyscallError("connect", syscall.ECONNREFUSED)}, keyUnreachable},
		{"darwin", errors.New("GET /api/onboarding: request failed"), keyUnreachable},
	} {
		r := newRig(t)
		setOS(r, c.goos)
		r.e.probe = func(context.Context, string) (ha.ProbeResult, error) { return ha.ProbeResult{}, c.err }
		_, err := r.e.Connect(context.Background(), "10.0.0.9")
		ee, ok := err.(*Error)
		if !ok || ee.Key != c.want {
			t.Errorf("%s %v: got %v want %s", c.goos, c.err, err, c.want)
		}
		if ok && c.want == keyMacLocalNetwork && ee.Status != 502 {
			t.Errorf("status %d", ee.Status)
		}
	}
}

func TestFailNoRouteOnMac(t *testing.T) {
	r := newRig(t)
	setOS(r, "darwin")
	if ee := r.e.fail(&haCallErr{call: "get_config", err: noRoute()}); ee.Key != keyMacLocalNetwork {
		t.Errorf("darwin: %v", ee)
	}
	if ee := r.e.fail(fmt.Errorf("haws: dial ws://x: %w", noRoute())); ee.Key != keyMacLocalNetwork {
		t.Errorf("darwin websocket: %v", ee)
	}
	if ee := r.e.fail(ha.ErrSessionExpired); ee.Key != keySessionExpired {
		t.Errorf("session expired changed: %v", ee)
	}
	setOS(r, "linux")
	if ee := r.e.fail(fmt.Errorf("haws: dial ws://x: %w", noRoute())); ee.Key != keyUnreachable {
		t.Errorf("linux: %v", ee)
	}
}

func TestSignInNoRouteOnMac(t *testing.T) {
	for goos, want := range map[string]string{"darwin": keyMacLocalNetwork, "linux": keySignInFailed} {
		r := newRig(t)
		setOS(r, goos)
		r.e.complete = func(context.Context, string, string) (homeAssistant, error) {
			return nil, fmt.Errorf("POST /auth/token: %w", noRoute())
		}
		_, err := r.e.SignInComplete(context.Background(), "good-state", "code")
		if ee, ok := err.(*Error); !ok || ee.Key != want {
			t.Errorf("%s: %v want %s", goos, err, want)
		}
	}
}

func TestSSHNoRouteOnMac(t *testing.T) {
	if ee := sshUnreachable("darwin", "ha.local", fmt.Errorf("dial: %w", noRoute())); ee.Key != keyMacLocalNetwork {
		t.Errorf("darwin: %v", ee)
	}
	if ee := sshUnreachable("linux", "ha.local", noRoute()); ee.Key != keySSHUnreachable {
		t.Errorf("linux: %v", ee)
	}
	if ee := sshUnreachable("darwin", "ha.local", errors.New("could not connect")); ee.Key != keySSHUnreachable {
		t.Errorf("darwin timeout: %v", ee)
	}
}

func TestDiscoverNoRouteOnMac(t *testing.T) {
	r := newRig(t)
	r.e.opts.Discover = func(context.Context) ([]api.Instance, error) {
		return []api.Instance{}, fmt.Errorf("every adapter: %w", syscall.EHOSTUNREACH)
	}
	setOS(r, "darwin")
	if _, err := r.e.Discover(context.Background()); err == nil || err.(*Error).Key != keyMacLocalNetwork {
		t.Errorf("darwin: %v", err)
	}
	// elsewhere the same result is an empty search, exactly as before
	setOS(r, "linux")
	if res, err := r.e.Discover(context.Background()); err != nil || len(res.Instances) != 0 {
		t.Errorf("linux: %v %+v", err, res)
	}
	// any other failure keeps its old key on both
	r.e.opts.Discover = func(context.Context) ([]api.Instance, error) { return nil, errors.New("no adapters") }
	for _, goos := range []string{"darwin", "linux"} {
		setOS(r, goos)
		if _, err := r.e.Discover(context.Background()); err == nil || err.(*Error).Key != keyDiscoverFailed {
			t.Errorf("%s other error: %v", goos, err)
		}
	}
}

// Fix round 1: "no route to host" changes meaning only on macOS. Every path
// that now carries the cause maps, on linux and windows, to exactly the key
// the same failure (without the cause) mapped to before.
type refusingRT struct{}

func (refusingRT) RoundTrip(req *http.Request) (*http.Response, error) {
	return nil, &url.Error{Op: req.Method, URL: req.URL.String(), Err: noRoute()}
}

func TestNoRouteKeepsItsOldKeyOffMac(t *testing.T) {
	_, haErr := ha.ProbeWith(context.Background(), &http.Client{Transport: refusingRT{}}, "http://192.168.77.5:8123")
	_, sshErr := sshx.Dial(context.Background(), sshx.DialOptions{Addr: "192.168.77.5:22", User: "root", Signer: testSigner(t), Timeout: time.Second,
		Dial: func(context.Context, string, string) (net.Conn, error) { return nil, noRoute() }})
	mcpErr := newTransportError("POST /api/mcp", noRoute())
	for _, c := range []struct {
		name  string
		err   error
		plain error // the same failure as it was before the cause was kept
	}{
		{"probe", haErr, errors.New("GET /api/onboarding: request failed")},
		{"probe in a call", &haCallErr{call: "get_config", err: haErr}, &haCallErr{call: "get_config", err: errors.New("GET /api/onboarding: request failed")}},
		{"rest/token", fmt.Errorf("x: %w", haErr), fmt.Errorf("x: %w", errors.New("GET /api/onboarding: request failed"))},
		{"ssh", sshErr, errors.New("could not connect")},
		{"mcp", mcpErr, &transportError{what: "POST /api/mcp"}},
	} {
		if c.err == nil || !errors.Is(c.err, syscall.EHOSTUNREACH) {
			t.Fatalf("%s: lost the cause: %v", c.name, c.err)
		}
		var ne net.Error
		if errors.As(c.err, &ne) {
			t.Errorf("%s: the cause makes it a net.Error, so the old mapping changes", c.name)
		}
		r := newRig(t)
		for _, goos := range []string{"linux", "windows"} {
			setOS(r, goos)
			if got, want := r.e.fail(c.err).Key, r.e.fail(c.plain).Key; got != want {
				t.Errorf("%s on %s: key %s, before %s", c.name, goos, got, want)
			}
			if got, want := mapErr(c.err).Key, mapErr(c.plain).Key; got != want {
				t.Errorf("%s mapErr: key %s, before %s", c.name, got, want)
			}
		}
		setOS(r, "darwin")
		if got := r.e.fail(c.err).Key; got != keyMacLocalNetwork {
			t.Errorf("%s on darwin: %s", c.name, got)
		}
	}
}

func TestSupervisorCallNoRouteOnMac(t *testing.T) {
	err := fmt.Errorf("supervisor: %w", noRoute())
	if ee := appErr("darwin", keySSHAppInstall, err).(*Error); ee.Key != keyMacLocalNetwork {
		t.Errorf("darwin: %v", ee)
	}
	if ee := appErr("linux", keySSHAppInstall, err).(*Error); ee.Key != keySSHAppInstall {
		t.Errorf("linux: %v", ee)
	}
	if ee := appErr("darwin", keySSHAppInstall, errors.New("other")).(*Error); ee.Key != keySSHAppInstall {
		t.Errorf("darwin other: %v", ee)
	}
}

func testSigner(t *testing.T) ssh.Signer {
	t.Helper()
	_, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	s, err := ssh.NewSignerFromKey(priv)
	if err != nil {
		t.Fatal(err)
	}
	return s
}
