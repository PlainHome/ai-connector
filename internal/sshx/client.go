// Package sshx is a small SSH client: public-key login only, no agent, no
// forwarding. Errors name what failed and never carry the private key or
// anything the server wrote on stderr.
package sshx

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"strings"
	"sync"
	"syscall"
	"time"

	"golang.org/x/crypto/ssh"
)

// DialOptions says where and how to connect.
type DialOptions struct {
	Addr    string // host:port
	User    string
	Signer  ssh.Signer
	HostKey ssh.PublicKey                                                     // nil: accept what the server presents; else it must match
	Timeout time.Duration                                                     // whole handshake; default 15 s
	Dial    func(ctx context.Context, network, addr string) (net.Conn, error) // nil: net.Dialer
}

var (
	// ErrHostKeyChanged: the server presented a key other than DialOptions.HostKey.
	ErrHostKeyChanged = errors.New("host key changed")
	// ErrAuth: the server refused the key.
	ErrAuth = errors.New("login refused")
	// ErrOutputTooLarge: a command wrote more than the caller allowed.
	ErrOutputTooLarge = errors.New("command output too large")
)

// Client is one logged-in connection.
type Client struct {
	c       *ssh.Client
	hostKey ssh.PublicKey
	once    sync.Once
	err     error
}

// Dial connects and logs in with the key. ctx and Timeout bound the dial and
// the handshake; when either ends the connection is closed.
func Dial(ctx context.Context, o DialOptions) (*Client, error) {
	if o.Signer == nil {
		return nil, errors.New("no key to log in with")
	}
	if o.Timeout <= 0 {
		o.Timeout = 15 * time.Second
	}
	ctx, cancel := context.WithTimeout(ctx, o.Timeout)
	defer cancel()

	dial := o.Dial
	if dial == nil {
		dial = (&net.Dialer{}).DialContext
	}
	conn, err := dial(ctx, "tcp", o.Addr)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if errors.Is(err, syscall.EHOSTUNREACH) {
			return nil, &connectError{}
		}
		return nil, errors.New("could not connect")
	}

	var seen ssh.PublicKey
	changed := false
	cfg := &ssh.ClientConfig{
		User:              o.User,
		HostKeyAlgorithms: hostKeyAlgos(o.HostKey),
		Auth:              []ssh.AuthMethod{ssh.PublicKeys(o.Signer)},
		HostKeyCallback: func(_ string, _ net.Addr, key ssh.PublicKey) error {
			seen = key
			if o.HostKey != nil && !bytes.Equal(o.HostKey.Marshal(), key.Marshal()) {
				changed = true
				return ErrHostKeyChanged
			}
			return nil
		},
	}

	type result struct {
		c   ssh.Conn
		ch  <-chan ssh.NewChannel
		rq  <-chan *ssh.Request
		err error
	}
	resCh := make(chan result, 1)
	go func() {
		c, ch, rq, err := ssh.NewClientConn(conn, o.Addr, cfg)
		resCh <- result{c, ch, rq, err}
	}()
	var r result
	select {
	case r = <-resCh:
	case <-ctx.Done():
		conn.Close()
		<-resCh
		return nil, ctx.Err()
	}
	if r.err != nil {
		conn.Close()
		switch {
		case changed:
			return nil, ErrHostKeyChanged
		case ctx.Err() != nil:
			return nil, ctx.Err()
		case seen != nil && strings.Contains(r.err.Error(), "unable to authenticate"):
			return nil, ErrAuth
		}
		return nil, errors.New("ssh handshake failed")
	}
	return &Client{c: ssh.NewClient(r.c, r.ch, r.rq), hostKey: seen}, nil
}

// hostKeyAlgos limits the negotiation to the pinned key's own type, so a server
// that holds several host keys cannot present another type and look "changed".
// nil (no pin) leaves the library defaults.
func hostKeyAlgos(pinned ssh.PublicKey) []string {
	if pinned == nil {
		return nil
	}
	switch t := pinned.Type(); t {
	case ssh.KeyAlgoRSA:
		return []string{ssh.KeyAlgoRSASHA512, ssh.KeyAlgoRSASHA256, ssh.KeyAlgoRSA}
	default:
		return []string{t}
	}
}

// HostKey is the key the server presented.
func (c *Client) HostKey() ssh.PublicKey { return c.hostKey }

// Close ends the connection. It is safe to call twice.
func (c *Client) Close() error {
	c.once.Do(func() { c.err = c.c.Close() })
	return c.err
}

// watch closes the session when ctx ends; call the returned func when done.
func watch(ctx context.Context, s *ssh.Session) (stop func()) {
	quit := make(chan struct{})
	finished := make(chan struct{})
	go func() {
		defer close(finished)
		select {
		case <-ctx.Done():
			s.Close()
		case <-quit:
		}
	}()
	return func() { close(quit); <-finished }
}

type limitWriter struct {
	buf  bytes.Buffer
	max  int
	over chan struct{}
	once sync.Once
	stop func() // ends the session when the limit is hit
}

func (w *limitWriter) Write(p []byte) (int, error) {
	if w.buf.Len()+len(p) > w.max {
		w.once.Do(func() {
			close(w.over)
			if w.stop != nil {
				go w.stop() // not inline: Close waits for the writer's goroutine
			}
		})
		return 0, ErrOutputTooLarge
	}
	return w.buf.Write(p)
}

func exitOf(err error) (int, error) {
	if err == nil {
		return 0, nil
	}
	var ee *ssh.ExitError
	if errors.As(err, &ee) {
		return ee.ExitStatus(), nil
	}
	return -1, errors.New("command ended without an exit status")
}

// Run runs cmd and returns its stdout. Output over maxOut bytes is an error
// (ErrOutputTooLarge), never a truncated success. A non-zero exit is not an
// error: it is returned in exit. Stderr is discarded.
func (c *Client) Run(ctx context.Context, cmd string, maxOut int) (string, int, error) {
	if err := ctx.Err(); err != nil {
		return "", -1, err
	}
	s, err := c.c.NewSession()
	if err != nil {
		return "", -1, errors.New("could not open a session")
	}
	defer s.Close()
	w := &limitWriter{max: maxOut, over: make(chan struct{})}
	w.stop = func() { s.Close() }
	s.Stdout = w
	stop := watch(ctx, s)
	defer stop()
	if err := s.Start(cmd); err != nil {
		if ctx.Err() != nil {
			return "", -1, ctx.Err()
		}
		return "", -1, errors.New("could not start the command")
	}
	werr := s.Wait()
	select {
	case <-w.over:
		return "", -1, ErrOutputTooLarge
	default:
	}
	if ctx.Err() != nil {
		return "", -1, ctx.Err()
	}
	exit, err := exitOf(werr)
	if err != nil {
		return "", -1, err
	}
	return w.buf.String(), exit, nil
}

// Stream runs cmd and hands its stdout to read. If read returns an error the
// command is stopped and that error is returned. Stderr is discarded.
func (c *Client) Stream(ctx context.Context, cmd string, read func(io.Reader) error) (int, error) {
	if err := ctx.Err(); err != nil {
		return -1, err
	}
	s, err := c.c.NewSession()
	if err != nil {
		return -1, errors.New("could not open a session")
	}
	defer s.Close()
	out, err := s.StdoutPipe()
	if err != nil {
		return -1, errors.New("could not open a session")
	}
	stop := watch(ctx, s)
	defer stop()
	if err := s.Start(cmd); err != nil {
		if ctx.Err() != nil {
			return -1, ctx.Err()
		}
		return -1, errors.New("could not start the command")
	}
	rerr := read(out)
	waitCh := make(chan error, 1)
	go func() { waitCh <- s.Wait() }()
	var werr error
	if rerr != nil {
		s.Close()
		werr = <-waitCh
	} else {
		werr = drainThenWait(out, s, waitCh)
	}
	if rerr != nil && !errors.Is(rerr, context.Canceled) && !errors.Is(rerr, context.DeadlineExceeded) {
		return -1, rerr
	}
	if ctx.Err() != nil {
		return -1, ctx.Err()
	}
	if rerr != nil {
		return -1, rerr
	}
	exit, err := exitOf(werr)
	if err != nil {
		return -1, fmt.Errorf("%w", err)
	}
	return exit, nil
}

// After the reader callback has returned, at most this much further output is
// discarded, for at most this long: a command that keeps writing is cut off.
const (
	drainMax  = 1 << 20
	drainTime = 2 * time.Second
)

// drainThenWait lets a command that is done reading finish: the rest of its
// output is discarded, but never more than drainMax bytes or drainTime. A
// command cut off that way has its session closed, and counts as having an
// exit status only if one had already arrived.
func drainThenWait(out io.Reader, s *ssh.Session, waitCh <-chan error) error {
	var n int64
	drained := make(chan struct{})
	go func() {
		n, _ = io.Copy(io.Discard, io.LimitReader(out, drainMax))
		close(drained)
	}()
	t := time.NewTimer(drainTime)
	defer t.Stop()
	cut := false
	select {
	case <-drained:
		cut = n >= drainMax
	case <-t.C:
		cut = true
	}
	if !cut {
		return <-waitCh // the command closed its output: its status follows
	}
	select {
	case err := <-waitCh:
		return err // the status had already arrived
	default:
	}
	s.Close()
	return <-waitCh
}

// connectError is "could not connect" that answers errors.Is for one cause
// (and has no Unwrap: the errno would make it a net.Error):
// "no route to host", which on macOS means the program has not been allowed to
// reach the local network. The text of the real error is dropped.
type connectError struct{}

func (*connectError) Error() string        { return "could not connect" }
func (*connectError) Is(target error) bool { return target == syscall.EHOSTUNREACH }
