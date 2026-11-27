package engine

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

// Round 2 review, hole 1: a typed probe that is cancelled (or times out) while its
// unguarded dial is still in flight. net/http finishes such a dial and puts the
// connection into the shared idle pool; req.Close on the probe request does not
// apply to it. A later guarded request to the same name then reuses that
// connection without any dial, so no home-network check runs, and the request
// (with the access key) goes to whatever the name pointed at during the probe.
func TestR2CancelledTypedProbeLeavesUnguardedConnectionInPool(t *testing.T) {
	g, name := typedRig(t)
	e := g.r.e
	if _, err := e.ConnectFrom(context.Background(), name, fp(true)); err != nil { // stored as found
		t.Fatalf("found pick: %v", err)
	}
	var seen atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "" {
			seen.Add(1)
		}
		w.WriteHeader(200)
	}))
	defer srv.Close()
	inDial := make(chan struct{})
	release := make(chan struct{})
	var first atomic.Bool
	e.rawDial = func(ctx context.Context, network, addr string) (net.Conn, error) {
		if first.CompareAndSwap(false, true) {
			close(inDial)
			<-release
		}
		return (&net.Dialer{}).DialContext(context.Background(), network, srv.Listener.Addr().String())
	}
	g.set("8.8.8.8") // hostile network: the name now points outside
	pctx, cancel := context.WithCancel(withTypedProbe(context.Background(), []string{"homeassistant.local"}))
	probeDone := make(chan struct{})
	go func() {
		defer close(probeDone)
		req, _ := http.NewRequestWithContext(pctx, "GET", name+"/api/", nil)
		if resp, err := e.client.Do(req); err == nil {
			_ = resp.Body.Close()
		}
	}()
	<-inDial
	cancel() // the typed try times out / is cancelled while the dial is in flight
	<-probeDone
	close(release)
	time.Sleep(300 * time.Millisecond) // the dial finishes; net/http pools the connection

	req, _ := http.NewRequest("GET", name+"/api/backup/info", nil)
	req.Header.Set("Authorization", "Bearer secret-for-test")
	resp, err := e.client.Do(req)
	if err == nil {
		_ = resp.Body.Close()
	}
	if seen.Load() > 0 {
		t.Errorf("a guarded request with the access key reused a connection opened unguarded (err=%v)", err)
	}
}

// Round 2 review, question 5: typed address stored for a name that is also in the
// found list, then the person clicks the found card of the same name.
func TestR2FoundCardAfterTypedIsGuardedAgain(t *testing.T) {
	g, name := typedRig(t)
	e := g.r.e
	g.set("8.8.8.8")
	if _, err := e.ConnectFrom(context.Background(), name, fp(false)); err != nil {
		t.Fatalf("typed: %v", err)
	}
	_, err := e.ConnectFrom(context.Background(), name, fp(true))
	if !isOffNetwork(err) {
		t.Errorf("found card after typed: err=%v, want off-network refusal; guarded=%v how=%s", err, e.guarded("homeassistant.local"), e.store.Get().BaseHow)
	}
}
