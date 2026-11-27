package imager

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// source is the shape of rpi-imager-haos.json as measured, built by hand: three Pi
// entries, the Yellow entries, an entry from a foreign host, an entry without
// devices, and icons everywhere.
const dl = "https://github.com/home-assistant/operating-system/releases/download/"

func srcEntry(name, url string, devices ...string) map[string]any {
	e := map[string]any{
		"name": name, "description": "Open source home automation that puts local control and privacy first.",
		"url": url, "icon": "https://version.home-assistant.io/brand/logo.png",
		"extract_size": 955273216, "extract_sha256": strings.Repeat("a", 64),
		"release_date": "2026-11-06", "image_download_size": 332066384, "image_download_sha256": strings.Repeat("b", 64),
		"website": "https://www.home-assistant.io",
	}
	if devices != nil {
		e["devices"] = devices
	}
	return e
}

func source(entries ...map[string]any) []byte {
	b, _ := json.Marshal(map[string]any{"os_list": entries})
	return b
}

func piEntries() []map[string]any {
	return []map[string]any{
		srcEntry("Home Assistant OS 18.5 (RPi 5)", dl+"18.5/haos_rpi5-64-18.5.img.xz", "pi5-64bit"),
		srcEntry("Home Assistant OS 18.5 (RPi 4/400)", dl+"18.5/haos_rpi4-64-18.5.img.xz", "pi4-64bit"),
		srcEntry("Home Assistant OS 18.5 (RPi 3)", dl+"18.5/haos_rpi3-64-18.5.img.xz", "pi3-64bit"),
	}
}

type outList struct {
	Imager struct {
		Devices []map[string]any `json:"devices"`
	} `json:"imager"`
	OSList []map[string]any `json:"os_list"`
}

func build(t *testing.T, src []byte) (outList, []byte) {
	t.Helper()
	b, err := BuildList(src)
	if err != nil {
		t.Fatalf("BuildList: %v", err)
	}
	var o outList
	if err := json.Unmarshal(b, &o); err != nil {
		t.Fatalf("result does not parse: %v", err)
	}
	return o, b
}

func TestBuildListKeepsThePiEntries(t *testing.T) {
	all := append(piEntries(),
		srcEntry("Home Assistant OS 18.5 (Yellow)", dl+"18.5/haos_yellow-18.5.img.xz", "pi4-64bit", "pi5-64bit"),
		srcEntry("Home Assistant OS Installer for Yellow", "https://github.com/NabuCasa/yellow-buildroot/releases/download/x/y.img.xz", "pi4-64bit"),
		srcEntry("No devices", dl+"18.5/haos_rpi4-64-18.5.img.xz"),
	)
	o, _ := build(t, source(all...))
	if len(o.OSList) != 3 {
		t.Fatalf("entries = %d, want 3: %v", len(o.OSList), o.OSList)
	}
	for i, e := range o.OSList {
		if e["init_format"] != "none" {
			t.Errorf("entry %d init_format = %v", i, e["init_format"])
		}
		if _, has := e["icon"]; has {
			t.Errorf("entry %d keeps an icon", i)
		}
		if !strings.HasPrefix(e["url"].(string), dl) {
			t.Errorf("entry %d url = %v", i, e["url"])
		}
		if caps, ok := e["capabilities"].([]any); !ok || len(caps) != 0 {
			t.Errorf("entry %d capabilities = %v", i, e["capabilities"])
		}
	}
	// the numbers and hashes survive
	if o.OSList[1]["extract_size"].(float64) != 955273216 || o.OSList[1]["image_download_sha256"] != strings.Repeat("b", 64) {
		t.Errorf("fields lost: %v", o.OSList[1])
	}
}

func TestBuildListDeviceBlockIsTheProvenOne(t *testing.T) {
	o, b := build(t, source(piEntries()...))
	want := `[
	 {"name":"Raspberry Pi 5","tags":["pi5-64bit","pi5-32bit"],"default":false,"description":"Raspberry Pi 5, 500 / 500+, and Compute Module 5","matching_type":"exclusive","capabilities":[]},
	 {"name":"Raspberry Pi 4","tags":["pi4-64bit","pi4-32bit"],"default":false,"description":"Raspberry Pi 4 Model B, 400, and Compute Module 4 / 4S","matching_type":"inclusive","capabilities":[]},
	 {"name":"Raspberry Pi 3","tags":["pi3-64bit","pi3-32bit"],"default":false,"description":"Raspberry Pi 3 Model A+ / B / B+ and Compute Module 3 / 3+","matching_type":"inclusive","capabilities":[]}]`
	var w []map[string]any
	if err := json.Unmarshal([]byte(want), &w); err != nil {
		t.Fatal(err)
	}
	g, _ := json.Marshal(o.Imager.Devices)
	wb, _ := json.Marshal(w)
	if !bytes.Equal(g, wb) {
		t.Fatalf("device block differs:\n got %s\nwant %s", g, wb)
	}
	if bytes.Contains(b, []byte("icon")) {
		t.Error("the list holds an icon")
	}
}

func TestBuildListDropsForeignURLs(t *testing.T) {
	for _, bad := range []string{
		"http://github.com/home-assistant/operating-system/releases/download/18.5/haos_rpi4-64-18.5.img.xz",
		"https://evil.example/home-assistant/operating-system/releases/download/18.5/haos_rpi4-64-18.5.img.xz",
		"https://github.com.evil.example/home-assistant/operating-system/releases/download/18.5/haos_rpi4-64-18.5.img.xz",
		"https://github.com/home-assistant/operating-system/releases/download/../../../x/haos_rpi4-64.img.xz",
		"https://github.com/home-assistant/operating-system-evil/releases/download/18.5/haos_rpi4-64-18.5.img.xz",
		"file:///C:/x.img.xz",
		"https://user@github.com/home-assistant/operating-system/releases/download/18.5/haos_rpi4-64-18.5.img.xz",
		"",
	} {
		src := source(append(piEntries()[:2], srcEntry("Foreign", bad, "pi3-64bit"))...)
		o, _ := build(t, src)
		if len(o.OSList) != 2 {
			t.Errorf("url %q was kept (%d entries)", bad, len(o.OSList))
		}
	}
}

func TestBuildListNothingLeftIsAnError(t *testing.T) {
	cases := map[string][]byte{
		"only foreign":   source(srcEntry("F", "https://evil.example/a.img.xz", "pi4-64bit")),
		"only yellow":    source(srcEntry("Y", dl+"18.5/haos_yellow-18.5.img.xz", "pi4-64bit", "pi5-64bit")),
		"no devices":     source(srcEntry("N", dl+"18.5/haos_rpi4-64-18.5.img.xz")),
		"empty list":     source(),
		"no os_list key": []byte(`{"imager":{}}`),
	}
	for name, src := range cases {
		if _, err := BuildList(src); err != ErrEmptyList {
			t.Errorf("%s: err = %v, want ErrEmptyList", name, err)
		}
	}
}

func TestBuildListGarbageIsAnError(t *testing.T) {
	for _, src := range []string{"", "not json", "[1,2]", `{"os_list": 5}`, "\x00\x01"} {
		_, err := BuildList([]byte(src))
		if err == nil {
			t.Errorf("%q: err = %v", src, err)
		}
	}
}

func TestBuildListSkipsABrokenEntryButKeepsTheRest(t *testing.T) {
	b, _ := json.Marshal(map[string]any{"os_list": []any{
		"a string", 7, map[string]any{"name": 5, "url": []int{1}},
		piEntries()[1],
	}})
	o, _ := build(t, b)
	if len(o.OSList) != 1 {
		t.Fatalf("entries = %d", len(o.OSList))
	}
}

func TestBuildListIsStable(t *testing.T) {
	a, _ := BuildList(source(piEntries()...))
	b, _ := BuildList(source(piEntries()...))
	if !bytes.Equal(a, b) {
		t.Fatal("two builds of the same source differ")
	}
}

func TestFetchListReturnsTheBody(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte(`{"os_list":[]}`)) }))
	defer srv.Close()
	b, err := FetchList(context.Background(), srv.Client(), srv.URL)
	if err != nil || string(b) != `{"os_list":[]}` {
		t.Fatalf("%q %v", b, err)
	}
}

func TestFetchListRefusesOverTwoMegabytes(t *testing.T) {
	big := bytes.Repeat([]byte("x"), MaxListBytes+1)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write(big) }))
	defer srv.Close()
	if _, err := FetchList(context.Background(), srv.Client(), srv.URL); err == nil {
		t.Fatal("a body over the limit was accepted")
	}
	exact := bytes.Repeat([]byte("x"), MaxListBytes)
	srv2 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write(exact) }))
	defer srv2.Close()
	if b, err := FetchList(context.Background(), srv2.Client(), srv2.URL); err != nil || len(b) != MaxListBytes {
		t.Fatalf("a body of exactly the limit: %d %v", len(b), err)
	}
}

func TestFetchListRefusesAnErrorStatus(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { http.Error(w, "no", 404) }))
	defer srv.Close()
	if _, err := FetchList(context.Background(), srv.Client(), srv.URL); err == nil {
		t.Fatal("404 accepted")
	}
}

func TestFetchListTimeLimitHolds(t *testing.T) {
	old := fetchTimeout
	fetchTimeout = 150 * time.Millisecond
	defer func() { fetchTimeout = old }()
	release := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"os_list":[`))
		w.(http.Flusher).Flush()
		select { // a slow drip: the headers came, the body never ends
		case <-release:
		case <-r.Context().Done():
		}
	}))
	defer srv.Close()
	defer close(release)
	start := time.Now()
	_, err := FetchList(context.Background(), srv.Client(), srv.URL)
	if err == nil {
		t.Fatal("a stalled body was accepted")
	}
	if d := time.Since(start); d > 3*time.Second {
		t.Fatalf("took %v", d)
	}
}

func TestFetchListFollowsNoRedirectToAnotherHost(t *testing.T) {
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte(`{"os_list":[]}`)) }))
	defer other.Close()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, other.URL, http.StatusFound)
	}))
	defer srv.Close()
	if _, err := FetchList(context.Background(), srv.Client(), srv.URL); err == nil {
		t.Fatal("redirect to another host followed")
	}
}

func TestListURLIsTheOnlyAddress(t *testing.T) {
	if ListURL != "https://version.home-assistant.io/rpi-imager-haos.json" {
		t.Fatal(ListURL)
	}
}

func TestBuildListDropsEntriesWithoutAUsableHash(t *testing.T) {
	good := piEntries()[0]
	mk := func(mut func(map[string]any)) map[string]any {
		e := srcEntry("Home Assistant OS 18.5 (RPi 4/400)", dl+"18.5/haos_rpi4-64-18.5.img.xz", "pi4-64bit")
		mut(e)
		return e
	}
	bad := map[string]map[string]any{
		"extract hash missing":            mk(func(e map[string]any) { delete(e, "extract_sha256") }),
		"extract hash short":              mk(func(e map[string]any) { e["extract_sha256"] = strings.Repeat("a", 63) }),
		"extract hash long":               mk(func(e map[string]any) { e["extract_sha256"] = strings.Repeat("a", 65) }),
		"extract hash not hex":            mk(func(e map[string]any) { e["extract_sha256"] = strings.Repeat("g", 64) }),
		"download hash missing with size": mk(func(e map[string]any) { delete(e, "image_download_sha256") }),
		"download hash short with size":   mk(func(e map[string]any) { e["image_download_sha256"] = "abc" }),
		"download hash not hex with size": mk(func(e map[string]any) { e["image_download_sha256"] = strings.Repeat("z", 64) }),
	}
	for name, e := range bad {
		o, err := BuildList(source(good, e))
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		var l outList
		if json.Unmarshal(o, &l) != nil || len(l.OSList) != 1 {
			t.Errorf("%s: the entry was kept: %s", name, o)
		}
	}
	// nothing left: the empty-list error
	if _, err := BuildList(source(bad["extract hash missing"])); !errors.Is(err, ErrEmptyList) {
		t.Fatalf("err = %v", err)
	}
	// no download size and no download hash: kept
	e := mk(func(e map[string]any) { delete(e, "image_download_sha256"); delete(e, "image_download_size") })
	o, _ := build(t, source(e))
	if len(o.OSList) != 1 {
		t.Fatalf("entry without download data dropped: %v", o.OSList)
	}
	if _, has := o.OSList[0]["image_download_sha256"]; has {
		t.Errorf("a download hash appeared: %v", o.OSList[0])
	}
}

func TestBuildListPassesValidHashesThroughUnchanged(t *testing.T) {
	up := "0123456789ABCDEFabcdef0123456789ABCDEFabcdef0123456789ABCDEFabcd"
	lo := "fedcba9876543210fedcba9876543210fedcba9876543210fedcba9876543210"
	e := srcEntry("Home Assistant OS 18.5 (RPi 4/400)", dl+"18.5/haos_rpi4-64-18.5.img.xz", "pi4-64bit")
	e["extract_sha256"], e["image_download_sha256"] = up, lo
	o, _ := build(t, source(e))
	if o.OSList[0]["extract_sha256"] != up || o.OSList[0]["image_download_sha256"] != lo {
		t.Fatalf("hashes changed: %v", o.OSList[0])
	}
}

func TestBuildListWebsiteOnlyOnHomeAssistantsOwnSite(t *testing.T) {
	cases := map[string]bool{
		"https://www.home-assistant.io/":                      true,
		"https://www.home-assistant.io/installation/":         true,
		"https://www.home-assistant.io":                       true,
		"https://www.home-assistant.io.evil.example/":         false,
		"https://www.home-assistant.io@evil.example/":         false,
		"https://evil.example/https://www.home-assistant.io/": false,
		"https://home-assistant.io/":                          false,
		"http://www.home-assistant.io/":                       false,
		"https://evil.example/":                               false,
		"javascript:alert(1)":                                 false,
	}
	for site, keep := range cases {
		e := srcEntry("Home Assistant OS 18.5 (RPi 4/400)", dl+"18.5/haos_rpi4-64-18.5.img.xz", "pi4-64bit")
		e["website"] = site
		o, _ := build(t, source(e))
		if len(o.OSList) != 1 {
			t.Fatalf("%q: the entry must stay", site)
		}
		got, has := o.OSList[0]["website"]
		if keep && got != site || !keep && has {
			t.Errorf("%q: website = %v (kept %v)", site, got, has)
		}
	}
}

// E6: at most one entry per board, and the board tag must match the file name.
func TestE6ManyValidRowsGiveThree(t *testing.T) {
	var rows []map[string]any
	for i := 0; i < 300; i++ {
		rows = append(rows,
			srcEntry(fmt.Sprintf("Home Assistant OS 18.%d (RPi 5)", i), fmt.Sprintf("%s18.%d/haos_rpi5-64-18.%d.img.xz", dl, i, i), "pi5-64bit"),
			srcEntry(fmt.Sprintf("Home Assistant OS 18.%d (RPi 4)", i), fmt.Sprintf("%s18.%d/haos_rpi4-64-18.%d.img.xz", dl, i, i), "pi4-64bit"),
			srcEntry(fmt.Sprintf("Home Assistant OS 18.%d (RPi 3)", i), fmt.Sprintf("%s18.%d/haos_rpi3-64-18.%d.img.xz", dl, i, i), "pi3-64bit"))
	}
	o, _ := build(t, source(rows...))
	if len(o.OSList) != 3 {
		t.Fatalf("entries: %d", len(o.OSList))
	}
	for i, want := range []string{"18.0 (RPi 5)", "18.0 (RPi 4)", "18.0 (RPi 3)"} {
		if !strings.Contains(o.OSList[i]["name"].(string), want) {
			t.Fatalf("entry %d is not the first valid one: %v", i, o.OSList[i]["name"])
		}
	}
}

func TestE6BoardTagMustMatchTheFileName(t *testing.T) {
	src := source(
		srcEntry("Pi 3 image tagged Pi 5", dl+"18.5/haos_rpi3-64-18.5.img.xz", "pi5-64bit"),
		srcEntry("Pi 5 image tagged Pi 4", dl+"18.5/haos_rpi5-64-18.5.img.xz", "pi4-64bit"),
		srcEntry("Pi 4 ok", dl+"18.5/haos_rpi4-64-18.5.img.xz", "pi4-64bit"))
	o, _ := build(t, src)
	if len(o.OSList) != 1 || o.OSList[0]["name"] != "Pi 4 ok" {
		t.Fatalf("%v", o.OSList)
	}
}
