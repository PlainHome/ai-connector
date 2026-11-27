// Package ha is the client for one Home Assistant instance: finding it and
// telling it from another web server (Normalize, Probe), signing in with the
// instance's own login page (Flow, Session), and reading facts about it
// (ReadFacts).
//
// Secrets: no function here returns, logs or formats an access token, a
// refresh token, an authorization code or a PKCE verifier. Errors carry the
// method, the path and the status, never a body or a header.
//
// Network rules, all decided on purpose:
//   - One *http.Client carries every HTTP request and every websocket
//     handshake of a Flow and its Sessions (WithHTTPClient injects it), so a
//     test can see every connection the package makes.
//   - No redirect to another host or scheme is ever followed, and a websocket
//     upgrade is never redirected at all: a token must not go where a server
//     points it.
//   - With no injected client the transport has Proxy == nil: the proxy
//     environment variables are ignored, because a token for a Home Assistant
//     on the LAN must not travel through a proxy. (A user who needs one
//     injects a client.)
//   - Token calls get 15 s and REST calls 60 s when the context has no
//     deadline of its own; a probe request gets 5 s.
package ha

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/plainhome/ai-connector/internal/homenet"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// ErrNotHomeAssistant means the address answered, but not like Home Assistant.
var ErrNotHomeAssistant = errors.New("the address answers, but it is not Home Assistant")

// ErrTryHTTPS means an http address answered with a redirect to https on the
// same host. The wizard can suggest the https address.
var ErrTryHTTPS = errors.New("the address redirects to https; use https")

var probeTimeout = 5 * time.Second

const probeReadLimit = 1 << 20

// defaultTransport has no proxy and bounded connection set-up.
func defaultTransport() *http.Transport {
	return &http.Transport{
		Proxy:               nil,
		DialContext:         (&net.Dialer{Timeout: 10 * time.Second}).DialContext,
		TLSHandshakeTimeout: 10 * time.Second,
	}
}

// baseOf renders scheme://host with the host re-escaped (an IPv6 zone's "%"
// is "%25" in a URL).
func baseOf(u *url.URL) string {
	return u.Scheme + "://" + strings.ReplaceAll(u.Host, "%", "%25")
}

// Canonical drops the scheme's default port from a base URL: http://h:80 is
// http://h and https://h:443 is https://h. Anything else is unchanged. Every
// base URL the program shows or stores is in this form. (Normalize, which
// turns typed text into an explicit scheme://host:port, is deliberately not:
// a portless http address typed by a person means 8123, so Normalize must
// keep "http://h:80" explicit to stay idempotent.)
func Canonical(base string) string {
	u, err := url.Parse(base)
	if err != nil || u.Host == "" {
		return base
	}
	if (u.Scheme == "http" && u.Port() == "80") || (u.Scheme == "https" && u.Port() == "443") {
		u.Host = strings.TrimSuffix(u.Host, ":"+u.Port())
	}
	return baseOf(u)
}

// Candidates turns what a person typed into the addresses to try, in order:
// no port typed or :8123 typed gives host:8123 and then host (port 80, as on
// Home Assistant OS 18); any other explicit port, or https, gives only what
// was typed. All are canonical and share one scheme.
func Candidates(raw string) ([]string, error) {
	n, err := Normalize(raw)
	if err != nil {
		return nil, err
	}
	u, err := url.Parse(n)
	if err != nil {
		return nil, errors.New("address is not valid")
	}
	out := []string{Canonical(n)}
	if u.Scheme == "http" && u.Port() == "8123" {
		out = append(out, "http://"+strings.TrimSuffix(strings.ReplaceAll(u.Host, "%", "%25"), ":8123"))
	}
	return out, nil
}

// FirstAccepted probes the candidates in order and returns the first that
// answers as a Home Assistant. The next candidate is tried only after a
// failure to connect or an answer that is not Home Assistant; never after the
// "this is Home Assistant but use https" hint, or once ctx is done. If every
// candidate fails it returns the FIRST candidate's error (what was typed).
func FirstAccepted(ctx context.Context, cands []string, probe func(context.Context, string) (ProbeResult, error)) (ProbeResult, error) {
	var first error
	for i, c := range cands {
		r, err := probe(ctx, c)
		if err == nil {
			return r, nil
		}
		if i == 0 {
			first = err
		}
		if ctx.Err() != nil || errors.Is(err, ErrTryHTTPS) {
			break
		}
	}
	return ProbeResult{}, first
}

// ProbeResult is what an unauthenticated look at an address found.
type ProbeResult struct {
	BaseURL   string
	Onboarded bool // first-time setup (creating the owner) is finished
}

// Normalize turns what a person typed into a base URL: scheme://host[:port].
//
// Accepted: host, host:port, [v6], http(s)://host[:port][/anything]. Anything
// after the authority (path, query, fragment, userinfo) is dropped. The scheme
// defaults to http. The port defaults to 8123 only when none was typed, the
// scheme is http (typed or defaulted) and there is no path; an explicit
// https://example.org keeps 443. The host is lower-cased. Errors never echo the
// input (it may carry a password in userinfo).
func Normalize(raw string) (string, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return "", errors.New("address is empty")
	}
	if !strings.Contains(s, "://") {
		if a, err := netip.ParseAddr(s); err == nil && a.Is6() {
			// A bare IPv6 address (maybe with a zone): colons are not a port.
			s = "[" + strings.ReplaceAll(s, "%", "%25") + "]"
		} else if schemeLike.MatchString(s) && !hostPortLike.MatchString(s) {
			// "mailto:x@y", "http:/evil", "javascript:…": a scheme without
			// "//" is not an address. "host:8123" still is.
			return "", errors.New("address must be http or https")
		}
		s = "http://" + s
	}
	u, err := url.Parse(s)
	if err != nil {
		return "", errors.New("address is not valid")
	}
	scheme := strings.ToLower(u.Scheme)
	if scheme != "http" && scheme != "https" {
		return "", errors.New("address must be http or https")
	}
	host := u.Hostname()
	if host == "" {
		return "", errors.New("address has no host")
	}
	if strings.ContainsAny(host, " \t/\\@?#") {
		return "", errors.New("address is not valid")
	}
	if i := strings.IndexByte(host, '%'); i >= 0 {
		host = strings.ToLower(host[:i]) + host[i:] // a zone name is case-sensitive
	} else {
		host = strings.ToLower(host)
	}
	port := u.Port()
	if port != "" {
		n, err := strconv.Atoi(port)
		if err != nil || n < 1 || n > 65535 {
			return "", errors.New("port is not valid")
		}
		port = strconv.Itoa(n)
	} else if scheme == "http" && (u.Path == "" || u.Path == "/") {
		port = "8123"
	}
	if strings.Contains(host, ":") { // IPv6 literal
		host = "[" + host + "]"
	}
	if port != "" {
		host += ":" + port
	}
	return strings.ReplaceAll(scheme+"://"+host, "%", "%25"), nil
}

var (
	schemeLike   = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9+.-]*:`)
	hostPortLike = regexp.MustCompile(`^[^:/?#@]+:[0-9]+([/?#]|$)`)
)

// checkBase accepts only what Normalize produces' shape: http(s)://host[:port].
func checkBase(baseURL string) (*url.URL, error) {
	u, err := url.Parse(baseURL)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" ||
		u.User != nil || (u.Path != "" && u.Path != "/") || u.RawQuery != "" || u.Fragment != "" {
		return nil, errors.New("base URL is not valid")
	}
	return u, nil
}

// pinnedClient copies c (nil means a default client) so that it follows no
// redirect to another host or scheme than u.
func pinnedClient(c *http.Client, u *url.URL) *http.Client {
	var cp http.Client
	if c != nil {
		cp = *c
		if cp.Transport == nil {
			cp.Transport = defaultTransport()
		}
	} else {
		cp.Transport = defaultTransport()
	}
	scheme, host := u.Scheme, u.Host
	cp.CheckRedirect = func(req *http.Request, via []*http.Request) error {
		if req.URL.Scheme != scheme || req.URL.Host != host {
			return http.ErrUseLastResponse
		}
		if len(via) >= 5 {
			return http.ErrUseLastResponse
		}
		return nil
	}
	return &cp
}

// Probe looks at baseURL without signing in. It asks GET /api/onboarding, which
// Home Assistant answers with 200 and a JSON list of {"step":…,"done":…} (the
// list stays after setup is finished, with every step done). Only Home
// Assistant sends that shape, so a plain web server, a 404 page or a router
// login page is not mistaken for it. If that endpoint is absent it falls back
// to GET /auth/providers ({"providers":[…]}), which exists only once the
// instance is onboarded. A refused connection or a timeout is returned as an
// ordinary error; ErrNotHomeAssistant means the address answered with
// something else.
func Probe(ctx context.Context, baseURL string) (ProbeResult, error) {
	return ProbeWith(ctx, nil, baseURL)
}

// ProbeWith is Probe through a given HTTP client (nil = default), so a test can
// assert which hosts were dialled.
func ProbeWith(ctx context.Context, client *http.Client, baseURL string) (ProbeResult, error) {
	u, err := checkBase(baseURL)
	if err != nil {
		return ProbeResult{}, err
	}
	base := baseOf(u)
	c := pinnedClient(client, u)

	status, body, err := probeGet(ctx, c, base, "/api/onboarding")
	if err != nil {
		return ProbeResult{}, err
	}
	if status == http.StatusOK {
		if done, valid := onboardingListDone(body); valid {
			return ProbeResult{BaseURL: Canonical(base), Onboarded: done}, nil
		}
	}

	status, body, err = probeGet(ctx, c, base, "/auth/providers")
	if err != nil {
		return ProbeResult{}, err
	}
	if status == http.StatusOK {
		var p struct {
			Providers []struct {
				Type *string `json:"type"`
			} `json:"providers"`
		}
		if json.Unmarshal(body, &p) == nil && len(p.Providers) > 0 && p.Providers[0].Type != nil {
			return ProbeResult{BaseURL: Canonical(base), Onboarded: true}, nil
		}
	}
	return ProbeResult{}, ErrNotHomeAssistant
}

// OnboardingState is what GET /api/onboarding tells about an address.
type OnboardingState int

const (
	// OnboardingNone: the address answered, but not with Home Assistant's
	// onboarding list (a 404, a page, anything else): not Home Assistant yet,
	// as far as this question can tell. The landing page of a new Home
	// Assistant OS looks like this.
	OnboardingNone OnboardingState = iota
	// OnboardingOpen: the list is there and at least one step is not done.
	OnboardingOpen
	// OnboardingDone: the list is there and every step is done (what Probe
	// calls Onboarded).
	OnboardingDone
)

// ProbeOnboarding asks one question without signing in: GET /api/onboarding.
// See OnboardingStateWith.
func ProbeOnboarding(ctx context.Context, baseURL string) (OnboardingState, error) {
	return OnboardingStateWith(ctx, nil, baseURL)
}

// OnboardingStateWith is the one question GET /api/onboarding through a given
// client (nil = default). An error means nothing answered at all. It is
// deliberately not Probe: it accepts the answer of a Home Assistant that is
// not set up yet, and it never asks a second path.
func OnboardingStateWith(ctx context.Context, client *http.Client, baseURL string) (OnboardingState, error) {
	u, err := checkBase(baseURL)
	if err != nil {
		return OnboardingNone, err
	}
	c := pinnedClient(client, u)
	status, body, err := probeGet(ctx, c, baseOf(u), "/api/onboarding")
	if err != nil {
		if errors.Is(err, ErrTryHTTPS) {
			return OnboardingNone, nil // something answered; it is not the list
		}
		return OnboardingNone, err
	}
	if status != http.StatusOK {
		return OnboardingNone, nil
	}
	done, valid := onboardingListDone(body)
	switch {
	case !valid:
		return OnboardingNone, nil
	case done:
		return OnboardingDone, nil
	}
	return OnboardingOpen, nil
}

// onboardingListDone reads a GET /api/onboarding body. valid is false unless
// it is a non-empty list in which every entry has "step" and "done"; done is
// true only when EVERY step is done. This is the one rule for "onboarded":
// Probe (the Find step) and the install watch both use it, so they cannot
// disagree.
func onboardingListDone(body []byte) (done, valid bool) {
	var steps []struct {
		Step *string `json:"step"`
		Done *bool   `json:"done"`
	}
	if json.Unmarshal(body, &steps) != nil || len(steps) == 0 {
		return false, false
	}
	done = true
	for _, st := range steps {
		if st.Step == nil || st.Done == nil {
			return false, false
		}
		done = done && *st.Done
	}
	return done, true
}

func probeGet(ctx context.Context, c *http.Client, base, path string) (int, []byte, error) {
	rctx, cancel := context.WithTimeout(ctx, probeTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(rctx, http.MethodGet, base+path, nil)
	if err != nil {
		return 0, nil, fmt.Errorf("GET %s: bad request", path)
	}
	resp, err := c.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return 0, nil, fmt.Errorf("GET %s: %w", path, ctx.Err())
		}
		return 0, nil, requestFailed(fmt.Sprintf("GET %s: request failed", path), err)
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 && resp.StatusCode < 400 && strings.HasPrefix(base, "http://") {
		if loc, err := resp.Location(); err == nil && loc.Scheme == "https" {
			if bu, err := url.Parse(base); err == nil && strings.EqualFold(loc.Hostname(), bu.Hostname()) {
				return 0, nil, ErrTryHTTPS
			}
		}
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, probeReadLimit))
	if err != nil {
		return 0, nil, fmt.Errorf("GET %s: reading reply failed", path)
	}
	return resp.StatusCode, b, nil
}

// noRouteMarker answers errors.Is(err, syscall.EHOSTUNREACH) and nothing
// else. It is deliberately not an Unwrap to the errno: syscall.Errno is a
// net.Error, and an error that unwraps to it would change how callers map
// failures on every system.
type noRouteMarker struct{}

func (noRouteMarker) Error() string        { return "no route to host" }
func (noRouteMarker) Is(target error) bool { return target == syscall.EHOSTUNREACH }

// flatError is a message with at most one marker behind it.
type flatError struct {
	msg   string
	cause error
}

func (f *flatError) Error() string { return f.msg }
func (f *flatError) Unwrap() error { return f.cause }

// requestFailed is the flattened "request failed" error (the text of the real
// error never goes on: it holds the address). The one cause that matters is
// kept for errors.Is: homenet.ErrOffNetwork (the program refused to follow a found
// Home Assistant's name to an address outside the home network), and syscall.EHOSTUNREACH, which on macOS means the program
// has not been allowed to reach the local network.
func requestFailed(msg string, err error) error {
	if errors.Is(err, homenet.ErrOffNetwork) {
		return &flatError{msg: msg, cause: homenet.ErrOffNetwork}
	}
	if errors.Is(err, syscall.EHOSTUNREACH) {
		return &flatError{msg: msg, cause: noRouteMarker{}}
	}
	return errors.New(msg)
}
