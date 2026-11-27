package server

import (
	"strings"
	"testing"
	"unicode/utf8"
)

// MED-07 part 3: shortening an error's detail never cuts a character in half.
func TestAuditScrubDetailKeepsValidUTF8(t *testing.T) {
	for name, d := range map[string]string{
		"two-byte letters, odd start":  "a" + strings.Repeat("é", 100),
		"greek":                        "α" + strings.Repeat("β", 100),
		"three-byte letters, shifted":  "ab" + strings.Repeat("中", 80),
		"danish words":                 strings.Repeat("blåbærgrød æøå ", 20),
		"four-byte characters shifted": "x" + strings.Repeat("\U0001F600", 60),
	} {
		got := scrubDetail(d)
		if !utf8.ValidString(got) {
			t.Errorf("%s: invalid UTF-8 after shortening: %q", name, got)
		}
		if len(got) > 130 {
			t.Errorf("%s: not shortened (%d bytes)", name, len(got))
		}
	}
}

// Guard: a short text is untouched; a long ASCII text is still shortened.
func TestAuditScrubDetailStillShortens(t *testing.T) {
	if got := scrubDetail("not found: light.kitchen"); got != "not found: light.kitchen" {
		t.Errorf("short text changed: %q", got)
	}
	got := scrubDetail(strings.Repeat("word ", 60))
	if len(got) >= 300 || !strings.HasSuffix(got, "...") {
		t.Errorf("long text: %d bytes %q", len(got), got)
	}
}
