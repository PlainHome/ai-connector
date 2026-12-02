package server

import (
	"context"
	"encoding/json"
	"strings"
	"sync"
	"testing"

	"github.com/plainhome/ai-connector/internal/api"
	"github.com/plainhome/ai-connector/internal/engine"
)

// Task 3: POST /api/install/place.
//
// The fake engine of api_test.go (which this task may not edit) gets its
// InstallPlace here, so that it satisfies the API interface. The implementer
// must NOT add another one. It records the call and the arguments, and echoes
// them in the view, as the real engine does.
func (f *fakeEngine) InstallPlace(_ context.Context, way string, page int) (api.InstallView, error) {
	placedMu.Lock()
	placed[f] = append(placed[f], placeCall{way, page})
	placedMu.Unlock()
	err := f.rec("InstallPlace")
	if err != nil {
		return api.InstallView{}, err
	}
	return api.InstallView{Way: way, Page: page, Found: []api.InstallInstance{}}, nil
}

// what each fake engine was asked to place (fakeEngine has no field for it)
var (
	placedMu sync.Mutex
	placed   = map[*fakeEngine][]placeCall{}
)

type placeCall struct {
	way  string
	page int
}

func placeRoute(body string) contractRoute {
	return contractRoute{"POST", "/api/install/place", body}
}

func TestInstallPlaceRoute(t *testing.T) {
	s, f, ck := newFakeServer(t)

	w := request(s, placeRoute(`{"way":"vm","page":1}`), "POST", ck, nil)
	if w.Code != 200 {
		t.Fatalf("%d %s", w.Code, w.Body.String())
	}
	var v api.InstallView
	if err := json.Unmarshal(w.Body.Bytes(), &v); err != nil || v.Way != "vm" || v.Page != 1 {
		t.Fatalf("%v %s", err, w.Body.String())
	}
	if !strings.Contains(w.Body.String(), `"way":"vm"`) || !strings.Contains(w.Body.String(), `"page":1`) {
		t.Fatalf("the view does not carry way and page under those names: %s", w.Body.String())
	}

	// no page: page 0
	w = request(s, placeRoute(`{"way":"vm"}`), "POST", ck, nil)
	if w.Code != 200 {
		t.Fatalf("%d %s", w.Code, w.Body.String())
	}
	_ = json.Unmarshal(w.Body.Bytes(), &v)
	if v.Way != "vm" || v.Page != 0 {
		t.Fatalf("%+v", v)
	}
	placedMu.Lock()
	got := append([]placeCall{}, placed[f]...)
	placedMu.Unlock()
	if len(got) != 2 || got[0] != (placeCall{"vm", 1}) || got[1] != (placeCall{"vm", 0}) {
		t.Fatalf("the engine was called with %v", got)
	}

	// the reset is a valid body too
	if w = request(s, placeRoute(`{"way":"","page":0}`), "POST", ck, nil); w.Code != 200 {
		t.Fatalf("reset: %d %s", w.Code, w.Body.String())
	}
}

// A body the route does not expect is refused as every other route refuses it
// (400, error.bad_request), and the engine is never called.
func TestInstallPlaceRouteRefusesWhatItDoesNotExpect(t *testing.T) {
	bodies := map[string]string{
		"unknown field":      `{"way":"vm","page":1,"x":1}`,
		"empty body":         ``,
		"not json":           `way=vm`,
		"array":              `[]`,
		"a string page":      `{"way":"vm","page":"1"}`,
		"a fraction":         `{"way":"vm","page":1.5}`,
		"a number as way":    `{"way":1,"page":1}`,
		"not a value":        `null0`,
		"two objects":        `{"way":"vm"}{"way":"pi"}`,
		"trailing text":      `{"way":"vm"} x`,
		"the secret as page": `{"way":"vm","page":1,"token":"abc"}`,
	}
	for name, body := range bodies {
		s, f, ck := newFakeServer(t)
		w := request(s, placeRoute(body), "POST", ck, nil)
		if w.Code != 400 || !strings.Contains(w.Body.String(), `"error":"error.bad_request"`) {
			t.Errorf("%s: %d %s", name, w.Code, w.Body.String())
		}
		if len(f.calls) != 0 {
			t.Errorf("%s: the engine was called: %v", name, f.calls)
		}
	}
}

func TestInstallPlaceRouteMethodContentTypeAndSession(t *testing.T) {
	s, f, ck := newFakeServer(t)
	rt := placeRoute(`{"way":"vm","page":1}`)
	if w := request(s, rt, "GET", ck, nil); w.Code != 405 {
		t.Errorf("GET: %d", w.Code)
	}
	// no session cookie: refused as the other install routes refuse it
	// (this server answers 403 for every route without the session cookie)
	want := request(s, contractRoute{"POST", "/api/install/open", ""}, "POST", nil, nil).Code
	if want != 403 {
		t.Errorf("the install/open route without a cookie answers %d, this server answers 403", want)
		want = 403
	}
	if w := request(s, rt, "POST", nil, nil); w.Code != want {
		t.Errorf("no cookie: %d, want %d", w.Code, want)
	}
	// a body that is not declared JSON is refused (415, as decode does)
	// (`post`, not `request`: request forces Content-Type to application/json)
	for _, ct := range []string{"text/plain", ""} {
		if w := post(s, rt.path, rt.body, ck, map[string]string{"Content-Type": ct}); w.Code != 415 {
			t.Errorf("content type %q: %d, want 415", ct, w.Code)
		}
	}
	// a request from another origin is refused as for every other write
	if w := request(s, rt, "POST", ck, map[string]string{"Origin": "http://evil.example", "Sec-Fetch-Site": "cross-site"}); w.Code != 403 {
		t.Errorf("cross-site: %d", w.Code)
	}
	if len(f.calls) != 0 {
		t.Errorf("a refused request reached the engine: %v", f.calls)
	}
}

// The engine's refusal keeps its key and status, so the page can show it.
func TestInstallPlaceRouteKeepsTheEnginesRefusal(t *testing.T) {
	for _, c := range []struct {
		key    string
		status int
	}{{"engine.install_place_invalid", 400}, {"engine.step_not_reachable", 409}} {
		s, f, ck := newFakeServer(t)
		f.err = &engine.Error{Key: c.key, Status: c.status}
		w := request(s, placeRoute(`{"way":"usb","page":0}`), "POST", ck, nil)
		if w.Code != c.status || !strings.Contains(w.Body.String(), `"error":"`+c.key+`"`) {
			t.Errorf("%s: %d %s", c.key, w.Code, w.Body.String())
		}
	}
}

// The view carries the new fields under the names the wizard reads.
func TestInstallViewJSONNames(t *testing.T) {
	b, err := json.Marshal(api.InstallView{Way: "minipc", Page: 3, System: "darwin", Links: api.InstallLinksView{
		InstallerDownload: "a", InstallerReleases: "b", SecureBootGuide: "c", HAInstallGuide: "d"}})
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatal(err)
	}
	for _, k := range []string{"imager", "found", "way", "page", "system", "links"} {
		if _, ok := m[k]; !ok {
			t.Errorf("the view has no %q: %s", k, b)
		}
	}
	links, _ := m["links"].(map[string]any)
	for k, want := range map[string]string{"installer_download": "a", "installer_releases": "b", "secure_boot_guide": "c", "ha_install_guide": "d"} {
		if links[k] != want {
			t.Errorf("links.%s = %v", k, links[k])
		}
	}
	if len(links) != 4 {
		t.Errorf("links has %d keys, want exactly four: %v", len(links), links)
	}
}
