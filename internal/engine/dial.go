package engine

import (
	"context"
	"net"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/plainhome/ai-connector/internal/homenet"
)

// dialLog records every address the engine's one HTTP client dialled.
type dialLog struct {
	mu    sync.Mutex
	addrs []string // the HTTP client's dials
	ssh   []string // the SSH client's dials
	names []string // names the program asked the system's name lookup for
}

func (d *dialLog) addSSH(a string) {
	d.mu.Lock()
	d.ssh = append(d.ssh, a)
	d.mu.Unlock()
}

func (d *dialLog) addName(n string) {
	d.mu.Lock()
	d.names = append(d.names, n)
	d.mu.Unlock()
}

func (d *dialLog) listSSH() []string {
	d.mu.Lock()
	defer d.mu.Unlock()
	return append([]string(nil), d.ssh...)
}

func (d *dialLog) listNames() []string {
	d.mu.Lock()
	defer d.mu.Unlock()
	return append([]string(nil), d.names...)
}

func (d *dialLog) add(a string) {
	d.mu.Lock()
	d.addrs = append(d.addrs, a)
	d.mu.Unlock()
}

func (d *dialLog) list() []string {
	d.mu.Lock()
	defer d.mu.Unlock()
	return append([]string(nil), d.addrs...)
}

// How an address was chosen (state.Data.BaseHow).
const (
	howFound = "found"
	howTyped = "typed"
)

// errOffNetwork: the name of a Home Assistant the program found now points
// outside the home network. Nothing was sent. It is a typed cause
// (homenet.ErrOffNetwork) that ha.requestFailed and mapErr both recognise.
var errOffNetwork = homenet.ErrOffNetwork

// markFound says that the Home Assistant at base was found by the program, not
// typed: its name stays guarded for the rest of the run. The set only grows. A
// host stays guarded while anything can still connect to it: the sign-out of an
// older session, a second Connect that overlaps the first, an idle connection.
func (e *Engine) markFound(base string) {
	u, err := url.Parse(base)
	if err != nil || u.Hostname() == "" {
		return
	}
	h := strings.ToLower(u.Hostname())
	e.mu.Lock()
	added := !e.foundHosts[h]
	e.foundHosts[h] = true
	e.mu.Unlock()
	if added && e.client != nil {
		// connections made to this name while it was unguarded (typed earlier in
		// this run) must not be reused without the look-up
		e.client.CloseIdleConnections()
	}
}

// guarded reports whether a connection to host must stay on the home network:
// host is a name (an address written as numbers needs no look-up), and it is the
// name of a Home Assistant the program found. A typed address is the person's
// own choice and is never restricted.
func (e *Engine) guarded(host string) bool {
	if net.ParseIP(strings.Trim(host, "[]")) != nil {
		return false
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.foundHosts[strings.ToLower(host)]
}

// checkHome looks the name up now and checks every answer. It returns nil, nil
// for a connection that is not guarded; an error for a failed look-up or for an
// answer outside the home network (errOffNetwork); otherwise the addresses to
// connect to. The caller connects to one of these addresses, never to the name
// again, so what was checked is what is used.
func (e *Engine) checkHome(ctx context.Context, host string) ([]net.IPAddr, error) {
	if !e.guarded(host) {
		return nil, nil
	}
	lctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	addrs, err := e.lookup(lctx, host)
	if err != nil {
		return nil, err
	}
	if !homenet.All(addrs) {
		return nil, errOffNetwork
	}
	return addrs, nil
}

// A typed probe has a client of its own. The person typed the address, so it is
// not held to the home network, but the shared client (which carries the access
// key, and whose idle connections are reused without any look-up) must never see
// a connection that was made unchecked. So the probe's context carries a
// typedProbe: its own transport (the same settings as the shared one, but no
// idle connections kept), used only for requests made with that context and
// only for the typed host names. The caller closes it when the probe ends, on
// every path; a dial that finishes after a cancel lands in that transport, which
// closes it, never in the shared pool.
type typedProbeKey struct{}

type typedProbe struct {
	hosts []string
	once  sync.Once
	tr    *http.Transport
}

func withTypedProbe(ctx context.Context, hosts []string) context.Context {
	return context.WithValue(ctx, typedProbeKey{}, &typedProbe{hosts: hosts})
}

// end drops the probe's connections.
func (p *typedProbe) end() {
	p.once.Do(func() {}) // a transport that was never needed is never built
	if p.tr != nil {
		p.tr.CloseIdleConnections()
	}
}

// sharedTransport sends a request made with a typedProbe context through that
// probe's own transport, every other request through the guarded shared one.
type sharedTransport struct {
	e    *Engine
	log  *dialLog
	base http.RoundTripper
}

// CloseIdleConnections lets http.Client.CloseIdleConnections reach the shared
// transport underneath.
func (t sharedTransport) CloseIdleConnections() {
	if c, ok := t.base.(interface{ CloseIdleConnections() }); ok {
		c.CloseIdleConnections()
	}
}

func (t sharedTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	if p, _ := req.Context().Value(typedProbeKey{}).(*typedProbe); p != nil {
		p.once.Do(func() { p.tr = t.e.newTransport(t.log, p.hosts) })
		if p.tr == nil { // end() already ran: nothing may be started on a finished probe
			return nil, context.Canceled
		}
		return p.tr.RoundTrip(req)
	}
	return t.base.RoundTrip(req)
}

// hostPortOf splits addr; an address without a port keeps it empty.
func hostPortOf(addr string) (string, string) {
	h, p, err := net.SplitHostPort(addr)
	if err != nil {
		return addr, ""
	}
	return h, p
}

// ipAddrString writes an address with its zone, if it has one ("fe80::1%eth0").
func ipAddrString(a net.IPAddr) string {
	if a.Zone != "" {
		return a.IP.String() + "%" + a.Zone
	}
	return a.IP.String()
}

// dialHome connects to the addresses checkHome returned, in order.
func (e *Engine) dialHome(ctx context.Context, network, port string, addrs []net.IPAddr) (net.Conn, error) {
	var last error
	for _, a := range addrs {
		c, err := e.rawDial(ctx, network, net.JoinHostPort(ipAddrString(a), port))
		if err == nil {
			return c, nil
		}
		last = err
	}
	return nil, last
}

// newRecordingClient is the one client for all Home Assistant traffic:
// probe, sign-in, REST, the websocket handshake and the MCP verify calls. No
// proxy (a token must not travel through one); every dial is recorded, and the
// names that are looked up. For a Home Assistant the program found, the name
// is looked up here, checked, and the checked address is the one connected to.
func newRecordingClient(e *Engine) (*http.Client, *dialLog) {
	log := &dialLog{}
	tr := e.newTransport(log, nil)
	// No redirect is ever followed: the MCP verify sends a long-lived token,
	// and a 30x must not carry it anywhere. (internal/ha copies this client
	// and installs its own same-host pin for sign-in, REST and websocket.)
	return &http.Client{Transport: sharedTransport{e: e, log: log, base: tr}, CheckRedirect: func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	}}, log
}

// newTransport is the one transport recipe: no proxy (a token must not travel
// through one), every dial recorded, a guarded name looked up, checked and
// connected by the checked address. unchecked lists host names that skip the
// check (only a typed probe's own transport has any) and that transport keeps no
// idle connection.
func (e *Engine) newTransport(log *dialLog, unchecked []string) *http.Transport {
	return &http.Transport{
		Proxy: nil,
		DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
			log.add(addr)
			host, port := hostPortOf(addr)
			if net.ParseIP(strings.Trim(host, "[]")) == nil {
				log.addName(host)
			}
			if !slices.ContainsFunc(unchecked, func(h string) bool { return strings.EqualFold(h, host) }) {
				addrs, err := e.checkHome(ctx, host)
				if err != nil {
					return nil, err
				}
				if addrs != nil {
					return e.dialHome(ctx, network, port, addrs)
				}
			}
			return e.rawDial(ctx, network, addr)
		},
		TLSHandshakeTimeout:   10 * time.Second,
		ResponseHeaderTimeout: 60 * time.Second,
		MaxIdleConnsPerHost:   4,
		IdleConnTimeout:       60 * time.Second,
		DisableKeepAlives:     len(unchecked) > 0,
	}
}
