package engine

import (
	"os"
	"path/filepath"
	"strings"

	"github.com/plainhome/ai-connector/catalog"
	"github.com/plainhome/ai-connector/internal/api"
	"github.com/plainhome/ai-connector/internal/assistants"
	"github.com/plainhome/ai-connector/internal/full"
)

// PromiseView is the page "What this program sends and stores": the lists of
// catalog/promise.json, with every path resolved for this computer from the
// same constants and folders the code writes to. lang picks the language of
// the measured facts (English when a language has none).
func (e *Engine) PromiseView(c *catalog.Catalog, lang string) api.PromiseView {
	p := c.Promise()
	goos := e.osName()
	e.mu.Lock()
	env := e.env
	e.mu.Unlock()
	r := promiseResolver{goos: goos, env: env, stateDir: e.opts.StateDir, saveDir: e.saveDir(), temp: os.TempDir()}
	if abs, err := filepath.Abs(r.stateDir); err == nil {
		r.stateDir = abs
	}
	out := api.PromiseView{System: goos}
	for _, d := range p.Destinations {
		out.Destinations = append(out.Destinations, api.PromiseItem{ID: d.ID, Hosts: append(append([]string(nil), d.Hosts...), d.Names...)})
	}
	for _, l := range p.Links {
		out.Links = append(out.Links, api.PromiseItem{ID: l.ID, Hosts: l.Hosts})
	}
	for _, h := range p.HandedOver {
		out.HandedOver = append(out.HandedOver, api.PromiseItem{ID: h.ID, Hosts: h.Hosts})
	}
	for _, f := range p.Files {
		out.Files = append(out.Files, api.PromiseFile{ID: f.ID, Group: f.Group, Secret: f.Secret, Paths: r.paths(f)})
	}
	for _, a := range p.Asks {
		out.Asks = append(out.Asks, api.PromiseAsk{ID: a.ID, Level: a.Level})
	}
	for _, k := range p.BrowserKeeps {
		out.Kept = append(out.Kept, api.PromiseKept{ID: k.ID, Store: k.Store, Names: k.Names})
	}
	out.Outside = p.OutsideControl
	w, ok := p.WebView[goos]
	if !ok {
		w = p.WebView["linux"]
	}
	texts := c.Texts(lang) // a missing or out-of-date text is English
	out.Window = api.PromiseWindow{Backend: w.Backend, Maker: w.Maker, Date: w.Date, Status: w.Status}
	for _, it := range w.Items {
		out.Window.Items = append(out.Window.Items, api.PromiseWindowItem{ID: it.ID, Host: it.Host, What: texts[catalog.WebViewItemKey(it.ID, "what")], Result: texts[catalog.WebViewItemKey(it.ID, "result")]})
	}
	if f, ok := p.FileByID("log"); ok {
		out.LogFile = r.inState(f.StateName)
	}
	return *out.Normalize()
}

// promiseResolver turns a file entry of the data into the paths this computer
// uses. Every name comes from the code (journal constants, the assistants
// package, the Full level's key names); the data only says which file it is.
type promiseResolver struct {
	goos     string
	env      assistants.Env
	stateDir string
	saveDir  string
	temp     string
}

// suffixPlaceholder stands, on the privacy page, for the name suffix a second
// Home Assistant on the same computer gets ("-cabin", "-2"): see suffix.go.
const suffixPlaceholder = "-<name>"

func (r promiseResolver) join(parts ...string) string {
	sep := "/"
	if r.goos == "windows" {
		sep = `\`
	}
	out := parts[0]
	for _, p := range parts[1:] {
		out = strings.TrimRight(out, `/\`) + sep + p
	}
	return out
}

func (r promiseResolver) inState(name string) string { return r.join(r.stateDir, name) }

func (r promiseResolver) home(parts ...string) string {
	return r.join(append([]string{r.env.Home}, parts...)...)
}

func (r promiseResolver) paths(f catalog.PromiseFile) []string {
	// Not made on this kind of computer: the data says so per system.
	if tpl, known := f.Paths[r.goos]; known && len(tpl) == 0 {
		return nil
	}
	switch f.ID {
	case "state", "journal", "log", "window_marker":
		return []string{r.inState(f.StateName)}
	case "webview_data": // a folder
		return []string{r.inState(f.StateName) + string(r.sepEnd())}
	case "instance":
		return []string{r.inState(f.StateName), r.inState("instance.lock")}
	case "imager_list":
		return []string{r.inState(listFileName)}
	case "assistant_settings":
		var out []string
		for _, a := range assistants.All(r.env) {
			if a.ConfigPath != "" {
				out = append(out, a.ConfigPath)
			}
		}
		return out
	case "assistant_copies":
		var out []string
		for _, a := range assistants.All(r.env) {
			if a.ConfigPath != "" {
				ext := filepath.Ext(a.ConfigPath)
				out = append(out, a.ConfigPath+".plainhome-ai-connector-<date>-<time>.bak", a.ConfigPath+".plainhome-ai-connector-previous-<date>-<time>"+ext)
			}
		}
		return out
	case "ssh_key":
		k, k2 := r.home(sshDirName, keyNames[0]), r.home(sshDirName, keyNames[0]+suffixPlaceholder)
		return []string{k, k + ".pub", k2, k2 + ".pub"}
	case "ssh_known_hosts":
		return []string{r.home(sshDirName, keyNames[0]+knownHostsSuffix), r.home(sshDirName, keyNames[0]+suffixPlaceholder+knownHostsSuffix)}
	case "ssh_helper_config":
		return []string{r.home(sshDirName, keyNames[0]+sshConfigSuffix), r.home(sshDirName, keyNames[0]+suffixPlaceholder+sshConfigSuffix)}
	case "profile":
		return []string{r.home(profileName)}
	case "profile_copies":
		return []string{r.home(profileName) + ".plainhome-ai-connector-<date>-<time>.bak"}
	case "workdir":
		return []string{r.home(workdirName) + string(r.sepEnd()), r.home(workdirName+suffixPlaceholder) + string(r.sepEnd())}
	case "folder_helpers":
		out := []string{}
		for _, dir := range []string{workdirName, workdirName + suffixPlaceholder} {
			if r.goos == "windows" {
				out = append(out, r.home(dir, full.HelperPS1Name))
			}
			out = append(out, r.home(dir, full.HelperWSName))
		}
		return out
	case "assistant_instructions", "assistant_instruction_copies":
		var out []string
		for _, id := range []string{assistants.ClaudeCode, assistants.Codex, assistants.Antigravity} {
			p := r.home(instructionRel(id)...)
			if f.ID == "assistant_instruction_copies" {
				p += ".plainhome-ai-connector-<date>-<time>.bak"
			}
			out = append(out, p)
		}
		return out
	case "backup_copy":
		return []string{r.join(r.saveDir, copyFileName+"<date>.tar")}
	case "report":
		return []string{r.join(r.saveDir, reportNamePrefix+"<date>-<time>.txt")}
	case "git_temp":
		return []string{r.join(r.temp, "plainhome-ai-connector-nohooks-<number>") + string(r.sepEnd())}
	}
	return nil
}

func (r promiseResolver) sepEnd() byte {
	if r.goos == "windows" {
		return '\\'
	}
	return '/'
}
