package discover

import (
	"errors"
	"net"
	"syscall"
	"testing"
)

type fakeRead struct {
	steps []func(b []byte) (int, *net.UDPAddr, error)
}

func (f *fakeRead) ReadFromUDP(b []byte) (int, *net.UDPAddr, error) {
	if len(f.steps) == 0 {
		return 0, nil, net.ErrClosed
	}
	s := f.steps[0]
	f.steps = f.steps[1:]
	return s(b)
}

// A read that returns data together with a "message too long" error (Windows) must
// not end the loop; the next whole datagram is still handled; a closed socket ends it.
func TestReadLoopGoesOnAfterAnOversizedDatagram(t *testing.T) {
	from := &net.UDPAddr{IP: net.ParseIP("192.0.2.7"), Port: 5353}
	for _, tooLong := range []error{syscall.EMSGSIZE, syscall.Errno(10040)} {
		f := &fakeRead{steps: []func([]byte) (int, *net.UDPAddr, error){
			func(b []byte) (int, *net.UDPAddr, error) { return len(b), from, tooLong },
			func(b []byte) (int, *net.UDPAddr, error) { return copy(b, "good"), from, nil },
			func(b []byte) (int, *net.UDPAddr, error) { return 0, nil, net.ErrClosed },
			func(b []byte) (int, *net.UDPAddr, error) {
				t.Error("read after the socket was closed")
				return 0, from, nil
			},
		}}
		var got []string
		readLoop(f, func(_ net.IP, p []byte) { got = append(got, string(p)) })
		if len(got) != 1 || got[0] != "good" {
			t.Fatalf("%v: handled %q, want only the good datagram", tooLong, got)
		}
	}
	if isTooLong(errors.New("other")) {
		t.Fatal("an unrelated error counted as too long")
	}
}
