// Package discover lists Home Assistant instances that announce themselves on
// the local network (mDNS service _home-assistant._tcp). It only listens: it
// never opens a connection to anything it hears about.
package discover

import (
	"context"
	"net"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/plainhome/ai-connector/internal/api"
	"github.com/plainhome/ai-connector/internal/ha"
	"github.com/plainhome/ai-connector/internal/homenet"
)

const (
	service  = "_home-assistant._tcp"
	domain   = "local"
	maxRunes = 80

	maxInstances = 64  // at most this many instances are returned
	maxAnnounced = 256 // at most this many distinct announcers are tracked
	maxAddrs     = 8   // addresses kept per instance
)

// Announcement is what one instance announced, before any cleaning.
type Announcement struct {
	Name string
	Host string
	Port int
	IPs  []net.IP
	TXT  map[string]string
}

// Clean keeps printable characters only (no control, format or private-use
// characters, no line breaks) and at most 80 runes. Everything that comes from
// the network goes through it.
func Clean(s string) string {
	var b strings.Builder
	n := 0
	for _, r := range s {
		if !unicode.IsPrint(r) {
			continue
		}
		if n >= maxRunes {
			break
		}
		b.WriteRune(r)
		n++
	}
	return strings.TrimSpace(b.String())
}

// local reports whether ip is on a private network: private (RFC 1918 and
// ULA), link-local, loopback or carrier-grade NAT. A public address is never
// listed.
func local(ip net.IP) bool { return homenet.IsHome(ip) }

// announcedIP is the address the instance announced: IPv4 preferred, else the
// first IPv6. Unspecified, multicast and public addresses are skipped.
func announcedIP(ips []net.IP) net.IP {
	var v6 net.IP
	for _, ip := range ips {
		if ip == nil || ip.IsUnspecified() || ip.IsMulticast() || !local(ip) {
			continue
		}
		if v4 := ip.To4(); v4 != nil {
			return v4
		}
		if v6 == nil {
			v6 = ip
		}
	}
	return v6
}

// txtHost reports whether a TXT URL's host is the announced address itself.
// Only then may the TXT URL refine the port. A name (a ".local" name or any
// other) is never used: it would be looked up later by the system, and the
// answer could be any address, including one outside the home network. The
// announced address is the source address of the answer, and the search is
// for a Home Assistant at home, so only that address is ever contacted.
func txtHost(host string, a Announcement) (matches, ok bool) {
	host = strings.ToLower(strings.TrimSuffix(host, "."))
	if ip := net.ParseIP(host); ip != nil {
		for _, x := range a.IPs {
			if x.Equal(ip) && local(ip) {
				return true, true
			}
		}
	}
	return false, false
}

// FromAnnouncement turns one announcement into an instance. The address is the
// address the answer came from (IP and announced port), so one Home Assistant
// gets one address, whatever the device calls itself. A TXT URL changes two
// things only: when its host is that very address, its scheme and port are used;
// when its host is a name (the address Home Assistant itself declares for local
// use), the name is handed on in Instance.Declared for the engine to check, and
// is never used here. The target of the device's service record (Instance.Host,
// normally "<uuid>.local") is never stored. The announced address must be
// private, link-local, loopback or in 100.64.0.0/10 (announcedIP). ok is false
// when there is no usable announced address or port.
func FromAnnouncement(a Announcement) (api.Instance, bool) {
	if a.Port <= 0 || a.Port > 65535 {
		return api.Instance{}, false
	}
	ip := announcedIP(a.IPs)
	if ip == nil {
		return api.Instance{}, false
	}
	port := strconv.Itoa(a.Port)
	base := "http://" + net.JoinHostPort(ip.String(), port)
	declared := ""
	for _, k := range []string{"internal_url", "base_url"} {
		raw := strings.TrimSpace(a.TXT[k])
		u, err := url.Parse(raw)
		if raw == "" || err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" {
			continue
		}
		matches, ok := txtHost(u.Hostname(), a)
		if !ok {
			if declared == "" && net.ParseIP(strings.Trim(u.Hostname(), "[]")) == nil {
				declared = announcedName(u.Hostname())
			}
			continue
		}
		p := port
		if matches && u.Port() != "" {
			p = u.Port()
		}
		cand := u.Scheme + "://" + net.JoinHostPort(strings.ToLower(u.Hostname()), p)
		if n, err := ha.Normalize(cand); err == nil {
			base = n
			break
		}
	}
	n, err := ha.Normalize(base)
	if err != nil {
		return api.Instance{}, false
	}
	n = ha.Canonical(n) // never the scheme's default port
	name := Clean(a.Name)
	if name == "" {
		name = Clean(a.Host)
	}
	if name == "" {
		name = n
	}
	return api.Instance{Name: name, BaseURL: n, Version: Clean(a.TXT["version"]), Landing: landing(a.TXT),
		Host: announcedName(a.Host), Declared: declared, ID: instanceID(a.TXT["uuid"]),
		Addr: net.JoinHostPort(ip.String(), port)}, true
}

var uuidRE = regexp.MustCompile(`^[0-9a-f]{32}$`)

// instanceID is Home Assistant's own id (the uuid in its announcement) in one
// form: 32 lower-case hex digits, or "" when the text is not one.
func instanceID(s string) string {
	s = strings.ToLower(strings.ReplaceAll(strings.TrimSpace(s), "-", ""))
	if uuidRE.MatchString(s) {
		return s
	}
	return ""
}

var hostnameRE = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]*[a-z0-9])?(\.[a-z0-9]([a-z0-9-]*[a-z0-9])?)*$`)

// announcedName is the name a device announced for itself (the target of its
// service record), lower case and without the final dot, or "" when it is not a
// plain host name. The caller may use it only after it has checked that the
// name resolves to the very address the answer came from.
func announcedName(host string) string {
	h := strings.ToLower(strings.TrimSuffix(strings.TrimSpace(host), "."))
	if h == "" || len(h) > 253 || !hostnameRE.MatchString(h) {
		return ""
	}
	return h
}

// landing: a new Home Assistant OS announces itself with the landingpage key
// (value "True") while it downloads Home Assistant. Present means set, unless
// it says no.
func landing(txt map[string]string) bool {
	v, ok := txt["landingpage"]
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "false", "0", "no":
		return false
	}
	return ok
}

// addIPs adds addresses without duplicates, up to maxAddrs.
func (a *Announcement) addIPs(ips []net.IP) {
	for _, ip := range ips {
		if len(a.IPs) >= maxAddrs {
			return
		}
		dup := false
		for _, x := range a.IPs {
			dup = dup || x.Equal(ip)
		}
		if !dup {
			a.IPs = append(a.IPs, ip)
		}
	}
}

// Dedupe drops repeated base URLs (first wins) and sorts by name.
func Dedupe(in []api.Instance) []api.Instance {
	seen := map[string]bool{}
	out := []api.Instance{}
	for _, i := range in {
		if seen[i.BaseURL] {
			continue
		}
		seen[i.BaseURL] = true
		out = append(out, i)
	}
	sort.SliceStable(out, func(a, b int) bool {
		if out[a].Name != out[b].Name {
			return out[a].Name < out[b].Name
		}
		return out[a].BaseURL < out[b].BaseURL
	})
	if len(out) > maxInstances {
		out = out[:maxInstances]
	}
	return out
}

// Browse sends a one-shot mDNS query on every usable adapter and returns what
// answered within wait (see mdns.go for what goes on the wire). It never
// connects to anything it hears about.
func Browse(ctx context.Context, wait time.Duration) ([]api.Instance, error) {
	return defaultQuerier().browse(ctx, wait)
}
