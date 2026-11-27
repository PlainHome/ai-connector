package homenet

import (
	"net"
	"testing"
)

func TestIsHome(t *testing.T) {
	for addr, want := range map[string]bool{
		"10.1.2.3": true, "172.16.0.1": true, "172.31.255.255": true, "192.168.1.5": true, "169.254.1.1": true, "127.0.0.1": true,
		"100.64.0.1": true, "100.127.255.255": true, "fd00::1": true, "fe80::1": true, "::1": true, "::ffff:192.168.1.5": true,
		"8.8.8.8": false, "172.32.0.1": false, "172.15.0.1": false, "100.128.0.1": false, "100.63.255.255": false,
		"2001:4860:4860::8888": false, "::ffff:8.8.8.8": false, "0.0.0.0": false, "224.0.0.251": false, "255.255.255.255": false, "::": false,
	} {
		if got := IsHome(net.ParseIP(addr)); got != want {
			t.Errorf("%s: %v want %v", addr, got, want)
		}
	}
	if IsHome(nil) {
		t.Error("nil")
	}
	if All(nil) || !All([]net.IPAddr{{IP: net.ParseIP("10.0.0.1")}}) || All([]net.IPAddr{{IP: net.ParseIP("10.0.0.1")}, {IP: net.ParseIP("8.8.8.8")}}) {
		t.Error("All")
	}
}
