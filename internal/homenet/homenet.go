// Package homenet says which addresses belong to a home network. It is the one
// rule behind "the program only contacts addresses at home": the search, the
// standard-name lookup, the connections to a Home Assistant the program found,
// and the documented list in catalog/promise.json all use it.
package homenet

import (
	"errors"
	"net"
)

// ErrOffNetwork is why a connection was refused: the name of a Home Assistant the
// program found now leads to an address that is not on the home network. The
// refusal is a typed cause, kept through every layer that flattens an error to
// plain text, so that only this refusal is ever reported as one. It carries no
// host and no address.
var ErrOffNetwork = errors.New("the name now points outside the home network")

// cgnat is 100.64.0.0/10 (carrier-grade NAT, also used by some overlay
// networks): it cannot be routed on the internet, so an address there is not
// a public one.
var cgnat = &net.IPNet{IP: net.IPv4(100, 64, 0, 0), Mask: net.CIDRMask(10, 32)}

// IsHome reports whether ip is a private (10/8, 172.16/12, 192.168/16),
// unique-local (fc00::/7), link-local (169.254/16, fe80::/10), loopback or
// 100.64.0.0/10 address. An IPv4-mapped IPv6 address is judged by its IPv4 part.
// nil, unspecified, multicast and every other address is not.
func IsHome(ip net.IP) bool {
	if ip == nil || ip.IsUnspecified() || ip.IsMulticast() {
		return false
	}
	return ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsLoopback() || cgnat.Contains(ip)
}

// All reports whether every address is a home address (and there is at least one).
func All(addrs []net.IPAddr) bool {
	if len(addrs) == 0 {
		return false
	}
	for _, a := range addrs {
		if !IsHome(a.IP) {
			return false
		}
	}
	return true
}

// Has reports whether one of addrs is ip.
func Has(addrs []net.IPAddr, ip net.IP) bool {
	for _, a := range addrs {
		if a.IP.Equal(ip) {
			return true
		}
	}
	return false
}
