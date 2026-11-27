package server

import (
	"strings"
	"testing"
	"testing/fstest"
)

func themedServer(t *testing.T, theme string) (*Server, string) {
	t.Helper()
	f := newFake()
	f.theme = theme
	assets := fstest.MapFS{"index.html": {Data: []byte(`<!doctype html><html lang="en"><body><div id="root"></div></body></html>`)}}
	s, err := New(assets, f)
	if err != nil {
		t.Fatal(err)
	}
	s.host = testHost
	return s, s.code
}

func TestIndexCarriesTheStoredTheme(t *testing.T) {
	for _, c := range []struct{ theme, want string }{
		{"dark", `<html data-theme="dark" lang="en">`},
		{"light", `<html data-theme="light" lang="en">`},
		{"system", `<html lang="en">`},
		{"", `<html lang="en">`},
		{`x" onload="evil`, `<html lang="en">`},
	} {
		s, code := themedServer(t, c.theme)
		w := do(s, "GET", "/", nil, login(t, s, code))
		if w.Code != 200 || !strings.Contains(w.Body.String(), c.want) {
			t.Errorf("theme %q: %d %s", c.theme, w.Code, w.Body.String())
		}
		if w.Header().Get("Cache-Control") != "no-store" {
			t.Errorf("theme %q: the page has Cache-Control %q", c.theme, w.Header().Get("Cache-Control"))
		}
	}
}
