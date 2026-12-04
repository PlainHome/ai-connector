package engine

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"sort"
	"strings"
	"sync"

	"github.com/plainhome/ai-connector/catalog"
	"github.com/plainhome/ai-connector/internal/api"
	"github.com/plainhome/ai-connector/internal/assistants"
	"github.com/plainhome/ai-connector/internal/state"
)

// assistantNames are product names, used in Home Assistant token names (not
// shown in the wizard, which has its own texts).
var assistantNames = map[string]string{
	assistants.ClaudeCode:  "Claude Code",
	assistants.Antigravity: "Antigravity",
	assistants.Codex:       "Codex",
}

// displayNames are the names a person sees for the assistants (as everywhere
// else in the wizard). assistantNames above keep the names older builds put
// into Home Assistant's key names, which must not change.
var displayNames = map[string]string{
	assistants.ClaudeCode:  "Claude",
	assistants.Antigravity: "Antigravity",
	assistants.Codex:       "ChatGPT",
}

func displayName(id string) string {
	if n, ok := displayNames[id]; ok {
		return n
	}
	return assistantNames[id]
}

var (
	assistantCatOnce sync.Once
	assistantCat     map[string]catalog.AssistantInfo
)

// assistantCatalogue is the embedded catalogue's assistant data by id. The
// embedded files are checked by the catalog tests, so a load failure here
// means a broken build and leaves the map empty.
func assistantCatalogue() map[string]catalog.AssistantInfo {
	assistantCatOnce.Do(func() {
		assistantCat = map[string]catalog.AssistantInfo{}
		if c, err := catalog.Load(); err == nil {
			for _, a := range c.Assistants() {
				assistantCat[a.ID] = a
			}
		}
	})
	return assistantCat
}

var (
	langCodesOnce sync.Once
	langCodes     map[string]bool
)

// knownLang reports whether code is a language of the embedded catalogue. Only such a code is stored
// or written to the log and the report; a load failure means a broken build and knows no language.
func knownLang(code string) bool {
	langCodesOnce.Do(func() {
		langCodes = map[string]bool{}
		if c, err := catalog.Load(); err == nil {
			for _, l := range c.Languages() {
				langCodes[l.Code] = true
			}
		}
	})
	return langCodes[code]
}

func planFrom(p catalog.PlanFact) api.AssistantPlan {
	out := api.AssistantPlan{Need: api.PlanUnknown, Checked: p.Checked, NoteKey: p.NoteKey}
	if p.NeedsPaid != nil {
		if *p.NeedsPaid {
			out.Need, out.SmallestPlan = api.PlanPaid, p.SmallestPlan
		} else {
			out.Need = api.PlanFree
		}
	}
	return out
}

const kindConfigFile = "config_file"

// ownedPaths are config files with a not-undone config_file journal entry:
// the only evidence that a "homeassistant" entry in them is ours.
func ownedPaths(d state.Data) map[string]state.Entry {
	out := map[string]state.Entry{}
	for _, j := range d.Journal {
		if j.Kind == kindConfigFile && !j.Undone && j.Undo["superseded"] != "true" {
			out[j.Undo["path"]] = j
		}
	}
	return out
}

func (e *Engine) assistantList() []assistants.Assistant {
	e.mu.Lock()
	env := e.env
	e.mu.Unlock()
	list := e.files.All(env)
	for i := range list {
		if list[i].ConfigPath == "" {
			list[i].Installed, list[i].Supported, list[i].Found = false, false, ""
		}
	}
	return list
}

// entryState is absent / ours / foreign by the journal-ownership rule.
func entryState(info entryInfo, owned bool) api.EntryState {
	switch {
	case !info.Present:
		return api.EntryAbsent
	case owned:
		return api.EntryOurs
	default:
		return api.EntryForeign
	}
}

// Assistants lists the three assistants and the state of our entry in each.
// A file that cannot be read is reported as absent here; the plan names the
// problem.
func (e *Engine) Assistants() (api.AssistantsResponse, error) {
	d := e.store.Get()
	out := api.AssistantsResponse{Assistants: []api.Assistant{}}
	e.mu.Lock()
	env := e.env
	location := ""
	if e.facts != nil {
		location = e.facts.LocationName
	}
	e.mu.Unlock()
	// The entry looked at is the one a plan for THIS Home Assistant would write
	// (its stored or planned name), and only the journal's entries for this
	// Home Assistant count as the program's: another one's plain entry is never
	// shown as this one's connection (design 5.18). Without an address nothing
	// can be told apart, and the plain name counts for any Home Assistant.
	base := d.BaseURL
	name := assistants.ServerName
	if base != "" {
		name += planSuffix(d, base, location, e.itemTaken(base))
	}
	owned := ownedNames(d, base)
	for _, a := range e.assistantList() {
		x := api.Assistant{ID: api.AssistantID(a.ID), Installed: a.Installed, Found: api.AssistantFound(a.Found), Supported: a.Supported,
			ConfigPath: a.ConfigPath, Entry: api.EntryAbsent}
		if info, ok := assistantCatalogue()[a.ID]; ok {
			x.DownloadURL = info.DownloadFor(env.GOOS)
			x.AppName, x.Maker, x.DescriptionKey = info.AppName, info.Maker, info.DescriptionKey
			x.SignUpURL, x.PriceURL, x.Plan = info.SignUpURL, info.PriceURL, planFrom(info.Plan)
		}
		if a.Supported && a.ConfigPath != "" {
			if info, err := e.files.InspectName(a, name); err == nil {
				mine := owned[a.ConfigPath+"\x00"+name]
				x.Entry = entryState(info, mine)
			}
		}
		out.Assistants = append(out.Assistants, x)
	}
	return *out.Normalize(), nil
}

// RiskyDomains are the entity domains that can act in the real world. They
// are never pre-selected, and exposing one needs its domain in
// ConnectRequest.confirm_risky. This is the one place the list lives.
var RiskyDomains = map[string]bool{
	"lock": true, "alarm_control_panel": true, "cover": true, "valve": true, "switch": true,
	"siren": true, "camera": true, "climate": true, "water_heater": true,
	"script": true, "automation": true, "scene": true, "button": true, "input_button": true,
	"vacuum": true, "lawn_mower": true, "remote": true,
}

func domainOf(id string) string {
	d, _, _ := strings.Cut(id, ".")
	return d
}

// PickerDomains are the kinds of entity the device picker offers: things in
// the house an assistant can sensibly see or control. Every other kind (stt,
// tts, conversation, zone, person, sun, update, notify, event, device_tracker,
// date/time/text/number/select helpers, …) is left out of ExposeView, cannot
// be newly exposed through ConnectPlan, and is never touched if the user
// already exposed it. This is the one place the list lives.
var PickerDomains = map[string]bool{
	"light": true, "switch": true, "sensor": true, "binary_sensor": true, "climate": true, "cover": true,
	"fan": true, "humidifier": true, "media_player": true, "scene": true, "script": true, "automation": true,
	"vacuum": true, "water_heater": true, "lock": true, "alarm_control_panel": true, "button": true,
	"input_button": true, "input_boolean": true, "camera": true, "valve": true, "siren": true, "remote": true,
	"lawn_mower": true, "weather": true, "calendar": true, "todo": true,
}

// NotPreselectedPlatforms provide sensors that are never pre-selected. This
// is the one place the list lives.
//   - Home Assistant's own housekeeping, not the house. Seen on a fresh
//     2026.11.2 instance: backup (status sensors, no entity_category) and sun
//     (diagnostic); the rest are integrations of the same kind.
//   - Where people are: a phone's sensors and location trackers (m7). A
//     person's location is not a default to hand to an assistant.
var NotPreselectedPlatforms = map[string]bool{
	// housekeeping
	"backup": true, "sun": true, "hassio": true, "cloud": true, "homeassistant_alerts": true,
	"homeassistant_hardware": true, "analytics_insights": true, "systemmonitor": true,
	"time_date": true, "uptime": true, "version": true, "updater": true,
	// people and their whereabouts
	"mobile_app": true, "owntracks": true, "life360": true, "icloud": true, "gpslogger": true,
	"locative": true, "geofency": true, "traccar": true, "traccar_server": true, "google_maps": true,
	"person": true, "device_tracker": true, "waze_travel_time": true, "here_travel_time": true,
}

// preselect: things in the house, not bookkeeping (U2). Lights; and sensors
// or binary sensors that have a registry entry with no entity_category and
// do not come from a housekeeping integration. Without a registry entry only
// lights. Already exposed and risky kinds never.
func preselect(en entity) bool {
	// diagnostic and configuration entries are never pre-selected, whatever their kind
	if en.Exposed || en.Category != "" || RiskyDomains[domainOf(en.ID)] {
		return false
	}
	switch domainOf(en.ID) {
	case "light":
		return true
	case "sensor", "binary_sensor":
		return en.InRegistry && en.Category == "" && !NotPreselectedPlatforms[en.Platform]
	}
	return false
}

// LockDomains are the kinds that can unlock a door or switch an alarm off. A
// device with one of them goes, whole, into the last group of the list.
var LockDomains = map[string]bool{"lock": true, "alarm_control_panel": true}

// kindOf says in one word what an assistant could do with an entity of this
// domain; the wizard has a sentence for each ("can only be read", ...).
func kindOf(domain string) string {
	switch domain {
	case "sensor", "binary_sensor", "weather", "calendar":
		return "read"
	case "light", "switch", "fan", "humidifier", "input_boolean", "siren":
		return "onoff"
	case "cover", "valve":
		return "openclose"
	case "lock":
		return "unlock"
	case "alarm_control_panel":
		return "alarm"
	case "script", "automation", "scene", "button", "input_button":
		return "run"
	case "camera":
		return "watch"
	case "todo":
		return "list"
	}
	return "adjust" // climate, water_heater, media_player, vacuum, lawn_mower, remote
}

func byName(a, b api.ExposeEntity) int {
	x, y := strings.ToLower(a.Name), strings.ToLower(b.Name)
	if c := strings.Compare(x, y); c != 0 {
		return c
	}
	return strings.Compare(a.EntityID, b.EntityID)
}

// buildExposeView is the pure grouping of ExposeView:
//   - Shared: everything already shared, as it is;
//   - Rooms: the rest by room, then device (devices without a room last, under
//     a room with an empty id), diagnostic and configuration entries of a
//     device in More; entries without a device in Other, by domain;
//   - Locks: every entry of every device that has a lock or an alarm panel,
//     its sensors too (nobody can tell that "Actuator" is a sensor), and the
//     lock and alarm entries that have no device. Nothing in it is pre-ticked;
//   - Ungrouped: the device registry could not be read (an entity then has no
//     device, so a lock's sensors cannot be told from ordinary ones): the list
//     is flat and nothing is pre-ticked.
func buildExposeView(list []entity) api.ExposeView {
	lockDevice := map[string]bool{}
	for _, en := range list {
		if en.DeviceID != "" && PickerDomains[domainOf(en.ID)] && LockDomains[domainOf(en.ID)] {
			lockDevice[en.DeviceID] = true
		}
	}
	type devAcc struct {
		area      string
		areaName  string
		dev       api.ExposeDevice
		locksHold bool
	}
	devs := map[string]*devAcc{}
	var order []string
	other := map[string][]api.ExposeEntity{}
	out := api.ExposeView{}
	for _, en := range list {
		dom := domainOf(en.ID)
		if !PickerDomains[dom] {
			continue
		}
		inLocks := LockDomains[dom] || (en.DeviceID != "" && lockDevice[en.DeviceID])
		ae := api.ExposeEntity{EntityID: en.ID, Name: en.Name, Domain: dom, Kind: kindOf(dom), Device: en.DeviceName,
			Exposed: en.Exposed, Diagnostic: en.Category == "diagnostic" || en.Category == "config", Risky: RiskyDomains[dom]}
		ae.Preselected = !inLocks && !en.Ungrouped && preselect(en)
		if en.Ungrouped {
			out.Ungrouped = true // the devices could not be read: nothing is pre-ticked
		}
		switch {
		case en.Exposed:
			out.Shared = append(out.Shared, ae)
		case en.DeviceID == "":
			if inLocks {
				out.Locks.Loose = append(out.Locks.Loose, ae)
			} else {
				other[dom] = append(other[dom], ae)
			}
		default:
			d := devs[en.DeviceID]
			if d == nil {
				d = &devAcc{area: en.AreaID, areaName: en.AreaName, locksHold: lockDevice[en.DeviceID],
					dev: api.ExposeDevice{ID: en.DeviceID, Name: en.DeviceName}}
				devs[en.DeviceID] = d
				order = append(order, en.DeviceID)
			}
			if ae.Diagnostic {
				d.dev.More = append(d.dev.More, ae)
			} else {
				d.dev.Entities = append(d.dev.Entities, ae)
			}
		}
	}
	slices.SortFunc(out.Shared, byName)
	slices.SortFunc(out.Locks.Loose, byName)
	rooms := map[string]*api.ExposeRoom{}
	for _, id := range order {
		d := devs[id]
		slices.SortFunc(d.dev.Entities, byName)
		slices.SortFunc(d.dev.More, byName)
		if d.locksHold {
			out.Locks.Devices = append(out.Locks.Devices, d.dev)
			continue
		}
		r := rooms[d.area]
		if r == nil {
			r = &api.ExposeRoom{ID: d.area, Name: d.areaName}
			rooms[d.area] = r
		}
		r.Devices = append(r.Devices, d.dev)
	}
	devLess := func(a, b api.ExposeDevice) int {
		if c := strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)); c != 0 {
			return c
		}
		return strings.Compare(a.ID, b.ID)
	}
	slices.SortFunc(out.Locks.Devices, devLess)
	for _, r := range rooms {
		slices.SortFunc(r.Devices, devLess)
		out.Rooms = append(out.Rooms, *r)
	}
	// a room without a name (no room) goes last
	slices.SortFunc(out.Rooms, func(a, b api.ExposeRoom) int {
		if (a.ID == "") != (b.ID == "") {
			if a.ID == "" {
				return 1
			}
			return -1
		}
		if c := strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)); c != 0 {
			return c
		}
		return strings.Compare(a.ID, b.ID)
	})
	doms := make([]string, 0, len(other))
	for d := range other {
		doms = append(doms, d)
	}
	// the other kinds: the everyday ones with something pre-selected first, the risky ones last
	hasPre := func(d string) bool {
		for _, en := range other[d] {
			if en.Preselected {
				return true
			}
		}
		return false
	}
	band := func(d string) int {
		switch {
		case RiskyDomains[d]:
			return 2
		case hasPre(d):
			return 0
		}
		return 1
	}
	sort.Slice(doms, func(i, j int) bool {
		if bi, bj := band(doms[i]), band(doms[j]); bi != bj {
			return bi < bj
		}
		return doms[i] < doms[j]
	})
	for _, d := range doms {
		ents := other[d]
		slices.SortFunc(ents, byName)
		out.Other = append(out.Other, api.ExposeGroup{Domain: d, Risky: RiskyDomains[d], Entities: ents})
	}
	return *out.Normalize()
}

// ExposeView lists the entities the user can share with the assistant.
func (e *Engine) ExposeView(ctx context.Context) (api.ExposeView, error) {
	s, err := e.session()
	if err != nil {
		return api.ExposeView{}, err
	}
	list, err := s.Entities(ctx)
	if err != nil {
		return api.ExposeView{}, e.fail(err)
	}
	return buildExposeView(list), nil
}

// McpView says whether the mcp_server entry exists and how wide it is.
func (e *Engine) McpView(ctx context.Context) (api.McpView, error) {
	s, err := e.session()
	if err != nil {
		return api.McpView{}, err
	}
	m, err := readMcp(ctx, s)
	if err != nil {
		return api.McpView{}, e.fail(err)
	}
	return m.view(), nil
}

type mcpState struct {
	several bool // more than one mcp_server entry: the tool will not guess
	entryID string
	scope   mcpScope
	known   bool // the scope could be read
}

func (m mcpState) view() api.McpView {
	if m.entryID == "" {
		return api.McpView{Entry: api.McpAbsent, Scope: api.ScopeUnknown}
	}
	if !m.known {
		return api.McpView{Entry: api.McpPresent, Scope: api.ScopeUnknown}
	}
	return api.McpView{Entry: api.McpPresent, Scope: api.McpScope(m.scope.kind())}
}

func readMcp(ctx context.Context, s homeAssistant) (mcpState, error) {
	ids, err := s.McpEntries(ctx)
	if err != nil {
		return mcpState{}, err
	}
	if len(ids) == 0 {
		return mcpState{}, nil
	}
	m := mcpState{entryID: ids[0], several: len(ids) > 1}
	sc, err := s.ReadMcpScope(ctx, m.entryID)
	switch {
	case errors.Is(err, errCannotNarrow):
		return m, nil
	case err != nil:
		return mcpState{}, err
	}
	m.scope, m.known = sc, true
	return m, nil
}

const (
	keyAppNotFound    = "engine.app_not_found"
	keyAppStartFailed = "engine.app_start_failed"
)

// appStarter starts an assistant's desktop app. The engine tests replace it,
// so no test starts a program.
type appStarter interface {
	Start(env assistants.Env, id string) error
}

type realApps struct{}

func (realApps) Start(env assistants.Env, id string) error { return assistants.StartApp(env, id) }

// AssistantOpen starts the desktop app of one assistant (the "Open {name}"
// button on the assistants page). The id only selects a fixed target; the
// program is never given anything from the page. It works on the assistants
// page only. When the app cannot be started, the error says to open it from
// the Start menu or Launchpad, and the list is not changed.
func (e *Engine) AssistantOpen(id api.AssistantID) (api.AssistantsResponse, error) {
	if api.StepID(e.store.Get().Current) != api.StepAssistants {
		return api.AssistantsResponse{}, errNotReachable()
	}
	switch string(id) {
	case assistants.ClaudeCode, assistants.Codex, assistants.Antigravity:
	default:
		return api.AssistantsResponse{}, &Error{Key: keyAssistantNotAvail, Detail: string(id), Status: http.StatusBadRequest}
	}
	e.mu.Lock()
	env := e.env
	e.mu.Unlock()
	if err := e.apps.Start(env, string(id)); err != nil {
		key := keyAppStartFailed
		if errors.Is(err, assistants.ErrAppNotFound) {
			key = keyAppNotFound
		}
		return api.AssistantsResponse{}, &Error{Key: key, Detail: string(id), Status: http.StatusConflict}
	}
	return e.Assistants()
}

// appNameOf is the name a person sees for the assistant's app (the catalogue's
// app name), falling back to the product name.
func appNameOf(id string) string {
	if a, ok := assistantCatalogue()[id]; ok && a.AppName != "" {
		return a.AppName
	}
	return assistantNames[id]
}
