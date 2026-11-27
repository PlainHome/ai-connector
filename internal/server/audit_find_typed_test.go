package server

import (
	"context"
	"net/http"
	"sync"
	"testing"

	"github.com/plainhome/ai-connector/internal/api"
)

// HIGH-05 over HTTP (written by the reviewer): the "found" flag of the request
// reaches the engine as it was sent: false, true, or absent (nil).
type flagEngine struct {
	*fakeEngine
	fmu   sync.Mutex
	seen  []string // "nil", "false" or "true", one per call
	plain int      // calls through the old Connect
}

func (f *flagEngine) ConnectFrom(_ context.Context, _ string, found *bool) (api.FindConnectResponse, error) {
	f.fmu.Lock()
	defer f.fmu.Unlock()
	switch {
	case found == nil:
		f.seen = append(f.seen, "nil")
	case *found:
		f.seen = append(f.seen, "true")
	default:
		f.seen = append(f.seen, "false")
	}
	return api.FindConnectResponse{}, nil
}

func TestAuditConnectRequestCarriesTheFoundFlag(t *testing.T) {
	s, fe, ck := newFakeServer(t)
	fl := &flagEngine{fakeEngine: fe}
	s.eng = fl
	for _, body := range []string{
		`{"url":"x","found":false}`,
		`{"url":"x","found":true}`,
		`{"url":"x"}`,
	} {
		w := post(s, "/api/find/connect", body, ck, nil)
		if w.Code != http.StatusOK {
			t.Fatalf("%s: status %d: %s", body, w.Code, w.Body.String())
		}
	}
	fl.fmu.Lock()
	defer fl.fmu.Unlock()
	want := []string{"false", "true", "nil"}
	if len(fl.seen) != 3 || fl.seen[0] != want[0] || fl.seen[1] != want[1] || fl.seen[2] != want[2] {
		t.Fatalf("engine saw %v, want %v", fl.seen, want)
	}
}

// Anything but the page's own same-origin, cookie-carrying request is refused
// before the engine sees the flag: a request that says found:false from elsewhere
// never reaches the engine.
func TestAuditFoundFalseFromAnotherOriginOrWithoutCookieNeverReachesEngine(t *testing.T) {
	s, fe, ck := newFakeServer(t)
	fl := &flagEngine{fakeEngine: fe}
	s.eng = fl
	body := `{"url":"x","found":false}`
	cases := []struct {
		name string
		ck   *http.Cookie
		hdr  map[string]string
	}{
		{"cross-site", ck, map[string]string{"Sec-Fetch-Site": "cross-site", "Origin": "http://evil.example"}},
		{"same-site only", ck, map[string]string{"Sec-Fetch-Site": "same-site", "Origin": "http://evil.example"}},
		{"foreign origin, no fetch metadata", ck, map[string]string{"Sec-Fetch-Site": "", "Origin": "http://evil.example"}},
		{"no cookie", nil, nil},
	}
	for _, c := range cases {
		w := post(s, "/api/find/connect", body, c.ck, c.hdr)
		if w.Code == http.StatusOK {
			t.Errorf("%s: accepted", c.name)
		}
	}
	fl.fmu.Lock()
	defer fl.fmu.Unlock()
	if len(fl.seen) != 0 {
		t.Errorf("engine was reached: %v", fl.seen)
	}
}

func TestAuditConnectRequestStillRefusesUnknownFields(t *testing.T) {
	s, fe, ck := newFakeServer(t)
	s.eng = &flagEngine{fakeEngine: fe}
	w := post(s, "/api/find/connect", `{"url":"x","found":false,"extra":1}`, ck, nil)
	if w.Code != http.StatusBadRequest {
		t.Errorf("status %d, want 400", w.Code)
	}
}
