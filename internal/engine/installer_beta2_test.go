package engine

import (
	"context"
	"testing"
)

// Beta.2 task 6: the wizard fills "{version}" in the download button from the engine's links
// (assumed field InstallLinksView.InstallerVersion, json installer_version).
func TestInstallViewCarriesInstallerVersion(t *testing.T) {
	for _, goos := range []string{"windows", "darwin", "linux"} {
		r := newInstallRig(t, goos)
		v, err := r.e.InstallView(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		if v.Links.InstallerVersion != "1.0.0-beta.2" {
			t.Errorf("GOOS %s: Links.InstallerVersion = %q, want 1.0.0-beta.2", goos, v.Links.InstallerVersion)
		}
	}
}
