// Package sshtest is an in-process SSH server for tests. It accepts public-key
// logins only, runs "exec" requests through a callback and refuses everything
// else (shells, PTYs, subsystems, forwards).
package sshtest

import (
	"crypto/ed25519"
	"crypto/rand"
	"errors"
	"io"
	"net"
	"sync"
	"testing"

	"golang.org/x/crypto/ssh"
)

// Server is a running test server. Addr is host:port on 127.0.0.1.
// HostKey is the host key the server started with and never changes (safe to
// read at any time). After Rotate, use CurrentHostKey for the key in force.
type Server struct {
	Addr    string
	HostKey ssh.PublicKey

	tb       testing.TB
	ln       net.Listener
	authFn   func() []ssh.PublicKey
	execFn   func(cmd string, stdout io.Writer) int
	mu       sync.Mutex
	signer   ssh.Signer
	conns    map[net.Conn]struct{}
	closed   bool
	attempts []string
	wg       sync.WaitGroup
}

func newSigner(tb testing.TB) ssh.Signer {
	tb.Helper()
	_, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		tb.Fatalf("sshtest: generating a host key: %v", err)
	}
	s, err := ssh.NewSignerFromKey(priv)
	if err != nil {
		tb.Fatalf("sshtest: host key signer: %v", err)
	}
	return s
}

// Start listens on 127.0.0.1:0 and stops the server with t.Cleanup.
// authorized is called on every login, so a test can add or remove a key later.
// exec runs a command, writes its stdout and returns the exit status.
func Start(t testing.TB, authorized func() []ssh.PublicKey, exec func(cmd string, stdout io.Writer) (exit int)) *Server {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("sshtest: listen: %v", err)
	}
	s := &Server{tb: t, ln: ln, authFn: authorized, execFn: exec, conns: map[net.Conn]struct{}{}}
	s.signer = newSigner(t)
	s.HostKey = s.signer.PublicKey()
	s.Addr = ln.Addr().String()
	s.wg.Add(1)
	go s.accept()
	t.Cleanup(s.stop)
	return s
}

// Rotate gives connections made from now on a new host key.
func (s *Server) Rotate() {
	sg := newSigner(s.tb)
	s.mu.Lock()
	s.signer = sg
	s.mu.Unlock()
}

// CurrentHostKey is the key presented to connections made now.
func (s *Server) CurrentHostKey() ssh.PublicKey {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.signer.PublicKey()
}

// Attempts lists the password-like login methods clients tried
// ("password", "keyboard-interactive"). Empty when the client only used keys.
func (s *Server) Attempts() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]string(nil), s.attempts...)
}

func (s *Server) note(m string) {
	s.mu.Lock()
	s.attempts = append(s.attempts, m)
	s.mu.Unlock()
}

func (s *Server) stop() {
	s.mu.Lock()
	s.closed = true
	for c := range s.conns {
		c.Close()
	}
	s.mu.Unlock()
	s.ln.Close()
	s.wg.Wait()
}

func (s *Server) accept() {
	defer s.wg.Done()
	for {
		c, err := s.ln.Accept()
		if err != nil {
			return
		}
		s.mu.Lock()
		if s.closed {
			s.mu.Unlock()
			c.Close()
			return
		}
		s.conns[c] = struct{}{}
		signer := s.signer
		s.wg.Add(1)
		s.mu.Unlock()
		go s.serve(c, signer)
	}
}

func (s *Server) serve(c net.Conn, signer ssh.Signer) {
	defer s.wg.Done()
	defer func() {
		c.Close()
		s.mu.Lock()
		delete(s.conns, c)
		s.mu.Unlock()
	}()
	cfg := &ssh.ServerConfig{
		PublicKeyCallback: func(_ ssh.ConnMetadata, key ssh.PublicKey) (*ssh.Permissions, error) {
			for _, k := range s.authFn() {
				if k != nil && string(k.Marshal()) == string(key.Marshal()) {
					return &ssh.Permissions{}, nil
				}
			}
			return nil, errors.New("key not authorized")
		},
		PasswordCallback: func(ssh.ConnMetadata, []byte) (*ssh.Permissions, error) {
			s.note("password")
			return nil, errors.New("refused")
		},
		KeyboardInteractiveCallback: func(ssh.ConnMetadata, ssh.KeyboardInteractiveChallenge) (*ssh.Permissions, error) {
			s.note("keyboard-interactive")
			return nil, errors.New("refused")
		},
	}
	cfg.AddHostKey(signer)
	sc, chans, reqs, err := ssh.NewServerConn(c, cfg)
	if err != nil {
		return
	}
	defer sc.Close()
	var cw sync.WaitGroup
	defer cw.Wait()
	cw.Add(1)
	go func() { defer cw.Done(); ssh.DiscardRequests(reqs) }() // global requests, incl. forwards: refused
	for nc := range chans {
		if nc.ChannelType() != "session" {
			nc.Reject(ssh.UnknownChannelType, "not supported")
			continue
		}
		ch, creqs, err := nc.Accept()
		if err != nil {
			continue
		}
		cw.Add(1)
		go func() { defer cw.Done(); s.session(ch, creqs) }()
	}
}

func (s *Server) session(ch ssh.Channel, reqs <-chan *ssh.Request) {
	defer ch.Close()
	var done sync.WaitGroup
	defer done.Wait()
	for r := range reqs {
		if r.Type != "exec" {
			if r.WantReply {
				r.Reply(false, nil)
			}
			continue
		}
		var p struct{ Cmd string }
		if ssh.Unmarshal(r.Payload, &p) != nil {
			r.Reply(false, nil)
			continue
		}
		r.Reply(true, nil)
		done.Add(1)
		go func() {
			defer done.Done()
			code := s.execFn(p.Cmd, ch)
			ch.SendRequest("exit-status", false, ssh.Marshal(struct{ Status uint32 }{uint32(code)}))
			ch.CloseWrite()
			ch.Close()
		}()
	}
}
