package ha

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/plainhome/ai-connector/internal/haws"
)

// StatusError is returned by REST for a non-2xx reply. Its text is the
// method, the path (no query) and the status.
type StatusError struct {
	Method, Path string
	Status       int
}

func (e *StatusError) Error() string {
	return fmt.Sprintf("%s %s: status %d", e.Method, e.Path, e.Status)
}

// sessState holds everything secret or mutable. It sits behind one unexported
// pointer so that printing a Session by value (fmt %v, %+v, %#v) shows an
// address and never a token.
type sessState struct {
	mu      sync.Mutex
	access  string
	refresh string
	expires time.Time
	revoked bool
	dead    bool // refresh token rejected by Home Assistant

	wsMu sync.Mutex
	ws   *haws.Conn
}

// Session is a signed-in connection to one Home Assistant. No exported field
// or method returns a token except AccessToken, whose result the caller must
// not log. The base URL is fixed at sign-in.
type Session struct {
	baseURL  string
	clientID string
	http     *http.Client
	dial     DialFunc // nil: haws.DialWith(s.http)
	now      func() time.Time
	st       *sessState
}

// BaseURL is the instance this session belongs to.
func (s Session) BaseURL() string { return s.baseURL }

// String prints only the base URL (also for %v and %+v, on a value or a pointer).
func (s Session) String() string { return "ha.Session(" + s.baseURL + ")" }

// GoString keeps %#v from dumping anything.
func (s Session) GoString() string { return s.String() }

func ttlOf(t tokenReply) time.Duration {
	if t.ExpiresIn <= 0 {
		return 30 * time.Minute
	}
	return time.Duration(t.ExpiresIn) * time.Second
}

func (s *Session) setTokens(t tokenReply) {
	s.st.mu.Lock()
	defer s.st.mu.Unlock()
	s.st.access, s.st.refresh = t.AccessToken, t.RefreshToken
	s.st.expires = s.now().Add(ttlOf(t))
}

// AccessToken returns a valid access token, refreshing it first when it
// expires within 60 seconds. Never log what it returns. Errors: ErrSessionClosed
// after Revoke; ErrSessionExpired when Home Assistant rejects the refresh token
// (permanent: later calls do not touch the network); a context error as itself.
func (s *Session) AccessToken(ctx context.Context) (string, error) {
	st := s.st
	st.mu.Lock()
	defer st.mu.Unlock()
	if st.revoked {
		return "", ErrSessionClosed
	}
	if st.dead {
		return "", ErrSessionExpired
	}
	if s.now().Add(refreshMargin).Before(st.expires) {
		return st.access, nil
	}
	var tok tokenReply
	status, err := s.postToken(ctx, "/auth/token", url.Values{
		"grant_type": {"refresh_token"}, "client_id": {s.clientID}, "refresh_token": {st.refresh},
	}, &tok)
	if err != nil {
		return "", err
	}
	switch {
	case status == http.StatusBadRequest || status == http.StatusUnauthorized:
		st.dead, st.access, st.refresh = true, "", ""
		return "", ErrSessionExpired
	case status != http.StatusOK || tok.AccessToken == "":
		return "", fmt.Errorf("POST /auth/token: status %d", status)
	}
	st.access = tok.AccessToken
	st.expires = s.now().Add(ttlOf(tok))
	return st.access, nil
}

// REST calls the instance's HTTP API with the session's token. path must
// start with "/" and is always resolved against the fixed base URL. body (if
// non-nil) is sent as JSON; a 2xx reply is decoded into out (if non-nil). The
// status is returned whenever the server answered; a non-2xx status also
// yields a *StatusError. Session errors (ErrSessionExpired, ErrSessionClosed,
// context errors) are wrapped with %w. 60 s unless ctx has a deadline.
func (s *Session) REST(ctx context.Context, method, path string, body, out any) (int, error) {
	if !strings.HasPrefix(path, "/") || strings.HasPrefix(path, "//") || strings.ContainsAny(path, "\\\r\n ") {
		return 0, errors.New("REST: path must start with a single /")
	}
	shown := path
	if i := strings.IndexAny(shown, "?#"); i >= 0 {
		shown = shown[:i]
	}
	fail := func(msg string) (int, error) { return 0, fmt.Errorf("%s %s: %s", method, shown, msg) }

	full := s.baseURL + path
	if u, err := url.Parse(full); err != nil || baseOf(u) != s.baseURL {
		return fail("bad path")
	}
	var rd io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return fail("cannot encode body")
		}
		rd = bytes.NewReader(b)
	}
	ctx, cancel := withDefaultTimeout(ctx, restTimeout)
	defer cancel()
	tok, err := s.AccessToken(ctx)
	if err != nil {
		return 0, fmt.Errorf("%s %s: %w", method, shown, err)
	}
	req, err := http.NewRequestWithContext(ctx, method, full, rd)
	if err != nil {
		return fail("bad request")
	}
	req.Header.Set("Authorization", "Bearer "+tok)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := s.http.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return 0, fmt.Errorf("%s %s: %w", method, shown, ctx.Err())
		}
		return 0, requestFailed(fmt.Sprintf("%s %s: request failed", method, shown), err)
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(io.LimitReader(resp.Body, 32<<20))
	if err != nil {
		return resp.StatusCode, fmt.Errorf("%s %s: reading reply failed", method, shown)
	}
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return resp.StatusCode, &StatusError{Method: method, Path: shown, Status: resp.StatusCode}
	}
	if out != nil && len(bytes.TrimSpace(b)) > 0 {
		if err := json.Unmarshal(b, out); err != nil {
			return resp.StatusCode, fmt.Errorf("%s %s: bad JSON reply", method, shown)
		}
	}
	return resp.StatusCode, nil
}

// Download opens a GET stream for a large file (a backup) with the session's
// token in a header, never in the URL. The caller reads and closes the body;
// the only limit is ctx (there is no default timeout, a download can take
// hours). A non-2xx reply is closed here and returned as a *StatusError. Like
// REST, path must start with a single / and stays on the fixed base URL.
func (s *Session) Download(ctx context.Context, path string) (*http.Response, error) {
	if !strings.HasPrefix(path, "/") || strings.HasPrefix(path, "//") || strings.ContainsAny(path, "\\\r\n ") {
		return nil, errors.New("Download: path must start with a single /")
	}
	shown := path
	if i := strings.IndexAny(shown, "?#"); i >= 0 {
		shown = shown[:i]
	}
	full := s.baseURL + path
	if u, err := url.Parse(full); err != nil || baseOf(u) != s.baseURL {
		return nil, fmt.Errorf("GET %s: bad path", shown)
	}
	tok, err := s.AccessToken(ctx)
	if err != nil {
		return nil, fmt.Errorf("GET %s: %w", shown, err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, full, nil)
	if err != nil {
		return nil, fmt.Errorf("GET %s: bad request", shown)
	}
	req.Header.Set("Authorization", "Bearer "+tok)
	resp, err := s.http.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return nil, fmt.Errorf("GET %s: %w", shown, ctx.Err())
		}
		return nil, requestFailed(fmt.Sprintf("GET %s: request failed", shown), err)
	}
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		_ = resp.Body.Close()
		return nil, &StatusError{Method: "GET", Path: shown, Status: resp.StatusCode}
	}
	return resp, nil
}

func (s *Session) dialWS(ctx context.Context) (*haws.Conn, error) {
	tok, err := s.AccessToken(ctx)
	if err != nil {
		return nil, err
	}
	if s.dial != nil {
		return s.dial(ctx, s.baseURL, tok)
	}
	return haws.DialWith(ctx, s.http, s.baseURL, tok)
}

// WS returns the session's one shared websocket. It is dialled on first use
// and again whenever the cached one is gone (its Done channel is closed, e.g.
// after a Home Assistant restart).
func (s *Session) WS(ctx context.Context) (*haws.Conn, error) {
	st := s.st
	st.wsMu.Lock()
	defer st.wsMu.Unlock()
	if st.ws != nil {
		select {
		case <-st.ws.Done():
			st.ws = nil
		default:
			return st.ws, nil
		}
	}
	c, err := s.dialWS(ctx)
	if err != nil {
		return nil, err
	}
	st.ws = c
	return c, nil
}

// WSCall sends one command on the shared websocket and returns its result.
// It NEVER re-sends: a connection that is already gone is replaced before the
// command is sent (see WS), but once the frame may have reached Home
// Assistant a transport failure is returned as it is, because the command
// may have run (a second long-lived token, a second backup). The caller
// decides whether to ask again.
func (s *Session) WSCall(ctx context.Context, msg map[string]any) (json.RawMessage, error) {
	c, err := s.WS(ctx)
	if err != nil {
		return nil, err
	}
	return c.Call(ctx, msg)
}

// Revoke signs the session out at Home Assistant (POST /auth/revoke with the
// refresh token) and closes the websocket. Afterwards the access token no
// longer works and the session is unusable. An already expired session has
// nothing left to revoke.
func (s *Session) Revoke(ctx context.Context) error {
	st := s.st
	st.mu.Lock()
	if st.revoked {
		st.mu.Unlock()
		return nil
	}
	refresh, dead := st.refresh, st.dead
	st.mu.Unlock()
	if !dead {
		status, err := s.postToken(ctx, revokePath, url.Values{"token": {refresh}}, nil)
		if err != nil {
			return err
		}
		if status != http.StatusOK {
			return fmt.Errorf("POST %s: status %d", revokePath, status)
		}
	}
	st.mu.Lock()
	st.revoked, st.access, st.refresh = true, "", ""
	st.mu.Unlock()
	s.Close()
	return nil
}

// Close closes the shared websocket. It does not sign out; see Revoke.
func (s *Session) Close() {
	s.st.wsMu.Lock()
	c := s.st.ws
	s.st.ws = nil
	s.st.wsMu.Unlock()
	if c != nil {
		_ = c.Close()
	}
}
