package ha

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
	"syscall"
	"testing"
)

type refusing struct{ err error }

func (r refusing) RoundTrip(req *http.Request) (*http.Response, error) {
	return nil, &url.Error{Op: req.Method, URL: req.URL.String(), Err: &net.OpError{Op: "dial", Net: "tcp", Err: r.err}}
}

// The flattened error keeps "no route to host" for errors.Is and nothing else.
func TestProbeKeepsNoRouteToHost(t *testing.T) {
	noRoute := os.NewSyscallError("connect", syscall.EHOSTUNREACH)
	_, err := ProbeWith(context.Background(), &http.Client{Transport: refusing{noRoute}}, "http://192.168.77.5:8123")
	if !errors.Is(err, syscall.EHOSTUNREACH) {
		t.Fatalf("lost the cause: %v", err)
	}
	if strings.Contains(err.Error(), "192.168.77.5") {
		t.Fatalf("address in the error: %v", err)
	}
	// any other failure is not marked
	_, err = ProbeWith(context.Background(), &http.Client{Transport: refusing{os.NewSyscallError("connect", syscall.ECONNREFUSED)}}, "http://192.168.77.5:8123")
	if err == nil || errors.Is(err, syscall.EHOSTUNREACH) {
		t.Fatalf("wrongly marked: %v", err)
	}
}
