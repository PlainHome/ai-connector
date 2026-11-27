package sshx

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"errors"
	"io"
	"net"
	"runtime"
	"strings"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"

	"github.com/plainhome/ai-connector/internal/sshx/sshtest"
)

func newKey(t *testing.T) ssh.Signer {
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

// setup starts a server whose exec handler is h. The handler gets a channel
// closed at test end, so a blocked command never outlives the test.
func setup(t *testing.T, h func(cmd string, w io.Writer, release <-chan struct{}) int) (*sshtest.Server, ssh.Signer) {
	t.Helper()
	k := newKey(t)
	release := make(chan struct{})
	srv := sshtest.Start(t, func() []ssh.PublicKey { return []ssh.PublicKey{k.PublicKey()} },
		func(cmd string, w io.Writer) int { return h(cmd, w, release) })
	t.Cleanup(func() { close(release) }) // runs before the server's own cleanup
	return srv, k
}

func echo(cmd string, w io.Writer, _ <-chan struct{}) int {
	switch {
	case cmd == "fail":
		io.WriteString(w, "partial")
		return 3
	case strings.HasPrefix(cmd, "say "):
		io.WriteString(w, strings.TrimPrefix(cmd, "say "))
	}
	return 0
}

func dial(t *testing.T, srv *sshtest.Server, k ssh.Signer, hk ssh.PublicKey) *Client {
	t.Helper()
	c, err := Dial(context.Background(), DialOptions{Addr: srv.Addr, User: "root", Signer: k, HostKey: hk, Timeout: 5 * time.Second})
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	t.Cleanup(func() { c.Close() })
	return c
}

func TestRunReturnsStdoutAndExit(t *testing.T) {
	srv, k := setup(t, echo)
	c := dial(t, srv, k, nil)
	out, exit, err := c.Run(context.Background(), "say hello", 100)
	if err != nil || out != "hello" || exit != 0 {
		t.Fatalf("got %q %d %v", out, exit, err)
	}
	out, exit, err = c.Run(context.Background(), "fail", 100)
	if err != nil || exit != 3 || out != "partial" {
		t.Fatalf("got %q %d %v", out, exit, err)
	}
	if !bytes.Equal(c.HostKey().Marshal(), srv.HostKey.Marshal()) {
		t.Fatal("HostKey does not report the server's key")
	}
}

func TestWrongKeyIsErrAuth(t *testing.T) {
	srv, _ := setup(t, echo)
	_, err := Dial(context.Background(), DialOptions{Addr: srv.Addr, User: "root", Signer: newKey(t), Timeout: 5 * time.Second})
	if !errors.Is(err, ErrAuth) {
		t.Fatalf("got %v", err)
	}
}

func TestPinnedHostKeyMismatch(t *testing.T) {
	srv, k := setup(t, echo)
	c := dial(t, srv, k, nil)
	pinned := c.HostKey()
	c.Close()
	dial(t, srv, k, pinned) // same key: fine
	srv.Rotate()
	_, err := Dial(context.Background(), DialOptions{Addr: srv.Addr, User: "root", Signer: k, HostKey: pinned, Timeout: 5 * time.Second})
	if !errors.Is(err, ErrHostKeyChanged) {
		t.Fatalf("got %v", err)
	}
	// without a pin the new key is accepted and reported
	c2 := dial(t, srv, k, nil)
	if bytes.Equal(c2.HostKey().Marshal(), pinned.Marshal()) {
		t.Fatal("expected the rotated key")
	}
}

func block(cmd string, w io.Writer, release <-chan struct{}) int {
	io.WriteString(w, "started")
	<-release
	return 0
}

func TestCancelDuringRun(t *testing.T) {
	srv, k := setup(t, block)
	c := dial(t, srv, k, nil)
	ctx, cancel := context.WithCancel(context.Background())
	time.AfterFunc(100*time.Millisecond, cancel)
	start := time.Now()
	_, _, err := c.Run(ctx, "x", 100)
	if !errors.Is(err, context.Canceled) || time.Since(start) > 2*time.Second {
		t.Fatalf("got %v after %v", err, time.Since(start))
	}
}

func TestCancelDuringStreamReturnsPromptly(t *testing.T) {
	srv, k := setup(t, block)
	c := dial(t, srv, k, nil)
	ctx, cancel := context.WithCancel(context.Background())
	time.AfterFunc(200*time.Millisecond, cancel)
	start := time.Now()
	_, err := c.Stream(ctx, "x", func(r io.Reader) error {
		_, err := io.Copy(io.Discard, r)
		return err
	})
	if !errors.Is(err, context.Canceled) || time.Since(start) > 2*time.Second {
		t.Fatalf("got %v after %v", err, time.Since(start))
	}
}

func TestRunOverMaxOutIsAnError(t *testing.T) {
	srv, k := setup(t, func(cmd string, w io.Writer, _ <-chan struct{}) int {
		w.Write(bytes.Repeat([]byte("a"), 5000))
		return 0
	})
	c := dial(t, srv, k, nil)
	out, _, err := c.Run(context.Background(), "x", 1000)
	if !errors.Is(err, ErrOutputTooLarge) || out != "" {
		t.Fatalf("got %d bytes, %v", len(out), err)
	}
	if out, _, err := c.Run(context.Background(), "x", 5000); err != nil || len(out) != 5000 {
		t.Fatalf("exactly maxOut must pass: %d %v", len(out), err)
	}
}

func TestStreamFiveMegabytesIntact(t *testing.T) {
	const n = 5 << 20
	data := make([]byte, n)
	rand.Read(data)
	srv, k := setup(t, func(cmd string, w io.Writer, _ <-chan struct{}) int {
		w.Write(data)
		return 7
	})
	c := dial(t, srv, k, nil)
	var got bytes.Buffer
	exit, err := c.Stream(context.Background(), "x", func(r io.Reader) error {
		_, err := io.Copy(&got, r)
		return err
	})
	if err != nil || exit != 7 {
		t.Fatalf("exit %d err %v", exit, err)
	}
	if !bytes.Equal(got.Bytes(), data) {
		t.Fatalf("stream differs: got %d bytes", got.Len())
	}
}

func TestStreamReadErrorStopsCommand(t *testing.T) {
	srv, k := setup(t, block)
	c := dial(t, srv, k, nil)
	boom := errors.New("boom")
	_, err := c.Stream(context.Background(), "x", func(r io.Reader) error { return boom })
	if !errors.Is(err, boom) {
		t.Fatalf("got %v", err)
	}
}

func TestNoPasswordOrInteractiveOffered(t *testing.T) {
	srv, k := setup(t, echo)
	c := dial(t, srv, k, nil)
	c.Close()
	// a refused key makes a client that had password methods fall back to them
	_, err := Dial(context.Background(), DialOptions{Addr: srv.Addr, User: "root", Signer: newKey(t), Timeout: 5 * time.Second})
	if !errors.Is(err, ErrAuth) {
		t.Fatal(err)
	}
	if a := srv.Attempts(); len(a) != 0 {
		t.Fatalf("password-like methods tried: %v", a)
	}
}

func TestErrorsCarryNoServerText(t *testing.T) {
	srv, _ := setup(t, echo)
	_, err := Dial(context.Background(), DialOptions{Addr: srv.Addr, User: "root", Signer: newKey(t), Timeout: 5 * time.Second})
	if err == nil || strings.Contains(err.Error(), "authorized") {
		t.Fatalf("got %v", err)
	}
}

func TestDialContextCancelDuringHandshake(t *testing.T) {
	srv, k := setup(t, echo)
	ctx, cancel := context.WithCancel(context.Background())
	_ = srv
	_, err := Dial(ctx, DialOptions{Addr: srv.Addr, User: "root", Signer: k,
		Dial: func(ctx context.Context, n, a string) (net.Conn, error) {
			cancel() // the context ends right after the TCP connect
			return (&net.Dialer{}).DialContext(context.Background(), n, a)
		}})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("got %v", err)
	}
}

func TestDialTimeoutWhenServerSilent(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	go func() {
		c, err := ln.Accept()
		if err == nil {
			defer c.Close()
			io.Copy(io.Discard, c) // never answers
		}
	}()
	start := time.Now()
	_, err = Dial(context.Background(), DialOptions{Addr: ln.Addr().String(), User: "u", Signer: newKey(t), Timeout: 300 * time.Millisecond})
	if !errors.Is(err, context.DeadlineExceeded) || time.Since(start) > 3*time.Second {
		t.Fatalf("got %v after %v", err, time.Since(start))
	}
}

func TestCloseLeavesNoGoroutines(t *testing.T) {
	srv, k := setup(t, echo)
	runtime.GC()
	time.Sleep(50 * time.Millisecond)
	before := runtime.NumGoroutine()
	c, err := Dial(context.Background(), DialOptions{Addr: srv.Addr, User: "root", Signer: k, Timeout: 5 * time.Second})
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 3; i++ {
		c.Run(context.Background(), "say x", 10)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	c.Run(ctx, "say x", 10)
	c.Close()
	c.Close() // twice is fine
	deadline := time.Now().Add(3 * time.Second)
	for runtime.NumGoroutine() > before && time.Now().Before(deadline) {
		time.Sleep(20 * time.Millisecond)
	}
	if after := runtime.NumGoroutine(); after > before {
		buf := make([]byte, 1<<16)
		t.Fatalf("goroutines: %d before, %d after\n%s", before, after, buf[:runtime.Stack(buf, true)])
	}
}

func TestRunOverMaxOutStopsEndlessCommand(t *testing.T) {
	srv, k := setup(t, func(cmd string, w io.Writer, _ <-chan struct{}) int {
		chunk := bytes.Repeat([]byte("a"), 64<<10)
		for {
			if _, err := w.Write(chunk); err != nil {
				return 1
			}
		}
	})
	c := dial(t, srv, k, nil)
	done := make(chan error, 1)
	go func() {
		_, _, err := c.Run(context.Background(), "x", 1000)
		done <- err
	}()
	select {
	case err := <-done:
		if !errors.Is(err, ErrOutputTooLarge) {
			t.Fatalf("got %v", err)
		}
	case <-time.After(2 * time.Second):
		c.Close() // unblock the stuck Run so the test can end
		t.Fatal("Run did not stop an endless command after maxOut")
	}
}

func TestStreamReaderErrorBeatsCancel(t *testing.T) {
	srv, k := setup(t, block)
	c := dial(t, srv, k, nil)
	ctx, cancel := context.WithCancel(context.Background())
	boom := errors.New("boom")
	_, err := c.Stream(ctx, "x", func(r io.Reader) error {
		cancel()
		time.Sleep(50 * time.Millisecond)
		return boom
	})
	if !errors.Is(err, boom) {
		t.Fatalf("got %v", err)
	}
}

func TestPinnedHostKeyWithSeveralServerKeyTypes(t *testing.T) {
	// the pinned key's type is the only one the client asks for
	srv, k := setup(t, echo)
	pinned := dial(t, srv, k, nil).HostKey()
	c := dial(t, srv, k, pinned)
	if c.HostKey().Type() != pinned.Type() {
		t.Fatal("type differs")
	}
	if got := hostKeyAlgos(pinned); len(got) != 1 || got[0] != ssh.KeyAlgoED25519 {
		t.Fatalf("algos %v", got)
	}
	if got := hostKeyAlgos(nil); got != nil {
		t.Fatalf("unpinned must leave defaults: %v", got)
	}
}

// E8g: after the reader has returned, further output is not drained forever.
func TestE8gStreamDoesNotDrainAnEndlessWriter(t *testing.T) {
	srv, k := setup(t, func(cmd string, w io.Writer, release <-chan struct{}) int {
		chunk := make([]byte, 32<<10)
		io.WriteString(w, "TARDONE")
		for {
			select {
			case <-release:
				return 0
			default:
			}
			if _, err := w.Write(chunk); err != nil {
				return 0
			}
		}
	})
	c := dial(t, srv, k, nil)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	start := time.Now()
	_, err := c.Stream(ctx, "x", func(r io.Reader) error {
		b := make([]byte, 7)
		_, err := io.ReadFull(r, b)
		return err
	})
	if took := time.Since(start); took > 6*time.Second {
		t.Fatalf("Stream drained for %v", took)
	}
	if err == nil || ctx.Err() != nil {
		t.Fatalf("an endless writer has no exit status; want the existing error, got %v (ctx %v)", err, ctx.Err())
	}
}

// E8g: a writer that finishes inside the limit still gives its exit status.
func TestE8gStreamSmallTrailingOutputKeepsExit(t *testing.T) {
	srv, k := setup(t, func(cmd string, w io.Writer, _ <-chan struct{}) int {
		io.WriteString(w, "TARDONE")
		w.Write(make([]byte, 300<<10))
		return 0
	})
	c := dial(t, srv, k, nil)
	exit, err := c.Stream(context.Background(), "x", func(r io.Reader) error {
		b := make([]byte, 7)
		_, err := io.ReadFull(r, b)
		return err
	})
	if err != nil || exit != 0 {
		t.Fatalf("exit %d err %v", exit, err)
	}
}
