package engine

import (
	"context"
	"net"
	"net/url"
	"sort"
	"sync"
	"time"

	"github.com/plainhome/ai-connector/internal/api"
	"github.com/plainhome/ai-connector/internal/ha"
	"github.com/plainhome/ai-connector/internal/homenet"
)

// The standard names Home Assistant answers to on most home networks. They
// work where multicast search does not (a firewall, an adapter that sends on
// the wrong network).
var wellKnownNames = []string{"homeassistant.local", "homeassistant"}

const (
	namePort     = "8123"
	maxNameAddrs = 4
	maxListed    = 64
)

// nameTimeout bounds the lookup and, separately, the probe of each name.
var nameTimeout = 2 * time.Second

// private: only addresses on a home network are ever probed or listed.
func private(ip net.IP) bool {
	return ip != nil && !ip.IsLoopback() && homenet.IsHome(ip)
}

// discoverNames resolves each standard name with the injected resolver. A name
// is considered only when EVERY answer is a home address (private, unique-local,
// link-local or 100.64.0.0/10; never this computer). The answers are tried in a
// fixed order, IPv4 first, and the name is listed only when the existing
// unauthenticated probe accepts a resolved address (the address is probed, not
// the name, so what was checked is what was resolved). The row is stored under
// the address that answered, the same address the network search stores for the
// same Home Assistant, and shown under the name. Errors are quiet: a name that
// does not resolve is the normal case.
func (e *Engine) discoverNames(ctx context.Context) []namedInstance {
	res := make([]*namedInstance, len(wellKnownNames))
	var wg sync.WaitGroup
	for i, name := range wellKnownNames {
		wg.Add(1)
		go func() {
			defer wg.Done()
			rctx, cancel := context.WithTimeout(ctx, nameTimeout)
			e.dials.addName(name)
			ips, err := e.opts.NameResolve(rctx, name)
			cancel()
			if err != nil {
				return
			}
			// every answer must be a home address, or the name is not listed (a
			// Home Assistant on an IPv6 network may also answer with a public
			// address; the instance is still listed by the search, under its own address)
			if len(ips) == 0 {
				return
			}
			for _, ip := range ips {
				if !private(ip) {
					return
				}
			}
			// the same order on every run: IPv4 first, then by text
			sort.Slice(ips, func(a, b int) bool {
				a4, b4 := ips[a].To4() != nil, ips[b].To4() != nil
				if a4 != b4 {
					return a4
				}
				return ips[a].String() < ips[b].String()
			})
			tried := 0
			for _, ip := range ips {
				if tried >= maxNameAddrs {
					continue
				}
				tried++
				// Port 8123 (older installs), then 80 (Home Assistant OS 18).
				for _, port := range []string{namePort, "80"} {
					hp := net.JoinHostPort(ip.String(), port)
					pctx, pcancel := context.WithTimeout(ctx, nameTimeout)
					_, perr := e.probe(pctx, ha.Canonical("http://"+hp))
					pcancel()
					if perr == nil {
						// stored under the address that answered (the same one the search
						// stores), and shown under the name that led to it
						res[i] = &namedInstance{api.Instance{Name: name, BaseURL: ha.Canonical("http://" + hp), Addr: hp, FromName: true}, hp}
						return
					}
				}
			}
		}()
	}
	wg.Wait()
	var out []namedInstance
	seen := map[string]bool{}
	for _, f := range res {
		if f != nil && !seen[f.key] {
			seen[f.key] = true
			out = append(out, *f)
		}
	}
	return out
}

// namedInstance is an instance found by name; key is the address and port the
// probe accepted, used to avoid listing the same instance twice.
type namedInstance struct {
	inst api.Instance
	key  string
}

// hostPort canonicalises the address of a listed instance for comparison.
func hostPort(base string) string {
	u, err := url.Parse(base)
	if err != nil {
		return ""
	}
	host, port := u.Hostname(), u.Port()
	if port == "" { // canonical form omits the scheme's default port
		port = map[string]string{"http": "80", "https": "443"}[u.Scheme]
	}
	if ip := net.ParseIP(host); ip != nil {
		host = ip.String()
	}
	return net.JoinHostPort(host, port)
}

// mergeInstances lists the network search results first, then the named ones
// that are not the same address and port, sorted by name and capped.
func mergeInstances(found []api.Instance, named []namedInstance) []api.Instance {
	out := append([]api.Instance{}, found...)
	seen := map[string]bool{}
	for _, in := range found {
		seen[hostPort(in.BaseURL)] = true
		if in.Addr != "" {
			seen[in.Addr] = true // the address the answer came from, whatever the row is stored under
		}
	}
	for _, n := range named {
		if !seen[n.key] {
			out = append(out, n.inst)
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	if len(out) > maxListed {
		out = out[:maxListed]
	}
	return out
}
