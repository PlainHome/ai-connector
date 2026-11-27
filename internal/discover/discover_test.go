package discover

import (
	"fmt"
	"net"
	"strings"
	"testing"

	"github.com/plainhome/ai-connector/internal/api"
)

func TestFromAnnouncement(t *testing.T) {
	ip := net.ParseIP("192.168.1.20")
	tests := []struct {
		name string
		in   Announcement
		want api.Instance
		ok   bool
	}{
		{"a txt .local name is never used: the announced address is", Announcement{Name: "Home", Port: 8123, IPs: []net.IP{ip},
			TXT: map[string]string{"internal_url": "http://ha.local:8123", "version": "2026.11.2"}},
			api.Instance{Name: "Home", BaseURL: "http://192.168.1.20:8123", Version: "2026.11.2", Declared: "ha.local"}, true},
		{"hostile txt url is ignored, announced address listed", Announcement{Name: "Home", Port: 8123, IPs: []net.IP{ip},
			TXT: map[string]string{"internal_url": "https://evil.example", "base_url": "https://evil.example:443"}},
			api.Instance{Name: "Home", BaseURL: "http://192.168.1.20:8123", Declared: "evil.example"}, true}, // a name is only handed on to be checked
		{"hostile txt url and nothing announced is dropped", Announcement{Name: "H", TXT: map[string]string{"base_url": "https://ha.example.org"}},
			api.Instance{}, false},
		{"public ip literal ignored", Announcement{Name: "H", Port: 8123, IPs: []net.IP{ip},
			TXT: map[string]string{"internal_url": "http://8.8.8.8:8123"}},
			api.Instance{Name: "H", BaseURL: "http://192.168.1.20:8123"}, true},
		{"private ip literal that is not the announced one is ignored", Announcement{Name: "H", Port: 8123, IPs: []net.IP{ip},
			TXT: map[string]string{"internal_url": "https://10.0.0.5:443"}},
			api.Instance{Name: "H", BaseURL: "http://192.168.1.20:8123"}, true},
		{"txt host is the announced address: its scheme and port", Announcement{Name: "H", Port: 8123, IPs: []net.IP{ip},
			TXT: map[string]string{"internal_url": "https://192.168.1.20:8443"}},
			api.Instance{Name: "H", BaseURL: "https://192.168.1.20:8443"}, true},
		{"loopback, link-local and ula literals are ignored", Announcement{Name: "H", Port: 8123, IPs: []net.IP{ip},
			TXT: map[string]string{"internal_url": "http://127.0.0.1", "base_url": "http://[fd00::5]"}},
			api.Instance{Name: "H", BaseURL: "http://192.168.1.20:8123"}, true},
		{"javascript txt url falls back to ip", Announcement{Name: "H", Port: 8123, IPs: []net.IP{ip},
			TXT: map[string]string{"internal_url": "javascript:alert(1)"}},
			api.Instance{Name: "H", BaseURL: "http://192.168.1.20:8123"}, true},
		{"ipv6 only is accepted, bracketed", Announcement{Name: "H", Port: 8123, IPs: []net.IP{net.ParseIP("fd00::1")}},
			api.Instance{Name: "H", BaseURL: "http://[fd00::1]:8123"}, true},
		{"ipv4 preferred over ipv6", Announcement{Name: "H", Port: 8123, IPs: []net.IP{net.ParseIP("fd00::1"), ip}},
			api.Instance{Name: "H", BaseURL: "http://192.168.1.20:8123"}, true},
		{"announced port 80 is canonical", Announcement{Name: "H", Port: 80, IPs: []net.IP{ip},
			TXT: map[string]string{"internal_url": "http://10.0.2.15", "base_url": "http://10.0.2.15"}},
			api.Instance{Name: "H", BaseURL: "http://192.168.1.20"}, true},
		{".local name on the announced port 80 is not used either", Announcement{Name: "H", Port: 80, IPs: []net.IP{ip},
			TXT: map[string]string{"internal_url": "http://ha.local"}},
			api.Instance{Name: "H", BaseURL: "http://192.168.1.20", Declared: "ha.local"}, true},
		{"port 0 dropped", Announcement{Name: "H", Port: 0, IPs: []net.IP{ip}}, api.Instance{}, false},
		{"port too large dropped", Announcement{Name: "H", Port: 70000, IPs: []net.IP{ip}}, api.Instance{}, false},
		{"no address", Announcement{Name: "H", Port: 8123}, api.Instance{}, false},
		{"path in txt url is dropped", Announcement{Name: "H", Port: 8123, IPs: []net.IP{ip}, TXT: map[string]string{"internal_url": "http://ha.local:8123/lovelace"}},
			api.Instance{Name: "H", BaseURL: "http://192.168.1.20:8123", Declared: "ha.local"}, true},
		{"name falls back to host", Announcement{Host: "ha.local.", Port: 8123, IPs: []net.IP{ip}},
			api.Instance{Name: "ha.local.", BaseURL: "http://192.168.1.20:8123", Host: "ha.local"}, true},
		{"control characters removed", Announcement{Name: "Ho\x00me\n\x1b[31m", Port: 8123, IPs: []net.IP{ip}},
			api.Instance{Name: "Home[31m", BaseURL: "http://192.168.1.20:8123"}, true},
	}
	for _, tc := range tests {
		got, ok := FromAnnouncement(tc.in)
		if ok && got.Addr == "" {
			t.Errorf("%s: no answering address kept", tc.name)
		}
		got.Addr = "" // checked separately below
		if ok != tc.ok || got != tc.want {
			t.Errorf("%s: got %+v %v, want %+v %v", tc.name, got, ok, tc.want, tc.ok)
		}
	}
}

func TestCapsAreEnforced(t *testing.T) {
	var many []api.Instance
	for i := 0; i < 500; i++ {
		in, ok := FromAnnouncement(Announcement{Name: fmt.Sprintf("h%03d", i), Port: 8123,
			IPs: []net.IP{net.IPv4(10, 0, byte(i/250), byte(i%250+1))}})
		if !ok {
			t.Fatal("announcement dropped")
		}
		many = append(many, in)
	}
	if got := Dedupe(many); len(got) != maxInstances {
		t.Fatalf("%d instances, want the cap %d", len(got), maxInstances)
	}
	var a Announcement
	var ips []net.IP
	for i := 0; i < 50; i++ {
		ips = append(ips, net.IPv4(10, 0, 0, byte(i+1)))
	}
	a.addIPs(ips)
	a.addIPs(ips)
	if len(a.IPs) != maxAddrs {
		t.Fatalf("%d addresses, want %d", len(a.IPs), maxAddrs)
	}
}

func TestCleanLimitsAndPrintable(t *testing.T) {
	long := strings.Repeat("ä", 200)
	if got := []rune(Clean(long)); len(got) != 80 {
		t.Fatalf("len %d", len(got))
	}
	for in, want := range map[string]string{
		"a\tb":         "ab",
		"‮evil":        "evil", // bidi override is not printable
		"  spaced  ":   "spaced",
		"":             "",
		"\x00\x01\x02": "",
	} {
		if got := Clean(in); got != want {
			t.Errorf("Clean(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestDedupeAndSort(t *testing.T) {
	in := []api.Instance{
		{Name: "b", BaseURL: "http://1.1.1.1:8123"},
		{Name: "a", BaseURL: "http://2.2.2.2:8123"},
		{Name: "c", BaseURL: "http://1.1.1.1:8123"},
	}
	got := Dedupe(in)
	if len(got) != 2 || got[0].Name != "a" || got[1].Name != "b" {
		t.Fatalf("%+v", got)
	}
	if got := Dedupe(nil); got == nil || len(got) != 0 {
		t.Fatalf("nil must become an empty list: %#v", got)
	}
}

func TestOnlyLocalAddressesAreListed(t *testing.T) {
	for addr, want := range map[string]bool{
		"8.8.8.8": false, "192.168.1.5": true, "10.0.0.2": true, "172.20.0.3": true,
		"169.254.1.1": true, "100.64.0.1": true, "fd00::1": true, "fe80::1": true,
		"2001:4860:4860::8888": false, "172.32.0.1": false, "100.128.0.1": false, "127.0.0.1": true,
	} {
		_, ok := FromAnnouncement(Announcement{Name: "H", Port: 8123, IPs: []net.IP{net.ParseIP(addr)}})
		if ok != want {
			t.Errorf("%s: listed=%v want %v", addr, ok, want)
		}
	}
	// the realistic announcement of a Home Assistant: SRV target <uuid>.local, a uuid, URLs
	const uid = "3992e3c8f6c64bcfa5f04aa1c0b2cd80"
	real := func(txt map[string]string) Announcement {
		txt["uuid"] = uid
		return Announcement{Name: "Home", Host: uid + ".local.", Port: 8123, IPs: []net.IP{net.ParseIP("192.168.1.20")}, TXT: txt}
	}
	for name, c := range map[string]struct {
		txt      map[string]string
		declared string
	}{
		"internal URL as a name":                  {map[string]string{"internal_url": "http://homeassistant.local:8123", "base_url": "http://192.168.1.20:8123"}, "homeassistant.local"},
		"internal URL as the address":             {map[string]string{"internal_url": "http://192.168.1.20:8123"}, ""},
		"no URL":                                  {map[string]string{}, ""},
		"the service target as the declared name": {map[string]string{"internal_url": "http://" + uid + ".local:8123"}, uid + ".local"},
	} {
		got, ok := FromAnnouncement(real(c.txt))
		if !ok || got.BaseURL != "http://192.168.1.20:8123" || got.ID != uid || got.Addr != "192.168.1.20:8123" || got.Declared != c.declared || got.Host != uid+".local" {
			t.Errorf("%s: %+v %v", name, got, ok)
		}
	}
	// the id is kept only as 32 hex digits
	for in, want := range map[string]string{uid: uid, "3992E3C8-F6C6-4BCF-A5F0-4AA1C0B2CD80": uid, "short": "", "": "", "zz92e3c8f6c64bcfa5f04aa1c0b2cd80": ""} {
		if got := instanceID(in); got != want {
			t.Errorf("instanceID(%q) = %q, want %q", in, got, want)
		}
	}
	// a public announced address with a public TXT host literal is never listed
	if got, ok := FromAnnouncement(Announcement{Name: "H", Port: 8123, IPs: []net.IP{net.ParseIP("8.8.8.8"), net.ParseIP("192.168.1.5")}, TXT: map[string]string{"internal_url": "http://8.8.8.8:8123"}}); !ok || got.BaseURL != "http://192.168.1.5:8123" {
		t.Errorf("public TXT literal: %+v %v", got, ok)
	}
	// the announced name is kept for the engine to check, and only when it is a plain host name
	for host, want := range map[string]string{"ha.local.": "ha.local", "Home-Assistant.LOCAL": "home-assistant.local", "": "", "bad name.local": "", "a..b": "", "-x.local": "", "evil/..": ""} {
		got, _ := FromAnnouncement(Announcement{Name: "H", Host: host, Port: 8123, IPs: []net.IP{net.ParseIP("192.168.1.5")}})
		if got.Host != want {
			t.Errorf("host %q kept as %q, want %q", host, got.Host, want)
		}
	}
	// a public address next to a private one: the private one is used
	got, ok := FromAnnouncement(Announcement{Name: "H", Port: 8123, IPs: []net.IP{net.ParseIP("8.8.8.8"), net.ParseIP("192.168.1.5")}})
	if !ok || got.BaseURL != "http://192.168.1.5:8123" {
		t.Errorf("mixed addresses: %+v %v", got, ok)
	}
	// a device that announces a name which would resolve to a public address cannot
	// make the program contact it: the name is not used, in any TXT key or as the host
	for _, txt := range []map[string]string{{"internal_url": "http://evil.local:8123"}, {"base_url": "https://evil.local"}, {"internal_url": "http://evil.example.org"}} {
		got, ok := FromAnnouncement(Announcement{Name: "H", Host: "evil.local.", Port: 8123, IPs: []net.IP{net.ParseIP("192.168.1.5")}, TXT: txt})
		if !ok || got.BaseURL != "http://192.168.1.5:8123" {
			t.Errorf("%v: %+v %v", txt, got, ok)
		}
	}
	if _, ok := FromAnnouncement(Announcement{Name: "H", Host: "evil.local.", Port: 8123, IPs: []net.IP{net.ParseIP("8.8.8.8")}, TXT: map[string]string{"internal_url": "http://evil.local:8123"}}); ok {
		t.Error("an announcement with only a public address was listed because of a name")
	}
	in, ok := FromAnnouncement(Announcement{Name: "H", Port: 8123, IPs: []net.IP{net.ParseIP("8.8.8.8"), net.ParseIP("192.168.1.5")}})
	if !ok || in.BaseURL != "http://192.168.1.5:8123" {
		t.Errorf("mixed: %+v %v", in, ok)
	}
}
