package engine

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/plainhome/ai-connector/internal/api"
	"github.com/plainhome/ai-connector/internal/assistants"
	"github.com/plainhome/ai-connector/internal/state"
)

const noteReplaced = "engine.note.replaced"

// Journal kinds of the Connect step.
const (
	kindToken    = "token"
	kindMcpEntry = "mcp_entry"
	kindMcpScope = "mcp_scope"
	kindExpose   = "expose"
)

// applyTimeout bounds one ConnectApply.
const applyTimeout = 20 * time.Minute // an app install pulls an image

// plannedChange is one announced change plus what doing it needs.
type plannedChange struct {
	change api.Change
	done   string // the past-tense text shown once the change succeeded (U3)
	run    func(ctx context.Context, a *applyRun) (journalID string, err error)
}

// applyRun holds what lives only for one ConnectApply call: the new token
// values (dropped when the call returns) and the outcome slice.
type applyRun struct {
	s       homeAssistant
	base    string
	tokens  map[string]string // assistant id -> new token; never stored elsewhere
	tokenAt map[string]int    // assistant id -> index of its token change
	tokenID map[string]string // assistant id -> refresh token id of the new token
	tokenJ  map[string]string // assistant id -> journal id of the new token
	// removedOld: an earlier token of this target was removed in this run, so a later failure leaves no working key
	removedOld map[string]bool
	// the mcp_server entry created in this run (deleted again if narrowing fails)
	createdEntry, createdEntryJ string
	createdAt                   int // index of the create change, -1 if none
	current                     int // index of the change being run
	planText                    []string
	results                     []api.AppliedChange
	emit                        func(i int)
	full                        *fullRun // the Full level's live values; nil for Control
}

// plan is the full decision for one ConnectRequest against current reality.
type plan struct {
	id        string
	base      string
	changes   []plannedChange
	verify    []string // every chosen assistant
	kept      map[string]bool
	byID      map[string]assistants.Assistant
	entryName string     // the server name of this run's entries: "homeassistant" plus the suffix
	suffix    string     // this Home Assistant's name suffix; stored by the apply, never by the plan
	location  string     // the location name the suffix was chosen with
	full      *fullSetup // what the Full rows decided; nil for Control
}

func uniqIDs[T ~string](in []T) []T {
	seen := map[T]bool{}
	var out []T
	for _, x := range in {
		if !seen[x] {
			seen[x] = true
			out = append(out, x)
		}
	}
	return out
}

// planID is a short hash over the canonical JSON of the changes: 24 lower-case
// hex characters, so it is never secret-shaped and stable for equal plans.
// Besides the changes it covers the whole request (G1): the requested
// assistants (one that needs no change is still verified and reported), the
// requested expose ids (the texts carry friendly names only), confirm_risky
// and replace_foreign, each sorted. plan_id itself is not hashed.
func planID(cs []api.Change, req api.ConnectRequest) string {
	if cs == nil {
		cs = []api.Change{}
	}
	sortedStr := func(in []string) []string {
		out := append([]string{}, in...)
		sort.Strings(out)
		return out
	}
	ids := func(in []api.AssistantID) []string {
		out := make([]string, len(in))
		for i, a := range in {
			out[i] = string(a)
		}
		return sortedStr(out)
	}
	level := req.Level
	if level == "" {
		level = api.LevelControl
	}
	b, _ := json.Marshal(struct {
		Changes        []api.Change `json:"changes"` // map keys are sorted by encoding/json
		Assistants     []string     `json:"assistants"`
		Expose         []string     `json:"expose"`
		ConfirmRisky   []string     `json:"confirm_risky"`
		ReplaceForeign []string     `json:"replace_foreign"`
		Level          string       `json:"level"`
		ConfirmFull    bool         `json:"confirm_full"`
	}{cs, ids(uniqIDs(req.Assistants)), sortedStr(uniqIDs(req.Expose)), sortedStr(uniqIDs(req.ConfirmRisky)), ids(uniqIDs(req.ReplaceForeign)), string(level), req.ConfirmFull})
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:12])
}

// pathStorable: the path, and the dated copy / sidecar names that will sit
// beside it, can be journalled.
func pathStorable(p string) bool {
	// the names internal/assistants gives the dated copy and the sidecar (M7)
	for _, v := range []string{p, p + ".plainhome-ai-connector-20261122-083000-2.bak", p + ".plainhome-ai-connector-previous-20261122-083000-2.json"} {
		if state.ContainsSecretShape(v) {
			return false
		}
	}
	return true
}

// buildPlan reads reality and decides. It changes nothing and stores nothing,
// not even the name suffix (the apply stores that). Every refusal happens
// here, before any change.
func (e *Engine) buildPlan(ctx context.Context, s homeAssistant, req api.ConnectRequest) (*plan, error) {
	d := e.store.Get()
	if d.BaseURL == "" {
		return nil, &Error{Key: keyNoAddress, Status: http.StatusConflict}
	}
	base := d.BaseURL
	mcpURL := base + "/api/mcp"
	origReq := req
	req.Assistants = uniqIDs(req.Assistants)
	req.Expose = uniqIDs(req.Expose)
	if len(req.Assistants) == 0 {
		return nil, &Error{Key: keyNoAssistant, Status: http.StatusBadRequest}
	}
	switch req.Level {
	case "", api.LevelControl:
	case api.LevelFull:
		// refused before anything is read for the Control rows (rulings 6)
		if err := e.fullAllowed(ctx, s, req); err != nil {
			return nil, err
		}
	default:
		return nil, errBadInput("level")
	}
	confirm := map[string]bool{}
	for _, c := range req.ConfirmRisky {
		confirm[c] = true
	}
	// replace_foreign is accepted and ignored: a connection that is not ours is
	// never replaced, ours is added beside it under its own name (design 5.18).
	location := ""
	e.mu.Lock()
	if e.facts != nil {
		location = e.facts.LocationName
	}
	e.mu.Unlock()
	suffix := planSuffix(d, base, location, e.itemTaken(base))
	entryName := assistants.ServerName + suffix
	p := &plan{base: base, kept: map[string]bool{}, byID: map[string]assistants.Assistant{}, entryName: entryName, suffix: suffix, location: location}
	// only what the program wrote for THIS Home Assistant is its own here (design 5.18)
	ownedEntries := ownedNames(d, base)

	// 1. assistants: available, storable, and foreign entries confirmed
	all := map[string]assistants.Assistant{}
	for _, a := range e.assistantList() {
		all[a.ID] = a
	}
	infos := map[string]entryInfo{}
	beside := map[string]bool{} // the file holds a plain "homeassistant" entry next to which ours is added
	for _, id := range req.Assistants {
		a, ok := all[string(id)]
		if !ok || !a.Supported || !a.Installed || a.ConfigPath == "" {
			return nil, &Error{Key: keyAssistantNotAvail, Detail: string(id), Status: http.StatusBadRequest}
		}
		if !pathStorable(a.ConfigPath) {
			return nil, &Error{Key: keyPathNotStorable, Detail: string(id), Status: http.StatusBadRequest}
		}
		info, err := e.files.InspectName(a, entryName)
		if err != nil {
			ee := mapErr(err)
			ee.Detail = string(id)
			return nil, ee
		}
		mine := ownedEntries[a.ConfigPath+"\x00"+entryName]
		if entryState(info, mine) == api.EntryForeign {
			// the chosen name was free when it was chosen; it is not ours now
			return nil, &Error{Key: assistants.KeyForeignEntry, Detail: string(id), Status: http.StatusBadRequest}
		}
		infos[a.ID] = info
		if suffix != "" {
			// "your connection that is already there stays": only true when this file has one
			plain, err := e.files.InspectName(a, assistants.ServerName)
			if err != nil {
				ee := mapErr(err)
				ee.Detail = string(id)
				return nil, ee
			}
			beside[a.ID] = plain.Present
		}
		p.byID[a.ID] = a
		p.verify = append(p.verify, a.ID)
	}

	// 2. exposure: every id still there; risky domains confirmed
	ents, err := s.Entities(ctx)
	if err != nil {
		return nil, err
	}
	byEnt := map[string]entity{}
	for _, en := range ents {
		byEnt[en.ID] = en
	}
	var newly []string
	for _, id := range req.Expose {
		en, ok := byEnt[id]
		if !ok {
			return nil, &Error{Key: keyEntityGone, Detail: id, Status: http.StatusConflict}
		}
		if en.Exposed {
			continue // already shared: left as it is, whatever its kind
		}
		if !PickerDomains[domainOf(id)] {
			// not offered by the picker: refused like an unknown entity
			return nil, &Error{Key: keyEntityGone, Detail: id, Status: http.StatusConflict}
		}
		if dom := domainOf(id); RiskyDomains[dom] && !confirm[dom] {
			return nil, &Error{Key: keyRiskyNotConfirmed, Detail: dom, Status: http.StatusBadRequest}
		}
		newly = append(newly, id)
	}
	sort.Strings(newly)
	names := map[string]string{}
	for _, id := range newly {
		names[id] = byEnt[id].Name
	}
	if len(newly) > 0 && !storable(e.newEntry(base, kindExpose, "conversation", plural("change.expose.done", len(newly)),
		exposeParams(newly, names), map[string]string{"entities": strings.Join(newly, ",")})) {
		return nil, errStateWriteNothing()
	}

	// 3. MCP entry and scope
	m, err := readMcp(ctx, s)
	if err != nil {
		return nil, err
	}
	switch {
	case m.several:
		return nil, &Error{Key: keyMcpSeveral, Status: http.StatusConflict}
	case m.entryID != "" && !m.known:
		return nil, &Error{Key: keyMcpUnreadable, Status: http.StatusBadGateway}
	}
	if m.entryID == "" {
		p.changes = append(p.changes, plannedChange{
			change: api.Change{Kind: api.ChangeMcpEntry, Target: "mcp_server", Text: "change.mcp_entry.plan", Params: map[string]string{}},
			done:   "change.mcp_entry.done",
			run:    e.runCreateMcp,
		})
		p.changes = append(p.changes, plannedChange{
			change: api.Change{Kind: api.ChangeMcpScope, Target: "mcp_server", Text: "change.mcp_scope.plan", Params: map[string]string{"from": "new"}},
			done:   "change.mcp_scope.done",
			run:    func(ctx context.Context, r *applyRun) (string, error) { return e.runNarrowMcp(ctx, r, false) },
		})
	} else if m.scope.kind() != "assist" {
		p.changes = append(p.changes, plannedChange{
			change: api.Change{Kind: api.ChangeMcpScope, Target: "mcp_server", Text: "change.mcp_scope.existing.plan", Params: map[string]string{"from": m.scope.kind()}},
			done:   "change.mcp_scope.existing.done",
			run:    func(ctx context.Context, r *applyRun) (string, error) { return e.runNarrowMcp(ctx, r, true) },
		})
	}
	if len(newly) > 0 {
		ids := newly
		p.changes = append(p.changes, plannedChange{
			change: api.Change{Kind: api.ChangeExpose, Target: "conversation", Text: plural("change.expose.plan", len(ids)),
				Params: exposeParams(ids, names)},
			done: plural("change.expose.done", len(ids)),
			run:  func(ctx context.Context, a *applyRun) (string, error) { return e.runExpose(ctx, a, ids, names) },
		})
	}

	// 4. per assistant: token and config file, unless what is there works
	tokens, err := s.ListTokens(ctx)
	if err != nil {
		return nil, err
	}
	for _, id := range p.verify {
		a := p.byID[id]
		info := infos[id]
		name := e.clientName(id)
		if !storable(e.newEntry(base, kindToken, id, "change.token.done", map[string]string{"name": name}, nil)) {
			return nil, errStateWriteNothing()
		}
		existing := ourTokens(tokens, name)
		mine := ownedEntries[a.ConfigPath+"\x00"+entryName]
		st := entryState(info, mine)
		keep, keepID, err := e.keepCheck(ctx, s, a, entryName, st, info, mcpURL, existing, m.entryID != "")
		if err != nil {
			return nil, err
		}
		if keep {
			p.kept[id] = true
			var extra []string
			for _, t := range existing {
				if t != keepID {
					extra = append(extra, t)
				}
			}
			if len(extra) > 0 {
				ex := extra
				p.changes = append(p.changes, plannedChange{
					change: api.Change{Kind: api.ChangeToken, Target: id, Text: plural("change.token.delete_extra.plan", len(ex)),
						Params: map[string]string{"assistant": displayName(id), "assistant_id": id, "name": name, "count": strconv.Itoa(len(ex))}},
					done: plural("change.token.delete_extra.done", len(ex)),
					run:  func(ctx context.Context, r *applyRun) (string, error) { return "", e.deleteOldTokens(ctx, r, ex) },
				})
			}
			continue
		}
		params := map[string]string{"assistant": displayName(id), "assistant_id": id, "name": name}
		text := "change.token.plan"
		switch {
		case len(existing) == 1:
			text = "change.token.replace.plan"
		case len(existing) > 1:
			text = "change.token.replace_many.plan.other" // only used for two or more
			params["count"] = strconv.Itoa(len(existing))
		}
		old, aid := existing, id
		p.changes = append(p.changes, plannedChange{
			change: api.Change{Kind: api.ChangeToken, Target: id, Text: text, Params: params},
			done:   "change.token.done",
			run: func(ctx context.Context, r *applyRun) (string, error) {
				return e.runToken(ctx, r, aid, name, old)
			},
		})
		ftext, fdone := "change.config_file.plan", "change.config_file.done"
		cparams := map[string]string{"assistant": displayName(id), "assistant_id": id, "file": a.ConfigPath, "app": appNameOf(id)}
		switch {
		case st == api.EntryOurs:
			ftext = "change.config_file.update.plan"
		case beside[id]:
			ftext, fdone = "change.config_file.add_beside.plan", "change.config_file.add_beside.done"
			cparams["name"], cparams["address"] = entryName, base
			if location != "" {
				cparams["location"] = location
			} else {
				ftext, fdone = "change.config_file.add_beside_noloc.plan", "change.config_file.add_beside_noloc.done"
			}
		}
		bes := beside[id]
		p.changes = append(p.changes, plannedChange{
			change: api.Change{Kind: api.ChangeConfigFile, Target: a.ConfigPath, Text: ftext, Params: cparams},
			done:   fdone,
			run: func(ctx context.Context, r *applyRun) (string, error) {
				return e.runConfig(ctx, r, a, st, entryName, location, mcpURL, bes)
			},
		})
	}
	if req.Level == api.LevelFull {
		rows, setup, err := e.buildFullPlan(ctx, s, d, base, req, tokens, suffix, location)
		if err != nil {
			return nil, err
		}
		p.changes = append(p.changes, rows...)
		p.full = setup
	} else if len(activeEntries(d, kindSSHKey))+len(activeEntries(d, kindSSHApp))+len(activeEntries(d, kindProfile)) > 0 {
		// Control after Full: the helper access of the earlier run stays in
		// place. One row says so; it changes nothing and journals nothing.
		p.changes = append(p.changes, plannedChange{
			change: api.Change{Kind: api.ChangeSSHKey, Target: "earlier", Text: "change.full_stays.plan", Params: map[string]string{}},
			done:   "change.full_stays.done",
			run:    func(context.Context, *applyRun) (string, error) { return "", nil },
		})
	}
	cs := make([]api.Change, len(p.changes))
	for i, c := range p.changes {
		cs[i] = c.change
	}
	p.id = planID(cs, origReq)
	return p, nil
}

// keepCheck decides whether the assistant's current setup stays: our entry
// with our URL, holding one of our tokens, which Home Assistant accepts now.
// Only a definite refusal (401/403) means "replace"; any other failure of the
// check fails the plan, so a passing network hiccup never deletes a working
// token.
func (e *Engine) keepCheck(ctx context.Context, s homeAssistant, a assistants.Assistant, entryName string, st api.EntryState,
	info entryInfo, mcpURL string, existing []string, mcpPresent bool) (bool, string, error) {
	if st != api.EntryOurs || info.URL != mcpURL || len(existing) == 0 || !mcpPresent {
		return false, "", nil
	}
	tok := readFileTokenNamed(a, entryName)
	iss := tokenIssuer(tok)
	if tok == "" || !contains(existing, iss) {
		return false, "", nil // the file holds no token of ours (hand-edited or rotated)
	}
	n, err := s.VerifyMCP(ctx, tok)
	tok = ""
	var ve *verifyError
	switch {
	case err == nil && n > 0:
		return true, iss, nil
	case errors.As(err, &ve) && ve.key == keyVerifyUnauthorized:
		return false, "", nil
	case err == nil:
		return false, "", &Error{Key: keyVerifyNoTools, Status: http.StatusBadGateway}
	}
	return false, "", &Error{Key: keyKeepCheckFailed, Detail: verifyKey(err), Status: http.StatusBadGateway}
}

func copyParams(m map[string]string) map[string]string {
	out := make(map[string]string, len(m))
	for k, v := range m {
		out[k] = v
	}
	return out
}

func contains(list []string, x string) bool {
	if x == "" {
		return false
	}
	for _, v := range list {
		if v == x {
			return true
		}
	}
	return false
}

func (e *Engine) connectPrecheck() (homeAssistant, error) {
	s, err := e.session()
	if err != nil {
		return nil, err
	}
	if !reachable(e.store.Get(), api.StepConnect) {
		return nil, errNotReachableAt(blockingStep(e.store.Get(), api.StepConnect))
	}
	return s, nil
}

// ConnectPlan returns exactly the changes ConnectApply would make now, and
// their plan_id.
func (e *Engine) ConnectPlan(ctx context.Context, req api.ConnectRequest) (api.PlanResponse, error) {
	s, err := e.connectPrecheck()
	if err != nil {
		return api.PlanResponse{}, err
	}
	p, err := e.buildPlan(ctx, s, req)
	if err != nil {
		return api.PlanResponse{}, e.fail(err)
	}
	out := api.PlanResponse{PlanID: p.id, Changes: []api.Change{}}
	for i, c := range p.changes {
		out.Changes = append(out.Changes, c.change)
		e.logRow("plan row", i, c.change.Kind, c.change.Text, c.change.Params, "")
	}
	return *out.Normalize(), nil
}

// ConnectApply recomputes the plan, refuses with engine.plan_changed if it is
// not the plan the user approved (req.PlanID), and performs it in order,
// stopping at the first failure. It blocks until done (it is not cut short
// by a cancelled request) and emits a "connect" event per change.
func (e *Engine) ConnectApply(ctx context.Context, req api.ConnectRequest) (api.ConnectResult, error) {
	s, err := e.connectPrecheck()
	if err != nil {
		return api.ConnectResult{}, err
	}
	if err := e.beginLong(); err != nil {
		return api.ConnectResult{}, err
	}
	var res api.ConnectResult
	func() {
		defer e.endLong()
		lctx, cancel := e.longCtx(ctx, applyTimeout)
		defer cancel()
		res, err = e.applyLocked(lctx, s, req)
	}()
	e.notifyState()
	return res, err
}

func (e *Engine) applyLocked(ctx context.Context, s homeAssistant, req api.ConnectRequest) (api.ConnectResult, error) {
	p, err := e.buildPlan(ctx, s, req)
	if err != nil {
		return api.ConnectResult{}, e.fail(err)
	}
	if req.PlanID == "" || req.PlanID != p.id {
		return api.ConnectResult{}, &Error{Key: keyPlanChanged, Status: http.StatusConflict}
	}
	// the suffix is stored when it is first used, before any item is written with it
	if err := e.applySuffix(p.base, p.location, p.suffix, e.itemTaken(p.base)); err != nil {
		return api.ConnectResult{}, e.fail(err)
	}
	r := &applyRun{s: s, base: p.base, tokens: map[string]string{}, tokenAt: map[string]int{},
		tokenID: map[string]string{}, tokenJ: map[string]string{}, removedOld: map[string]bool{}, createdAt: -1}
	if p.full != nil {
		r.full = p.full.run()
		defer r.full.drop()
	}
	defer clear(r.tokens)
	r.results = make([]api.AppliedChange, len(p.changes))
	r.planText = make([]string, len(p.changes))
	for i, c := range p.changes {
		r.results[i] = api.AppliedChange{Change: c.change}
		r.results[i].Params = copyParams(c.change.Params)
		r.planText[i] = c.change.Text
	}
	r.emit = func(i int) { e.notify("connect", api.ConnectEvent{Index: i, Change: r.results[i]}) }
	failed := false
	for i, c := range p.changes {
		if failed {
			r.results[i].Error = keyNotAttempted
			e.logRow("apply row", i, c.change.Kind, c.change.Text, c.change.Params, "not attempted")
			r.emit(i)
			continue
		}
		if c.change.Kind == api.ChangeToken {
			r.tokenAt[c.change.Target] = i
		}
		r.current = i
		started := time.Now()
		jid, err := c.run(ctx, r)
		if err != nil {
			ee := e.fail(err)
			r.results[i].OK, r.results[i].Error = false, ee.Key
			failed = true
			e.logRow("apply row", i, c.change.Kind, c.change.Text, c.change.Params, fmt.Sprintf("failed: %s in %d ms", ee.Key, time.Since(started).Milliseconds()))
		} else {
			e.logRow("apply row", i, c.change.Kind, c.change.Text, c.change.Params, fmt.Sprintf("ok in %d ms", time.Since(started).Milliseconds()))
			r.results[i].OK = true
			if c.done != "" {
				r.results[i].Text = c.done // a done row says what happened (U3)
			}
			if jid != "" {
				r.results[i].JournalID = jid
				if c.change.Kind == api.ChangeConfigFile {
					e.adoptEntryText(&r.results[i], jid)
				}
			}
		}
		r.emit(i)
	}

	// a new apply is a new connection: the note that an assistant was tried ends
	if len(p.verify) > 0 {
		ended := make([]string, len(p.verify))
		copy(ended, p.verify)
		_ = e.store.Update(func(d *state.Data) { clearTriedIn(d, ended...) })
	}
	// verify every chosen assistant with the token its file now holds
	res := api.ConnectResult{Changes: r.results, Verify: map[string]api.VerifyResult{}}
	allOK := !failed
	for _, id := range p.verify {
		tok := r.tokens[id]
		if tok == "" && p.kept[id] {
			tok = readFileTokenNamed(p.byID[id], p.entryName)
		}
		if tok == "" {
			res.Verify[id] = api.VerifyResult{OK: false, Error: keyNotAttempted}
			allOK = false
			continue
		}
		n, verr := s.VerifyMCP(ctx, tok)
		tok = ""
		if verr != nil || n == 0 {
			k := keyVerifyNoTools
			if verr != nil {
				k = verifyKey(verr)
			}
			res.Verify[id] = api.VerifyResult{OK: false, Error: k}
			allOK = false
			continue
		}
		res.Verify[id] = api.VerifyResult{OK: true, Tools: n}
	}
	if allOK {
		_ = e.setStepIf(p.base, api.StepConnect, api.StatusDone)
	}
	return *res.Normalize(), nil
}

// adoptEntryText makes the result row of a settings-file change say what the
// journal entry says (the recap on the Connect and Done pages reads the
// entry): one source for both, so the two never word the same change
// differently.
func (e *Engine) adoptEntryText(row *api.AppliedChange, jid string) {
	for _, j := range e.store.Get().Journal {
		if j.ID != jid {
			continue
		}
		row.Text = j.Text
		for k, v := range j.Params {
			if row.Params == nil {
				row.Params = map[string]string{}
			}
			row.Params[k] = v
		}
		return
	}
}

// ---------------------------------------------------------------- the changes

func (e *Engine) runCreateMcp(ctx context.Context, r *applyRun) (string, error) {
	id, err := r.s.CreateMcpEntry(ctx)
	if err != nil {
		return "", err
	}
	jid, err := e.appendEntry(e.newEntry(r.base, kindMcpEntry, "mcp_server", "change.mcp_entry.done", nil,
		map[string]string{"entry_id": id}), nil)
	if err != nil {
		cctx, cancel := compCtx(ctx)
		defer cancel()
		if derr := r.s.DeleteMcpEntry(cctx, id); derr != nil {
			return "", errComp(keyCompMcpEntry)
		}
		return "", errStateWriteReverted()
	}
	r.createdEntry, r.createdEntryJ = id, jid
	r.createdAt = r.current
	return jid, nil
}

// runNarrowMcp limits the entry to Assist. If that fails and the entry was
// created in this run, the entry is deleted again: a broad entry never stays
// switched on.
func (e *Engine) runNarrowMcp(ctx context.Context, r *applyRun, existed bool) (string, error) {
	fail := func(cause error) (string, error) {
		if r.createdEntry != "" {
			cctx, cancel := compCtx(ctx)
			defer cancel()
			if derr := r.s.DeleteMcpEntry(cctx, r.createdEntry); derr != nil {
				return "", errComp(keyCompMcpNarrow)
			}
			_ = e.markUndone(r.createdEntryJ, "")
			r.createdEntry = ""
			// the "switched on" row is no longer true (M3)
			if i := r.createdAt; i >= 0 && i < len(r.results) {
				r.results[i].OK, r.results[i].Error = false, keyMcpRemovedAgain
				r.results[i].Text = r.planText[i]
				r.emit(i)
			}
		}
		return "", cause
	}
	cannot := &Error{Key: keyMcpCannotNarrowNew, Status: http.StatusBadGateway}
	if existed {
		cannot = &Error{Key: keyMcpCannotNarrowExisting, Status: http.StatusBadGateway}
	}
	m, err := readMcp(ctx, r.s)
	if err != nil {
		return fail(err)
	}
	if m.entryID == "" || !m.known || m.several {
		return fail(cannot)
	}
	prev := m.scope
	if prev.kind() == "assist" {
		return "", nil
	}
	if err := r.s.SetMcpScope(ctx, m.entryID, assistOnly(prev)); err != nil {
		if errors.Is(err, errCannotNarrow) {
			return fail(cannot)
		}
		return fail(err)
	}
	after, err := r.s.ReadMcpScope(ctx, m.entryID)
	if err != nil || after.kind() != "assist" {
		return fail(cannot)
	}
	text := "change.mcp_scope.done"
	if existed {
		text = "change.mcp_scope.existing.done"
	}
	undo := map[string]string{
		"entry_id": m.entryID, "all_llm_apis": boolStr(prev.AllAPIs), "llm_hass_api": strings.Join(prev.APIs, ","),
		"require_admin": boolStr(prev.RequireAdmin), "read_only": boolStr(prev.ReadOnly), "has_read_only": boolStr(prev.HasReadOnly),
	}
	jid, err := e.appendEntry(e.newEntry(r.base, kindMcpScope, "mcp_server", text, map[string]string{"from": prev.kind()}, undo), nil)
	if err != nil {
		if r.createdEntry != "" {
			return fail(errStateWriteReverted()) // the new entry goes away entirely
		}
		cctx, cancel := compCtx(ctx)
		defer cancel()
		if rerr := r.s.SetMcpScope(cctx, m.entryID, prev); rerr != nil {
			return "", errComp(keyCompMcpScope)
		}
		return "", errStateWriteReverted()
	}
	return jid, nil
}

// exposeParams: the count and the friendly names, one per line, sorted (U1).
func exposeParams(ids []string, names map[string]string) map[string]string {
	ns := make([]string, 0, len(ids))
	for _, id := range ids {
		n := names[id]
		if n == "" {
			n = id
		}
		ns = append(ns, n)
	}
	sort.Strings(ns)
	return map[string]string{"count": strconv.Itoa(len(ids)), "names": strings.Join(ns, "\n")}
}

func (e *Engine) runExpose(ctx context.Context, r *applyRun, ids []string, names map[string]string) (string, error) {
	if err := r.s.SetExposed(ctx, ids, true); err != nil {
		return "", err
	}
	jid, err := e.appendEntry(e.newEntry(r.base, kindExpose, "conversation", plural("change.expose.done", len(ids)),
		exposeParams(ids, names),
		map[string]string{"entities": strings.Join(ids, ","), "previous": "false"}), nil)
	if err != nil {
		cctx, cancel := compCtx(ctx)
		defer cancel()
		if rerr := r.s.SetExposed(cctx, ids, false); rerr != nil {
			return "", errComp(keyCompExpose)
		}
		return "", errStateWriteReverted()
	}
	return jid, nil
}

// deleteOldTokens deletes tokens of ours and marks their journal entries
// as replaced, in one update after each delete.
func (e *Engine) deleteOldTokens(ctx context.Context, r *applyRun, old []string) error {
	for _, t := range old {
		if err := r.s.DeleteToken(ctx, t); err != nil {
			return err
		}
		tid := t
		_ = e.store.Update(func(d *state.Data) {
			for i := range d.Journal {
				j := &d.Journal[i]
				if j.Kind == kindToken && !j.Undone && j.Undo["refresh_token_id"] == tid {
					markIn(d, j.ID, noteReplaced)
				}
			}
		})
	}
	return nil
}

// runToken deletes our old tokens for the assistant, creates a new one and
// journals it at once (by its refresh-token id), so no live token exists
// that undo does not know. The value stays in r.tokens for the config write
// and verify only.
func (e *Engine) runToken(ctx context.Context, r *applyRun, id, name string, old []string) (string, error) {
	return e.makeToken(ctx, r, id, name, old,
		map[string]string{"assistant": displayName(id), "assistant_id": id, "name": name})
}

// makeToken is runToken for any target (an assistant id, or "shell" for the
// terminal's token of the Full level); params are the journal entry's.
func (e *Engine) makeToken(ctx context.Context, r *applyRun, id, name string, old []string, params map[string]string) (string, error) {
	if err := e.deleteOldTokens(ctx, r, old); err != nil {
		if ctx.Err() != nil {
			return "", err
		}
		// a lost connection or an ended sign-in keeps its own message; a plain
		// refusal says where to delete the token by hand
		switch ee := mapErr(err); ee.Key {
		case keySessionExpired, keyConnectionLost, keyMacLocalNetwork, keyOffNetwork:
			return "", ee
		}
		return "", &Error{Key: keyTokenDeleteRefused, Status: http.StatusBadGateway, Params: map[string]string{"name": name}}
	}
	if len(old) > 0 {
		r.removedOld[id] = true
	}
	tok, err := r.s.CreateToken(ctx, name, tokenLifespanDays)
	if err != nil {
		if id == shellTarget && len(old) > 0 && ctx.Err() == nil {
			// the earlier key is already removed: whatever went wrong (a lost connection
			// or an ended sign-in too), the message says the shortcut waits for this step
			return "", &Error{Key: keyTokenFailedGone, Status: http.StatusBadGateway}
		}
		return "", err
	}
	tid := tokenIssuer(tok)
	if tid == "" {
		if list, lerr := r.s.ListTokens(ctx); lerr == nil {
			if ids := ourTokens(list, name); len(ids) == 1 {
				tid = ids[0]
			}
		}
	}
	if tid == "" {
		// a token we cannot name cannot be undone: delete every token with
		// our name for this assistant (old ones were deleted above) (M4)
		tok = ""
		cctx, cancel := compCtx(ctx)
		defer cancel()
		list, lerr := r.s.ListTokens(cctx)
		if lerr != nil {
			return "", errComp(keyCompToken)
		}
		for _, t := range ourTokens(list, name) {
			if derr := r.s.DeleteToken(cctx, t); derr != nil {
				return "", errComp(keyCompToken)
			}
		}
		return "", &Error{Key: keyTokenUnrecorded, Status: http.StatusBadGateway}
	}
	text := "change.token.done"
	if id == shellTarget {
		text = "change.token.shell.done"
	}
	jid, err := e.appendEntry(e.newEntry(r.base, kindToken, id, text, params,
		map[string]string{"refresh_token_id": tid}), nil)
	if err != nil {
		cctx, cancel := compCtx(ctx)
		defer cancel()
		if derr := r.s.DeleteToken(cctx, tid); derr != nil {
			return "", errComp(keyCompToken)
		}
		return "", errStateWriteReverted()
	}
	r.tokens[id], r.tokenID[id], r.tokenJ[id] = tok, tid, jid
	return jid, nil
}

// rollbackToken deletes the token made in this run for assistant id, and only
// then marks its journal entry undone. A failed delete leaves the entry
// active so a later undo retries it.
func (e *Engine) rollbackToken(ctx context.Context, r *applyRun, id string) {
	tid, jid := r.tokenID[id], r.tokenJ[id]
	delete(r.tokens, id)
	key := keyTokenRolledBack
	cctx, cancel := compCtx(ctx)
	defer cancel()
	if err := r.s.DeleteToken(cctx, tid); err != nil {
		key = keyCompToken
	} else if err := e.markUndone(jid, ""); err != nil {
		key = keyStateStale
	}
	if i, ok := r.tokenAt[id]; ok {
		r.results[i].OK, r.results[i].Error = false, key
		r.results[i].Text = r.planText[i]
		r.emit(i)
	}
}

// runConfig writes the assistant's entry with the new token and journals the
// write. On a write failure the new token is rolled back; if the journal
// append fails after the write, the write is undone too.
func (e *Engine) runConfig(ctx context.Context, r *applyRun, a assistants.Assistant, st api.EntryState, entryName, location, mcpURL string, beside bool) (string, error) {
	tok := r.tokens[a.ID]
	if tok == "" {
		return "", &Error{Key: keyNotAttempted, Status: http.StatusInternalServerError}
	}
	opts := writeOptions{Now: e.now()}
	if st == api.EntryOurs {
		// only ever our own entry for THIS Home Assistant is overwritten: the journal
		// must say so for this file, this name and this address (design 5.18)
		if !ownedNames(e.store.Get(), r.base)[a.ConfigPath+"\x00"+entryName] {
			e.rollbackToken(ctx, r, a.ID)
			return "", &Error{Key: assistants.KeyForeignEntry, Detail: a.ID, Status: http.StatusConflict}
		}
		opts.Replace = true
	}
	entry := assistants.Entry{URL: mcpURL, Token: tok}
	if entryName != assistants.ServerName {
		entry.Name = entryName
	}
	wr, err := e.files.Write(a, entry, opts)
	if err != nil {
		e.rollbackToken(ctx, r, a.ID)
		return "", err
	}
	jid, jerr := e.journalConfig(r.base, a, wr, mcpURL, entryName, location, beside)
	if jerr != nil {
		if _, rerr := e.files.Remove(a, removeOptions{Name: entry.Name, DropContainer: wr.CreatedContainer, RestoreFrom: wr.PreviousPath, Now: e.now()}); rerr != nil {
			return "", errComp(keyCompConfig)
		}
		e.rollbackToken(ctx, r, a.ID)
		return "", errStateWriteReverted()
	}
	info, err := e.files.InspectName(a, entryName)
	if err != nil || !info.Present || info.URL != mcpURL {
		// journalled (undo knows the write), token kept with it
		return jid, &Error{Key: keyConfigNotConfirm, Detail: a.ID, Status: http.StatusInternalServerError}
	}
	return jid, nil
}

// journalConfig journals a config write. An earlier, still active write of
// the same file holds what the file was before we first touched it: the new
// entry inherits that, and the earlier one is marked superseded, in the same
// update.
func (e *Engine) journalConfig(base string, a assistants.Assistant, wr writeResult, mcpURL, entryName, location string, beside bool) (string, error) {
	path := wr.Path
	if path == "" {
		path = a.ConfigPath
	}
	d := e.store.Get()
	created, container, previous := wr.Created, wr.CreatedContainer, wr.PreviousPath
	for _, j := range d.Journal {
		if j.Kind != kindConfigFile || j.Undone || j.Undo["path"] != path || j.Undo["superseded"] == "true" || entryNameOf(j.Undo) != entryName || j.Undo["base_url"] != base {
			continue
		}
		created = j.Undo["created"] == "true"
		container = j.Undo["created_container"] == "true"
		if j.Undo["previous_path"] != "" {
			previous = j.Undo["previous_path"]
		}
	}
	params := map[string]string{"assistant": displayName(a.ID), "assistant_id": a.ID, "file": path}
	if wr.BackupPath != "" {
		params["backup_file"] = wr.BackupPath
	}
	text := "change.config_file.done"
	if entryName != assistants.ServerName && beside {
		text = "change.config_file.add_beside.done"
		params["name"] = entryName
		if location != "" {
			params["location"] = location
		} else {
			text = "change.config_file.add_beside_noloc.done"
		}
	}
	if previous != "" {
		params["previous_file"] = previous // also when inherited from an earlier write (m2)
	}
	en := e.newEntry(base, kindConfigFile, path, text, params, map[string]string{
		"assistant": a.ID, "path": path, "url": mcpURL, "created": boolStr(created),
		"created_container": boolStr(container), "previous_path": previous,
		"token_fp":   wr.TokenFingerprint, // undo leaves an entry whose token was changed by hand (G2)
		"entry_name": entryName,
	})
	return e.appendEntry(en, func(d *state.Data) {
		for i := range d.Journal {
			j := &d.Journal[i]
			if j.Kind == kindConfigFile && !j.Undone && j.Undo["path"] == path && entryNameOf(j.Undo) == entryName && j.Undo["base_url"] == base && j.Undo["superseded"] != "true" && j.ID != d.Journal[len(d.Journal)-1].ID {
				j.Undo["superseded"] = "true"
			}
		}
	})
}

// verifyKey maps a verify failure to a text key.
func verifyKey(err error) string {
	var ve *verifyError
	if errors.As(err, &ve) {
		return ve.key
	}
	return keyVerifyFailed
}

type verifyError struct{ key string }

func (v *verifyError) Error() string { return v.key }

// logRow writes one row of a plan or of an apply to the detailed trail: its
// kind, its text key and its outcome. The names of the things shared are written
// for the sharing row (names of devices are allowed in the trail), and nothing of
// any other row's target or parameters: a key, a login or a file of the person's.
func (e *Engine) logRow(what string, i int, kind api.ChangeKind, text string, params map[string]string, outcome string) {
	if !e.opts.Trail.Detailed() {
		return
	}
	t := ""
	if kind == api.ChangeExpose {
		t = " names=" + strings.ReplaceAll(params["names"], "\n", ", ")
	}
	if outcome != "" {
		outcome = " " + outcome
	}
	e.opts.Trail.Detailf("%s %d: kind=%s text=%s%s%s", what, i+1, kind, text, t, outcome)
}
