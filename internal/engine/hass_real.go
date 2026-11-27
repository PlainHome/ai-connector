package engine

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"time"

	"github.com/plainhome/ai-connector/internal/ha"
	"github.com/plainhome/ai-connector/internal/haws"
)

// realHA speaks to Home Assistant through one *ha.Session. Message shapes
// follow the M0 proofs (p1, p2, p2 scope, p6) and probes against 2026.11.2;
// see task-B1-report.md. Commands that create something (a token, an entry,
// a backup) go through Session.WSCall or REST, which send exactly once.
type realHA struct {
	s      *ha.Session
	client *http.Client // the engine's recording client, for the MCP verify
}

func (h *realHA) ws(ctx context.Context, msg map[string]any, out any) error {
	raw, err := h.s.WSCall(ctx, msg)
	if err != nil {
		return wsErr(fmt.Sprint(msg["type"]), err)
	}
	if out != nil {
		if err := json.Unmarshal(raw, out); err != nil {
			return &haCallErr{call: fmt.Sprint(msg["type"]), err: errors.New("bad reply")}
		}
	}
	return nil
}

// wsErr labels a websocket call's failure: Home Assistant's own answer
// (*haws.Error) and session errors stay as they are; anything else (the
// connection dropped or closed, a timeout) is a lostError.
func wsErr(call string, err error) error {
	var he *haws.Error
	switch {
	case errors.As(err, &he), errors.Is(err, ha.ErrSessionExpired), errors.Is(err, ha.ErrSessionClosed),
		errors.Is(err, context.Canceled):
		return &haCallErr{call: call, err: err}
	}
	return &lostError{call: call}
}

func (h *realHA) rest(ctx context.Context, method, path string, body, out any) (int, error) {
	st, err := h.s.REST(ctx, method, path, body, out)
	if err != nil && st == 0 && !errors.Is(err, ha.ErrSessionExpired) && !errors.Is(err, ha.ErrSessionClosed) &&
		!errors.Is(err, context.Canceled) {
		return st, &lostError{call: method + " " + path}
	}
	return st, err
}

func (h *realHA) BaseURL() string { return h.s.BaseURL() }

func (h *realHA) Facts(ctx context.Context) (ha.Facts, error) { return ha.ReadFacts(ctx, h.s) }

func (h *realHA) ListTokens(ctx context.Context) ([]tokenInfo, error) {
	var list []struct {
		ID         string  `json:"id"`
		ClientName *string `json:"client_name"`
		Type       string  `json:"type"`
	}
	if err := h.ws(ctx, map[string]any{"type": "auth/refresh_tokens"}, &list); err != nil {
		return nil, err
	}
	out := make([]tokenInfo, 0, len(list))
	for _, t := range list {
		cn := ""
		if t.ClientName != nil {
			cn = *t.ClientName
		}
		out = append(out, tokenInfo{ID: t.ID, ClientName: cn, Type: t.Type})
	}
	return out, nil
}

func (h *realHA) CreateToken(ctx context.Context, name string, days int) (string, error) {
	var tok string
	err := h.ws(ctx, map[string]any{"type": "auth/long_lived_access_token", "client_name": name, "lifespan": days}, &tok)
	if err == nil && tok == "" {
		err = &haCallErr{call: "auth/long_lived_access_token", err: errors.New("empty reply")}
	}
	return tok, err
}

func (h *realHA) DeleteToken(ctx context.Context, id string) error {
	return h.ws(ctx, map[string]any{"type": "auth/delete_refresh_token", "refresh_token_id": id}, nil)
}

// --- mcp_server

func (h *realHA) McpEntries(ctx context.Context) ([]string, error) {
	var list []struct {
		EntryID string `json:"entry_id"`
	}
	if err := h.ws(ctx, map[string]any{"type": "config_entries/get", "domain": "mcp_server"}, &list); err != nil {
		return nil, err
	}
	var ids []string
	for _, e := range list {
		ids = append(ids, e.EntryID)
	}
	return ids, nil
}

type flowStep struct {
	Type       string           `json:"type"`
	FlowID     string           `json:"flow_id"`
	DataSchema []map[string]any `json:"data_schema"`
	Errors     map[string]any   `json:"errors"`
	Result     struct {
		EntryID string `json:"entry_id"`
	} `json:"result"`
}

const (
	flowPath    = "/api/config/config_entries/flow"
	optionsPath = "/api/config/config_entries/options/flow"
)

func (h *realHA) CreateMcpEntry(ctx context.Context) (string, error) {
	var st flowStep
	if _, err := h.rest(ctx, "POST", flowPath, map[string]any{"handler": "mcp_server"}, &st); err != nil {
		return "", err
	}
	for i := 0; i < 5 && st.Type == "form"; i++ {
		input := map[string]any{}
		for _, f := range st.DataSchema {
			if d, ok := f["default"]; ok {
				input[fmt.Sprint(f["name"])] = d
			}
		}
		id := st.FlowID
		st = flowStep{}
		if _, err := h.rest(ctx, "POST", flowPath+"/"+id, input, &st); err != nil {
			return "", err
		}
	}
	if st.Type != "create_entry" || st.Result.EntryID == "" {
		return "", &haCallErr{call: "mcp_server config flow", err: fmt.Errorf("ended in %q", st.Type)}
	}
	return st.Result.EntryID, nil
}

func (h *realHA) DeleteMcpEntry(ctx context.Context, id string) error {
	_, err := h.rest(ctx, "DELETE", "/api/config/config_entries/entry/"+id, nil, nil)
	return err
}

func schemaField(schema []map[string]any, name string) map[string]any {
	for _, f := range schema {
		if f["name"] == name {
			return f
		}
	}
	return nil
}

func selectOptions(f map[string]any) []string {
	sel, _ := f["selector"].(map[string]any)
	var out []string
	for _, cfg := range sel {
		cm, _ := cfg.(map[string]any)
		ol, _ := cm["options"].([]any)
		for _, o := range ol {
			if om, ok := o.(map[string]any); ok {
				out = append(out, fmt.Sprint(om["value"]))
			} else {
				out = append(out, fmt.Sprint(o))
			}
		}
	}
	return out
}

func boolDefault(f map[string]any, def bool) bool {
	if f == nil {
		return def
	}
	if b, ok := f["default"].(bool); ok {
		return b
	}
	return def
}

func (h *realHA) openOptions(ctx context.Context, id string) (flowStep, error) {
	var st flowStep
	code, err := h.rest(ctx, "POST", optionsPath, map[string]any{"handler": id}, &st)
	if err != nil {
		if code == http.StatusNotFound || code == http.StatusBadRequest || code == http.StatusMethodNotAllowed {
			return st, errCannotNarrow
		}
		return st, err
	}
	return st, nil
}

func (h *realHA) abortOptions(id string) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	_, _ = h.rest(ctx, "DELETE", optionsPath+"/"+id, nil, nil)
}

// ReadMcpScope opens the entry's options flow, reads the current values from
// the form defaults (Home Assistant pre-fills them; 2026.11.2) and aborts the
// flow.
func (h *realHA) ReadMcpScope(ctx context.Context, id string) (mcpScope, error) {
	st, err := h.openOptions(ctx, id)
	if err != nil {
		return mcpScope{}, err
	}
	if st.FlowID != "" {
		defer h.abortOptions(st.FlowID)
	}
	if st.Type != "form" || schemaField(st.DataSchema, "all_llm_apis") == nil {
		return mcpScope{}, errCannotNarrow
	}
	sc := mcpScope{
		AllAPIs:      boolDefault(schemaField(st.DataSchema, "all_llm_apis"), true),
		RequireAdmin: boolDefault(schemaField(st.DataSchema, "require_admin"), true),
	}
	if f := schemaField(st.DataSchema, "read_only"); f != nil {
		sc.HasReadOnly, sc.ReadOnly = true, boolDefault(f, false)
	}
	if f := schemaField(st.DataSchema, "llm_hass_api"); f != nil {
		if l, ok := f["default"].([]any); ok {
			for _, v := range l {
				sc.APIs = append(sc.APIs, fmt.Sprint(v))
			}
		}
	}
	sort.Strings(sc.APIs)
	return sc, nil
}

// SetMcpScope submits the options flow with s (as the scope proof does: up
// to four form steps, because older versions show llm_hass_api only after
// all_llm_apis is switched off).
func (h *realHA) SetMcpScope(ctx context.Context, id string, s mcpScope) error {
	st, err := h.openOptions(ctx, id)
	if err != nil {
		return err
	}
	finished := false
	defer func() {
		if !finished && st.FlowID != "" {
			h.abortOptions(st.FlowID)
		}
	}()
	sawAPIs := false
	for i := 0; i < 4 && st.Type == "form"; i++ {
		in := map[string]any{"all_llm_apis": s.AllAPIs, "require_admin": s.RequireAdmin}
		if f := schemaField(st.DataSchema, "llm_hass_api"); f != nil {
			sawAPIs = true
			if !s.AllAPIs {
				opts := selectOptions(f)
				for _, a := range s.APIs {
					if !contains(opts, a) {
						return errCannotNarrow
					}
				}
			}
			apis := s.APIs
			if apis == nil {
				apis = []string{}
			}
			in["llm_hass_api"] = apis
		}
		if schemaField(st.DataSchema, "read_only") != nil && s.HasReadOnly {
			in["read_only"] = s.ReadOnly
		}
		fid := st.FlowID
		st = flowStep{}
		if _, err := h.rest(ctx, "POST", optionsPath+"/"+fid, in, &st); err != nil {
			finished = true // the flow is gone or broken; nothing to abort
			return err
		}
		if st.FlowID == "" {
			st.FlowID = fid
		}
		if len(st.Errors) > 0 {
			return &haCallErr{call: "mcp_server options flow", err: errors.New("form errors")}
		}
	}
	if st.Type != "create_entry" {
		return &haCallErr{call: "mcp_server options flow", err: fmt.Errorf("ended in %q", st.Type)}
	}
	finished = true
	if !s.AllAPIs && !sawAPIs {
		return errCannotNarrow
	}
	return nil
}

// --- exposure

func (h *realHA) Entities(ctx context.Context) ([]entity, error) {
	var states []struct {
		EntityID   string         `json:"entity_id"`
		Attributes map[string]any `json:"attributes"`
	}
	if err := h.ws(ctx, map[string]any{"type": "get_states"}, &states); err != nil {
		return nil, err
	}
	var reg []struct {
		EntityID     string  `json:"entity_id"`
		Name         *string `json:"name"`
		OriginalName *string `json:"original_name"`
		HiddenBy     *string `json:"hidden_by"`
		DisabledBy   *string `json:"disabled_by"`
		Category     *string `json:"entity_category"`
		Platform     string  `json:"platform"`
		DeviceID     *string `json:"device_id"`
	}
	if err := h.ws(ctx, map[string]any{"type": "config/entity_registry/list"}, &reg); err != nil {
		return nil, err
	}
	// Devices and rooms only order the list; when they cannot be read the list is
	// flat, not missing.
	var devReg []struct {
		ID         string  `json:"id"`
		Name       *string `json:"name"`
		NameByUser *string `json:"name_by_user"`
		AreaID     *string `json:"area_id"`
	}
	ungrouped := false
	if err := h.ws(ctx, map[string]any{"type": "config/device_registry/list"}, &devReg); err != nil {
		// Without the devices nobody can tell which sensors belong to a lock: the
		// list is shown flat and NOTHING in it is pre-ticked (fail closed).
		devReg, ungrouped = nil, true
	}
	var areaReg []struct {
		AreaID string `json:"area_id"`
		Name   string `json:"name"`
	}
	if err := h.ws(ctx, map[string]any{"type": "config/area_registry/list"}, &areaReg); err != nil {
		areaReg = nil
	}
	areaName := map[string]string{}
	for _, a := range areaReg {
		areaName[a.AreaID] = a.Name
	}
	type devInfo struct{ name, area string }
	devs := map[string]devInfo{}
	for _, d := range devReg {
		di := devInfo{}
		if d.NameByUser != nil && *d.NameByUser != "" {
			di.name = *d.NameByUser
		} else if d.Name != nil {
			di.name = *d.Name
		}
		if d.AreaID != nil && areaName[*d.AreaID] != "" {
			di.area = *d.AreaID
		}
		devs[d.ID] = di
	}
	var exp struct {
		Exposed map[string]map[string]bool `json:"exposed_entities"`
	}
	if err := h.ws(ctx, map[string]any{"type": "homeassistant/expose_entity/list"}, &exp); err != nil {
		return nil, err
	}
	type regInfo struct {
		name, category, platform, device string
		skip, known                      bool
	}
	ri := map[string]regInfo{}
	for _, r := range reg {
		n := ""
		if r.Name != nil {
			n = *r.Name
		} else if r.OriginalName != nil {
			n = *r.OriginalName
		}
		cat := ""
		if r.Category != nil {
			cat = *r.Category
		}
		dev := ""
		if r.DeviceID != nil {
			if _, ok := devs[*r.DeviceID]; ok {
				dev = *r.DeviceID
			}
		}
		ri[r.EntityID] = regInfo{name: n, category: cat, platform: r.Platform, device: dev, known: true,
			skip: r.HiddenBy != nil || r.DisabledBy != nil}
	}
	out := make([]entity, 0, len(states))
	for _, s := range states {
		r := ri[s.EntityID]
		if r.skip {
			continue
		}
		name, _ := s.Attributes["friendly_name"].(string)
		if name == "" {
			name = r.name
		}
		if name == "" {
			name = s.EntityID
		}
		en := entity{ID: s.EntityID, Name: name, Exposed: exp.Exposed[s.EntityID]["conversation"],
			Category: r.category, Platform: r.platform, InRegistry: r.known, Ungrouped: ungrouped}
		if r.device != "" {
			di := devs[r.device]
			en.DeviceID, en.DeviceName, en.AreaID, en.AreaName = r.device, di.name, di.area, areaName[di.area]
		}
		out = append(out, en)
	}
	return out, nil
}

func (h *realHA) SetExposed(ctx context.Context, ids []string, expose bool) error {
	return h.ws(ctx, map[string]any{"type": "homeassistant/expose_entity", "assistants": []string{"conversation"},
		"entity_ids": ids, "should_expose": expose}, nil)
}

// --- backups

func (h *realHA) BackupConfig(ctx context.Context) (backupConfig, error) {
	var r struct {
		Config struct {
			Configured   bool `json:"automatic_backups_configured"`
			CreateBackup struct {
				AgentIDs []string `json:"agent_ids"`
				Password *string  `json:"password"`
			} `json:"create_backup"`
			Retention struct {
				Copies *int `json:"copies"`
				Days   *int `json:"days"`
			} `json:"retention"`
			Schedule struct {
				Recurrence string   `json:"recurrence"`
				Time       *string  `json:"time"`
				Days       []string `json:"days"`
			} `json:"schedule"`
		} `json:"config"`
	}
	if err := h.ws(ctx, map[string]any{"type": "backup/config/info"}, &r); err != nil {
		return backupConfig{}, err
	}
	c := r.Config
	out := backupConfig{AutomaticConfigured: c.Configured, HasPassword: c.CreateBackup.Password != nil && *c.CreateBackup.Password != "",
		AgentIDs: c.CreateBackup.AgentIDs, Recurrence: c.Schedule.Recurrence, Days: c.Schedule.Days,
		RetentionCopies: c.Retention.Copies, RetentionDays: c.Retention.Days}
	if c.Schedule.Time != nil {
		out.Time = *c.Schedule.Time
	}
	// the password value is dropped here: only whether one is set leaves this function
	c.CreateBackup.Password = nil
	return out, nil
}

func (h *realHA) BackupAgents(ctx context.Context) ([]backupAgent, error) {
	var r struct {
		Agents []struct {
			AgentID string `json:"agent_id"`
			Name    string `json:"name"`
		} `json:"agents"`
	}
	if err := h.ws(ctx, map[string]any{"type": "backup/agents/info"}, &r); err != nil {
		return nil, err
	}
	out := make([]backupAgent, 0, len(r.Agents))
	for _, a := range r.Agents {
		out = append(out, backupAgent{ID: a.AgentID, Name: a.Name})
	}
	return out, nil
}

func (h *realHA) BackupDetails(ctx context.Context, id string) (backupFiles, error) {
	var r struct {
		Backup struct {
			Agents map[string]struct {
				Protected bool  `json:"protected"`
				Size      int64 `json:"size"`
			} `json:"agents"`
		} `json:"backup"`
	}
	if err := h.ws(ctx, map[string]any{"type": "backup/details", "backup_id": id}, &r); err != nil {
		return nil, err
	}
	out := backupFiles{}
	for a, v := range r.Backup.Agents {
		out[a] = backupFile{Size: v.Size, Protected: v.Protected}
	}
	return out, nil
}

func (h *realHA) DownloadBackup(ctx context.Context, id, agent string) (io.ReadCloser, int64, error) {
	resp, err := h.s.Download(ctx, "/api/backup/download/"+url.PathEscape(id)+"?agent_id="+url.QueryEscape(agent))
	if err != nil {
		return nil, 0, err
	}
	return resp.Body, resp.ContentLength, nil
}

func (h *realHA) KeyMatches(ctx context.Context, match func(key string) bool) (bool, bool, error) {
	var r struct {
		Config struct {
			CreateBackup struct {
				Password *string `json:"password"`
			} `json:"create_backup"`
		} `json:"config"`
	}
	if err := h.ws(ctx, map[string]any{"type": "backup/config/info"}, &r); err != nil {
		return false, false, err
	}
	pw := r.Config.CreateBackup.Password
	if pw == nil || *pw == "" {
		return false, false, nil
	}
	ok := match(*pw)
	// the key is compared here and leaves this function only as yes or no
	r.Config.CreateBackup.Password = nil
	return ok, true, nil
}

func (h *realHA) UpdateBackupConfig(ctx context.Context, u backupUpdate) error {
	agents := u.AgentIDs
	if agents == nil {
		agents = []string{}
	}
	cb := map[string]any{"agent_ids": agents}
	switch {
	case u.Password != "":
		cb["password"] = u.Password
	case u.ClearPassword:
		cb["password"] = nil
	}
	days := u.Days
	if days == nil {
		days = []string{}
	}
	msg := map[string]any{
		"type":          "backup/config/update",
		"create_backup": cb,
		"schedule":      map[string]any{"recurrence": u.Recurrence, "time": u.Time, "days": days},
	}
	if u.Retention != nil {
		msg["retention"] = map[string]any{"copies": u.Retention.Copies, "days": u.Retention.Days}
	}
	if u.Configured != nil {
		msg["automatic_backups_configured"] = *u.Configured
	}
	err := h.ws(ctx, msg, nil)
	delete(cb, "password")
	return err
}

type backupEvent struct {
	ManagerState string `json:"manager_state"`
	Stage        string `json:"stage"`
	State        string `json:"state"`
	Reason       string `json:"reason"`
}

// RunBackup: backup/subscribe_events first (the first event is the current
// manager state), then, when idle, backup/generate (or
// backup/generate_with_automatic_settings) on the same connection, then wait
// for state completed/failed and confirm the job id in backup/info.
func (h *realHA) RunBackup(ctx context.Context, name string, automatic bool, local string, stage func(string)) (backupResult, error) {
	c, err := h.s.WS(ctx)
	if err != nil {
		return backupResult{}, err
	}
	res := backupResult{UsedSettings: automatic}
	events := make(chan backupEvent, 64)
	sctx, cancel := context.WithCancel(ctx)
	defer cancel()
	subErr := make(chan error, 1)
	go func() {
		subErr <- c.Subscribe(sctx, map[string]any{"type": "backup/subscribe_events"}, func(raw json.RawMessage) bool {
			var ev backupEvent
			if json.Unmarshal(raw, &ev) == nil {
				select {
				case events <- ev:
				case <-sctx.Done():
					return true
				}
			}
			return false
		})
	}()
	next := func() (backupEvent, error) {
		select {
		case ev := <-events:
			return ev, nil
		case err := <-subErr:
			if err == nil {
				err = errors.New("subscription ended")
			}
			return backupEvent{}, &haCallErr{call: "backup/subscribe_events", err: err}
		case <-ctx.Done():
			return backupEvent{}, ctx.Err()
		}
	}
	// 1. wait until the manager is idle
	ev, err := next()
	if err != nil {
		return res, err
	}
	for ev.ManagerState != "idle" {
		if !res.WaitedOther {
			res.WaitedOther = true
			stage("waiting_other")
		}
		if ev, err = next(); err != nil {
			return res, err
		}
	}
	// the backups that exist before ours: the new one is the one not in this
	// list (on Home Assistant OS the job id is not the backup id)
	beforeIDs, err := h.backupList(ctx)
	if err != nil {
		return res, err
	}
	// 2. start ours (sent once)
	var started struct {
		JobID string `json:"backup_job_id"`
	}
	msg := map[string]any{"type": "backup/generate_with_automatic_settings"}
	if !automatic {
		msg = map[string]any{"type": "backup/generate", "agent_ids": []string{local},
			"include_homeassistant": true, "include_database": true, "name": name}
	}
	raw, err := c.Call(ctx, msg)
	if err != nil {
		var he *haws.Error
		if errors.As(err, &he) {
			// Home Assistant refused the request outright: nothing started
			return res, &Error{Key: keyBackupRefused, Detail: "code " + he.Code, Status: http.StatusBadGateway}
		}
		return res, wsErr(fmt.Sprint(msg["type"]), err)
	}
	if json.Unmarshal(raw, &started) != nil || started.JobID == "" {
		return res, &haCallErr{call: fmt.Sprint(msg["type"]), err: errors.New("no job id")}
	}
	// 3. follow it
	for {
		if ev, err = next(); err != nil {
			return res, err
		}
		if ev.ManagerState != "create_backup" {
			continue
		}
		if ev.Stage != "" {
			stage(ev.Stage)
		}
		if ev.State == "failed" {
			return res, &haCallErr{call: "backup", err: &haws.Error{Code: "backup_failed", Message: ev.Reason}}
		}
		if ev.State == "completed" {
			break
		}
	}
	// 4. confirm in backup/info
	after, err := h.backupRefs(ctx)
	if err != nil {
		return res, err
	}
	if b, ok := findNewBackup(beforeIDs, after, started.JobID, name, automatic); ok {
		res.ID, res.Name = b.ID, b.Name
		return res, nil
	}
	return res, &Error{Key: keyBackupNotFound, Status: http.StatusBadGateway}
}

type backupRef struct{ ID, Name string }

func (h *realHA) backupRefs(ctx context.Context) ([]backupRef, error) {
	var info struct {
		Backups []struct {
			ID   string `json:"backup_id"`
			Name string `json:"name"`
		} `json:"backups"`
	}
	if err := h.ws(ctx, map[string]any{"type": "backup/info"}, &info); err != nil {
		return nil, err
	}
	out := make([]backupRef, 0, len(info.Backups))
	for _, b := range info.Backups {
		out = append(out, backupRef{ID: b.ID, Name: b.Name})
	}
	return out, nil
}

func (h *realHA) backupList(ctx context.Context) ([]string, error) {
	refs, err := h.backupRefs(ctx)
	if err != nil {
		return nil, err
	}
	ids := make([]string, len(refs))
	for i, r := range refs {
		ids[i] = r.ID
	}
	return ids, nil
}

// findNewBackup identifies the backup the job made. Never by "job id ==
// backup id" alone (true on Container, false on Home Assistant OS):
//  1. an id equal to the job id (Container);
//  2. manual path: the one new entry carrying our name;
//  3. the one entry that is in the list now and was not there before.
//
// Several new entries and no other clue: not identified (no guessing).
func findNewBackup(before []string, after []backupRef, jobID, name string, automatic bool) (backupRef, bool) {
	known := map[string]bool{}
	for _, id := range before {
		known[id] = true
	}
	var fresh []backupRef
	for _, b := range after {
		if jobID != "" && b.ID == jobID {
			return b, true
		}
		if !known[b.ID] {
			fresh = append(fresh, b)
		}
	}
	if !automatic {
		var named []backupRef
		for _, b := range fresh {
			if b.Name == name {
				named = append(named, b)
			}
		}
		if len(named) == 1 {
			return named[0], true
		}
	}
	if len(fresh) == 1 {
		return fresh[0], true
	}
	return backupRef{}, false
}

// --- MCP verify

// VerifyMCP posts initialize and tools/list to /api/mcp with the token, as
// proofs/p2_mcp_test.go does, and counts the tools.
func (h *realHA) VerifyMCP(ctx context.Context, token string) (int, error) {
	return verifyMCP(ctx, h.client, h.s.BaseURL(), token)
}

func verifyMCP(ctx context.Context, client *http.Client, base, token string) (int, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	session := "" // Mcp-Session-Id of the server, when it gives one
	post := func(body map[string]any) (int, map[string]json.RawMessage, error) {
		b, _ := json.Marshal(body)
		req, err := http.NewRequestWithContext(ctx, "POST", base+"/api/mcp", bytes.NewReader(b))
		if err != nil {
			return 0, nil, err
		}
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Accept", "application/json, text/event-stream")
		if session != "" {
			req.Header.Set("Mcp-Session-Id", session)
		}
		resp, err := client.Do(req)
		if err != nil {
			return 0, nil, newTransportError("POST /api/mcp", err)
		}
		defer resp.Body.Close()
		rb, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
		if sid := resp.Header.Get("Mcp-Session-Id"); sid != "" {
			session = sid
		}
		if _, isNote := body["id"]; !isNote {
			// a notification gets no answer: 200 or 202 are both fine
			return resp.StatusCode, nil, nil
		}
		if resp.StatusCode != http.StatusOK {
			return resp.StatusCode, nil, nil
		}
		m, err := rpcMessage(resp.Header.Get("Content-Type"), rb)
		return resp.StatusCode, m, err
	}
	statusErr := func(st int) error {
		switch st {
		case http.StatusUnauthorized, http.StatusForbidden:
			return &verifyError{key: keyVerifyUnauthorized}
		case http.StatusNotFound:
			return &verifyError{key: keyVerifyNoMCP}
		}
		return &verifyError{key: keyVerifyFailed}
	}
	st, m, err := post(map[string]any{"jsonrpc": "2.0", "id": 1, "method": "initialize", "params": map[string]any{
		"protocolVersion": "2025-06-18", "capabilities": map[string]any{},
		"clientInfo": map[string]any{"name": "plainhome-ai-connector", "version": "1"}}})
	if err != nil {
		return 0, &verifyError{key: keyVerifyFailed}
	}
	if st != http.StatusOK || m["result"] == nil {
		return 0, statusErr(st)
	}
	// the client tells the server it is ready; a server that keeps no session
	// ignores it, one that does needs it before tools/list
	if nst, _, nerr := post(map[string]any{"jsonrpc": "2.0", "method": "notifications/initialized"}); nerr != nil {
		return 0, &verifyError{key: keyVerifyFailed}
	} else if nst == http.StatusUnauthorized || nst == http.StatusForbidden {
		return 0, statusErr(nst)
	}
	st, m, err = post(map[string]any{"jsonrpc": "2.0", "id": 2, "method": "tools/list"})
	if err != nil {
		return 0, &verifyError{key: keyVerifyFailed}
	}
	if st != http.StatusOK {
		return 0, statusErr(st)
	}
	var lr struct {
		Tools []json.RawMessage `json:"tools"`
	}
	if json.Unmarshal(m["result"], &lr) != nil {
		return 0, &verifyError{key: keyVerifyFailed}
	}
	if len(lr.Tools) == 0 {
		return 0, &verifyError{key: keyVerifyNoTools}
	}
	return len(lr.Tools), nil
}

// rpcMessage reads the answer from a JSON or event-stream body. In a stream
// every event (a block between blank lines, its data lines joined) is read on
// its own; the answer is the first one that has a result or an error, so a
// notification before it is passed over.
func rpcMessage(ct string, body []byte) (map[string]json.RawMessage, error) {
	body = bytes.TrimSpace(body)
	if !strings.HasPrefix(ct, "text/event-stream") {
		var m map[string]json.RawMessage
		if err := json.Unmarshal(body, &m); err != nil {
			return nil, errors.New("not a JSON-RPC message")
		}
		return m, nil
	}
	sc := bufio.NewScanner(bytes.NewReader(body))
	sc.Buffer(make([]byte, 1<<20), 4<<20)
	var first map[string]json.RawMessage
	var data []string
	flush := func() map[string]json.RawMessage {
		if len(data) == 0 {
			return nil
		}
		raw := strings.Join(data, "\n")
		data = nil
		var m map[string]json.RawMessage
		if json.Unmarshal([]byte(raw), &m) != nil {
			return nil
		}
		if first == nil {
			first = m
		}
		if m["result"] != nil || m["error"] != nil {
			return m
		}
		return nil
	}
	for sc.Scan() {
		line := strings.TrimRight(sc.Text(), "\r")
		if line == "" {
			if m := flush(); m != nil {
				return m, nil
			}
			continue
		}
		if d, ok := strings.CutPrefix(line, "data:"); ok {
			data = append(data, strings.TrimSpace(d))
		}
	}
	if m := flush(); m != nil {
		return m, nil
	}
	if first == nil {
		return nil, errors.New("not a JSON-RPC message")
	}
	return first, nil
}

func (h *realHA) Revoke(ctx context.Context) error { return h.s.Revoke(ctx) }
func (h *realHA) Close()                           { h.s.Close() }

// --- the Supervisor's apps (supervisor/api passthrough)
//
// Shapes proven on Home Assistant OS 18.4 (proofs/p3_supervisor_test.go): the envelope {type, endpoint, method,
// timeout[, data]}; the reply is the Supervisor's data object. Home Assistant
// Container answers unknown_command: that is errNoSupervisor().

// Supervisor timeouts: the one inside the message (seconds) and the bound of
// the websocket call. An install pulls an image (50 s measured, can be minutes).
const (
	supReadTimeout    = 60
	supChangeTimeout  = 300
	supInstallTimeout = 600
)

func (h *realHA) sup(ctx context.Context, endpoint, method string, data map[string]any, timeout int, out any) error {
	msg := map[string]any{"type": "supervisor/api", "endpoint": endpoint, "method": method, "timeout": timeout}
	if data != nil {
		msg["data"] = data
	}
	cctx, cancel := context.WithTimeout(ctx, time.Duration(timeout+30)*time.Second)
	defer cancel()
	raw, err := h.s.WSCall(cctx, msg)
	if err != nil {
		var he *haws.Error
		if errors.As(err, &he) && he.Code == "unknown_command" {
			return errNoSupervisor()
		}
		return wsErr("supervisor/api "+method+" "+endpoint, err)
	}
	if out != nil && len(raw) > 0 && string(raw) != "null" {
		if err := json.Unmarshal(raw, out); err != nil {
			return &haCallErr{call: "supervisor/api " + method + " " + endpoint, err: errors.New("bad reply")}
		}
	}
	return nil
}

func (h *realHA) AddonInStore(ctx context.Context, slug string) (bool, error) {
	var st struct {
		Addons []struct {
			Slug string `json:"slug"`
		} `json:"addons"`
	}
	if err := h.sup(ctx, "/store", "get", nil, supReadTimeout, &st); err != nil {
		return false, err
	}
	for _, a := range st.Addons {
		if a.Slug == slug {
			return true, nil
		}
	}
	return false, nil
}

// AddonInfo asks the list of installed apps first (GET /addons), because
// /addons/<slug>/info of an app that is not installed is an error.
func (h *realHA) AddonInfo(ctx context.Context, slug string) (addonInfo, error) {
	var list struct {
		Addons []struct {
			Slug string `json:"slug"`
		} `json:"addons"`
	}
	if err := h.sup(ctx, "/addons", "get", nil, supReadTimeout, &list); err != nil {
		return addonInfo{}, err
	}
	installed := false
	for _, a := range list.Addons {
		installed = installed || a.Slug == slug
	}
	if !installed {
		return addonInfo{}, nil
	}
	var in struct {
		State    string         `json:"state"`
		Boot     string         `json:"boot"`
		Watchdog bool           `json:"watchdog"`
		Options  map[string]any `json:"options"`
		Network  map[string]any `json:"network"`
	}
	if err := h.sup(ctx, "/addons/"+slug+"/info", "get", nil, supReadTimeout, &in); err != nil {
		return addonInfo{}, err
	}
	return addonInfo{Installed: true, State: in.State, Boot: in.Boot, Watchdog: in.Watchdog, Options: in.Options, Network: in.Network}, nil
}

// maxPortApps bounds the reads of AddonPorts: one list and at most this many
// app infos.
const maxPortApps = 40

// AddonPorts reads GET /addons, then GET /addons/<slug>/info of each other
// installed app (at most maxPortApps) for the host ports of its network.
func (h *realHA) AddonPorts(ctx context.Context) ([]addonPorts, error) {
	var list struct {
		Addons []struct {
			Slug string `json:"slug"`
		} `json:"addons"`
	}
	if err := h.sup(ctx, "/addons", "get", nil, supReadTimeout, &list); err != nil {
		return nil, err
	}
	var out []addonPorts
	for _, a := range list.Addons {
		if a.Slug == "" || a.Slug == sshAppSlug {
			continue
		}
		if len(out) >= maxPortApps {
			break
		}
		var in struct {
			Network map[string]any `json:"network"`
		}
		if err := h.sup(ctx, "/addons/"+a.Slug+"/info", "get", nil, supReadTimeout, &in); err != nil {
			return nil, err
		}
		ap := addonPorts{Slug: a.Slug}
		for _, v := range in.Network {
			if n := appPort(map[string]any{"22/tcp": v}); n > 0 {
				ap.Ports = append(ap.Ports, n)
			}
		}
		out = append(out, ap)
	}
	return out, nil
}

func (h *realHA) AddonInstall(ctx context.Context, slug string) error {
	return h.sup(ctx, "/store/addons/"+slug+"/install", "post", nil, supInstallTimeout, nil)
}

func (h *realHA) AddonUninstall(ctx context.Context, slug string) error {
	return h.sup(ctx, "/addons/"+slug+"/uninstall", "post", nil, supChangeTimeout, nil)
}

func (h *realHA) AddonConfigure(ctx context.Context, slug string, body map[string]any) error {
	return h.sup(ctx, "/addons/"+slug+"/options", "post", body, supChangeTimeout, nil)
}

func (h *realHA) AddonStart(ctx context.Context, slug string) error {
	return h.sup(ctx, "/addons/"+slug+"/start", "post", nil, supChangeTimeout, nil)
}

func (h *realHA) AddonRestart(ctx context.Context, slug string) error {
	return h.sup(ctx, "/addons/"+slug+"/restart", "post", nil, supChangeTimeout, nil)
}
