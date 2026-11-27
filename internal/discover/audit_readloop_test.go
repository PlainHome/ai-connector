package discover

import (
	"context"
	"errors"
	"net"
	"syscall"
	"testing"
	"time"
)

// scriptConn replays a list of reads, then reports a closed connection.
type scriptConn struct {
	reads []scriptRead
	i     int
	calls int
}

type scriptRead struct {
	data []byte
	err  error
}

func (s *scriptConn) ReadFromUDP(b []byte) (int, *net.UDPAddr, error) {
	s.calls++
	if s.i >= len(s.reads) {
		return 0, nil, net.ErrClosed
	}
	r := s.reads[s.i]
	s.i++
	n := copy(b, r.data)
	return n, &net.UDPAddr{IP: net.ParseIP("192.168.1.20"), Port: 5353}, r.err
}

func runLoop(t *testing.T, c udpReader) (got [][]byte) {
	t.Helper()
	done := make(chan struct{})
	go func() {
		defer close(done)
		readLoop(c, func(_ net.IP, pkt []byte) { got = append(got, append([]byte(nil), pkt...)) })
	}()
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("readLoop did not end")
	}
	return got
}

func TestAuditReadLoopSurvivesTooLongWithData(t *testing.T) {
	for name, errv := range map[string]error{
		"unix":    syscall.EMSGSIZE,
		"windows": syscall.Errno(10040),
		"wrapped": &net.OpError{Op: "read", Err: syscall.Errno(10040)},
	} {
		long := make([]byte, maxPacket+1)
		for i := range long {
			long[i] = 'X'
		}
		c := &scriptConn{reads: []scriptRead{
			{data: long, err: errv},
			{data: []byte("good-one"), err: nil},
			{data: []byte("trunc"), err: errv}, // data plus too-long: never handed on
			{data: []byte("good-two")},
		}}
		got := runLoop(t, c)
		if len(got) != 2 || string(got[0]) != "good-one" || string(got[1]) != "good-two" {
			t.Fatalf("%s: handled %q, want exactly the two good answers", name, got)
		}
		if c.calls != 5 {
			t.Errorf("%s: %d reads, want 5 (4 scripted + the closing one)", name, c.calls)
		}
	}
}

func TestAuditReadLoopEndsOnFatalErrorWithoutSpinning(t *testing.T) {
	c := &scriptConn{reads: []scriptRead{{data: []byte("a")}, {err: net.ErrClosed}, {data: []byte("never")}}}
	got := runLoop(t, c)
	if len(got) != 1 || c.calls != 2 {
		t.Fatalf("handled %d, reads %d; want 1 and 2", len(got), c.calls)
	}
	// some other fatal error too
	c2 := &scriptConn{reads: []scriptRead{{err: errors.New("boom")}, {data: []byte("never")}}}
	if got := runLoop(t, c2); len(got) != 0 || c2.calls != 1 {
		t.Fatalf("boom: handled %d, reads %d", len(got), c2.calls)
	}
}

func TestAuditReadLoopEndsWhenContextClosesTheSocket(t *testing.T) {
	conn, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Skip(err)
	}
	defer conn.Close()
	ctx, cancel := context.WithCancel(context.Background())
	stop := context.AfterFunc(ctx, func() { conn.Close() })
	defer stop()
	go func() { time.Sleep(100 * time.Millisecond); cancel() }()
	runLoop(t, conn)
}

func TestAuditReadLoopOversizedRealDatagramIsNotParsed(t *testing.T) {
	conn, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Skip(err)
	}
	defer conn.Close()
	tx, err := net.DialUDP("udp4", nil, conn.LocalAddr().(*net.UDPAddr))
	if err != nil {
		t.Skip(err)
	}
	defer tx.Close()
	_, _ = tx.Write(make([]byte, maxPacket+500))
	_, _ = tx.Write([]byte("fine"))
	go func() { time.Sleep(300 * time.Millisecond); conn.Close() }()
	got := runLoop(t, conn)
	for _, g := range got {
		if len(g) > maxPacket {
			t.Fatalf("a datagram of %d bytes was handed on", len(g))
		}
	}
	if len(got) != 1 || string(got[0]) != "fine" {
		t.Fatalf("handled %q, want just \"fine\"", got)
	}
}
