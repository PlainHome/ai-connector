package catalog

import (
	"fmt"
	"io/fs"
	"net/url"
	"regexp"
	"strings"
)

// PlanFact is what the maker's own pages say about the plan a person needs.
// NeedsPaid is nil when the pages do not settle it ("not confirmed"); the
// wizard then says so and points at the price page. Checked is the day a human
// or a task read the maker's pages.
type PlanFact struct {
	NeedsPaid    *bool  `json:"needs_paid"`
	SmallestPlan string `json:"smallest_plan"`
	Checked      string `json:"checked"`
	NoteKey      string `json:"note_key"`
}

// AssistantInfo is one AI assistant's catalogue entry. Every URL is https on
// the maker's own domain (AllowedAssistantHosts). Download maps a system
// (GOOS: windows, darwin, linux) to the download page; "default" is used for
// a system not listed.
type AssistantInfo struct {
	ID             string            `json:"id"`
	AppName        string            `json:"app_name"`
	Maker          string            `json:"maker"`
	DescriptionKey string            `json:"description_key"`
	Download       map[string]string `json:"download"`
	SignUpURL      string            `json:"sign_up_url"`
	PriceURL       string            `json:"price_url"`
	Plan           PlanFact          `json:"plan"`
}

// AllowedAssistantHosts are the only hosts a catalogue URL may point at: the
// makers' own domains. A new host is a design change.
var AllowedAssistantHosts = map[string]bool{
	"claude.com":          true,
	"claude.ai":           true,
	"chatgpt.com":         true,
	"antigravity.google":  true,
	"accounts.google.com": true,
}

var dateRE = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}$`)

// DownloadFor returns the download page for goos.
func (a AssistantInfo) DownloadFor(goos string) string {
	if u, ok := a.Download[goos]; ok {
		return u
	}
	return a.Download["default"]
}

func checkURL(id, what, raw string) error {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.User != nil || u.Port() != "" || !AllowedAssistantHosts[u.Hostname()] {
		return fmt.Errorf("catalog: assistant %s: %s %q is not an https address on a maker's domain", id, what, raw)
	}
	return nil
}

func (a AssistantInfo) validate() error {
	if a.ID == "" || a.AppName == "" || a.Maker == "" || a.DescriptionKey == "" {
		return fmt.Errorf("catalog: assistant %q: id, app_name, maker and description_key are required", a.ID)
	}
	if a.Download["default"] == "" {
		return fmt.Errorf("catalog: assistant %s: download needs a default", a.ID)
	}
	for sys, u := range a.Download {
		if err := checkURL(a.ID, "download."+sys, u); err != nil {
			return err
		}
	}
	if err := checkURL(a.ID, "sign_up_url", a.SignUpURL); err != nil {
		return err
	}
	if err := checkURL(a.ID, "price_url", a.PriceURL); err != nil {
		return err
	}
	p := a.Plan
	if !dateRE.MatchString(p.Checked) || p.NoteKey == "" {
		return fmt.Errorf("catalog: assistant %s: plan needs a checked date and a note_key", a.ID)
	}
	if (p.NeedsPaid != nil && *p.NeedsPaid) != (p.SmallestPlan != "") {
		return fmt.Errorf("catalog: assistant %s: smallest_plan is set exactly when needs_paid is true", a.ID)
	}
	return nil
}

func loadAssistants(fsys fs.FS, c *Catalog) error {
	var list []AssistantInfo
	if err := readJSON(fsys, "assistants.json", &list); err != nil {
		return err
	}
	seen := map[string]bool{}
	for _, a := range list {
		if err := a.validate(); err != nil {
			return err
		}
		if seen[a.ID] {
			return fmt.Errorf("catalog: assistant %s listed twice", a.ID)
		}
		seen[a.ID] = true
		for _, k := range []string{a.DescriptionKey, a.Plan.NoteKey} {
			if !strings.HasPrefix(k, "ui.") {
				return fmt.Errorf("catalog: assistant %s: text key %q must start with ui.", a.ID, k)
			}
			if _, ok := c.texts["en"][k]; !ok {
				return fmt.Errorf("catalog: assistant %s: text key %q is missing in English", a.ID, k)
			}
		}
	}
	c.assistants = list
	return nil
}

// Assistants returns the assistant entries in page order.
func (c *Catalog) Assistants() []AssistantInfo {
	out := make([]AssistantInfo, len(c.assistants))
	copy(out, c.assistants)
	return out
}
