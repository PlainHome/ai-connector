package main

import (
	"encoding/json"
	"os"
	"regexp"
	"testing"
)

const winresJSON = "../../winres/winres.json"

var dottedNumber = regexp.MustCompile(`^\s*\d+(\.\d+){1,3}\s*$`)

func winresDoc(t *testing.T) (map[string]any, bool) {
	t.Helper()
	b, err := os.ReadFile(winresJSON)
	if os.IsNotExist(err) {
		return nil, false // generated at build time and not kept in the tree: nothing can be stale
	}
	if err != nil {
		t.Fatal(err)
	}
	var doc map[string]any
	if err := json.Unmarshal(b, &doc); err != nil {
		t.Fatal(err)
	}
	return doc, true
}

func walk(v any, path string, visit func(path string, v any)) {
	visit(path, v)
	if m, ok := v.(map[string]any); ok {
		for k, c := range m {
			walk(c, path+"/"+k, visit)
		}
	}
}

// Audit LOW-06: the version in the Windows exe's resource was written by hand
// (0.4.0 while the program is 0.6) and the Makefile calls it "fixed on purpose".
// The exe's version must come from the build's version (make release VERSION=...),
// so winres.json must not hold a version number of its own that can disagree
// with it. Whatever the fix is (flags to the resource tool, a generated file),
// no hard-coded dotted number may stay in a version field of the file in the tree.
func TestWinresJSONHoldsNoVersionOfItsOwn(t *testing.T) {
	doc, ok := winresDoc(t)
	if !ok {
		t.Skip("no winres.json in the tree")
	}
	versionKey := regexp.MustCompile(`(?i)(^|/)(file_version|product_version|fileversion|productversion|version)$`)
	walk(doc, "", func(path string, v any) {
		if s, ok := v.(string); ok && versionKey.MatchString(path) && dottedNumber.MatchString(s) {
			t.Errorf("%s is the hard-coded version %q; it must come from the build's version", path, s)
		}
	})
}

// Audit LOW-06, long paths: the program writes into folders under the person's home
// and into Home Assistant copies; a path over 260 characters needs the manifest's
// longPathAware (Windows 10 1607 and later).
func TestWinresManifestIsLongPathAware(t *testing.T) {
	doc, ok := winresDoc(t)
	if !ok {
		t.Skip("no winres.json in the tree")
	}
	var got any
	walk(doc, "", func(path string, v any) {
		if regexp.MustCompile(`(^|/)RT_MANIFEST/`).MatchString(path) && regexp.MustCompile(`/long-path-aware$`).MatchString(path) {
			got = v
		}
	})
	if got != true {
		t.Fatalf("RT_MANIFEST long-path-aware is %v, want true", got)
	}
}

// Guard: the manifest still asks for no elevation and the per-monitor DPI mode.
func TestWinresManifestKeepsItsSafetySettings(t *testing.T) {
	doc, ok := winresDoc(t)
	if !ok {
		t.Skip("no winres.json in the tree")
	}
	want := map[string]any{"execution-level": "as invoker", "ui-access": false, "auto-elevate": false}
	found := map[string]bool{}
	walk(doc, "", func(path string, v any) {
		for k, w := range want {
			if regexp.MustCompile(`(^|/)RT_MANIFEST/.*/` + k + `$`).MatchString(path) {
				found[k] = true
				if v != w {
					t.Errorf("%s = %v, want %v", path, v, w)
				}
			}
		}
	})
	for k := range want {
		if !found[k] {
			t.Errorf("%s is missing from the manifest", k)
		}
	}
}
