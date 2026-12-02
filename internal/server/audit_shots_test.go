package server

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/plainhome/ai-connector/catalog"
)

// Plan 2026-12-02-install-ways, Task 4: the wizard's pictures are served from
// the program itself, under the unchanged policy. The files are read from
// wizard/public/shots/ (what Vite copies into the embedded dist); that dist
// really holds them is the build step's check, not this test's.
func TestShotsAreServedFromSelf(t *testing.T) {
	cat, err := catalog.Load()
	if err != nil {
		t.Fatal(err)
	}
	shots := cat.InstallShots()
	if len(shots) == 0 {
		t.Fatal("no shots in the data")
	}
	dir := filepath.Join("..", "..", "wizard", "public")
	if _, err := os.Stat(filepath.Join(dir, "shots")); err != nil {
		t.Fatalf("no wizard/public/shots folder: %v", err)
	}
	s, err := New(os.DirFS(dir), newFake())
	if err != nil {
		t.Fatal(err)
	}
	s.host = testHost
	ck := login(t, s, s.code)
	want, err := os.ReadFile(filepath.Join(dir, "shots", shots[0].File))
	if err != nil {
		t.Fatalf("shot file %s missing: %v", shots[0].File, err)
	}
	for _, sh := range shots {
		w := do(s, "GET", "/shots/"+sh.File, nil, ck)
		if w.Code != 200 {
			t.Errorf("GET /shots/%s = %d, want 200", sh.File, w.Code)
			continue
		}
		wantType := "image/webp"
		if strings.HasSuffix(sh.File, ".png") {
			wantType = "image/png"
		}
		if ct := w.Header().Get("Content-Type"); ct != wantType {
			t.Errorf("%s: Content-Type %q, want %q", sh.File, ct, wantType)
		}
		if w.Header().Get("X-Content-Type-Options") != "nosniff" {
			t.Errorf("%s: no nosniff header", sh.File)
		}
		csp := w.Header().Get("Content-Security-Policy")
		if csp != "default-src 'self'; frame-ancestors 'none'; base-uri 'none'; form-action 'self'" {
			t.Errorf("%s: policy changed to %q", sh.File, csp)
		}
		for _, bad := range []string{"img-src", "data:", "http:", "https:", "blob:", "*"} {
			if strings.Contains(csp, bad) {
				t.Errorf("%s: policy contains %q", sh.File, bad)
			}
		}
	}
	if w := do(s, "GET", "/shots/"+shots[0].File, nil, ck); len(want) == 0 || w.Body.Len() != len(want) {
		t.Errorf("served %d bytes of %s, the file has %d", w.Body.Len(), shots[0].File, len(want))
	}
	if w := do(s, "GET", "/shots/", nil, ck); w.Code == 200 {
		t.Error("the shots folder is listed")
	}
}
