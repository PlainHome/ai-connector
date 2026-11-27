package ha

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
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

// Errors a caller may want to branch on.
var (
	ErrNoPendingSignIn = errors.New("no sign-in is waiting")
	ErrBadState        = errors.New("sign-in state does not match")
	ErrSignInExpired   = errors.New("sign-in expired")
	ErrSessionClosed   = errors.New("session is revoked")
	// ErrSessionExpired: Home Assistant no longer accepts the session's refresh
	// token (revoked in its UI, user deleted). The session is dead for good:
	// later calls return this without touching the network. Sign in again.
	ErrSessionExpired = errors.New("session expired: sign in again")
)

// Timeouts applied when the caller's context has no deadline of its own.
var (
	tokenTimeout = 15 * time.Second
	restTimeout  = 60 * time.Second
)

func withDefaultTimeout(ctx context.Context, d time.Duration) (context.Context, context.CancelFunc) {
	if _, ok := ctx.Deadline(); ok {
		return ctx, func() {}
	}
	return context.WithTimeout(ctx, d)
}

const (
	pendingTTL    = 10 * time.Minute
	refreshMargin = 60 * time.Second
)

// DialFunc opens a websocket to Home Assistant. By default the package dials
// with haws.DialWith through the same *http.Client as REST (so WithHTTPClient
// sees the websocket handshake too, and no redirect is followed). WithDial
// replaces that entirely; the replacement must itself refuse redirects.
type DialFunc func(ctx context.Context, baseURL, token string) (*haws.Conn, error)

// Option configures a Flow (and every Session it creates).
type Option func(*Flow)

// WithHTTPClient makes every outgoing HTTP request of the Flow and of its
// Sessions go through c (its Transport and Timeout are used; redirects to
// another host are always refused). Inject it with
// ha.NewFlow(ha.WithHTTPClient(c)).
func WithHTTPClient(c *http.Client) Option { return func(f *Flow) { f.client = c } }

// WithDial replaces the websocket dial function (default: haws.DialWith on the injected client).
func WithDial(d DialFunc) Option { return func(f *Flow) { f.dial = d } }

// WithClock replaces time.Now (for tests of expiry).
func WithClock(now func() time.Time) Option { return func(f *Flow) { f.now = now } }

type pending struct {
	state, verifier, baseURL, clientID string
	expires                            time.Time
}

// Flow runs the browser sign-in: Begin returns the URL to open, Complete
// trades the code that came back to the callback for a Session. One sign-in is
// pending at a time; Begin replaces an earlier one.
type Flow struct {
	client *http.Client
	dial   DialFunc
	now    func() time.Time

	mu   sync.Mutex
	pend *pending
}

// NewFlow returns a Flow.
func NewFlow(opts ...Option) *Flow {
	f := &Flow{now: time.Now}
	for _, o := range opts {
		o(f)
	}
	return f
}

func randomURLSafe(n int) (string, error) {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

// Begin starts a sign-in against baseURL. origin is the wizard's own origin
// (scheme://host:port, no path): client_id is origin+"/", redirect_uri is
// origin+"/auth/callback". It returns the /auth/authorize URL to open.
func (f *Flow) Begin(baseURL, origin string) (string, error) {
	bu, err := checkBase(baseURL)
	if err != nil {
		return "", err
	}
	ou, err := checkBase(origin)
	if err != nil {
		return "", errors.New("origin is not valid")
	}
	originStr := ou.Scheme + "://" + ou.Host
	state, err := randomURLSafe(24)
	if err != nil {
		return "", errors.New("no randomness")
	}
	verifier, err := randomURLSafe(32) // 43 unreserved characters
	if err != nil {
		return "", errors.New("no randomness")
	}
	sum := sha256.Sum256([]byte(verifier))
	q := url.Values{
		"response_type":         {"code"},
		"client_id":             {originStr + "/"},
		"redirect_uri":          {originStr + "/auth/callback"},
		"state":                 {state},
		"code_challenge":        {base64.RawURLEncoding.EncodeToString(sum[:])},
		"code_challenge_method": {"S256"},
	}
	f.mu.Lock()
	f.pend = &pending{state: state, verifier: verifier, baseURL: baseOf(bu),
		clientID: originStr + "/", expires: f.now().Add(pendingTTL)}
	f.mu.Unlock()
	return baseOf(bu) + "/auth/authorize?" + q.Encode(), nil
}

// Complete finishes the pending sign-in with the state and code the callback
// received. A wrong state leaves the pending sign-in alone (anyone can hit the
// callback); a right state consumes it, whatever the exchange then does.
func (f *Flow) Complete(ctx context.Context, state, code string) (*Session, error) {
	f.mu.Lock()
	p := f.pend
	if p == nil {
		f.mu.Unlock()
		return nil, ErrNoPendingSignIn
	}
	if subtle.ConstantTimeCompare([]byte(p.state), []byte(state)) != 1 {
		f.mu.Unlock()
		return nil, ErrBadState
	}
	f.pend = nil
	expired := !f.now().Before(p.expires)
	f.mu.Unlock()
	if expired {
		return nil, ErrSignInExpired
	}
	if code == "" {
		return nil, errors.New("sign-in returned no code")
	}

	bu, err := checkBase(p.baseURL)
	if err != nil {
		return nil, err
	}
	s := &Session{baseURL: p.baseURL, clientID: p.clientID, http: pinnedClient(f.client, bu), dial: f.dial, now: f.now, st: &sessState{}}
	var tok tokenReply
	status, err := s.postToken(ctx, "/auth/token", url.Values{
		"grant_type": {"authorization_code"}, "client_id": {p.clientID}, "code": {code}, "code_verifier": {p.verifier},
	}, &tok)
	if err != nil {
		return nil, err
	}
	if status != http.StatusOK || tok.AccessToken == "" || tok.RefreshToken == "" {
		return nil, fmt.Errorf("POST /auth/token: status %d", status)
	}
	s.setTokens(tok)
	return s, nil
}

type tokenReply struct {
	AccessToken  string `json:"access_token"`
	RefreshToken string `json:"refresh_token"`
	ExpiresIn    int    `json:"expires_in"`
}

// postToken posts a form to /auth/token. Callers hold no lock requirement.
func (s *Session) postToken(ctx context.Context, path string, form url.Values, out *tokenReply) (int, error) {
	ctx, cancel := withDefaultTimeout(ctx, tokenTimeout)
	defer cancel()
	method := http.MethodPost
	req, err := http.NewRequestWithContext(ctx, method, s.baseURL+path, strings.NewReader(form.Encode()))
	if err != nil {
		return 0, fmt.Errorf("POST %s: bad request", path)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := s.http.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return 0, fmt.Errorf("POST %s: %w", path, ctx.Err())
		}
		return 0, requestFailed(fmt.Sprintf("POST %s: request failed", path), err)
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return 0, fmt.Errorf("POST %s: reading reply failed", path)
	}
	if out != nil && resp.StatusCode == http.StatusOK {
		if err := json.Unmarshal(b, out); err != nil {
			return resp.StatusCode, fmt.Errorf("POST %s: bad JSON reply", path)
		}
	}
	return resp.StatusCode, nil
}

// revokePath is the endpoint M0's P1 proof used for sign-out.
const revokePath = "/auth/revoke"
