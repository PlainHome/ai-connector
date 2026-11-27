package main

import (
	"encoding/xml"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// Audit HIGH-01 (owner's decision, 2026-11-24): the smallest macOS is 13.3, because
// WebKit sends Sec-Fetch-Site from 13.3 on and the server refuses an /api/ request
// without it or an Origin. Every place that states the minimum must say 13.3.

const minMacOS = "13.3"

func plistValue(t *testing.T, plist []byte, key string) string {
	t.Helper()
	d := xml.NewDecoder(strings.NewReader(string(plist)))
	var last, text string
	next := false
	for {
		tok, err := d.Token()
		if err != nil {
			t.Fatalf("key %s not found: %v", key, err)
		}
		switch e := tok.(type) {
		case xml.StartElement:
			text = ""
		case xml.CharData:
			text += string(e)
		case xml.EndElement:
			switch e.Name.Local {
			case "key":
				last = text
				next = last == key
			case "string":
				if next {
					return text
				}
			}
		}
	}
}

func TestBundleTemplateStatesTheMinimumMacOS(t *testing.T) {
	plist, err := renderPlist(tpl, "0.6.1")
	if err != nil {
		t.Fatal(err)
	}
	if got := plistValue(t, plist, "LSMinimumSystemVersion"); got != minMacOS {
		t.Fatalf("LSMinimumSystemVersion = %q, want %q", got, minMacOS)
	}
}

func TestREADMEStatesTheMinimumMacOS(t *testing.T) {
	b, err := os.ReadFile("../../README.md")
	if err != nil {
		t.Fatal(err)
	}
	if !regexp.MustCompile(`(?is)macos[^.\n]{0,80}13\.3|13\.3[^.\n]{0,80}macos`).Match(b) {
		t.Fatal("README.md does not say that the smallest macOS is 13.3")
	}
}

// Every statement of a smallest macOS version in the README and in the English texts
// of the catalogue must agree with the bundle. (Found by a search for "macOS N or
// later", "at least macOS N", "minimum ... macOS N", "requires macOS N".)
func TestNoStatementOfADifferentMinimumMacOS(t *testing.T) {
	var files []string
	files = append(files, "../../README.md")
	for _, pat := range []string{"../../catalog/*.json", "../../catalog/locales/en/*.json", "../../catalog/rules/*"} {
		m, _ := filepath.Glob(pat)
		files = append(files, m...)
	}
	num := `(\d+(?:\.\d+)*)`
	res := []*regexp.Regexp{
		regexp.MustCompile(`(?i)macOS\s+` + num + `\s*(?:\+|or\s+(?:later|newer|higher)|and\s+(?:later|newer|higher))`),
		regexp.MustCompile(`(?i)(?:at\s+least|requires?|needs?|minimum[^.\n]{0,40}?|from|since)\s+macOS\s+` + num),
	}
	seen := 0
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			continue
		}
		for _, re := range res {
			for _, m := range re.FindAllStringSubmatch(string(b), -1) {
				seen++
				if m[1] != minMacOS {
					t.Errorf("%s says macOS %s: %q", f, m[1], m[0])
				}
			}
		}
	}
	t.Logf("%d statements of a smallest macOS checked", seen)
}
