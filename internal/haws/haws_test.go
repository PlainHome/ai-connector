package haws

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
)

const testToken = "super-secret-token-value"

// fakeHA serves /api/websocket. handler runs after a successful auth.
func fakeHA(t *testing.T, handler func(ctx context.Context, c *websocket.Conn)) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/websocket" {
			http.NotFound(w, r)
			return
		}
		c, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		defer c.CloseNow()
		ctx := r.Context()
		_ = wsjson.Write(ctx, c, map[string]any{"type": "auth_required", "ha_version": "test"})
		var auth map[string]any
		if err := wsjson.Read(ctx, c, &auth); err != nil {
			return
		}
		if auth["type"] != "auth" || auth["access_token"] != testToken {
			_ = wsjson.Write(ctx, c, map[string]any{"type": "auth_invalid", "message": "Invalid access token or password"})
			return
		}
		_ = wsjson.Write(ctx, c, map[string]any{"type": "auth_ok", "ha_version": "test"})
		if handler != nil {
			handler(ctx, c)
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

func ctx5(t *testing.T) context.Context {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	t.Cleanup(cancel)
	return ctx
}

func TestDialAuthOK(t *testing.T) {
	srv := fakeHA(t, nil)
	conn, err := Dial(ctx5(t), srv.URL, testToken)
	if err != nil {
		t.Fatal(err)
	}
	if err := conn.Close(); err != nil {
		t.Logf("close: %v", err)
	}
}

func TestDialAuthInvalid(t *testing.T) {
	srv := fakeHA(t, nil)
	bad := "wrong-token-xyz"
	_, err := Dial(ctx5(t), srv.URL, bad)
	if err == nil {
		t.Fatal("expected error")
	}
	if strings.Contains(err.Error(), bad) || strings.Contains(err.Error(), testToken) {
		t.Fatalf("error contains token: %v", err)
	}
}

func TestCallMatchesID(t *testing.T) {
	srv := fakeHA(t, func(ctx context.Context, c *websocket.Conn) {
		for {
			var m map[string]any
			if err := wsjson.Read(ctx, c, &m); err != nil {
				return
			}
			id := m["id"]
			// a stray result for another id must be ignored
			_ = wsjson.Write(ctx, c, map[string]any{"id": 9999, "type": "result", "success": true, "result": "stray"})
			_ = wsjson.Write(ctx, c, map[string]any{"id": id, "type": "result", "success": true, "result": map[string]any{"echo": m["type"]}})
		}
	})
	conn, err := Dial(ctx5(t), srv.URL, testToken)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	for _, typ := range []string{"get_config", "ping"} {
		raw, err := conn.Call(ctx5(t), map[string]any{"type": typ})
		if err != nil {
			t.Fatal(err)
		}
		var got struct{ Echo string }
		if err := json.Unmarshal(raw, &got); err != nil || got.Echo != typ {
			t.Fatalf("got %s err %v, want echo %s", raw, err, typ)
		}
	}
}

func TestCallErrorResult(t *testing.T) {
	srv := fakeHA(t, func(ctx context.Context, c *websocket.Conn) {
		var m map[string]any
		if err := wsjson.Read(ctx, c, &m); err != nil {
			return
		}
		_ = wsjson.Write(ctx, c, map[string]any{"id": m["id"], "type": "result", "success": false,
			"error": map[string]any{"code": "unknown_command", "message": "nope"}})
	})
	conn, err := Dial(ctx5(t), srv.URL, testToken)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	_, err = conn.Call(ctx5(t), map[string]any{"type": "bogus"})
	var he *Error
	if !errors.As(err, &he) || he.Code != "unknown_command" || he.Message != "nope" {
		t.Fatalf("got %v", err)
	}
}

func TestSubscribe(t *testing.T) {
	srv := fakeHA(t, func(ctx context.Context, c *websocket.Conn) {
		var m map[string]any
		if err := wsjson.Read(ctx, c, &m); err != nil {
			return
		}
		_ = wsjson.Write(ctx, c, map[string]any{"id": m["id"], "type": "result", "success": true, "result": nil})
		for i := 0; i < 3; i++ {
			_ = wsjson.Write(ctx, c, map[string]any{"id": m["id"], "type": "event", "event": i})
		}
	})
	conn, err := Dial(ctx5(t), srv.URL, testToken)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	n := 0
	err = conn.Subscribe(ctx5(t), map[string]any{"type": "subscribe_events"}, func(json.RawMessage) bool {
		n++
		return n == 2
	})
	if err != nil || n != 2 {
		t.Fatalf("n=%d err=%v", n, err)
	}
}

func TestDialErrorHasNoUserinfo(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_, err := Dial(ctx, "http://user:pw@127.0.0.1:1", testToken)
	if err == nil {
		t.Fatal("expected a dial error")
	}
	if strings.Contains(err.Error(), "pw") || strings.Contains(err.Error(), "user:") {
		t.Fatalf("error leaks userinfo: %v", err)
	}
}

func echoServer(t *testing.T) *httptest.Server {
	return fakeHA(t, func(ctx context.Context, c *websocket.Conn) {
		for {
			var m map[string]any
			if err := wsjson.Read(ctx, c, &m); err != nil {
				return
			}
			_ = wsjson.Write(ctx, c, map[string]any{"id": m["id"], "type": "result", "success": true, "result": m["n"]})
		}
	})
}

func waitDone(t *testing.T, c *Conn) {
	t.Helper()
	select {
	case <-c.Done():
	case <-time.After(5 * time.Second):
		t.Fatal("reader goroutine did not stop")
	}
}

func TestConcurrentCalls(t *testing.T) {
	// the server collects 20 requests, then answers them in reverse order
	const n = 20
	srv := fakeHA(t, func(ctx context.Context, c *websocket.Conn) {
		var ms []map[string]any
		for len(ms) < n {
			var m map[string]any
			if err := wsjson.Read(ctx, c, &m); err != nil {
				return
			}
			ms = append(ms, m)
		}
		for i := n - 1; i >= 0; i-- {
			_ = wsjson.Write(ctx, c, map[string]any{"id": ms[i]["id"], "type": "result", "success": true, "result": ms[i]["n"]})
		}
		for { // keep reading so the close handshake is answered
			var m map[string]any
			if wsjson.Read(ctx, c, &m) != nil {
				return
			}
		}
	})
	conn, err := Dial(ctx5(t), srv.URL, testToken)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	var wg sync.WaitGroup
	errs := make(chan error, n)
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			raw, err := conn.Call(ctx5(t), map[string]any{"type": "x", "n": i})
			if err != nil {
				errs <- err
				return
			}
			var got int
			if json.Unmarshal(raw, &got) != nil || got != i {
				errs <- fmt.Errorf("call %d got %s", i, raw)
			}
		}(i)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Error(err)
	}
}

// subServer answers a subscribe with a result, records unsubscribes, and
// echoes every other command. Events are pushed on demand through push.
type subServer struct {
	unsub chan map[string]any
	push  chan any
	subID chan int
}

func newSubServer(t *testing.T) (*httptest.Server, *subServer) {
	s := &subServer{unsub: make(chan map[string]any, 4), push: make(chan any, 16), subID: make(chan int, 1)}
	srv := fakeHA(t, func(ctx context.Context, c *websocket.Conn) {
		go func() {
			id := <-s.subID
			for {
				select {
				case ev := <-s.push:
					_ = wsjson.Write(ctx, c, map[string]any{"id": id, "type": "event", "event": ev})
				case <-ctx.Done():
					return
				}
			}
		}()
		for {
			var m map[string]any
			if err := wsjson.Read(ctx, c, &m); err != nil {
				return
			}
			switch m["type"] {
			case "subscribe_events":
				_ = wsjson.Write(ctx, c, map[string]any{"id": m["id"], "type": "result", "success": true, "result": nil})
				s.subID <- int(m["id"].(float64))
			case "unsubscribe_events":
				s.unsub <- m
				_ = wsjson.Write(ctx, c, map[string]any{"id": m["id"], "type": "result", "success": true, "result": nil})
			default:
				_ = wsjson.Write(ctx, c, map[string]any{"id": m["id"], "type": "result", "success": true, "result": m["n"]})
			}
		}
	})
	return srv, s
}

func TestCallDuringSubscribe(t *testing.T) {
	srv, s := newSubServer(t)
	conn, err := Dial(ctx5(t), srv.URL, testToken)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	first := make(chan struct{})
	finish := make(chan struct{})
	subDone := make(chan error, 1)
	go func() {
		n := 0
		subDone <- conn.Subscribe(ctx5(t), map[string]any{"type": "subscribe_events"}, func(json.RawMessage) bool {
			n++
			if n == 1 {
				close(first)
				return false // hold the subscription open
			}
			close(finish)
			return true
		})
	}()
	s.push <- 1
	<-first
	for i := 0; i < 3; i++ {
		raw, err := conn.Call(ctx5(t), map[string]any{"type": "ping", "n": i})
		if err != nil || string(raw) != fmt.Sprint(i) {
			t.Fatalf("call %d: %s %v", i, raw, err)
		}
	}
	select {
	case err := <-subDone:
		t.Fatalf("subscription ended early: %v", err)
	default:
	}
	s.push <- 2
	<-finish
	if err := <-subDone; err != nil {
		t.Fatal(err)
	}
}

func TestCallInsideOnEvent(t *testing.T) {
	srv, s := newSubServer(t)
	conn, err := Dial(ctx5(t), srv.URL, testToken)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	s.push <- "a"
	var callErr error
	err = conn.Subscribe(ctx5(t), map[string]any{"type": "subscribe_events"}, func(json.RawMessage) bool {
		_, callErr = conn.Call(ctx5(t), map[string]any{"type": "ping", "n": 1})
		return true
	})
	if err != nil || callErr != nil {
		t.Fatalf("subscribe %v, inner call %v", err, callErr)
	}
}

func TestCancelledCallLeavesConnUsable(t *testing.T) {
	release := make(chan struct{})
	srv := fakeHA(t, func(ctx context.Context, c *websocket.Conn) {
		var first map[string]any
		for {
			var m map[string]any
			if err := wsjson.Read(ctx, c, &m); err != nil {
				return
			}
			if m["type"] == "slow" {
				first = m
				continue
			}
			if first != nil { // answer the slow one late, then the new one
				<-release
				_ = wsjson.Write(ctx, c, map[string]any{"id": first["id"], "type": "result", "success": true, "result": "late"})
				first = nil
			}
			_ = wsjson.Write(ctx, c, map[string]any{"id": m["id"], "type": "result", "success": true, "result": m["n"]})
		}
	})
	conn, err := Dial(ctx5(t), srv.URL, testToken)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	cctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	if _, err := conn.Call(cctx, map[string]any{"type": "slow"}); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("got %v", err)
	}
	close(release)
	raw, err := conn.Call(ctx5(t), map[string]any{"type": "ping", "n": 7})
	if err != nil || string(raw) != "7" {
		t.Fatalf("got %s err %v", raw, err)
	}
	select {
	case <-conn.Done():
		t.Fatal("connection died")
	default:
	}
}

func TestSubscribeSendsUnsubscribe(t *testing.T) {
	for _, name := range []string{"onEventDone", "ctxCancelled"} {
		t.Run(name, func(t *testing.T) {
			srv, s := newSubServer(t)
			conn, err := Dial(ctx5(t), srv.URL, testToken)
			if err != nil {
				t.Fatal(err)
			}
			defer conn.Close()
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			got := make(chan struct{})
			go func() {
				// wait for the first event, then finish
				<-got
				if name == "ctxCancelled" {
					cancel()
				}
			}()
			s.push <- "e"
			err = conn.Subscribe(ctx, map[string]any{"type": "subscribe_events"}, func(json.RawMessage) bool {
				close(got)
				return name == "onEventDone"
			})
			if name == "ctxCancelled" && !errors.Is(err, context.Canceled) {
				t.Fatalf("got %v", err)
			}
			if name == "onEventDone" && err != nil {
				t.Fatal(err)
			}
			select {
			case m := <-s.unsub:
				if m["type"] != "unsubscribe_events" || m["subscription"] != float64(1) {
					t.Fatalf("bad unsubscribe %v", m)
				}
			case <-time.After(5 * time.Second):
				t.Fatal("no unsubscribe_events received")
			}
		})
	}
}

func TestCloseFailsPending(t *testing.T) {
	srv := fakeHA(t, func(ctx context.Context, c *websocket.Conn) {
		for { // keep reading so the close handshake is answered
			var m map[string]any
			if wsjson.Read(ctx, c, &m) != nil {
				return
			}
		}
	})
	conn, err := Dial(ctx5(t), srv.URL, testToken)
	if err != nil {
		t.Fatal(err)
	}
	res := make(chan error, 3)
	for i := 0; i < 2; i++ {
		go func() { _, err := conn.Call(context.Background(), map[string]any{"type": "hang"}); res <- err }()
	}
	go func() {
		res <- conn.Subscribe(context.Background(), map[string]any{"type": "subscribe_events"}, func(json.RawMessage) bool { return false })
	}()
	time.Sleep(200 * time.Millisecond)
	closed := time.Now()
	conn.Close()
	conn.Close() // idempotent
	for i := 0; i < 3; i++ {
		select {
		case err := <-res:
			if err == nil {
				t.Fatal("pending call returned nil after Close")
			}
			if strings.Contains(err.Error(), testToken) {
				t.Fatal("token in error")
			}
		case <-time.After(2*time.Second - time.Since(closed)):
			t.Fatal("pending call not released within 2 s of Close")
		}
	}
	waitDone(t, conn)
	if _, err := conn.Call(ctx5(t), map[string]any{"type": "x"}); err == nil {
		t.Fatal("call after Close succeeded")
	}
}

func TestServerDropEndsConn(t *testing.T) {
	srv := fakeHA(t, func(ctx context.Context, c *websocket.Conn) {
		var m map[string]any
		_ = wsjson.Read(ctx, c, &m)
		c.CloseNow()
	})
	conn, err := Dial(ctx5(t), srv.URL, testToken)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := conn.Call(ctx5(t), map[string]any{"type": "x"}); err == nil {
		t.Fatal("expected error")
	}
	waitDone(t, conn)
	conn.Close()
}

func TestNoGoroutineLeak(t *testing.T) {
	before := runtime.NumGoroutine()
	srv := echoServer(t)
	for i := 0; i < 5; i++ {
		conn, err := Dial(ctx5(t), srv.URL, testToken)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := conn.Call(ctx5(t), map[string]any{"type": "x", "n": 1}); err != nil {
			t.Fatal(err)
		}
		conn.Close()
		waitDone(t, conn)
	}
	srv.Close()
	deadline := time.Now().Add(3 * time.Second)
	for runtime.NumGoroutine() > before+2 && time.Now().Before(deadline) {
		time.Sleep(50 * time.Millisecond)
	}
	if n := runtime.NumGoroutine(); n > before+2 {
		t.Fatalf("goroutines: before %d, after %d", before, n)
	}
}

// redirectPair returns a base URL whose /api/websocket answers 302 to a second
// listener, and a function reporting how many requests the second one saw.
func redirectPair(t *testing.T) (base string, otherHits func() int) {
	t.Helper()
	other := fakeHA(t, nil)
	var mu sync.Mutex
	n := 0
	counter := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		n++
		mu.Unlock()
		other.Config.Handler.ServeHTTP(w, r)
	}))
	t.Cleanup(counter.Close)
	front := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, counter.URL+"/api/websocket", http.StatusFound)
	}))
	t.Cleanup(front.Close)
	return front.URL, func() int { mu.Lock(); defer mu.Unlock(); return n }
}

func TestDialRefusesRedirects(t *testing.T) {
	base, hits := redirectPair(t)
	if c, err := Dial(ctx5(t), base, testToken); err == nil {
		c.Close()
		t.Fatal("Dial followed a redirect")
	} else if strings.Contains(err.Error(), testToken) {
		t.Fatal("error leaks the token")
	}
	if hits() != 0 {
		t.Fatalf("the redirect target received %d request(s)", hits())
	}
}

func TestDialWithRefusesRedirectsEvenIfClientFollows(t *testing.T) {
	base, hits := redirectPair(t)
	follower := &http.Client{} // default CheckRedirect follows
	if c, err := DialWith(ctx5(t), follower, base, testToken); err == nil {
		c.Close()
		t.Fatal("DialWith followed a redirect")
	}
	if hits() != 0 {
		t.Fatalf("the redirect target received %d request(s)", hits())
	}
	if follower.CheckRedirect != nil {
		t.Fatal("DialWith modified the caller's client")
	}
}

func TestDialWithUsesGivenClient(t *testing.T) {
	srv := fakeHA(t, nil)
	var saw bool
	cl := &http.Client{Transport: rtFunc(func(r *http.Request) (*http.Response, error) {
		saw = true
		return http.DefaultTransport.RoundTrip(r)
	})}
	c, err := DialWith(ctx5(t), cl, srv.URL, testToken)
	if err != nil {
		t.Fatal(err)
	}
	c.Close()
	if !saw {
		t.Fatal("the given client's transport was not used")
	}
}

type rtFunc func(*http.Request) (*http.Response, error)

func (f rtFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestDefaultClientHasNoProxy(t *testing.T) {
	tr, ok := defaultClient.Transport.(*http.Transport)
	if !ok || tr.Proxy != nil {
		t.Fatal("default websocket transport must have Proxy == nil")
	}
	if defaultClient.CheckRedirect == nil {
		t.Fatal("default client must refuse redirects")
	}
}

// lanIP returns a non-loopback IPv4 address of this machine ("" if none):
// the environment proxy is never used for loopback targets.
func lanIP() string {
	addrs, _ := net.InterfaceAddrs()
	for _, a := range addrs {
		if ipn, ok := a.(*net.IPNet); ok && ipn.IP.To4() != nil && !ipn.IP.IsLoopback() {
			return ipn.IP.String()
		}
	}
	return ""
}

func TestDialWithNilTransportIgnoresProxyEnv(t *testing.T) {
	ip := lanIP()
	if ip == "" {
		t.Skip("no non-loopback address to test with")
	}
	pl, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer pl.Close()
	var mu sync.Mutex
	conns := 0
	go func() {
		for {
			c, err := pl.Accept()
			if err != nil {
				return
			}
			mu.Lock()
			conns++
			mu.Unlock()
			c.Close()
		}
	}()
	proxy := "http://" + pl.Addr().String()
	for _, k := range []string{"HTTP_PROXY", "HTTPS_PROXY", "http_proxy", "https_proxy"} {
		t.Setenv(k, proxy)
	}
	t.Setenv("NO_PROXY", "")
	t.Setenv("no_proxy", "")

	// Target on a non-loopback address, so a proxy would be used if consulted.
	ln, err := net.Listen("tcp", ip+":0")
	if err != nil {
		t.Skip("cannot listen on", ip)
	}
	inner := fakeHA(t, nil)
	srv := httptest.NewUnstartedServer(inner.Config.Handler)
	srv.Listener.Close()
	srv.Listener = ln
	srv.Start()
	t.Cleanup(srv.Close)

	client := &http.Client{}
	c, err := DialWith(ctx5(t), client, "http://"+ln.Addr().String(), testToken)
	if err == nil {
		c.Close()
	}
	mu.Lock()
	n := conns
	mu.Unlock()
	if n != 0 {
		t.Fatalf("the proxy saw %d connection(s): the token would have travelled through it", n)
	}
	if err != nil {
		t.Fatalf("dial failed: %v", err)
	}
	if client.Transport != nil {
		t.Fatal("DialWith modified the caller's client")
	}
}

func TestCloseIsBoundedAgainstSilentPeer(t *testing.T) {
	release := make(chan struct{})
	srv := fakeHA(t, func(ctx context.Context, c *websocket.Conn) {
		select { // never reads, so never answers the close handshake
		case <-release:
		case <-ctx.Done():
		}
	})
	t.Cleanup(func() { close(release) })
	conn, err := Dial(ctx5(t), srv.URL, testToken)
	if err != nil {
		t.Fatal(err)
	}
	callErr := make(chan error, 1)
	go func() {
		_, err := conn.Call(context.Background(), map[string]any{"type": "never"})
		callErr <- err
	}()
	time.Sleep(100 * time.Millisecond)
	start := time.Now()
	var wg sync.WaitGroup
	for i := 0; i < 3; i++ { // concurrent Close is safe
		wg.Add(1)
		go func() { defer wg.Done(); conn.Close() }()
	}
	wg.Wait()
	if d := time.Since(start); d > time.Second {
		t.Fatalf("Close took %v", d)
	}
	select {
	case <-conn.Done():
	case <-time.After(time.Second):
		t.Fatal("Done not closed after Close")
	}
	select {
	case err := <-callErr:
		if err == nil {
			t.Fatal("pending call returned no error")
		}
	case <-time.After(time.Second):
		t.Fatal("pending call not released")
	}
}

func TestDialStalledHandshakeIsBounded(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	var cmu sync.Mutex
	var accepted []net.Conn
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			cmu.Lock()
			accepted = append(accepted, c)
			cmu.Unlock()
		}
	}()
	before := runtime.NumGoroutine()
	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()
	start := time.Now()
	c, err := Dial(ctx, "http://"+ln.Addr().String(), testToken)
	if err == nil {
		c.Close()
		t.Fatal("expected an error")
	}
	if strings.Contains(err.Error(), testToken) {
		t.Fatal("error leaks the token")
	}
	if d := time.Since(start); d > time.Second {
		t.Fatalf("Dial took %v", d)
	}
	ln.Close()
	cmu.Lock()
	for _, a := range accepted {
		a.Close()
	}
	cmu.Unlock()
	deadline := time.Now().Add(3 * time.Second)
	for runtime.NumGoroutine() > before+2 && time.Now().Before(deadline) {
		time.Sleep(50 * time.Millisecond)
	}
	if n := runtime.NumGoroutine(); n > before+2 {
		t.Fatalf("goroutines: before %d, after %d", before, n)
	}
}
