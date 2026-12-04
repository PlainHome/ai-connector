package catalog

import (
	"os"
	"regexp"
	"strings"
	"testing"
)

// Beta.2 task 6: the Installer pin moves to 1.0.0-beta.2 and the Mac's password
// question is announced. Texts are compared with curly quotes made straight.

const (
	betaWin = "https://github.com/home-assistant/installer/releases/download/1.0.0-beta.2/Home.Assistant.Installer_1.0.0-beta.2_x64-setup.exe"
	betaMac = "https://github.com/home-assistant/installer/releases/download/1.0.0-beta.2/Home.Assistant.Installer_1.0.0-beta.2_universal.dmg"

	macAdminText = `When the Installer starts writing, your Mac asks: "Home Assistant Installer wants to make changes. Enter your password to allow this." Type the password you use to log in to this Mac, not your Home Assistant password. Writing to a USB stick needs it.`
	almostThere  = `On the Installer's "Almost there" page you can press Next. It then looks for your new Home Assistant; you may press Skip and Close, because this program finds it for you. Do not use the Installer's link to open Home Assistant: on a network with another Home Assistant it may open the wrong one.`
	macEject     = "Your Mac may say it cannot read the USB stick. Choose Eject, not Initialize."
	keepBeside   = "Keep this window next to the Installer and follow along page by page."
)

func straight(s string) string {
	return strings.NewReplacer("“", `"`, "”", `"`, "‘", "'", "’", "'").Replace(s)
}

func enKeyWithText(t *testing.T, want string) string {
	t.Helper()
	for k, v := range mustLoad(t).Texts("en") {
		if straight(v) == want {
			return k
		}
	}
	return ""
}

func TestInstallerBeta2Pin(t *testing.T) {
	l := mustLoad(t).InstallLinks()
	if l.InstallerVersion != "1.0.0-beta.2" {
		t.Errorf("InstallerVersion = %q, want 1.0.0-beta.2", l.InstallerVersion)
	}
	if l.InstallerTargets["windows"] != betaWin {
		t.Errorf("InstallerTargets[windows] = %q, want %q", l.InstallerTargets["windows"], betaWin)
	}
	if l.InstallerTargets["darwin"] != betaMac {
		t.Errorf("InstallerTargets[darwin] = %q, want %q", l.InstallerTargets["darwin"], betaMac)
	}
	if l.InstallerTargets["other"] != "https://github.com/home-assistant/installer/releases" {
		t.Errorf("InstallerTargets[other] = %q", l.InstallerTargets["other"])
	}
	if l.Checked != "2026-12-04" {
		t.Errorf("Checked = %q, want 2026-12-04", l.Checked)
	}
}

func TestInstallerButtonTextHasVersion(t *testing.T) {
	got := mustLoad(t).Texts("en")["ui.install.link.installer_download"]
	if got != "Download Home Assistant Installer {version}" {
		t.Errorf("ui.install.link.installer_download = %q", got)
	}
}

// The assumed key names: ui.install.minipc.admin.mac and ui.install.minipc.setup.follow.
func TestInstallerBeta2Texts(t *testing.T) {
	en := mustLoad(t).Texts("en")
	if got := straight(en["ui.install.minipc.admin.mac"]); got != macAdminText {
		t.Errorf("ui.install.minipc.admin.mac = %q, want %q", got, macAdminText)
	}
	if got := en["ui.install.minipc.setup.follow"]; got != keepBeside {
		t.Errorf("ui.install.minipc.setup.follow = %q, want %q", got, keepBeside)
	}
	if got := straight(en["ui.install.minipc.close.almost"]); got != almostThere {
		t.Errorf("ui.install.minipc.close.almost = %q, want %q", got, almostThere)
	}
	if got := straight(en["ui.install.minipc.close.mac_eject"]); got != macEject {
		t.Errorf("ui.install.minipc.close.mac_eject = %q, want %q", got, macEject)
	}
	if k := enKeyWithText(t, macAdminText); k == "" {
		t.Error("no English text holds the Mac admin sentence verbatim")
	}
	// The Windows text stays and does not mention the Mac's question.
	if w := en["ui.install.minipc.admin.body"]; !strings.Contains(w, "Restart as administrator") || strings.Contains(w, "wants to make changes") {
		t.Errorf("ui.install.minipc.admin.body changed meaning: %q", w)
	}
}

func readRepoFile(t *testing.T, rel string) string {
	t.Helper()
	b, err := os.ReadFile("../" + rel)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestInstallerBeta2NamedInDocs(t *testing.T) {
	tp := readRepoFile(t, "third_party/home-assistant-installer/README.md")
	// The pictures were taken with beta.1 and not retaken: that stays true and is said.
	if !strings.Contains(tp, "Version shown: 1.0.0-beta.1") {
		t.Error("third_party README must keep \"Version shown: 1.0.0-beta.1\" (the pictures are from beta.1)")
	}
	if !regexp.MustCompile(`(?i)pinned[^\n]*1\.0\.0-beta\.2`).MatchString(tp) {
		t.Error("third_party README must say the pinned download is 1.0.0-beta.2")
	}
	if !regexp.MustCompile(`(?i)not (yet )?(been )?retaken`).MatchString(tp) {
		t.Error("third_party README must say the pictures have not been retaken")
	}
	rd := readRepoFile(t, "README.md")
	if !strings.Contains(rd, "Home Assistant Installer 1.0.0-beta.2") {
		t.Error("README must name Home Assistant Installer 1.0.0-beta.2 as the pinned version")
	}
	if strings.Contains(rd, "Home Assistant Installer 1.0.0-beta.1 (a beta") {
		t.Error("README still names Home Assistant Installer 1.0.0-beta.1 as the pinned version")
	}
}
