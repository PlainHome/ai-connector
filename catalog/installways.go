package catalog

import (
	"fmt"
	"io/fs"
	"net/url"
	"regexp"
)

// InstallWay is one way of installing Home Assistant that the install step
// offers (installways.json). Pages are shown in order; the last is always the
// shared "watch" page. Systems, when not empty, limits the way to those
// systems (GOOS values).
type InstallWay struct {
	ID       string        `json:"id"`
	Advanced bool          `json:"advanced,omitempty"`
	Systems  []string      `json:"systems,omitempty"`
	Pages    []InstallPage `json:"pages"`
}

// InstallPage is one page of a way. Its texts are the keys
// ui.install.<way>.<page>.{title,body,next,different}. Shot names a picture
// (an InstallShot id), Link a web address in InstallLinks (installer_download,
// secure_boot_guide or ha_install_guide). Systems, when not empty, shows the
// page only on those systems; on a system in Untried the page says that it
// has not yet been tried there, and shows no picture.
type InstallPage struct {
	ID      string   `json:"id"`
	Shot    string   `json:"shot,omitempty"`
	Link    string   `json:"link,omitempty"`
	Systems []string `json:"systems,omitempty"`
	Untried []string `json:"untried,omitempty"`
}

// InstallShot is one picture: a screenshot shipped inside the wizard, under
// wizard/public/shots/. Credit is "hai" (a screen of Home Assistant Installer,
// shown with its credit line), "windows" (a window of Windows itself, shown
// with its own credit line) or "none".
type InstallShot struct {
	ID     string `json:"id"`
	File   string `json:"file"`
	Credit string `json:"credit"`
	Width  int    `json:"width"`
	Height int    `json:"height"`
}

// InstallLinks are the pinned web addresses of the install ways. The program
// never contacts them: they are links the person's browser opens.
// InstallerDownload holds, per system ("windows", "darwin", "other"), the
// forwarding address on plainhome.fyi; InstallerTargets holds, with the same
// keys, the file each forward must reach (data for tests and the site).
// SecureBootGuide maps a language to the guide's address; "en" is required.
type InstallLinks struct {
	InstallerVersion  string            `json:"installer_version"`
	Checked           string            `json:"checked"`
	InstallerDownload map[string]string `json:"installer_download"`
	InstallerTargets  map[string]string `json:"installer_targets"`
	InstallerReleases string            `json:"installer_releases"`
	SecureBootGuide   map[string]string `json:"secure_boot_guide"`
	HAInstallGuide    string            `json:"ha_install_guide"`
}

// InstallLinkIDs are the values a page's Link may take.
var InstallLinkIDs = []string{"installer_download", "secure_boot_guide", "ha_install_guide"}

type installWaysFile struct {
	Ways  []InstallWay  `json:"ways"`
	Shots []InstallShot `json:"shots"`
	Links InstallLinks  `json:"links"`
}

var installID = regexp.MustCompile(`^[a-z_]+$`)

func loadInstallWays(fsys fs.FS, c *Catalog) error {
	if _, err := fs.Stat(fsys, "installways.json"); err != nil {
		return nil // a test catalogue without the ways; the embedded one always has them
	}
	var f installWaysFile
	if err := readJSON(fsys, "installways.json", &f); err != nil {
		return err
	}
	shots := map[string]bool{}
	for _, s := range f.Shots {
		if !installID.MatchString(s.ID) || shots[s.ID] {
			return fmt.Errorf("catalog: install shot %q: the id is not lower case and underscores, or is listed twice", s.ID)
		}
		shots[s.ID] = true
		if s.File == "" || (s.Credit != "hai" && s.Credit != "windows" && s.Credit != "none") || s.Width <= 0 || s.Height <= 0 {
			return fmt.Errorf("catalog: install shot %s: needs a file, a credit (hai, windows or none) and a size", s.ID)
		}
	}
	ways := map[string]bool{}
	for _, w := range f.Ways {
		if !installID.MatchString(w.ID) || ways[w.ID] {
			return fmt.Errorf("catalog: install way %q: the id is not lower case and underscores, or is listed twice", w.ID)
		}
		ways[w.ID] = true
		if len(w.Pages) == 0 || w.Pages[len(w.Pages)-1].ID != "watch" {
			return fmt.Errorf("catalog: install way %s: the last page must be watch", w.ID)
		}
		if err := knownSystems(w.Systems); err != nil {
			return fmt.Errorf("catalog: install way %s: %w", w.ID, err)
		}
		pages := map[string]bool{}
		for _, p := range w.Pages {
			if !installID.MatchString(p.ID) || pages[p.ID] {
				return fmt.Errorf("catalog: install way %s: page %q is not lower case and underscores, or is listed twice", w.ID, p.ID)
			}
			pages[p.ID] = true
			if p.Shot != "" && !shots[p.Shot] {
				return fmt.Errorf("catalog: install way %s, page %s: unknown picture %q", w.ID, p.ID, p.Shot)
			}
			if p.Link != "" && !contains(InstallLinkIDs, p.Link) {
				return fmt.Errorf("catalog: install way %s, page %s: unknown link %q", w.ID, p.ID, p.Link)
			}
			if err := knownSystems(p.Systems); err != nil {
				return fmt.Errorf("catalog: install way %s, page %s: %w", w.ID, p.ID, err)
			}
			if err := knownSystems(p.Untried); err != nil {
				return fmt.Errorf("catalog: install way %s, page %s: %w", w.ID, p.ID, err)
			}
		}
	}
	if err := f.Links.validate(); err != nil {
		return err
	}
	c.installWays, c.installShots, c.installLinks = f.Ways, f.Shots, f.Links
	return nil
}

func knownSystems(list []string) error {
	for _, s := range list {
		if !contains(PromiseSystems, s) {
			return fmt.Errorf("unknown system %q", s)
		}
	}
	return nil
}

func (l InstallLinks) validate() error {
	urls := []string{l.InstallerReleases, l.HAInstallGuide}
	for _, key := range []string{"windows", "darwin", "other"} {
		if l.InstallerDownload[key] == "" || l.InstallerTargets[key] == "" {
			return fmt.Errorf("catalog: install links: installer_download and installer_targets need %q", key)
		}
		urls = append(urls, l.InstallerDownload[key], l.InstallerTargets[key])
	}
	if l.SecureBootGuide["en"] == "" {
		return fmt.Errorf("catalog: install links: secure_boot_guide needs \"en\"")
	}
	for _, u := range l.SecureBootGuide {
		urls = append(urls, u)
	}
	for _, raw := range urls {
		u, err := url.Parse(raw)
		if err != nil || u.Scheme != "https" || u.Hostname() == "" {
			return fmt.Errorf("catalog: install links: %q is not an https address", raw)
		}
	}
	return nil
}

// InstallWays returns the ways of installing Home Assistant, in the order the
// install step offers them.
func (c *Catalog) InstallWays() []InstallWay {
	out := make([]InstallWay, len(c.installWays))
	for i, w := range c.installWays {
		w.Systems = append([]string(nil), w.Systems...)
		pages := make([]InstallPage, len(w.Pages))
		for j, p := range w.Pages {
			p.Systems = append([]string(nil), p.Systems...)
			p.Untried = append([]string(nil), p.Untried...)
			pages[j] = p
		}
		w.Pages = pages
		out[i] = w
	}
	return out
}

// InstallShots returns the pictures the install pages name.
func (c *Catalog) InstallShots() []InstallShot {
	return append([]InstallShot(nil), c.installShots...)
}

// InstallLinks returns the pinned web addresses of the install ways.
func (c *Catalog) InstallLinks() InstallLinks {
	l := c.installLinks
	l.InstallerDownload = copyMap(l.InstallerDownload)
	l.InstallerTargets = copyMap(l.InstallerTargets)
	l.SecureBootGuide = copyMap(l.SecureBootGuide)
	return l
}

func copyMap(m map[string]string) map[string]string {
	if m == nil {
		return nil
	}
	out := make(map[string]string, len(m))
	for k, v := range m {
		out[k] = v
	}
	return out
}
