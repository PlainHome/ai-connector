package discover

import (
	"encoding/json"
	"net"
	"testing"
)

func TestLandingPageMarkIsCarried(t *testing.T) {
	ip := net.ParseIP("192.168.1.50")
	cases := []struct {
		name string
		txt  map[string]string
		want bool
	}{
		{"True as the landing page announces it", map[string]string{"landingpage": "True", "version": "0000.0.0"}, true},
		{"present, any other value", map[string]string{"landingpage": "1"}, true},
		{"present and empty", map[string]string{"landingpage": ""}, true},
		{"false", map[string]string{"landingpage": "false"}, false},
		{"zero", map[string]string{"landingpage": "0"}, false},
		{"absent", map[string]string{"version": "2026.11.2"}, false},
	}
	for _, c := range cases {
		in, ok := FromAnnouncement(Announcement{Name: "Home", Port: 80, IPs: []net.IP{ip}, TXT: c.txt})
		if !ok || in.Landing != c.want {
			t.Errorf("%s: landing = %v (ok %v), want %v", c.name, in.Landing, ok, c.want)
		}
		if in.Version != c.txt["version"] {
			t.Errorf("%s: version = %q", c.name, in.Version)
		}
	}
}

// What the Find step shows must not change: the mark never reaches the JSON.
func TestLandingMarkIsNotInTheFindJSON(t *testing.T) {
	in, _ := FromAnnouncement(Announcement{Name: "Home", Port: 80, IPs: []net.IP{net.ParseIP("192.168.1.50")}, TXT: map[string]string{"landingpage": "True", "version": "0000.0.0"}})
	b, _ := json.Marshal(in)
	if string(b) != `{"name":"Home","base_url":"http://192.168.1.50","version":"0000.0.0"}` {
		t.Fatalf("%s", b)
	}
}

func TestMdnsKeepsTheLandingPageKey(t *testing.T) {
	if !wantedTXT["landingpage"] {
		t.Fatal("the landingpage TXT key is dropped before it is read")
	}
}
