package engine

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/plainhome/ai-connector/internal/api"
	"github.com/plainhome/ai-connector/internal/ha"
	"github.com/plainhome/ai-connector/internal/homenet"
	"github.com/plainhome/ai-connector/internal/state"
)

// Discover returns what the injected discovery function finds, plus the
// standard names (find_names.go) when a resolver is injected. Neither runs
// when discovery is off (Options.Discover nil). A failed network search with
// nothing from the names is an error, as before.
func (e *Engine) Discover(ctx context.Context) (api.DiscoverResponse, error) {
	out, _, err := e.discover(ctx)
	return out, err
}

// discover is Discover that also says whether the network search failed while
// the standard names still gave something: the list is then partial.
func (e *Engine) discover(ctx context.Context) (out api.DiscoverResponse, partial bool, _ error) {
	out = api.DiscoverResponse{Instances: []api.Instance{}}
	if e.opts.Discover == nil {
		return out, false, nil
	}
	var named []namedInstance
	var wg sync.WaitGroup
	if e.opts.NameResolve != nil {
		wg.Add(1)
		go func() {
			defer wg.Done()
			named = e.discoverNames(ctx)
		}()
	}
	list, err := e.opts.Discover(ctx)
	wg.Wait()
	if err != nil && errors.Is(err, syscall.EHOSTUNREACH) && e.osName() != "darwin" {
		err = nil // only macOS reads this as "not allowed"; elsewhere it is an empty search, as before
	}
	partial = err != nil
	if err != nil && len(named) == 0 {
		if m := macLocalNetwork(e.osName(), err); m != nil {
			return out, true, m
		}
		return out, true, &Error{Key: keyDiscoverFailed, Status: http.StatusInternalServerError}
	}
	out.Instances = mergeInstances(e.declaredWhereSafe(ctx, list), named)
	e.opts.Trail.Detailf("search round: the network search announced %d, the standard names %d, listed %d", len(list), len(named), len(out.Instances))
	e.mu.Lock()
	for _, in := range out.Instances {
		e.foundKeys[hostPort(in.BaseURL)] = true
	}
	e.mu.Unlock()
	return *out.Normalize(), partial, nil
}

// connectBound limits the whole port search of Connect.
const connectBound = 20 * time.Second

// stepsAfterFind are reset when the user picks a different Home Assistant.
var stepsAfterFind = []api.StepID{api.StepSignin, api.StepCheck, api.StepBackup, api.StepAssistants, api.StepAccess, api.StepConnect, api.StepBackups, api.StepDone}

// Connect normalises what the user typed, probes exactly that address and
// stores it as the base URL. A different address than before resets the
// steps that belong to the old instance (the journal is kept).
func (e *Engine) Connect(ctx context.Context, raw string) (api.FindConnectResponse, error) {
	return e.ConnectFrom(ctx, raw, nil)
}

// ConnectFrom is Connect with the answer to "was this address picked from the
// found list?". fromFound true: guarded as soon as the name is known as found.
// false: the person typed it, so it is never restricted, it is stored as typed
// and its name stops being guarded. nil (an older caller that sent only the
// address): the name is guarded when it is known as found, the safe reading.
func (e *Engine) ConnectFrom(ctx context.Context, raw string, fromFound *bool) (api.FindConnectResponse, error) {
	typed := fromFound != nil && !*fromFound
	picked := fromFound != nil && *fromFound // a found card: always guarded and stored as found
	if e.isBusy() {
		return api.FindConnectResponse{}, errBusy()
	}
	cands, err := ha.Candidates(raw)
	if err != nil {
		return api.FindConnectResponse{}, &Error{Key: keyBadAddress, Status: http.StatusBadRequest}
	}
	// A Home Assistant the program found keeps to the home network from the
	// first probe on; a typed address does not. Hosts only join the guard, they
	// never leave it, so nothing that can still connect to an older one (its
	// sign-out below, an overlapping Connect) is left unguarded.
	e.mu.Lock()
	found := false
	var typedHosts []string // typed: the names whose probe (and only it) skips the guard
	for _, c := range cands {
		if typed {
			if u, err := url.Parse(c); err == nil {
				typedHosts = append(typedHosts, strings.ToLower(u.Hostname()))
			}
			continue
		}
		found = found || picked || e.foundKeys[hostPort(c)]
	}
	e.mu.Unlock()
	if found {
		e.markFound(cands[0])
	}
	// Each probe has its own timeout; this bounds the whole search.
	pctx, pcancel := context.WithTimeout(ctx, connectBound)
	var tp *typedProbe
	if typed {
		// the probe gets a transport of its own, closed when it ends on every path
		pctx = withTypedProbe(pctx, typedHosts)
		tp, _ = pctx.Value(typedProbeKey{}).(*typedProbe)
		if tp != nil {
			defer tp.end() // also on a panic; end is safe to call twice
		}
	}
	res, err := ha.FirstAccepted(pctx, cands, e.probe)
	pcancel()
	if tp != nil {
		tp.end()
	}
	if err != nil {
		switch {
		case errors.Is(err, ha.ErrNotHomeAssistant), errors.Is(err, ha.ErrTryHTTPS):
			return api.FindConnectResponse{}, mapErr(err)
		default:
			if m := macLocalNetwork(e.osName(), err); m != nil {
				return api.FindConnectResponse{}, m
			}
			if errors.Is(err, errOffNetwork) {
				return api.FindConnectResponse{}, &Error{Key: keyOffNetwork, Status: http.StatusBadGateway}
			}
			return api.FindConnectResponse{}, &Error{Key: keyUnreachable, Status: http.StatusBadGateway}
		}
	}
	out := api.FindConnectResponse{BaseURL: res.BaseURL, Onboarded: res.Onboarded}
	if !res.Onboarded {
		return out, nil
	}
	e.mu.Lock()
	found = !typed && (picked || e.foundKeys[hostPort(res.BaseURL)])
	e.mu.Unlock()
	// (a typed address leaves the guard below, in the same step as it is stored)
	how := howTyped
	if found {
		how = howFound
	}
	e.mu.Lock()
	if e.busy {
		e.mu.Unlock()
		return api.FindConnectResponse{}, errBusy()
	}
	var old homeAssistant
	d := e.store.Get()
	changed := d.BaseURL != res.BaseURL
	if changed {
		old, e.sess, e.facts = e.sess, nil, nil
		e.backup = api.BackupStatus{State: api.BackupIdle}
	}
	e.mu.Unlock()
	if old != nil {
		_ = old.Revoke(ctx)
		old.Close()
	}
	fromInstall := false
	if found {
		e.markFound(res.BaseURL)
	}
	if err := e.store.Update(func(d *state.Data) {
		fromInstall = api.StepID(d.Current) == api.StepInstall
		if changed {
			for _, s := range stepsAfterFind {
				delete(d.Steps, string(s))
			}
			d.Current = string(api.StepFind)
		}
		d.BaseURL = res.BaseURL
		d.BaseHow = how
		// a Home Assistant is chosen: the install lists of "already there" and
		// "seen being set up" have done their work
		d.InstallSeen, d.InstallSeenOK, d.InstallNew = nil, false, nil
		setStep(d, api.StepWelcome, api.StatusDone)
		if fromInstall {
			setStep(d, api.StepInstall, api.StatusDone) // connected from that page
		} else if !finished(stepStatus(*d, api.StepInstall)) {
			setStep(d, api.StepInstall, api.StatusSkipped)
		}
		setStep(d, api.StepFind, api.StatusDone)
	}); err != nil {
		return api.FindConnectResponse{}, e.fail(err)
	}
	if typed {
		// only the guard is released (foundHosts); foundKeys keeps the knowledge
		// that the name is in the found list, so a later pick of its card is
		// guarded and stored as found again
		e.mu.Lock()
		for _, c := range append(cands, res.BaseURL) {
			if u, err := url.Parse(c); err == nil {
				delete(e.foundHosts, strings.ToLower(u.Hostname()))
			}
		}
		e.mu.Unlock()
	}
	if fromInstall && !changed { // a changed address already moved on to Find
		e.mu.Lock()
		e.installConnected = true
		e.mu.Unlock()
	}
	e.notifyState()
	return out, nil
}

// uuidName is the name Home Assistant gives itself on the network,
// "<instance uuid>.local". It is never stored: it is not a name anyone chose.
var uuidName = regexp.MustCompile(`^[0-9a-f]{32}\.local$`)

// declaredWhereSafe settles the address a found instance is stored under, so
// that one Home Assistant gets one address, the same on every run. The address is
// the one the answer came from. Only when Home Assistant itself declares a host
// name for local use in its announcement (its internal or base URL) is that name
// stored instead, and only when, looked up just now, every answer is a home
// address and one of them is the address the answer came from. The target of its
// service record ("<uuid>.local") is never used. Rows that are one and the same
// Home Assistant (the same id in the announcement, or the same address) become
// one row, the lowest address first, so that which row stays does not depend on
// the order the answers came in.
func (e *Engine) declaredWhereSafe(ctx context.Context, list []api.Instance) []api.Instance {
	rows := append([]api.Instance(nil), list...)
	sort.SliceStable(rows, func(i, j int) bool { return rows[i].Addr < rows[j].Addr })
	var out []api.Instance
	seenID, seenAddr := map[string]bool{}, map[string]bool{}
	for _, in := range rows {
		if in.ID != "" && seenID[in.ID] {
			continue
		}
		key := in.Addr
		if key == "" {
			key = hostPort(in.BaseURL)
		}
		if seenAddr[key] {
			continue
		}
		seenID[in.ID], seenAddr[key] = in.ID != "", true
		out = append(out, in)
	}
	var wg sync.WaitGroup
	for i := range out {
		in := out[i]
		if in.Declared == "" || in.Declared == in.Host || uuidName.MatchString(in.Declared) || in.Addr == "" {
			continue
		}
		answerHost, answerPort, err := net.SplitHostPort(in.Addr)
		if err != nil {
			continue
		}
		answerIP := net.ParseIP(strings.Trim(answerHost, "[]"))
		u, err := url.Parse(in.BaseURL)
		if answerIP == nil || err != nil {
			continue
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			e.dials.addName(in.Declared)
			rctx, cancel := context.WithTimeout(ctx, nameTimeout)
			defer cancel()
			addrs, err := e.lookup(rctx, in.Declared)
			if err != nil || !homenet.All(addrs) || !homenet.Has(addrs, answerIP) {
				return
			}
			out[i].BaseURL = ha.Canonical(u.Scheme + "://" + net.JoinHostPort(in.Declared, answerPort))
		}()
	}
	wg.Wait()
	return out
}
