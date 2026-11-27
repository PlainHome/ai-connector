package main

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"
)

var when = time.Date(2026, 11, 23, 12, 0, 0, 0, time.UTC)

func makeTar(t *testing.T, files map[string]string, order []string) io.Reader {
	t.Helper()
	var b bytes.Buffer
	tw := tar.NewWriter(&b)
	// what `git archive` writes first: a global pax header with the commit id
	if err := tw.WriteHeader(&tar.Header{Typeflag: tar.TypeXGlobalHeader, Name: "pax_global_header", PAXRecords: map[string]string{"comment": "abc"}}); err != nil {
		t.Fatal(err)
	}
	if err := tw.WriteHeader(&tar.Header{Typeflag: tar.TypeDir, Name: "docs/", Mode: 0o755, ModTime: when}); err != nil {
		t.Fatal(err)
	}
	for _, n := range order {
		c := files[n]
		if err := tw.WriteHeader(&tar.Header{Name: n, Mode: 0o644, Size: int64(len(c)), ModTime: when}); err != nil {
			t.Fatal(err)
		}
		tw.Write([]byte(c))
	}
	tw.Close()
	return &b
}

func names(t *testing.T, p string) map[string]string {
	t.Helper()
	zr, err := zip.OpenReader(p)
	if err != nil {
		t.Fatal(err)
	}
	defer zr.Close()
	m := map[string]string{}
	for _, f := range zr.File {
		rc, _ := f.Open()
		b, _ := io.ReadAll(rc)
		rc.Close()
		m[f.Name] = string(b)
	}
	return m
}

func TestBuildSplitsSourceAndScreenshots(t *testing.T) {
	dir := t.TempDir()
	exe := filepath.Join(dir, "x.exe")
	os.WriteFile(exe, []byte("MZ-program"), 0o600)
	files := map[string]string{
		"README.md":                    "readme",
		"cmd/main.go":                  "package main",
		"docs/guide.md":                "guide",
		"docs/screenshots/v0.1/a.png":  "png-a",
		"docs/screenshots/v0.1/B.JPG":  "jpg-b",
		"docs/screenshots/NOTES.md":    "notes stay in the source",
		"other/docs/screenshots/c.png": "not the screenshot folder",
	}
	var order []string
	for n := range files {
		order = append(order, n)
	}
	sort.Strings(order)
	out, so := filepath.Join(dir, "r", "main.zip"), filepath.Join(dir, "r", "shots.zip")
	if err := build(makeTar(t, files, order), exe, out, so, nil); err != nil {
		t.Fatal(err)
	}
	main, shots := names(t, out), names(t, so)
	if main["plainhome-ai-connector.exe"] != "MZ-program" || main["README.md"] != "readme" {
		t.Fatalf("exe or readme missing: %v", keys(main))
	}
	for _, want := range []string{"source/README.md", "source/cmd/main.go", "source/docs/guide.md", "source/docs/screenshots/NOTES.md", "source/other/docs/screenshots/c.png"} {
		if _, ok := main[want]; !ok {
			t.Errorf("main zip lacks %s: %v", want, keys(main))
		}
	}
	for n := range main {
		if strings.HasPrefix(n, "source/docs/screenshots/v0.1/") || strings.Contains(n, ".git") || strings.Contains(n, "pax_global") {
			t.Errorf("main zip holds %s", n)
		}
	}
	if len(shots) != 2 || shots["source/docs/screenshots/v0.1/a.png"] != "png-a" || shots["source/docs/screenshots/v0.1/B.JPG"] != "jpg-b" {
		t.Fatalf("screenshots zip: %v", keys(shots))
	}
	// the first two entries are the program and the readme
	zr, _ := zip.OpenReader(out)
	defer zr.Close()
	if zr.File[0].Name != "plainhome-ai-connector.exe" || zr.File[1].Name != "README.md" || zr.File[0].Mode()&0o111 == 0 {
		t.Fatalf("order or mode: %s %s %v", zr.File[0].Name, zr.File[1].Name, zr.File[0].Mode())
	}
}

func TestBuildIsReproducible(t *testing.T) {
	dir := t.TempDir()
	exe := filepath.Join(dir, "x.exe")
	os.WriteFile(exe, []byte("MZ"), 0o600)
	files := map[string]string{"README.md": "r", "a.go": "a"}
	order := []string{"README.md", "a.go"}
	var sums [2][]byte
	for i := range sums {
		out := filepath.Join(dir, "o", "m.zip")
		if err := build(makeTar(t, files, order), exe, out, filepath.Join(dir, "o", "s.zip"), nil); err != nil {
			t.Fatal(err)
		}
		sums[i], _ = os.ReadFile(out)
	}
	if !bytes.Equal(sums[0], sums[1]) {
		t.Fatal("two builds of the same archive differ")
	}
}

func TestBuildRefusesWhatIsWrong(t *testing.T) {
	dir := t.TempDir()
	exe := filepath.Join(dir, "x.exe")
	os.WriteFile(exe, []byte("MZ"), 0o600)
	o, s := filepath.Join(dir, "m.zip"), filepath.Join(dir, "s.zip")
	if err := build(makeTar(t, map[string]string{"a.go": "a"}, []string{"a.go"}), exe, o, s, nil); err == nil || !strings.Contains(err.Error(), "README.md") {
		t.Errorf("no README: %v", err)
	}
	if err := build(makeTar(t, map[string]string{"../evil": "x", "README.md": "r"}, []string{"README.md", "../evil"}), exe, o, s, nil); err == nil {
		t.Error("a path outside the tree was accepted")
	}
	if err := build(strings.NewReader("this is not a tar"), exe, o, s, nil); err == nil {
		t.Error("garbage was accepted")
	}
	if err := build(makeTar(t, map[string]string{"README.md": "r"}, []string{"README.md"}), filepath.Join(dir, "missing.exe"), o, s, nil); err == nil {
		t.Error("a missing exe was accepted")
	}
	if err := build(makeTar(t, nil, nil), "", "", "", nil); err == nil {
		t.Error("missing flags were accepted")
	}
}

func keys(m map[string]string) []string {
	var k []string
	for n := range m {
		k = append(k, n)
	}
	sort.Strings(k)
	return k
}

// Only the images under a kept folder are published; every other image is in neither zip.
func TestBuildKeepsOnlyTheNamedScreenshotFolders(t *testing.T) {
	dir := t.TempDir()
	exe := filepath.Join(dir, "x.exe")
	os.WriteFile(exe, []byte("MZ"), 0o600)
	files := map[string]string{
		"README.md":                               "r",
		"docs/screenshots/v0.1/en/01.png":         "en",
		"docs/screenshots/v0.1/en-existing/1.png": "old",
		"docs/screenshots/v0.1/haos/1.png":        "by hand",
		"docs/screenshots/v0.2/x/1.png":           "older set",
	}
	var order []string
	for n := range files {
		order = append(order, n)
	}
	sort.Strings(order)
	out, so := filepath.Join(dir, "m.zip"), filepath.Join(dir, "s.zip")
	if err := build(makeTar(t, files, order), exe, out, so, []string{"docs/screenshots/v0.1/en/"}); err != nil {
		t.Fatal(err)
	}
	shots := names(t, so)
	if len(shots) != 1 || shots["source/docs/screenshots/v0.1/en/01.png"] != "en" {
		t.Fatalf("screenshots zip: %v", keys(shots))
	}
	for n := range names(t, out) {
		if strings.HasSuffix(n, ".png") {
			t.Errorf("main zip holds %s", n)
		}
	}
}

// The archive may leave docs/ out (export-ignore): the screenshots zip then reads the images
// from the working tree given by -screens-root, only under the kept folders.
func TestBuildReadsScreenshotsFromTheWorkingTree(t *testing.T) {
	dir := t.TempDir()
	exe := filepath.Join(dir, "x.exe")
	os.WriteFile(exe, []byte("MZ"), 0o600)
	root := filepath.Join(dir, "tree")
	for n, c := range map[string]string{"docs/screenshots/v0.1/en/01.png": "en", "docs/screenshots/v0.1/haos/1.png": "by hand", "docs/screenshots/NOTES.md": "n"} {
		p := filepath.Join(root, filepath.FromSlash(n))
		os.MkdirAll(filepath.Dir(p), 0o755)
		os.WriteFile(p, []byte(c), 0o644)
	}
	out, so := filepath.Join(dir, "m.zip"), filepath.Join(dir, "s.zip")
	tarball := makeTar(t, map[string]string{"README.md": "r"}, []string{"README.md"})
	if err := buildFrom(tarball, exe, out, so, []string{"docs/screenshots/v0.1/en/"}, root); err != nil {
		t.Fatal(err)
	}
	shots := names(t, so)
	if len(shots) != 1 || shots["source/docs/screenshots/v0.1/en/01.png"] != "en" {
		t.Fatalf("screenshots zip: %v", keys(shots))
	}
}
