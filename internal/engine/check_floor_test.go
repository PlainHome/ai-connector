package engine

import (
	"testing"

	"github.com/plainhome/ai-connector/internal/api"
)

// The lowest accepted Home Assistant version is 2026.10: before it the MCP Server
// entry has no options flow, so the access cannot be limited.

func TestVersionFloorIs2026_10(t *testing.T) {
	l := map[string]string{"updates": "U-LINK", "profile_security": "P"}
	facts := func(v string) api.Facts {
		return api.Facts{Version: v, InstallationType: "Home Assistant OS", IsAdmin: true}
	}
	for _, v := range []string{"2026.10.0", "2026.10.4", "2026.11.2", "2026.12.0b1", "2027.1.0", "2026.10"} {
		for _, p := range problemsFor(facts(v), l) {
			if p.Code == "version_too_old" {
				t.Errorf("%s: must be accepted, got version_too_old", v)
			}
		}
	}
	for _, v := range []string{"2026.9.4", "2026.8.3", "2026.4.4", "2026.2.0", "2025.12.5"} {
		ps := problemsFor(facts(v), l)
		if len(ps) != 1 {
			t.Errorf("%s: want exactly one problem, got %+v", v, ps)
			continue
		}
		p := ps[0]
		if p.Code != "version_too_old" || p.Severity != api.SeverityBlock || p.Text != "problem.version_too_old" || p.Link != "U-LINK" {
			t.Errorf("%s: wrong problem %+v", v, p)
		}
	}
}

func TestVersionFloorUnreadableStaysUnknown(t *testing.T) {
	ps := problemsFor(api.Facts{Version: "not-a-version", InstallationType: "Home Assistant OS", IsAdmin: true}, map[string]string{})
	if len(ps) != 1 || ps[0].Code != "version_unknown" {
		t.Errorf("want one version_unknown, got %+v", ps)
	}
}
