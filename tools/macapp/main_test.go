package main

import (
	"archive/zip"
	"bytes"
	"debug/macho"
	"encoding/xml"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

const tpl = "../../packaging/macos/Info.plist.tmpl"

// makeZip packs a real darwin/arm64 Mach-O (the program is sealed, so a fake file is not enough).
// It returns the zip's path, its bytes and the input executable's bytes.
func makeZip(t *testing.T, version string) (string, []byte, []byte) {
	t.Helper()
	dir := t.TempDir()
	exe := realMachO(t)
	content, err := os.ReadFile(exe)
	if err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(dir, "out", "x.zip")
	if err := run([]string{"-exe", exe, "-version", version, "-out", out, "-plist", tpl}, io.Discard); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	return out, b, content
}

// textOf returns the code of a Mach-O's __text section.
func textOf(t *testing.T, b []byte) []byte {
	t.Helper()
	f, err := macho.NewFile(bytes.NewReader(b))
	if err != nil {
		t.Fatalf("not a Mach-O: %v", err)
	}
	sec := f.Section("__text")
	if sec == nil {
		t.Fatal("no __text section")
	}
	d, err := sec.Data()
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func readEntry(t *testing.T, f *zip.File) []byte {
	rc, err := f.Open()
	if err != nil {
		t.Fatal(err)
	}
	defer rc.Close()
	b, _ := io.ReadAll(rc)
	return b
}

func TestEntriesModesOrder(t *testing.T) {
	_, b, content := makeZip(t, "0.2.0-dev+abc1234")
	zr, err := zip.NewReader(bytes.NewReader(b), int64(len(b)))
	if err != nil {
		t.Fatal(err)
	}
	want := []struct {
		name string
		mode string
	}{
		{"PlainHome AI Connector.app/", "drwxr-xr-x"},
		{"PlainHome AI Connector.app/Contents/", "drwxr-xr-x"},
		{"PlainHome AI Connector.app/Contents/Info.plist", "-rw-r--r--"},
		{"PlainHome AI Connector.app/Contents/MacOS/", "drwxr-xr-x"},
		{"PlainHome AI Connector.app/Contents/MacOS/plainhome-ai-connector", "-rwxr-xr-x"},
		{"PlainHome AI Connector.app/Contents/_CodeSignature/", "drwxr-xr-x"},
		{"PlainHome AI Connector.app/Contents/_CodeSignature/CodeResources", "-rw-r--r--"},
	}
	if len(zr.File) != len(want) {
		t.Fatalf("got %d entries, want %d", len(zr.File), len(want))
	}
	for i, w := range want {
		f := zr.File[i]
		if f.Name != w.name || f.Mode().String() != w.mode {
			t.Errorf("entry %d: %s %s, want %s %s", i, f.Name, f.Mode(), w.name, w.mode)
		}
		if f.CreatorVersion>>8 != 3 {
			t.Errorf("entry %d: creator system %d, want 3 (Unix)", i, f.CreatorVersion>>8)
		}
		if f.Modified.Year() != 2026 {
			t.Errorf("entry %d: time %v", i, f.Modified)
		}
		if !strings.HasPrefix(f.Name, "PlainHome AI Connector.app/") {
			t.Errorf("entry %d outside the app folder", i)
		}
	}
	// sealing rewrites the headers and appends the signature, so compare the code, not the file
	if !bytes.Equal(textOf(t, readEntry(t, zr.File[4])), textOf(t, content)) {
		t.Error("the program's code differs from the input")
	}
}

func TestPlist(t *testing.T) {
	_, b, _ := makeZip(t, "0.2.0-dev+abc1234")
	zr, _ := zip.NewReader(bytes.NewReader(b), int64(len(b)))
	p := readEntry(t, zr.File[2])
	// Parse as XML and collect key/value pairs in order.
	dec := xml.NewDecoder(bytes.NewReader(p))
	dec.Strict = true
	got := map[string]string{}
	var key, text string
	for {
		tok, err := dec.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatalf("plist is not valid XML: %v", err)
		}
		switch e := tok.(type) {
		case xml.StartElement:
			text = ""
			if e.Name.Local == "true" {
				got[key] = "true"
			}
		case xml.CharData:
			text += string(e)
		case xml.EndElement:
			switch e.Name.Local {
			case "key":
				key = text
			case "string":
				got[key] = text
			}
		}
	}
	want := map[string]string{
		"CFBundleName":                       "PlainHome AI Connector",
		"CFBundleDisplayName":                "PlainHome AI Connector",
		"CFBundleExecutable":                 "plainhome-ai-connector",
		"CFBundleIdentifier":                 "fyi.plainhome.ai-connector",
		"CFBundlePackageType":                "APPL",
		"CFBundleShortVersionString":         "0.2.0",
		"CFBundleVersion":                    "0.2.0",
		"PlainHomeBuild":                     "0.2.0-dev+abc1234",
		"CFBundleInfoDictionaryVersion":      "6.0",
		"LSMinimumSystemVersion":             "13.3",
		"NSHighResolutionCapable":            "true",
		"NSPrincipalClass":                   "NSApplication",
		"NSAllowsLocalNetworking":            "true", // inside NSAppTransportSecurity, see TestPlistWindowKeys
		"NSAllowsArbitraryLoadsInWebContent": "true",
		"NSLocalNetworkUsageDescription":     "Finds your Home Assistant on your home network and connects to it.",
	}
	for k, v := range want {
		if got[k] != v {
			t.Errorf("%s = %q, want %q", k, got[k], v)
		}
	}
	if len(got) != len(want) {
		t.Errorf("plist has %d keys, want %d: %v", len(got), len(want), got)
	}
	// The executable key names the file in the zip.
	if !strings.HasSuffix(zr.File[4].Name, "/MacOS/"+got["CFBundleExecutable"]) {
		t.Error("CFBundleExecutable does not match the file in MacOS/")
	}
}

// The window needs a Dock icon (no LSUIElement) and plain http to 127.0.0.1 and
// to a Home Assistant on a private address (ATS, macOS 14 and later).
func TestPlistWindowKeys(t *testing.T) {
	_, b, _ := makeZip(t, "0.4.0")
	zr, _ := zip.NewReader(bytes.NewReader(b), int64(len(b)))
	p := string(readEntry(t, zr.File[2]))
	if strings.Contains(p, "LSUIElement") {
		t.Error("LSUIElement makes the app an agent without a Dock icon; a windowed app must not have it")
	}
	ats := regexp.MustCompile(`<key>NSAppTransportSecurity</key>\s*<dict>\s*<key>NSAllowsLocalNetworking</key>\s*<true/>\s*<key>NSAllowsArbitraryLoadsInWebContent</key>\s*<true/>\s*</dict>`)
	if !ats.MatchString(p) {
		t.Error("NSAppTransportSecurity must hold exactly NSAllowsLocalNetworking and NSAllowsArbitraryLoadsInWebContent, both true")
	}
	// the broad switch would also lift ATS for the program's own connections
	if strings.Contains(p, "<key>NSAllowsArbitraryLoads</key>") {
		t.Error("NSAllowsArbitraryLoads must not be set; only the web-content variant")
	}
}

func TestReproducible(t *testing.T) {
	dir := t.TempDir()
	exe := realMachO(t)
	var outs [2][]byte
	for i := range outs {
		out := filepath.Join(dir, "z"+string(rune('a'+i))+".zip")
		if err := run([]string{"-exe", exe, "-version", "1.2.3", "-out", out, "-plist", tpl}, io.Discard); err != nil {
			t.Fatal(err)
		}
		outs[i], _ = os.ReadFile(out)
	}
	if !bytes.Equal(outs[0], outs[1]) {
		t.Error("two runs gave different bytes")
	}
}

func TestErrors(t *testing.T) {
	dir := t.TempDir()
	out := filepath.Join(dir, "o.zip")
	exe := realMachO(t)
	cases := map[string][]string{
		"no exe":        {"-version", "1.0.0", "-out", out, "-plist", tpl},
		"missing exe":   {"-exe", filepath.Join(dir, "nope"), "-version", "1.0.0", "-out", out, "-plist", tpl},
		"no version":    {"-exe", exe, "-out", out, "-plist", tpl},
		"bad version":   {"-exe", exe, "-version", "dev", "-out", out, "-plist", tpl},
		"no out":        {"-exe", exe, "-version", "1.0.0", "-plist", tpl},
		"missing plist": {"-exe", exe, "-version", "1.0.0", "-out", out, "-plist", filepath.Join(dir, "no.tmpl")},
	}
	for name, args := range cases {
		if err := run(args, io.Discard); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
	if _, err := os.Stat(out); err == nil {
		t.Error("a zip was written despite errors")
	}
}

// A file that is not a Mach-O cannot be sealed, and an unsealed bundle is "damaged" on a Mac.
// EXPECTED TO FAIL until macapp refuses such input (today it packs it unsealed).
func TestNonMachOIsRefused(t *testing.T) {
	dir := t.TempDir()
	exe := filepath.Join(dir, "bin")
	if err := os.WriteFile(exe, []byte("\xcf\xfa\xed\xfe not really a binary \x00\x01"), 0o755); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(dir, "o.zip")
	if err := run([]string{"-exe", exe, "-version", "1.0.0", "-out", out, "-plist", tpl}, io.Discard); err == nil {
		t.Error("a non-Mach-O input was accepted")
	}
	if _, err := os.Stat(out); err == nil {
		t.Error("a zip was written for a non-Mach-O input")
	}
}

func TestShortVersion(t *testing.T) {
	for in, want := range map[string]string{"0.2.0-dev+abc1234": "0.2.0", "1.4": "1.4.0", "3": "3.0.0", "v1.2.3": "1.2.3", "0.0.0-test": "0.0.0"} {
		if got, err := shortVersion(in); err != nil || got != want {
			t.Errorf("%q: %q %v, want %q", in, got, err, want)
		}
	}
}
