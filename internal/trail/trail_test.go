package trail

import (
	"fmt"
	"strings"
	"sync"
	"testing"
)

// Fake secrets, shaped like the real ones: an access key (a signed token with
// dots), a start code (43 characters of base64url), an encryption key (groups
// of upper-case letters and digits), and a web address with a query string.
const (
	fakeAccessKey = "ey" + "JhbGciOiJIUzI1NiJ9." + "ey" + "Jpc3MiOiJmYWtlMTIzNDU2Nzg5MCIsImlhdCI6MTc2NDAwMDAwMH0.Zm9vYmFyYmF6cXV4MTIzNDU2Nzg5MEFCQ0RFRkdISUo"
	fakeStartCode = "Qm9vZ3lXb29neTEyMzQ1Njc4OUFCQ0RFRkdISUpLTA"
	fakeEncKey    = "3H7Q-ABCD-9XYZ-12KM-PQRS-TUVW-4N8B-ZZ77"
	fakeQueryURL  = "http://127.0.0.1:41873/?start=" + fakeStartCode + "&x=1"
)

var secrets = []string{fakeAccessKey, fakeStartCode, fakeEncKey, "start=" + fakeStartCode, "x=1"}

// every kind of line the program writes, each carrying every fake secret
func kinds() map[string]string {
	all := fmt.Sprintf("%s %s %s %s", fakeAccessKey, fakeStartCode, fakeEncKey, fakeQueryURL)
	return map[string]string{
		"start":   "start (browser: true, search: true) " + all,
		"page":    "page: connect " + all,
		"call":    "call: POST /api/connect/apply?start=" + fakeStartCode + " -> 200 in 12ms " + all,
		"plan":    "plan row: kind=token text=change.token.plan " + all,
		"apply":   "apply row: kind=config_file ok=false error=engine.x " + all,
		"error":   `error shown to the person: key=engine.x status=500 route=GET /api/x detail="` + all + `"`,
		"search":  "search round: found 1 at " + fakeQueryURL + " state=ready " + all,
		"window":  "window: a navigation to " + fakeQueryURL + " was handed to the browser " + all,
		"bearer":  "Authorization: Bearer " + fakeAccessKey + " " + all,
		"assign":  "token=" + fakeAccessKey + " password=" + fakeEncKey + " " + all,
		"journal": "journal: kind=profile outcome=ok " + all,
	}
}

func TestScrubRemovesEverySecretFromEveryKindOfLine(t *testing.T) {
	for kind, line := range kinds() {
		got := Scrub(line)
		for _, s := range secrets {
			if strings.Contains(got, s) {
				t.Errorf("%s: %q survived in %q", kind, s, got)
			}
		}
		if !strings.Contains(got, Removed) {
			t.Errorf("%s: nothing was removed: %q", kind, got)
		}
	}
}

func TestTrailLinesNeverHoldASecret(t *testing.T) {
	var mu sync.Mutex
	var out []string
	tr := New(func(f string, a ...any) {
		mu.Lock()
		out = append(out, fmt.Sprintf(f, a...))
		mu.Unlock()
	}, true)
	// the program also knows some values exactly
	tr.Hide("plain-word-secret-xyz")
	for kind, line := range kinds() {
		tr.Logf("%s", line)
		tr.Detailf("%s", line)
		tr.Logf("%s: %s", kind, line)
	}
	tr.Logf("known value plain-word-secret-xyz in a line")
	if len(out) != 3*len(kinds())+1 {
		t.Fatalf("%d lines", len(out))
	}
	for _, l := range out {
		for _, s := range append(secrets, "plain-word-secret-xyz") {
			if strings.Contains(l, s) {
				t.Errorf("%q survived in %q", s, l)
			}
		}
	}
}

func TestDetailfIsOffUnlessDetailed(t *testing.T) {
	n := 0
	sink := func(string, ...any) { n++ }
	New(sink, false).Detailf("x")
	if n != 0 {
		t.Fatal("Detailf wrote in a normal build")
	}
	New(sink, false).Logf("x")
	New(sink, true).Detailf("x")
	if n != 2 {
		t.Fatalf("%d lines", n)
	}
	var nilTrail *Trail
	nilTrail.Logf("x") // must not panic
	nilTrail.Detailf("x")
	nilTrail.Hide("abcdefghij")
}

// A line that holds nothing secret is left alone: paths, names, entity ids and
// plain questions stay readable for the helper.
func TestScrubKeepsOrdinaryText(t *testing.T) {
	for _, s := range []string{
		`the wide search found claude in /home/anne/.local/bin; the plain search did not`,
		`C:\Users\anne\AppData\Local\plainhome-ai-connector\plainhome-ai-connector.log`,
		"sensor.living_room_temperature_sensor_outside is exposed",
		"/home/anne/Downloads/home-assistant-safety-backup-2026-11-23.tar",
		"Does it work? yes",
		"error shown to the person: key=engine.step_not_reachable status=409 route=POST /api/goto",
		"http://homeassistant.local:8123 answered",
	} {
		if got := Scrub(s); got != s {
			t.Errorf("changed %q to %q", s, got)
		}
	}
}

func TestHideIgnoresShortValues(t *testing.T) {
	var got string
	tr := New(func(f string, a ...any) { got = fmt.Sprintf(f, a...) }, false)
	tr.Hide("ab")
	tr.Logf("about a table")
	if got != "about a table" {
		t.Fatalf("%q", got)
	}
}
