package catalog

import (
	"fmt"
	"github.com/plainhome/ai-connector/internal/homenet"
	"io/fs"
	"net"
	"sort"
	"strings"
)

// The promise: two complete lists, kept as data so that the page in the
// wizard, the README and the tests all read the same thing. One list is every
// network destination the program contacts (and every place it hands an
// address to a browser or another program); the other is every file and
// folder it writes on the computer. promise_test.go compares both with the Go
// code, so the lists cannot drift from what the program does.
//
// The sentences live in the locale files under ui.promise.*, keyed by the ids
// below; this file holds ids, hosts, paths and the measured facts only.

// Destination kinds.
const (
	DestPersonHA    = "person_home_assistant"     // the Home Assistant the person picked (web and websocket)
	DestPersonSSH   = "person_home_assistant_ssh" // the same computer, over SSH (Full level)
	DestPrivate     = "private_probe"             // a private-network address found by name or search, probed on fixed ports
	DestNameLookup  = "name_lookup"               // the system's name resolver asked for fixed names
	DestLocalSearch = "local_search"              // multicast search on the home network (mDNS)
	DestFixed       = "fixed"                     // one named host and port
	DestWebView     = "web_view"                  // what the window's web view does
	DestLoopback    = "loopback"                  // this computer only
)

// PromiseDestination is one place the program itself connects to.
type PromiseDestination struct {
	ID    string   `json:"id"`
	Kind  string   `json:"kind"`
	Hosts []string `json:"hosts,omitempty"` // host:port for fixed; host for loopback; group:port for local_search
	Names []string `json:"names,omitempty"` // name_lookup: the names asked for
	Ports []string `json:"ports,omitempty"` // private_probe: the ports tried
	Steps []string `json:"steps"`
	Level string   `json:"level,omitempty"`
}

// PromiseLinks is a group of web addresses the program hands to the person's
// browser after a click. The browser contacts them, not the program.
type PromiseLinks struct {
	ID    string   `json:"id"`
	Hosts []string `json:"hosts"`
}

// PromiseHandedOver is another program the program starts, which then has its
// own connections.
type PromiseHandedOver struct {
	ID    string   `json:"id"`
	Hosts []string `json:"hosts,omitempty"`
}

// PromiseFile is one file or folder the program writes. Paths holds a
// template per system (windows, darwin, linux); an empty list means the file
// is not made on that system.
type PromiseFile struct {
	ID        string              `json:"id"`
	Group     string              `json:"group"` // program: made by the program itself; change: made by a change the person approved
	Secret    string              `json:"secret"`
	Paths     map[string][]string `json:"paths"`
	StateName string              `json:"state_name,omitempty"` // the name inside the state folder
	// Fields (the state file only) names every top-level field of state.json. A test fails when the
	// file has a field that is not listed, or a listed one that the text of the entry does not mention.
	Fields []string `json:"fields,omitempty"`
}

// PromiseCode ties a Go source file to the destinations, files or programs it
// is allowed to reach. The test that scans the source fails on any file that
// is not listed here.
type PromiseCode struct {
	Go           string   `json:"go"`
	Destinations []string `json:"destinations,omitempty"`
	Files        []string `json:"files,omitempty"`
	HandedOver   []string `json:"handed_over,omitempty"`
	Note         string   `json:"note,omitempty"`
}

// PromiseCodeLists are the three scanned lists.
type PromiseCodeLists struct {
	Connections []PromiseCode `json:"connections"`
	Writes      []PromiseCode `json:"writes"`
	Starts      []PromiseCode `json:"starts"`
}

// PromiseAsk is one kind of thing the program asks the person's Home Assistant
// to do. Calls are the exact requests it makes: "ws:<type>" for a websocket
// command, "http:<path>" for a web request, "supervisor:<endpoint> <method>"
// for a call to the Supervisor through the websocket. A test compares the
// union of all Calls with the requests found in the code.
type PromiseAsk struct {
	ID    string   `json:"id"`
	Level string   `json:"level"` // control or full
	Calls []string `json:"calls"`
}

// PromiseKept is something the wizard's page keeps in the window or the
// browser (not a file of the program). Store is cookie, local_storage,
// session_storage, clipboard or browser; Go or TS is the source file that does it.
type PromiseKept struct {
	ID     string   `json:"id"`
	Store  string   `json:"store"`
	Names  []string `json:"names"`
	Go     string   `json:"go,omitempty"`
	TS     string   `json:"ts,omitempty"`
	TSMore []string `json:"ts_more,omitempty"`
}

// WebViewItem is one thing the system's web view was seen (or not seen) doing.
// The sentences ("what" it was and what was seen) live in the locale files under
// ui.promise.window.item.<id>.what and .result, like every other text; this
// holds the id and the host only.
type WebViewItem struct {
	ID   string `json:"id"`
	Host string `json:"host,omitempty"`
}

// WebViewFacts is what was measured for one system. Status is measured,
// not_measured or not_applicable. This is the one place to update when a new
// measurement comes in: the page and the README read it.
type WebViewFacts struct {
	Backend string        `json:"backend"` // webview2, webkit or none
	Maker   string        `json:"maker"`
	Date    string        `json:"date"`
	Status  string        `json:"status"`
	Items   []WebViewItem `json:"items"`
}

// Promise is the loaded promise.json.
type Promise struct {
	Destinations   []PromiseDestination    `json:"destinations"`
	Links          []PromiseLinks          `json:"links"`
	HandedOver     []PromiseHandedOver     `json:"handed_over"`
	Files          []PromiseFile           `json:"files"`
	Asks           []PromiseAsk            `json:"asks"`
	BrowserKeeps   []PromiseKept           `json:"browser_keeps"`
	ChangeKinds    map[string][]string     `json:"change_kinds"`
	OutsideControl []string                `json:"outside_control"`
	Code           PromiseCodeLists        `json:"code"`
	WebView        map[string]WebViewFacts `json:"webview"`
}

// The systems the lists are written for.
var PromiseSystems = []string{"windows", "darwin", "linux"}

// SecretKinds are the allowed values of PromiseFile.Secret. "no" holds no
// secret; every other value names what kind of secret may be in the file.
var SecretKinds = []string{"no", "maybe", "ha_access", "run_key", "ssh_key", "ha_config", "ha_backup"}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

// TextKeys are the keys the data needs in the locale files, in the order the
// page shows them.
func (p *Promise) TextKeys() []string {
	var ks []string
	for _, d := range p.Destinations {
		for _, f := range []string{"name", "who", "when", "sent", "never"} {
			ks = append(ks, "ui.promise.dest."+d.ID+"."+f)
		}
	}
	for _, l := range p.Links {
		for _, f := range []string{"name", "who", "when"} {
			ks = append(ks, "ui.promise.link."+l.ID+"."+f)
		}
	}
	for _, h := range p.HandedOver {
		for _, f := range []string{"who", "what"} {
			ks = append(ks, "ui.promise.handed."+h.ID+"."+f)
		}
	}
	for _, a := range p.Asks {
		ks = append(ks, "ui.promise.asks."+a.ID+".name", "ui.promise.asks."+a.ID+".what")
	}
	for _, k := range p.BrowserKeeps {
		ks = append(ks, "ui.promise.kept."+k.ID+".name", "ui.promise.kept."+k.ID+".what", "ui.promise.kept."+k.ID+".goes")
	}
	for _, f := range p.Files {
		ks = append(ks, "ui.promise.file."+f.ID+".name", "ui.promise.file."+f.ID+".what", "ui.promise.file."+f.ID+".undo")
	}
	for _, s := range SecretKinds {
		ks = append(ks, "ui.promise.secret."+s)
	}
	for _, o := range p.OutsideControl {
		ks = append(ks, "ui.promise.outside."+o)
	}
	seen := map[string]bool{}
	for _, sys := range PromiseSystems {
		for _, it := range p.WebView[sys].Items {
			if !seen[it.ID] {
				seen[it.ID] = true
				ks = append(ks, WebViewItemKey(it.ID, "what"), WebViewItemKey(it.ID, "result"))
			}
		}
	}
	return ks
}

// WebViewItemKey is the text key of a web view item's sentence; part is "what"
// (what the web view may do) or "result" (what was seen).
func WebViewItemKey(id, part string) string { return "ui.promise.window.item." + id + "." + part }

func hostOf(hostport string) string {
	if h, _, err := net.SplitHostPort(hostport); err == nil {
		return h
	}
	return hostport
}

func (p *Promise) validate(c *Catalog) error {
	ids := map[string]bool{}
	kinds := []string{DestPersonHA, DestPersonSSH, DestPrivate, DestNameLookup, DestLocalSearch, DestFixed, DestWebView, DestLoopback}
	for _, d := range p.Destinations {
		if d.ID == "" || ids[d.ID] {
			return fmt.Errorf("catalog: promise: destination id %q is empty or listed twice", d.ID)
		}
		ids[d.ID] = true
		if !contains(kinds, d.Kind) {
			return fmt.Errorf("catalog: promise: destination %s has the unknown kind %q", d.ID, d.Kind)
		}
		if len(d.Steps) == 0 {
			return fmt.Errorf("catalog: promise: destination %s names no step", d.ID)
		}
		switch d.Kind {
		case DestFixed, DestLocalSearch:
			if len(d.Hosts) == 0 {
				return fmt.Errorf("catalog: promise: destination %s needs hosts", d.ID)
			}
			for _, h := range d.Hosts {
				if _, port, err := net.SplitHostPort(h); err != nil || port == "" {
					return fmt.Errorf("catalog: promise: destination %s: host %q needs a port", d.ID, h)
				}
			}
		case DestPrivate:
			if len(d.Ports) == 0 {
				return fmt.Errorf("catalog: promise: destination %s needs ports", d.ID)
			}
		case DestNameLookup:
			if len(d.Names) == 0 {
				return fmt.Errorf("catalog: promise: destination %s needs names", d.ID)
			}
		}
	}
	// the makers' pages are exactly the pinned hosts of the assistant catalogue
	for _, l := range p.Links {
		if l.ID == "assistant_makers" {
			if len(l.Hosts) != len(AllowedAssistantHosts) {
				return fmt.Errorf("catalog: promise: assistant_makers must list exactly the allowed assistant hosts")
			}
			for _, h := range l.Hosts {
				if !AllowedAssistantHosts[h] {
					return fmt.Errorf("catalog: promise: assistant_makers lists %q, which is not an allowed assistant host", h)
				}
			}
		}
	}
	askIDs := map[string]bool{}
	for _, a := range p.Asks {
		if a.ID == "" || askIDs[a.ID] || len(a.Calls) == 0 || (a.Level != "control" && a.Level != "full") {
			return fmt.Errorf("catalog: promise: ask %q is empty, listed twice, has no calls or has no level", a.ID)
		}
		askIDs[a.ID] = true
	}
	keptIDs := map[string]bool{}
	for _, k := range p.BrowserKeeps {
		if k.ID == "" || keptIDs[k.ID] || !contains([]string{"cookie", "local_storage", "session_storage", "clipboard", "browser"}, k.Store) {
			return fmt.Errorf("catalog: promise: browser_keeps %q is empty, listed twice or has an unknown store", k.ID)
		}
		keptIDs[k.ID] = true
	}
	fileIDs := map[string]PromiseFile{}
	for _, f := range p.Files {
		if f.ID == "" || fileIDs[f.ID].ID != "" {
			return fmt.Errorf("catalog: promise: file id %q is empty or listed twice", f.ID)
		}
		fileIDs[f.ID] = f
		if f.Group != "program" && f.Group != "change" {
			return fmt.Errorf("catalog: promise: file %s has the unknown group %q", f.ID, f.Group)
		}
		if !contains(SecretKinds, f.Secret) {
			return fmt.Errorf("catalog: promise: file %s has the unknown secret value %q", f.ID, f.Secret)
		}
		for _, sys := range PromiseSystems {
			if _, ok := f.Paths[sys]; !ok {
				return fmt.Errorf("catalog: promise: file %s has no paths entry for %s (an empty list says it is not made there)", f.ID, sys)
			}
		}
	}
	referenced := map[string]bool{}
	for kind, fs := range p.ChangeKinds {
		for _, id := range fs {
			if _, ok := fileIDs[id]; !ok {
				return fmt.Errorf("catalog: promise: change kind %s names the unknown file %s", kind, id)
			}
			referenced[id] = true
		}
	}
	for _, f := range p.Files {
		if f.Group == "change" && !referenced[f.ID] {
			return fmt.Errorf("catalog: promise: file %s is written by a change but no change kind names it", f.ID)
		}
	}
	for _, sys := range PromiseSystems {
		w, ok := p.WebView[sys]
		if !ok {
			return fmt.Errorf("catalog: promise: webview has no entry for %s", sys)
		}
		if w.Status != "measured" && w.Status != "not_measured" && w.Status != "not_applicable" {
			return fmt.Errorf("catalog: promise: webview %s has the unknown status %q", sys, w.Status)
		}
		if w.Status == "measured" && !dateRE.MatchString(w.Date) {
			return fmt.Errorf("catalog: promise: webview %s is measured but has no date", sys)
		}
		for _, it := range w.Items {
			if it.ID == "" {
				return fmt.Errorf("catalog: promise: webview %s has an item without an id", sys)
			}
		}
	}
	for _, k := range p.TextKeys() {
		if _, ok := c.texts["en"][k]; !ok {
			return fmt.Errorf("catalog: promise: text key %q is missing in English", k)
		}
	}
	return nil
}

func loadPromise(fsys fs.FS, c *Catalog) error {
	var p Promise
	if _, err := fs.Stat(fsys, "promise.json"); err != nil {
		return nil // a test catalogue without the lists; the embedded one always has them
	}
	if err := readJSON(fsys, "promise.json", &p); err != nil {
		return err
	}
	if err := p.validate(c); err != nil {
		return err
	}
	c.promise = p
	return nil
}

// Promise returns the two lists. The value is shared: do not change it.
func (c *Catalog) Promise() *Promise { return &c.promise }

// AllowedDial reports whether the program's own network client may open a
// connection to addr ("host:port") when the person picked the Home Assistant at
// haAddr. It is the one rule behind the "only these places" promise: the tests
// that run the flow call it for every connection the engine made. The program's
// own page on 127.0.0.1 (loopback) is served, never dialled, so it is not here:
// a test that dials 127.0.0.1 must say which address is its Home Assistant.
func (p *Promise) AllowedDial(addr, haAddr string) bool {
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return false
	}
	for _, d := range p.Destinations {
		switch d.Kind {
		case DestPersonHA:
			if addr == haAddr {
				return true
			}
		case DestPrivate:
			if ip := net.ParseIP(strings.Trim(host, "[]")); homenet.IsHome(ip) && contains(d.Ports, port) {
				return true
			}
		case DestFixed, DestLocalSearch:
			for _, h := range d.Hosts {
				if strings.EqualFold(h, addr) {
					return true
				}
			}
		}
	}
	return false
}

// AllowedSSHDial is AllowedDial for the SSH client of the Full level: the same
// computer as the picked Home Assistant, on whatever port its SSH app has.
func (p *Promise) AllowedSSHDial(addr, haAddr string) bool {
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		return false
	}
	for _, d := range p.Destinations {
		if d.Kind == DestPersonSSH {
			if h, _, err := net.SplitHostPort(haAddr); err == nil && strings.EqualFold(h, host) {
				return true
			}
		}
	}
	return false
}

// AllowedName reports whether the program may ask the system's name lookup
// for name on its own: the standard names, and the names of the fixed
// destinations. A name the person typed or picked is not on this list (the
// caller knows it).
func (p *Promise) AllowedName(name string) bool {
	for _, d := range p.Destinations {
		if d.Kind == DestNameLookup && contains(d.Names, name) {
			return true
		}
		if d.Kind == DestFixed {
			for _, h := range d.Hosts {
				if strings.EqualFold(hostOf(h), name) {
					return true
				}
			}
		}
	}
	return false
}

// KnownHosts returns every host name that may appear in a web address written
// in the program's code: the fixed destinations, the loopback host, the pages
// opened in a browser and the hosts of the programs it hands over to.
func (p *Promise) KnownHosts() (connects, links map[string]bool) {
	connects, links = map[string]bool{}, map[string]bool{}
	for _, d := range p.Destinations {
		if d.Kind == DestFixed || d.Kind == DestLoopback || d.Kind == DestLocalSearch {
			for _, h := range d.Hosts {
				connects[strings.ToLower(hostOf(h))] = true
			}
		}
	}
	for _, l := range p.Links {
		for _, h := range l.Hosts {
			links[strings.ToLower(h)] = true
		}
	}
	for _, h := range p.HandedOver {
		for _, x := range h.Hosts {
			links[strings.ToLower(x)] = true
		}
	}
	return connects, links
}

// DestinationIDs, FileIDs and so on are helpers for the tests and the view.
func (p *Promise) FileByID(id string) (PromiseFile, bool) {
	for _, f := range p.Files {
		if f.ID == id {
			return f, true
		}
	}
	return PromiseFile{}, false
}

// SortedKinds returns the change kinds in a fixed order.
func (p *Promise) SortedKinds() []string {
	var ks []string
	for k := range p.ChangeKinds {
		ks = append(ks, k)
	}
	sort.Strings(ks)
	return ks
}
