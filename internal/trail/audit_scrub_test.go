package trail

import (
	"strings"
	"testing"
	"unicode/utf8"
)

// MED-07 part 1: one log line is one line. A newline in what is written (an
// error text, a device name) must not start a second, forged line.
func TestAuditScrubKeepsOneLine(t *testing.T) {
	for _, in := range []string{
		"entity name\n2026-11-24 12:00:00 apply row: kind=token ok=true",
		"a\r\nb",
		"a\rb",
		"a\nb\nc",
	} {
		got := Scrub(in)
		if strings.ContainsAny(got, "\r\n") {
			t.Errorf("Scrub(%q) = %q: still has a line break", in, got)
		}
	}
	// the words on both sides of the break are kept
	if got := Scrub("before\nafter"); !strings.Contains(got, "before") || !strings.Contains(got, "after") {
		t.Errorf("words lost: %q", got)
	}
}

// MED-07 part 2: a standard base64 secret in which '/' cuts every run below the
// length the scrubber looks for.
func TestAuditScrubBase64WithSlashes(t *testing.T) {
	secret := "Ab3dE6gH9jK2/mN5pQ8sT1vW4yZ7/aB0cD3fG6hJ9kL2/nM5oP8qR1tU4wX7"
	got := Scrub("token from the server " + secret + " end")
	for _, piece := range strings.Split(secret, "/") {
		if strings.Contains(got, piece) {
			t.Errorf("part %q of the secret survived: %q", piece, got)
		}
	}
}

// MED-07 part 2: Home Assistant style keys written in lower case (groups of four
// joined by dashes) and a password or token written as JSON or YAML.
func TestAuditScrubLowerCaseKeyAndStructuredAssignments(t *testing.T) {
	key := "abcd-ef12-ghjk-mn34-pqrs-tu56-vwxy-z789"
	if got := Scrub("the key is " + key); strings.Contains(got, key) || strings.Contains(got, "ghjk") {
		t.Errorf("lower-case key survived: %q", got)
	}
	for _, in := range []string{
		`{"password": "hunter2hunter2"}`,
		`{"token":"hunter2hunter2"}`,
		`password: hunter2hunter2`,
		`token: hunter2hunter2`,
		`secret: hunter2hunter2`,
		`"secret" : "hunter2hunter2"`,
	} {
		if got := Scrub(in); strings.Contains(got, "hunter2hunter2") {
			t.Errorf("Scrub(%q) = %q: the value survived", in, got)
		}
	}
}

// Guard: what is readable today stays readable. (Checked against today's
// behaviour before these were written: none of them is changed by Scrub now.)
func TestAuditScrubLeavesOrdinaryTextAlone(t *testing.T) {
	for name, in := range map[string]string{
		"long lower-case word":   "the internationalization_configuration_management module loaded",
		"entity id":              "sensor.this_is_a_very_long_entity_name_for_a_sensor_in_the_kitchen_power on",
		"unix path":              "/home/Anne/projects/Foo2/config/assistant/settings",
		"mac path":               "/Users/Anne/Library/Application Support/Claude/claude_desktop_config.json",
		"windows path":           `C:\Users\Anne Hansen\AppData\Roaming\Claude\claude_desktop_config.json`,
		"uuid-like id":           "device 0f8e3a7c-91b2-4d5e-8a6f-1c2d3b4a5968 answered",
		"prose about a token":    "the token was refused, try again",
		"prose about a password": "the password page opened",
		"plain line":             "page: connect",
		"danish text":            "Sikkerhedskopien er gemt på computeren",
	} {
		if got := Scrub(in); got != in {
			t.Errorf("%s: changed: %q -> %q", name, in, got)
		}
	}
}

func TestAuditScrubKeepsValidUTF8(t *testing.T) {
	in := "Sikkerhedskopi på æøå " + strings.Repeat("ß", 40) + "\nnæste"
	if got := Scrub(in); !utf8.ValidString(got) {
		t.Errorf("invalid UTF-8: %q", got)
	}
}
