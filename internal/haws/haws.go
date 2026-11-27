// Package haws is a minimal Home Assistant websocket client: authenticate,
// call a command, subscribe to events. No error returned from this package
// contains the access token, and any userinfo in the base URL is stripped
// before it is used or put in an error.
//
// Guarantees:
//
//   - One reader goroutine per connection routes frames by id, using a context
//     bound to the connection's lifetime, never a caller's. Writes are
//     serialised.
//   - Call is safe from any goroutine, any number at once. A caller whose
//     context ends stops waiting; only that call is abandoned, the connection
//     stays usable, and the late reply is dropped quietly.
//   - Subscribe blocks until onEvent returns true, its context ends or the
//     connection is gone. Call works meanwhile, including from inside
//     onEvent. On return Subscribe sends unsubscribe_events with its own
//     short timeout, even when the caller's context is already cancelled.
//   - Close is idempotent and safe during calls; pending calls return an
//     error. Done is closed when the connection is gone and the reader has
//     stopped, so no goroutine outlives the connection.
//   - Frames up to 16 MiB are accepted.
package haws

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
)

// Error is a failed command result reported by Home Assistant.
type Error struct{ Code, Message string }

func (e *Error) Error() string { return fmt.Sprintf("home assistant error %s: %s", e.Code, e.Message) }

// Conn is an authenticated websocket connection.
type Conn struct {
	ws     *websocket.Conn
	ctx    context.Context // connection lifetime
	cancel context.CancelFunc

	wmu sync.Mutex // serialises writes

	mu      sync.Mutex
	nextID  int
	pending map[int]*waiter
	err     error // set once when the connection is gone

	gone     chan struct{} // closed as soon as the connection is unusable: wakes every waiter
	goneOnce sync.Once

	done      chan struct{} // closed when the reader has stopped
	closeOnce sync.Once
	closeErr  error
}

// waiter is the route for one id: a reply channel and, for a subscription,
// an unbounded event queue (so the reader never blocks on a slow onEvent).
type waiter struct {
	reply chan *frame // capacity 1
	sub   bool
	qmu   sync.Mutex
	queue []json.RawMessage
	wake  chan struct{} // capacity 1
}

type frame struct {
	ID      int             `json:"id"`
	Type    string          `json:"type"`
	Success bool            `json:"success"`
	Result  json.RawMessage `json:"result"`
	Event   json.RawMessage `json:"event"`
	Error   *Error          `json:"error"`
	Message string          `json:"message"`
}

// ErrRedirect is the error for a websocket upgrade that was answered with a
// redirect. It is never followed: the access token would go to whoever the
// redirect names.
var ErrRedirect = errors.New("haws: refusing to follow a redirect")

func refuseRedirect(*http.Request, []*http.Request) error { return ErrRedirect }

// defaultClient is what Dial uses: no redirects, no environment proxy (a
// token for a Home Assistant on the LAN must not travel through one), bounded
// dial and handshake times.
var defaultClient = &http.Client{
	CheckRedirect: refuseRedirect,
	Transport: &http.Transport{
		Proxy:                 nil,
		DialContext:           (&net.Dialer{Timeout: 10 * time.Second}).DialContext,
		TLSHandshakeTimeout:   10 * time.Second,
		ResponseHeaderTimeout: 15 * time.Second,
	},
}

// Dial connects to baseURL (http:// or https://) and performs the auth
// handshake, with a client that refuses every redirect and ignores proxy
// environment variables.
func Dial(ctx context.Context, baseURL, token string) (*Conn, error) {
	return DialWith(ctx, defaultClient, baseURL, token)
}

// DialWith is Dial through the given client's transport (nil means the
// default client). Redirects are refused whatever the client says: it is
// copied and its CheckRedirect replaced, the caller's client is not changed.
// A client with a nil Transport gets the proxy-free default transport; a
// transport the caller supplies is used as is.
func DialWith(ctx context.Context, client *http.Client, baseURL, token string) (*Conn, error) {
	if client == nil {
		client = defaultClient
	}
	cp := *client
	cp.CheckRedirect = refuseRedirect
	if cp.Transport == nil {
		// A nil Transport means http.DefaultTransport, which honours the proxy
		// environment variables: the token must not travel through a proxy.
		cp.Transport = defaultClient.Transport
	}
	u := strings.TrimRight(baseURL, "/")
	if pu, err := url.Parse(u); err == nil && pu.User != nil {
		pu.User = nil // never dial with, or report, credentials from the URL
		u = pu.String()
	}
	switch {
	case strings.HasPrefix(u, "https://"):
		u = "wss://" + strings.TrimPrefix(u, "https://")
	case strings.HasPrefix(u, "http://"):
		u = "ws://" + strings.TrimPrefix(u, "http://")
	}
	u += "/api/websocket"
	ws, _, err := websocket.Dial(ctx, u, &websocket.DialOptions{HTTPClient: &cp})
	if err != nil {
		return nil, fmt.Errorf("haws: dial %s: %w", u, err)
	}
	ws.SetReadLimit(16 << 20)
	fail := func(format string, a ...any) (*Conn, error) {
		ws.CloseNow()
		return nil, fmt.Errorf(format, a...)
	}
	var f frame
	if err := wsjson.Read(ctx, ws, &f); err != nil {
		return fail("haws: read auth_required: %w", err)
	}
	if f.Type != "auth_required" {
		return fail("haws: expected auth_required, got %q", f.Type)
	}
	if err := wsjson.Write(ctx, ws, map[string]any{"type": "auth", "access_token": token}); err != nil {
		return fail("haws: send auth: %w", err)
	}
	f = frame{}
	if err := wsjson.Read(ctx, ws, &f); err != nil {
		return fail("haws: read auth reply: %w", err)
	}
	switch f.Type {
	case "auth_ok":
		return newConn(ws), nil
	case "auth_invalid":
		return fail("haws: authentication rejected")
	default:
		return fail("haws: unexpected auth reply %q", f.Type)
	}
}

func newConn(ws *websocket.Conn) *Conn {
	ctx, cancel := context.WithCancel(context.Background())
	c := &Conn{ws: ws, ctx: ctx, cancel: cancel, pending: map[int]*waiter{}, gone: make(chan struct{}), done: make(chan struct{})}
	go c.readLoop()
	return c
}

// closeGrace bounds the polite websocket close handshake in Close.
const closeGrace = 400 * time.Millisecond

var errClosed = errors.New("haws: connection closed")

// fail records why the connection is gone (first reason wins) and wakes
// everyone who is waiting.
func (c *Conn) fail(err error) {
	c.mu.Lock()
	if c.err == nil {
		c.err = err
	}
	c.mu.Unlock()
	c.goneOnce.Do(func() { close(c.gone) })
	c.cancel()
}

func (c *Conn) connErr() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.err != nil {
		return c.err
	}
	return errClosed
}

func (c *Conn) readLoop() {
	defer close(c.done)
	defer c.ws.CloseNow()
	for {
		var f frame
		if err := wsjson.Read(c.ctx, c.ws, &f); err != nil {
			c.fail(fmt.Errorf("haws: connection lost: %w", err))
			return
		}
		c.mu.Lock()
		w := c.pending[f.ID]
		c.mu.Unlock()
		if w == nil {
			continue // stray or late: dropped
		}
		switch f.Type {
		case "event":
			if !w.sub {
				continue
			}
			w.qmu.Lock()
			w.queue = append(w.queue, f.Event)
			w.qmu.Unlock()
			select {
			case w.wake <- struct{}{}:
			default:
			}
		default:
			fr := f
			select {
			case w.reply <- &fr:
			default:
			}
		}
	}
}

// register allocates an id and its route.
func (c *Conn) register(sub bool) (int, *waiter, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.err != nil {
		return 0, nil, c.err
	}
	select {
	case <-c.ctx.Done():
		return 0, nil, errClosed
	default:
	}
	c.nextID++
	w := &waiter{reply: make(chan *frame, 1), sub: sub, wake: make(chan struct{}, 1)}
	c.pending[c.nextID] = w
	return c.nextID, w, nil
}

func (c *Conn) unregister(id int) {
	c.mu.Lock()
	delete(c.pending, id)
	c.mu.Unlock()
}

// send writes msg with id. The write is bound to the connection's lifetime
// (plus a timeout), never to the caller's context: a cancelled context during
// a websocket write would close the connection for everyone.
func (c *Conn) send(id int, msg map[string]any) error {
	out := make(map[string]any, len(msg)+1)
	for k, v := range msg {
		out[k] = v
	}
	out["id"] = id
	c.wmu.Lock()
	defer c.wmu.Unlock()
	ctx, cancel := context.WithTimeout(c.ctx, 30*time.Second)
	defer cancel()
	if err := wsjson.Write(ctx, c.ws, out); err != nil {
		err = fmt.Errorf("haws: send: %w", err)
		c.fail(err)
		return err
	}
	return nil
}

// await waits for the reply to id, the caller's context or the connection.
func (c *Conn) await(ctx context.Context, w *waiter) (*frame, error) {
	select {
	case f := <-w.reply:
		return f, nil
	default:
	}
	select {
	case f := <-w.reply:
		return f, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-c.gone:
		return nil, c.connErr()
	}
}

func resultOf(f *frame) (json.RawMessage, error) {
	if f.Type != "result" {
		return nil, fmt.Errorf("haws: unexpected frame type %q", f.Type)
	}
	if !f.Success {
		if f.Error != nil {
			return nil, f.Error
		}
		return nil, &Error{Code: "unknown", Message: "command failed"}
	}
	return f.Result, nil
}

// Call sends msg with a fresh id and returns the result of the matching reply.
func (c *Conn) Call(ctx context.Context, msg map[string]any) (json.RawMessage, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	id, w, err := c.register(false)
	if err != nil {
		return nil, err
	}
	defer c.unregister(id)
	if err := c.send(id, msg); err != nil {
		return nil, err
	}
	f, err := c.await(ctx, w)
	if err != nil {
		return nil, err
	}
	return resultOf(f)
}

// Subscribe sends msg, then passes each event to onEvent until it returns
// true, ctx ends or the connection is gone. It then sends unsubscribe_events.
func (c *Conn) Subscribe(ctx context.Context, msg map[string]any, onEvent func(json.RawMessage) (done bool)) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	id, w, err := c.register(true)
	if err != nil {
		return err
	}
	unregistered := false
	stopRouting := func() {
		if !unregistered {
			unregistered = true
			c.unregister(id)
		}
	}
	defer stopRouting()
	if err := c.send(id, msg); err != nil {
		return err
	}
	// Once the subscribe frame is written the server may be subscribed, so
	// every exit from here on unsubscribes (unless the server refused it).
	subscribed := true
	defer func() {
		if !subscribed {
			return
		}
		// Stop routing events first, then tell the server. Own timeout, on
		// the connection's lifetime: the caller's ctx may be dead already.
		stopRouting()
		uctx, cancel := context.WithTimeout(c.ctx, 5*time.Second)
		defer cancel()
		uid, uw, err := c.register(false)
		if err != nil {
			return
		}
		defer c.unregister(uid)
		if c.send(uid, map[string]any{"type": "unsubscribe_events", "subscription": id}) != nil {
			return
		}
		_, _ = c.await(uctx, uw)
	}()
	f, err := c.await(ctx, w)
	if err != nil {
		return err
	}
	if _, err := resultOf(f); err != nil {
		subscribed = false
		return err
	}
	for {
		w.qmu.Lock()
		q := w.queue
		w.queue = nil
		w.qmu.Unlock()
		for _, ev := range q {
			if onEvent(ev) {
				return nil
			}
		}
		if len(q) > 0 {
			continue
		}
		select {
		case <-w.wake:
		case <-ctx.Done():
			return ctx.Err()
		case <-c.gone:
			return c.connErr()
		}
	}
}

// Done is closed when the connection is gone and its reader has stopped.
func (c *Conn) Done() <-chan struct{} { return c.done }

// Close closes the connection. It is idempotent and safe during calls:
// pending calls and subscriptions are released at once, then the websocket
// close handshake runs with a short bound, after which the connection is
// closed by force and the reader is stopped.
func (c *Conn) Close() error {
	c.closeOnce.Do(func() {
		c.mu.Lock()
		if c.err == nil {
			c.err = errClosed
		}
		c.mu.Unlock()
		c.goneOnce.Do(func() { close(c.gone) })
		res := make(chan error, 1)
		go func() { res <- c.ws.Close(websocket.StatusNormalClosure, "") }()
		select {
		case c.closeErr = <-res:
		case <-time.After(closeGrace):
			// The peer does not answer the close handshake: force it.
			// Cancelling first releases the reader, which may be holding the
			// websocket's close lock; CloseNow then cannot block behind it.
			c.cancel()
			go c.ws.CloseNow()
			select {
			case <-res:
			case <-time.After(closeGrace):
			}
		}
		c.cancel()
		<-c.done
	})
	return c.closeErr
}
