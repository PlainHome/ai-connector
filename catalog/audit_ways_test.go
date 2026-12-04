package catalog

import (
	"encoding/json"
	"io/fs"
	"net/url"
	"reflect"
	"regexp"
	"strings"
	"testing"
	"testing/fstest"
)

// Plan 2026-12-02-install-ways, Task 1: the ways as data.
// Interfaces used (from the plan): InstallWay, InstallPage, InstallShot, InstallLinks,
// (*Catalog).InstallWays / InstallShots / InstallLinks.

func installWayByID(t *testing.T, id string) InstallWay {
	t.Helper()
	for _, w := range mustLoad(t).InstallWays() {
		if w.ID == id {
			return w
		}
	}
	t.Fatalf("no install way %q", id)
	return InstallWay{}
}

func installPageIDs(w InstallWay) []string {
	var ids []string
	for _, p := range w.Pages {
		ids = append(ids, p.ID)
	}
	return ids
}

func installPageByID(t *testing.T, w InstallWay, id string) InstallPage {
	t.Helper()
	for _, p := range w.Pages {
		if p.ID == id {
			return p
		}
	}
	t.Fatalf("way %s has no page %q", w.ID, id)
	return InstallPage{}
}

func TestInstallWaysOrder(t *testing.T) {
	ways := mustLoad(t).InstallWays()
	var ids []string
	for _, w := range ways {
		ids = append(ids, w.ID)
	}
	if !reflect.DeepEqual(ids, []string{"pi", "minipc", "vm"}) {
		t.Fatalf("way ids = %v, want [pi minipc vm]", ids)
	}
	if !ways[2].Advanced {
		t.Error("the vm way must be Advanced")
	}
	if ways[0].Advanced || ways[1].Advanced {
		t.Error("only the vm way is Advanced")
	}
	for _, w := range ways {
		if len(w.Pages) == 0 {
			t.Errorf("way %s has no pages", w.ID)
			continue
		}
		if last := w.Pages[len(w.Pages)-1].ID; last != "watch" {
			t.Errorf("way %s: last page is %q, want watch", w.ID, last)
		}
		seen := map[string]bool{}
		for _, p := range w.Pages {
			if seen[p.ID] {
				t.Errorf("way %s: page id %q is repeated", w.ID, p.ID)
			}
			seen[p.ID] = true
		}
	}
}

// Round 2 (review I-4): the order is pinned explicitly. The page ids stay; the TEXTS change so
// that the page "secureboot" first says to plug in screen, keyboard and cable, and "boot" starts
// with putting the stick in (see TestInstallMiniPCConnectBeforeSecureBoot).
func TestInstallWaysMiniPCPages(t *testing.T) {
	want := []string{"need", "download", "smartscreen", "setup", "choose", "admin", "stick", "close", "secureboot", "boot", "disk", "restart", "watch"}
	got := installPageIDs(installWayByID(t, "minipc"))
	if !reflect.DeepEqual(got, want) {
		t.Errorf("minipc pages = %v, want %v", got, want)
	}
	if got := installPageIDs(installWayByID(t, "pi")); !reflect.DeepEqual(got, []string{"need", "write", "start", "watch"}) {
		t.Errorf("pi pages = %v, want [need write start watch]", got)
	}
	if got := installPageIDs(installWayByID(t, "vm")); !reflect.DeepEqual(got, []string{"outline", "watch"}) {
		t.Errorf("vm pages = %v, want [outline watch]", got)
	}
}

// The plan's "Interfaces" paragraph: which page carries which picture and link.
func TestInstallPageShotsAndLinksMapping(t *testing.T) {
	shots := map[string]string{
		"smartscreen": "win_smartscreen", "setup": "win_setup", "choose": "hai_choose",
		"admin": "hai_admin", "stick": "hai_stick", "close": "hai_done",
		"disk": "live_disks", "restart": "live_done",
	}
	links := map[string]string{"download": "installer_download", "secureboot": "secure_boot_guide"}
	mini := installWayByID(t, "minipc")
	for _, p := range mini.Pages {
		if p.Shot != shots[p.ID] {
			t.Errorf("minipc page %s: Shot = %q, want %q", p.ID, p.Shot, shots[p.ID])
		}
		if p.Link != links[p.ID] {
			t.Errorf("minipc page %s: Link = %q, want %q", p.ID, p.Link, links[p.ID])
		}
	}
	if l := installPageByID(t, installWayByID(t, "vm"), "outline").Link; l != "ha_install_guide" {
		t.Errorf("vm outline Link = %q, want ha_install_guide", l)
	}
}

var isoDate = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}$`)

func TestInstallLinksPinned(t *testing.T) {
	l := mustLoad(t).InstallLinks()
	if l.InstallerVersion != "1.0.0-beta.2" {
		t.Errorf("InstallerVersion = %q, want 1.0.0-beta.2", l.InstallerVersion)
	}
	base := "https://plainhome.fyi/go/home-assistant-installer/"
	for key, suffix := range map[string]string{"windows": "windows", "darwin": "macos", "other": "other"} {
		if got := l.InstallerDownload[key]; got != base+suffix {
			t.Errorf("InstallerDownload[%s] = %q, want %q", key, got, base+suffix)
		}
	}
	prefix := "https://github.com/home-assistant/installer/releases/download/" + l.InstallerVersion + "/"
	w := l.InstallerTargets["windows"]
	if !strings.HasPrefix(w, prefix) || !strings.HasSuffix(w, "_x64-setup.exe") {
		t.Errorf("InstallerTargets[windows] = %q, want prefix %q and suffix _x64-setup.exe", w, prefix)
	}
	const rel = "https://github.com/home-assistant/installer/releases"
	if l.InstallerReleases != rel {
		t.Errorf("InstallerReleases = %q, want %q", l.InstallerReleases, rel)
	}
	if l.InstallerTargets["other"] != rel {
		t.Errorf("InstallerTargets[other] = %q, want %q", l.InstallerTargets["other"], rel)
	}
	if l.InstallerTargets["darwin"] == "" {
		t.Error("InstallerTargets[darwin] is empty (a release file, or the releases page)")
	}
	if got := l.SecureBootGuide["en"]; got != "https://plainhome.fyi/guides/secure-boot/" {
		t.Errorf("SecureBootGuide[en] = %q", got)
	}
	if !isoDate.MatchString(l.Checked) {
		t.Errorf("Checked = %q, want YYYY-MM-DD", l.Checked)
	}
	if l.HAInstallGuide == "" {
		t.Error("HAInstallGuide is empty")
	}
}

// Round 2 (review I-1): every page untried on a Mac is untried on Linux too (the Linux person is
// told to take the .deb, see TestInstallLinuxTextIsMarkedUntried). `close` is untried as well.
func TestInstallMacPagesUntried(t *testing.T) {
	mini := installWayByID(t, "minipc")
	for _, id := range []string{"download", "setup", "choose", "admin", "stick", "close"} {
		if p := installPageByID(t, mini, id); !reflect.DeepEqual(p.Untried, []string{"darwin", "linux"}) {
			t.Errorf("page %s: Untried = %v, want [darwin linux]", id, p.Untried)
		}
	}
	if p := installPageByID(t, mini, "smartscreen"); !reflect.DeepEqual(p.Systems, []string{"windows"}) {
		t.Errorf("smartscreen: Systems = %v, want [windows]", p.Systems)
	}
	// A page shown on a Mac (or Linux) and not marked untried there may carry a picture only when
	// the screen was seen on the mini PC itself (boot, disk, restart). A page marked untried shows
	// no picture whatever its data says, so it is skipped. `close` is NOT allowed here any more.
	allowed := map[string]bool{"boot": true, "disk": true, "restart": true}
	for _, sys := range []string{"darwin", "linux"} {
		for _, p := range mini.Pages {
			shown := len(p.Systems) == 0 || contains(p.Systems, sys)
			if shown && !contains(p.Untried, sys) && p.Shot != "" && !allowed[p.ID] {
				t.Errorf("page %s is shown on %s, not marked untried there, and has the picture %q", p.ID, sys, p.Shot)
			}
		}
	}
}

func TestInstallWaysOfferedOnMac(t *testing.T) {
	if s := installWayByID(t, "minipc").Systems; len(s) != 0 {
		t.Errorf("minipc way Systems = %v, want no limit (windows, darwin, linux)", s)
	}
}

// Round 2: the exact host of each link, and that host in the promise entry made for it.
func TestInstallLinkHostsInPromise(t *testing.T) {
	c := mustLoad(t)
	l := c.InstallLinks()
	const gh, pf, ha = "github.com", "plainhome.fyi", "www.home-assistant.io"
	type entry struct{ name, raw, host, promiseID string }
	entries := []entry{
		{"InstallerReleases", l.InstallerReleases, gh, "home_assistant_installer"},
		{"HAInstallGuide", l.HAInstallGuide, ha, "home_assistant_docs"},
	}
	for _, k := range []string{"windows", "darwin", "other"} {
		entries = append(entries,
			entry{"InstallerDownload[" + k + "]", l.InstallerDownload[k], pf, "plainhome_guides"},
			entry{"InstallerTargets[" + k + "]", l.InstallerTargets[k], gh, "home_assistant_installer"})
	}
	entries = append(entries, entry{"SecureBootGuide[en]", l.SecureBootGuide["en"], pf, "plainhome_guides"})
	for k, u := range l.SecureBootGuide {
		if k != "en" {
			entries = append(entries, entry{"SecureBootGuide[" + k + "]", u, pf, "plainhome_guides"})
		}
	}
	promiseHosts := map[string][]string{}
	for _, g := range c.Promise().Links {
		promiseHosts[g.ID] = g.Hosts
	}
	destHosts := map[string]bool{}
	for _, d := range c.Promise().Destinations {
		for _, h := range d.Hosts {
			if i := strings.LastIndex(h, ":"); i > 0 {
				h = h[:i]
			}
			destHosts[h] = true
		}
	}
	for _, e := range entries {
		u, err := url.Parse(e.raw)
		if err != nil || u.Scheme != "https" || u.Hostname() == "" {
			t.Errorf("%s: not an https address: %q", e.name, e.raw)
			continue
		}
		if u.Hostname() != e.host {
			t.Errorf("%s: host = %s, want exactly %s (%q)", e.name, u.Hostname(), e.host, e.raw)
		}
		hosts, ok := promiseHosts[e.promiseID]
		if !ok {
			t.Errorf("promise.json links has no entry %q", e.promiseID)
		} else if !contains(hosts, e.host) {
			t.Errorf("promise links entry %s does not list host %s (has %v)", e.promiseID, e.host, hosts)
		}
		if destHosts[u.Hostname()] {
			t.Errorf("%s: host %s is in a destinations entry; a link is not a destination", e.name, u.Hostname())
		}
	}
}

// Round 2: the loader refuses bad data. Uses the existing loadInstallWays(fsys fs.FS, c *Catalog) error
// on an in-memory file made from the real installways.json with one change.
func TestInstallLoaderRejectsBadData(t *testing.T) {
	raw, err := fs.ReadFile(files, "installways.json")
	if err != nil {
		t.Fatal(err)
	}
	load := func(mutate func(m map[string]any)) error {
		var m map[string]any
		if err := json.Unmarshal(raw, &m); err != nil {
			t.Fatal(err)
		}
		mutate(m)
		b, err := json.Marshal(m)
		if err != nil {
			t.Fatal(err)
		}
		return loadInstallWays(fstest.MapFS{"installways.json": {Data: b}}, &Catalog{})
	}
	pagesOf := func(m map[string]any, way string) []any {
		for _, w := range m["ways"].([]any) {
			if wm := w.(map[string]any); wm["id"] == way {
				return wm["pages"].([]any)
			}
		}
		t.Fatalf("no way %s", way)
		return nil
	}
	if err := load(func(m map[string]any) {}); err != nil {
		t.Fatalf("unchanged data must load: %v", err)
	}
	bad := map[string]func(m map[string]any){
		"unknown shot id": func(m map[string]any) {
			pagesOf(m, "minipc")[2].(map[string]any)["shot"] = "no_such_shot"
		},
		"unknown link id": func(m map[string]any) {
			pagesOf(m, "minipc")[1].(map[string]any)["link"] = "no_such_link"
		},
		"duplicate page id": func(m map[string]any) {
			p := pagesOf(m, "pi")
			p[1].(map[string]any)["id"] = "need"
		},
		"a way without pages": func(m map[string]any) {
			for _, w := range m["ways"].([]any) {
				if wm := w.(map[string]any); wm["id"] == "vm" {
					wm["pages"] = []any{}
				}
			}
		},
		"last page not watch": func(m map[string]any) {
			p := pagesOf(m, "pi")
			p[len(p)-1].(map[string]any)["id"] = "done"
		},
		"unknown system": func(m map[string]any) {
			pagesOf(m, "minipc")[2].(map[string]any)["systems"] = []any{"beos"}
		},
		"http address": func(m map[string]any) {
			m["links"].(map[string]any)["ha_install_guide"] = "http://www.home-assistant.io/installation/"
		},
	}
	for name, mut := range bad {
		if err := load(mut); err == nil {
			t.Errorf("loader accepted bad data: %s", name)
		}
	}
}

var shotIDForm = regexp.MustCompile(`^[a-z_]+$`)

func TestInstallPageLinksAndShotsKnown(t *testing.T) {
	c := mustLoad(t)
	known := map[string]bool{}
	for _, s := range c.InstallShots() {
		if !shotIDForm.MatchString(s.ID) {
			t.Errorf("shot id %q does not match ^[a-z_]+$", s.ID)
		}
		if known[s.ID] {
			t.Errorf("shot id %q is repeated", s.ID)
		}
		known[s.ID] = true
		if s.File == "" {
			t.Errorf("shot %s has no file", s.ID)
		}
		if s.Credit != "hai" && s.Credit != "windows" && s.Credit != "none" {
			t.Errorf("shot %s: Credit = %q, want hai, windows or none", s.ID, s.Credit)
		}
		if s.Width <= 0 || s.Height <= 0 {
			t.Errorf("shot %s: size %dx%d", s.ID, s.Width, s.Height)
		}
	}
	okLinks := map[string]bool{"installer_download": true, "secure_boot_guide": true, "ha_install_guide": true}
	for _, w := range c.InstallWays() {
		for _, p := range w.Pages {
			if p.Link != "" && !okLinks[p.Link] {
				t.Errorf("%s/%s: unknown link %q", w.ID, p.ID, p.Link)
			}
			if p.Shot != "" {
				if !shotIDForm.MatchString(p.Shot) {
					t.Errorf("%s/%s: shot %q does not match ^[a-z_]+$", w.ID, p.ID, p.Shot)
				}
				if !known[p.Shot] {
					t.Errorf("%s/%s: shot %q has no InstallShot entry", w.ID, p.ID, p.Shot)
				}
			}
		}
	}
}
