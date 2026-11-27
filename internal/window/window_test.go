package window

import "testing"

func TestNavPolicy(t *testing.T) {
	no := func(string) bool { return false }
	yes := func(string) bool { return true }
	onlyInner := func(u string) bool { return u == "http://127.0.0.1:1/uuid" }
	cases := []struct {
		raw   string
		allow func(string) bool
		want  navDecision
	}{
		{"http://127.0.0.1:1/", nil, navAllow},
		{"https://example.org/x", nil, navAllow},
		{"http://127.0.0.1:1/", yes, navAllow},
		{"http://127.0.0.1:1/", no, navExternal},
		{"https://example.org/x", no, navExternal},
		{"about:blank", no, navAllow},
		{"about:blank", nil, navAllow},
		{"about:srcdoc", nil, navCancel},
		{"blob:http://127.0.0.1:1/uuid", nil, navAllow},
		{"blob:http://127.0.0.1:1/uuid", onlyInner, navAllow},
		{"blob:http://127.0.0.1:1/other", onlyInner, navCancel},
		{"blob:https://evil.example/uuid", no, navCancel},
		{"blob:null/uuid", nil, navCancel},
		{"blob:", nil, navCancel},
		{"blob:data:text/html,x", yes, navCancel},
		{"data:text/html,x", yes, navCancel},
		{"javascript:alert(1)", yes, navCancel},
		{"file:///etc/passwd", yes, navCancel},
		{"edge://settings", yes, navCancel},
		{"myapp://x", yes, navCancel},
		{"HTTP://127.0.0.1:1/", nil, navAllow},
		{"HTTPS://example.org/x", no, navExternal},
		{"BLOB:http://127.0.0.1:1/uuid", nil, navAllow},
		{"Blob:HTTP://127.0.0.1:1/uuid", onlyInner, navCancel}, // inner differs only in case of the scheme: the host part is compared as given
		{"ABOUT:BLANK", no, navAllow},
		{"JAVASCRIPT:alert(1)", yes, navCancel},
		{"http://", nil, navCancel},
		{"%zz", nil, navCancel},
		{"", nil, navCancel},
	}
	for _, c := range cases {
		if got := navPolicy(c.raw, c.allow); got != c.want {
			t.Errorf("%q: %v want %v", c.raw, got, c.want)
		}
	}
}

func TestWebViewArgs(t *testing.T) {
	args, hook := webViewArgs(nil)
	if hook || len(args) == 0 {
		t.Fatalf("default: %v %v", args, hook)
	}
	seen := map[string]bool{}
	for _, a := range args {
		if len(a) < 3 || a[:2] != "--" || seen[a] {
			t.Errorf("bad or repeated switch %q", a)
		}
		seen[a] = true
	}
	for _, must := range []string{"--disable-component-update", "--disable-background-networking"} {
		if !seen[must] {
			t.Errorf("%s missing", must)
		}
	}
	args[0] = "changed"
	if again, _ := webViewArgs(nil); again[0] == "changed" {
		t.Error("the caller can change the built-in list")
	}
	empty, hook := webViewArgs(ptrTo(""))
	if !hook || len(empty) != 0 {
		t.Errorf("empty override: %v %v", empty, hook)
	}
	two, hook := webViewArgs(ptrTo("--a  --b=1"))
	if !hook || len(two) != 2 || two[1] != "--b=1" {
		t.Errorf("override: %v", two)
	}
}

func ptrTo(s string) *string { return &s }

func TestInitialContentSize(t *testing.T) {
	cases := []struct {
		name                 string
		workW, workH, fw, fh int
		wantW, wantH         int
	}{
		{"1920x1080, taskbar 40", 1920, 1040, 16, 39, 1056, 937},
		{"4K at 100%", 3840, 2120, 16, 39, 1056, 1000},
		{"1366x768, taskbar 40", 1366, 728, 16, 39, 1056, 625},
		{"1280x800 (a small virtual machine), taskbar 48", 1280, 752, 16, 39, 1056, 649},
		{"1280x720 laptop at 100%", 1280, 680, 16, 39, 1056, 600},
		{"narrower than the preferred width", 1000, 900, 16, 39, 920, 797},
		{"smaller than the minimum: use the screen", 700, 500, 16, 39, 684, 461},
		{"just at the minimum", 864, 703, 16, 39, 800, 600},
		{"macOS 1440x900 visible frame", 1440, 875, 0, 28, 1056, 783},
		{"degenerate", 0, 0, 16, 39, 1, 1},
		{"negative input", -5, -5, 16, 39, 1, 1},
		{"portrait 1080x1920", 1080, 1880, 16, 39, 1000, 1000},
		{"portrait 768x1024 (the minimum beats the margin)", 768, 984, 16, 39, 752, 881},
		// a 200 % display (3840x2160 pixels, work area 3840x2120 -> 1920x1060 units, frame 16x39 units)
		{"200 percent 4K in units", 1920, 1060, 16, 39, 1056, 957},
		// a 150 % laptop (1920x1080 pixels, taskbar -> about 1280x688 units)
		{"150 percent 1080p in units", 1280, 688, 16, 39, 1056, 600},
	}
	for _, c := range cases {
		w, h := initialContentSize(c.workW, c.workH, 800, 600, c.fw, c.fh)
		if w != c.wantW || h != c.wantH {
			t.Errorf("%s: %dx%d, want %dx%d", c.name, w, h, c.wantW, c.wantH)
		}
		// the whole window (content plus frame) is inside the work area whenever the work
		// area is bigger than the frame itself
		if c.workW > c.fw && w+c.fw > c.workW || c.workH > c.fh && h+c.fh > c.workH {
			t.Errorf("%s: the window (%dx%d + frame) is larger than the work area %dx%d", c.name, w, h, c.workW, c.workH)
		}
	}
}
