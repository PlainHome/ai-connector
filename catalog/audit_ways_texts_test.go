package catalog

import (
	"regexp"
	"strings"
	"testing"
)

// Plan 2026-12-02-install-ways, Task 2: the English texts for the install ways.
// Key rule: ui.install.<way>.<page>.{title,body,next,different} for every page of minipc and vm
// except watch.

func installGuidedKeys(t *testing.T) (keys map[string][]string) {
	t.Helper()
	keys = map[string][]string{}
	for _, w := range mustLoad(t).InstallWays() {
		if w.ID != "minipc" && w.ID != "vm" {
			continue
		}
		for _, p := range w.Pages {
			if p.ID == "watch" {
				continue
			}
			for _, part := range []string{"title", "body", "next", "different"} {
				keys[part] = append(keys[part], "ui.install."+w.ID+"."+p.ID+"."+part)
			}
		}
	}
	if len(keys["title"]) == 0 {
		t.Fatal("no guided pages found in minipc and vm")
	}
	return keys
}

func TestInstallWayKeysInEnglish(t *testing.T) {
	c := mustLoad(t)
	en := c.Texts("en")
	for _, list := range installGuidedKeys(t) {
		for _, k := range list {
			if strings.TrimSpace(en[k]) == "" {
				t.Errorf("missing or empty English text %s", k)
			}
		}
	}
	for _, s := range c.InstallShots() {
		k := "ui.install.shot." + s.ID + ".alt"
		if strings.TrimSpace(en[k]) == "" {
			t.Errorf("missing or empty English text %s", k)
		}
	}
}

// Round 2: where the plan gives an order, the labels must come in that order.
func TestInstallTextsQuoteTheOtherProgram(t *testing.T) {
	en := mustLoad(t).Texts("en")
	want := map[string][]string{
		"ui.install.minipc.smartscreen.body": {"More info", "Run anyway"},
		"ui.install.minipc.choose.body":      {"Let's go", "Mini PC or other computer", "Create a USB installer"},
		"ui.install.minipc.admin.body":       {"Restart as administrator", "Yes"},
		"ui.install.minipc.stick.body":       {"Create", "Erase and install"},
		"ui.install.minipc.disk.body":        {"Erase and install"},
		"ui.install.minipc.restart.body":     {"Restart"},
	}
	for key, subs := range want {
		txt := en[key]
		if txt == "" {
			t.Errorf("missing English text %s", key)
			continue
		}
		pos := 0
		for _, sub := range subs {
			// each label must appear AFTER the previous one (a later occurrence is searched from there)
			i := strings.Index(txt[pos:], sub)
			if i < 0 {
				t.Errorf("%s does not quote %q after position %d (labels must come in the order %v): %q", key, sub, pos, subs, txt)
				break
			}
			pos += i + len(sub)
		}
	}
}

// Round 2: every visible line of the install pages: title, body, next, and the extra lines and
// check lists. Not checked: `.different` and `.probes` (folds). The Secure Boot page is the one
// place that must name UEFI and AHCI (review I-3), so those two words are allowed there.
func TestInstallVisibleTextsHaveNoJargon(t *testing.T) {
	en := mustLoad(t).Texts("en")
	keys := installGuidedKeys(t)
	var visible []string
	for _, part := range []string{"title", "body", "next"} {
		visible = append(visible, keys[part]...)
	}
	visible = append(visible,
		"ui.install.minipc.need.not_this_pc", "ui.install.minipc.admin.behind",
		"ui.install.minipc.disk.two_disks", "ui.install.minipc.restart.stick_out",
		"ui.install.untried.darwin", "ui.install.untried.linux",
		"ui.install.minipc.download.releases",
		"ui.install.check.minipc.1", "ui.install.check.minipc.2", "ui.install.check.minipc.3", "ui.install.check.minipc.4",
		"ui.install.check.vm.1", "ui.install.check.vm.2", "ui.install.check.vm.3")
	words := []string{"UEFI", "AHCI", "ISO", "mDNS", "partition", "NVMe", "SATA"}
	for _, k := range visible {
		txt, ok := en[k]
		if !ok {
			t.Errorf("missing English text %s", k)
			continue
		}
		for _, w := range words {
			if strings.HasPrefix(k, "ui.install.minipc.secureboot.") && (w == "UEFI" || w == "AHCI") {
				continue
			}
			if regexp.MustCompile(`\b` + w + `\b`).MatchString(txt) {
				t.Errorf("%s uses the jargon word %s: %q", k, w, txt)
			}
		}
	}
}

func TestInstallVmTextSaysBridged(t *testing.T) {
	en := mustLoad(t).Texts("en")
	for _, k := range []string{"ui.install.vm.outline.body", "ui.install.check.vm.1"} {
		if !strings.Contains(en[k], "bridged") {
			t.Errorf("%s must say \"bridged\": %q", k, en[k])
		}
	}
}

func TestInstallCreditText(t *testing.T) {
	txt := mustLoad(t).Texts("en")["ui.install.shot.credit.hai"]
	for _, s := range []string{"Home Assistant Installer", "Open Home Foundation", "Apache-2.0", "not affiliated", "orange", "added"} {
		if !strings.Contains(txt, s) {
			t.Errorf("ui.install.shot.credit.hai lacks %q (the pictures carry an orange frame that we added): %q", s, txt)
		}
	}
}

// Round 2: the boot page has no picture, so its texts must not point at one,
// and the dropped shot has no text left.
func TestInstallBootPageHasNoPictureText(t *testing.T) {
	en := mustLoad(t).Texts("en")
	if _, ok := en["ui.install.shot.pc_bootmenu.alt"]; ok {
		t.Error("ui.install.shot.pc_bootmenu.alt must not exist")
	}
	for _, k := range []string{"ui.install.minipc.boot.body", "ui.install.minipc.boot.different"} {
		if strings.Contains(strings.ToLower(en[k]), "picture") {
			t.Errorf("%s mentions a picture, the boot page has none: %q", k, en[k])
		}
	}
}

func TestInstallMacTextsAreMarkedUntried(t *testing.T) {
	en := mustLoad(t).Texts("en")
	u := en["ui.install.untried.darwin"]
	if !strings.Contains(u, "Mac") || !strings.Contains(u, "not yet tried") {
		t.Errorf("ui.install.untried.darwin must contain \"Mac\" and \"not yet tried\": %q", u)
	}
	keys := installGuidedKeys(t)
	for _, part := range []string{"title", "body"} {
		for _, k := range keys[part] {
			if !strings.HasPrefix(k, "ui.install.minipc.") {
				continue
			}
			for _, bad := range []string{"Finder", "Gatekeeper"} {
				if strings.Contains(en[k], bad) {
					t.Errorf("%s names a Mac screen we have not seen (%s)", k, bad)
				}
			}
		}
	}
}

func TestInstallDownloadPageNamesReleases(t *testing.T) {
	c := mustLoad(t)
	txt := c.Texts("en")["ui.install.minipc.download.releases"]
	if !strings.Contains(txt, "{releases}") {
		t.Errorf("ui.install.minipc.download.releases must carry the {releases} placeholder: %q", txt)
	}
	const want = "https://github.com/home-assistant/installer/releases"
	if got := c.InstallLinks().InstallerReleases; got != want {
		t.Errorf("InstallLinks().InstallerReleases = %q, want %q", got, want)
	}
}

func TestWelcomeInstallButtonNamesNoDevice(t *testing.T) {
	txt := mustLoad(t).Texts("en")["ui.welcome.install_button"]
	if strings.TrimSpace(txt) == "" {
		t.Fatal("ui.welcome.install_button is missing")
	}
	for _, bad := range []string{"Raspberry", "mini PC"} {
		if strings.Contains(txt, bad) {
			t.Errorf("ui.welcome.install_button names a device (%s): %q", bad, txt)
		}
	}
}

// ---- Round 2 (review I-1 to I-8) ----

func TestInstallLinuxTextIsMarkedUntried(t *testing.T) { // I-1
	u := mustLoad(t).Texts("en")["ui.install.untried.linux"]
	for _, s := range []string{"Linux", "not yet tried", ".deb", "AppImage"} {
		if !strings.Contains(u, s) {
			t.Errorf("ui.install.untried.linux lacks %q: %q", s, u)
		}
	}
}

func TestInstallNeedPageNamesTheProcessor(t *testing.T) { // I-2
	txt := mustLoad(t).Texts("en")["ui.install.minipc.need.body"]
	for _, s := range []string{"Intel", "AMD", "Mac"} {
		if !strings.Contains(txt, s) {
			t.Errorf("ui.install.minipc.need.body lacks %q: %q", s, txt)
		}
	}
}

func TestInstallSecureBootPageNamesAllThreeSettings(t *testing.T) { // I-3
	txt := mustLoad(t).Texts("en")["ui.install.minipc.secureboot.body"]
	for _, s := range []string{"Secure Boot", "UEFI", "AHCI"} {
		if !strings.Contains(txt, s) {
			t.Errorf("ui.install.minipc.secureboot.body (visible text) lacks %q: %q", s, txt)
		}
	}
}

// I-4: the page order of the minipc way is UNCHANGED (ids as in TestInstallWaysMiniPCPages:
// need, download, smartscreen, setup, choose, admin, stick, close, secureboot, boot, disk,
// restart, watch). The connecting of screen, keyboard and cable moves INTO the secureboot page
// (the first page of the mini PC part); boot starts with the stick.
func TestInstallMiniPCConnectBeforeSecureBoot(t *testing.T) {
	en := mustLoad(t).Texts("en")
	ids := installPageIDs(installWayByID(t, "minipc"))
	idx := map[string]int{}
	for i, id := range ids {
		idx[id] = i
	}
	if idx["close"] >= idx["secureboot"] || idx["secureboot"] >= idx["boot"] {
		t.Fatalf("order must stay close, secureboot, boot: %v", ids)
	}
	sb := en["ui.install.minipc.secureboot.body"]
	for _, s := range []string{"screen", "keyboard", "cable"} {
		if !strings.Contains(sb, s) {
			t.Errorf("secureboot.body must tell to plug in the %s first: %q", s, sb)
		}
	}
	if i, j := strings.Index(sb, "keyboard"), strings.Index(sb, "Secure Boot"); i < 0 || j < 0 || i > j {
		t.Errorf("secureboot.body must mention the keyboard before it explains Secure Boot: %q", sb)
	}
	boot := en["ui.install.minipc.boot.body"]
	if !strings.Contains(boot, "USB stick") {
		t.Errorf("boot.body must tell to put the USB stick in: %q", boot)
	}
	for _, s := range []string{"keyboard", "cable"} {
		if strings.Contains(boot, s) {
			t.Errorf("boot.body must no longer carry the connecting (%s): %q", s, boot)
		}
	}
}

func TestInstallTextsDoNotSayStartMenu(t *testing.T) { // I-5
	en := mustLoad(t).Texts("en")
	n := 0
	for k, v := range en {
		if strings.HasPrefix(k, "ui.install.minipc.") || strings.HasPrefix(k, "ui.install.vm.") ||
			strings.HasPrefix(k, "ui.install.check.") || strings.HasPrefix(k, "ui.install.shot.") {
			n++
			if strings.Contains(strings.ToLower(v), "start menu") {
				t.Errorf("%s says \"start menu\" (a Windows user presses the Windows key): %q", k, v)
			}
		}
	}
	if n == 0 {
		t.Fatal("no install texts found")
	}
}

// I-6: the wizard shows the list of checks after LONG_WAIT_MS = 30 * 60_000 ms
// (wizard/src/steps/Install.tsx:20), i.e. 30 minutes. The text must say so.
func TestInstallWatchTextAgreesWithLongWait(t *testing.T) {
	txt := mustLoad(t).Texts("en")["ui.install.watch.different"]
	if !strings.Contains(txt, "30 minutes") {
		t.Errorf("ui.install.watch.different must name 30 minutes (LONG_WAIT_MS): %q", txt)
	}
	if strings.Contains(txt, "20 minutes") {
		t.Errorf("ui.install.watch.different names 20 minutes, the list appears after 30: %q", txt)
	}
}

func TestInstallBootDifferentSaysBlackScreen(t *testing.T) { // I-7
	txt := mustLoad(t).Texts("en")["ui.install.minipc.boot.different"]
	if !strings.Contains(txt, "black") {
		t.Errorf("ui.install.minipc.boot.different must say what to do when the screen stays black: %q", txt)
	}
}

func TestInstallDownloadBodyMentionsKeepingTheFile(t *testing.T) { // I-8
	txt := mustLoad(t).Texts("en")["ui.install.minipc.download.body"]
	if !strings.Contains(txt, "keep") {
		t.Errorf("ui.install.minipc.download.body (visible) must say the browser may ask to keep the file: %q", txt)
	}
}

// Round 3, I-3 and M-1: the alt texts must not promise what the picture or the
// page contradicts. hai_done sits on the page that says "close the program", so
// no frame on Next; hai_stick is not "just before it writes" (confirm and Create
// come after Next).
func TestInstallShotAltsDoNotMislead(t *testing.T) {
	tx := mustLoad(t).Texts("en")
	done := tx["ui.install.shot.hai_done.alt"]
	if done == "" || strings.Contains(strings.ToLower(done), "orange") {
		t.Errorf("hai_done alt must exist and not mention an orange frame: %q", done)
	}
	stick := tx["ui.install.shot.hai_stick.alt"]
	if stick == "" || strings.Contains(strings.ToLower(stick), "just before it writes") {
		t.Errorf("hai_stick alt must exist and not say \"just before it writes\": %q", stick)
	}
}
