package catalog

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Final wave after the whole-branch review (2026-12-02): I-1, I-3, I-5.

// I-1: Windows' own dialogs follow the language of the person's Windows, so
// the English texts describe the thing to click by place as well as by name.
func TestWindowsDialogsDescribedByPlace(t *testing.T) {
	en := mustLoad(t).Texts("en")
	smart := en["ui.install.minipc.smartscreen.body"]
	for _, s := range []string{"More info", "Run anyway", "language of your Windows"} {
		if !strings.Contains(smart, s) {
			t.Errorf("smartscreen.body lacks %q: %q", s, smart)
		}
	}
	admin := en["ui.install.minipc.admin.body"]
	if !strings.Contains(admin, "language of your Windows") && !strings.Contains(admin, "left") && !strings.Contains(admin, "right") {
		t.Errorf("admin.body must say the words follow the language of your Windows, or name the left/right place of the two buttons: %q", admin)
	}
	stick := en["ui.install.minipc.stick.body"]
	if !strings.Contains(stick, "do not format") {
		t.Errorf("stick.body must say \"do not format\" (not rely on the word Cancel alone): %q", stick)
	}
}

// I-3: the host that serves the installer download is in the promise.
func TestInstallerPromiseNamesTheDownloadHost(t *testing.T) {
	var hosts []string
	for _, g := range mustLoad(t).Promise().Links {
		if g.ID == "home_assistant_installer" {
			hosts = g.Hosts
		}
	}
	has := func(h string) bool {
		for _, x := range hosts {
			if x == h {
				return true
			}
		}
		return false
	}
	for _, h := range []string{"github.com", "release-assets.githubusercontent.com"} {
		if !has(h) {
			t.Errorf("promise entry home_assistant_installer lacks host %s (has %v)", h, hosts)
		}
	}
}

// I-5a: Windows' own window has its own credit text.
func TestWindowsCreditText(t *testing.T) {
	c := mustLoad(t)
	var credit string
	for _, s := range c.InstallShots() {
		if s.ID == "win_smartscreen" {
			credit = s.Credit
		} else if s.Credit != "hai" {
			t.Errorf("shot %s has credit %q, want hai", s.ID, s.Credit)
		}
	}
	if credit != "windows" {
		t.Errorf("win_smartscreen credit = %q, want windows", credit)
	}
	txt := c.Texts("en")["ui.install.shot.credit.windows"]
	for _, s := range []string{"Windows", "Microsoft", "orange"} {
		if !strings.Contains(txt, s) {
			t.Errorf("ui.install.shot.credit.windows lacks %q: %q", s, txt)
		}
	}
	if strings.Contains(txt, "Open Home Foundation") {
		t.Errorf("the Windows credit must not name the Open Home Foundation: %q", txt)
	}
}

// I-5b: the published source carries the licence of the program whose screens are shown.
func TestInstallerScreensCarryTheirLicence(t *testing.T) {
	dir := filepath.Join(repoRoot, "third_party", "home-assistant-installer")
	lic, err := os.ReadFile(filepath.Join(dir, "LICENSE"))
	if err != nil {
		t.Fatalf("no licence for the redistributed screenshots: %v", err)
	}
	head := strings.TrimSpace(string(lic))
	if !strings.HasPrefix(head, "Apache License") || !strings.Contains(head, "Version 2.0, January 2004") || !strings.Contains(head, "TERMS AND CONDITIONS FOR USE, REPRODUCTION, AND DISTRIBUTION") {
		t.Errorf("LICENSE does not start like the Apache License 2.0 text: %.120q", head)
	}
	rd, err := os.ReadFile(filepath.Join(dir, "README.md"))
	if err != nil {
		t.Fatalf("no README for the redistributed screenshots: %v", err)
	}
	text := string(rd)
	for _, s := range mustLoad(t).InstallShots() {
		if s.Credit == "hai" && !strings.Contains(text, s.File) {
			t.Errorf("README.md does not name %s, a screenshot of Home Assistant Installer", s.File)
		}
		if s.Credit != "hai" && strings.Contains(text, s.File) {
			t.Errorf("README.md names %s, which is not a screenshot of that program (credit %s)", s.File, s.Credit)
		}
	}
	for _, s := range []string{"cropping", "scaling", "orange frame", "unmodified"} {
		if !strings.Contains(text, s) {
			t.Errorf("README.md lacks %q (the pictures are unmodified apart from cropping, scaling and an orange frame)", s)
		}
	}
}

// I-5c: live_disks is the screen a person really sees: a USB device, no optical drive.
func TestLiveDisksAltIsWhatAPersonSees(t *testing.T) {
	alt := mustLoad(t).Texts("en")["ui.install.shot.live_disks.alt"]
	if !strings.Contains(alt, "USB") {
		t.Errorf("live_disks alt must mention the USB device: %q", alt)
	}
	if strings.Contains(strings.ToLower(alt), "optical") {
		t.Errorf("live_disks alt must not mention an optical drive: %q", alt)
	}
}
