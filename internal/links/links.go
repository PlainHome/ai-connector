// Package links holds the table of paths into the user's own Home Assistant
// frontend, keyed by the Home Assistant version they first applied to.
// The link table is Go data (not catalog/links.json) so it sits beside the
// code that picks from it.
package links

import (
	"strconv"
	"strings"
)

type ver struct{ year, month int }

type entry struct {
	from  ver
	paths map[string]string
}

// table is ordered oldest first. Only one entry is known: nothing in the
// design or research shows a path differing between 2026.2 and 2026.8, so none
// is invented. Add an entry when a browser check finds a real difference.
var table = []entry{
	{ver{2026, 2}, map[string]string{
		"profile_security": "/profile/security",
		"integrations":     "/config/integrations/dashboard",
		"add_mcp_server":   "/config/integrations/dashboard/add?domain=mcp_server",
		"add_onedrive":     "/config/integrations/dashboard/add?domain=onedrive",
		"add_google_drive": "/config/integrations/dashboard/add?domain=google_drive",
		"expose":           "/config/voice-assistants/expose",
		"backup_settings":  "/config/backup/settings",
		"backup_overview":  "/config/backup/overview",
		"updates":          "/config/updates",
	}},
}

// parse reads "2026.11", "2026.11.2" or "2026.11.0b3". ok is false if unparsable.
func parse(v string) (ver, bool) {
	parts := strings.Split(strings.TrimSpace(v), ".")
	if len(parts) < 2 {
		return ver{}, false
	}
	y, err := strconv.Atoi(parts[0])
	if err != nil || y <= 0 {
		return ver{}, false
	}
	m := parts[1]
	end := 0
	for end < len(m) && m[end] >= '0' && m[end] <= '9' {
		end++
	}
	mo, err := strconv.Atoi(m[:end])
	if err != nil || mo <= 0 {
		return ver{}, false
	}
	return ver{y, mo}, true
}

func less(a, b ver) bool { return a.year < b.year || (a.year == b.year && a.month < b.month) }

func pick(t []entry, version string) map[string]string {
	v, ok := parse(version)
	if !ok {
		return t[len(t)-1].paths
	}
	chosen := t[0] // older than the first entry gets the first entry
	for _, e := range t {
		if !less(v, e.from) {
			chosen = e
		}
	}
	return chosen.paths
}

// For returns the paths for a Home Assistant version. Compared numerically by
// year then month; older than the first entry gets the first; unknown or
// unparsable gets the newest. The result is a fresh map.
func For(version string) map[string]string {
	src := pick(table, version)
	out := make(map[string]string, len(src))
	for k, v := range src {
		out[k] = v
	}
	return out
}

// Resolve returns full URLs: baseURL (trailing slash removed) plus each path.
func Resolve(baseURL, version string) map[string]string {
	base := strings.TrimRight(baseURL, "/")
	out := For(version)
	for k, p := range out {
		out[k] = base + p
	}
	return out
}
