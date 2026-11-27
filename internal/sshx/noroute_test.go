package sshx

import (
	"context"
	"errors"
	"net"
	"strings"
	"syscall"
	"testing"
	"time"
)

func TestDialKeepsNoRouteToHost(t *testing.T) {
	for _, c := range []struct {
		cause error
		want  bool
	}{{syscall.EHOSTUNREACH, true}, {syscall.ECONNREFUSED, false}} {
		_, err := Dial(context.Background(), DialOptions{Addr: "192.168.77.5:22", User: "root", Signer: newKey(t), Timeout: time.Second,
			Dial: func(context.Context, string, string) (net.Conn, error) {
				return nil, &net.OpError{Op: "dial", Net: "tcp", Err: c.cause}
			}})
		if err == nil || errors.Is(err, syscall.EHOSTUNREACH) != c.want {
			t.Errorf("%v: %v", c.cause, err)
		}
		if err != nil && strings.Contains(err.Error(), "192.168") {
			t.Errorf("address in the error: %v", err)
		}
	}
}
