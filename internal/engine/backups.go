package engine

import (
	"context"
	"crypto/rand"
	"net/http"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/plainhome/ai-connector/internal/api"
	"github.com/plainhome/ai-connector/internal/state"
)

const (
	kindBackups  = "backups"
	pwAlphabet   = "ABCDEFGHJKLMNPQRSTUVWXYZ23456789" // no 0/O or 1/I; 32 symbols, so no modulo bias
	pwGroups     = 7
	pwGroupWidth = 4
)

// newBackupPassword makes the encryption key: 28 characters from an
// unambiguous alphabet in 7 groups of 4, joined by dashes. The caller sets
// it in Home Assistant and drops it.
func newBackupPassword() (string, error) {
	b := make([]byte, pwGroups*pwGroupWidth)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	var sb strings.Builder
	for i, c := range b {
		if i > 0 && i%pwGroupWidth == 0 {
			sb.WriteByte('-')
		}
		sb.WriteByte(pwAlphabet[int(c)%len(pwAlphabet)]) // 256 % 32 == 0: no bias
	}
	clear(b)
	return sb.String(), nil
}

// ourBackupsEntry is the newest not-undone backups journal entry, if any.
func ourBackupsEntry(d state.Data, base string) (state.Entry, bool) {
	for i := len(d.Journal) - 1; i >= 0; i-- {
		if j := d.Journal[i]; j.Kind == kindBackups && !j.Undone && j.Undo["base_url"] == base {
			return j, true
		}
	}
	return state.Entry{}, false
}

// Backups notes (journal params.undo_note).
const (
	noteAttemptClosed    = "engine.note.backups_attempt_closed"
	noteAttemptRestarted = "engine.note.backups_attempt_restarted"
	noteBackupsKeyKept   = "engine.note.backups_key_kept"
)

// markKitSaved records that the person proved they hold the key: every
// backups entry of this instance with a key of ours gets kit_saved. It is the
// one place that sets the mark.
func markKitSaved(d *state.Data, base string) {
	for i := range d.Journal {
		j := &d.Journal[i]
		if j.Kind == kindBackups && j.Undo["base_url"] == base && j.Undo["password_set"] == "true" {
			j.Undo["kit_saved"] = "true"
		}
	}
}

// kitNeeded: a configuration of ours is in place for this instance
// (applied, not undone) using a key this program generated, and the user
// has not confirmed saving the emergency kit (d). After its undo the key
// stays in Home Assistant, but no kit is asked for; the undo note says where
// the key is.
func kitNeeded(d state.Data, base string) bool {
	if kitWaived(d, base) {
		return false
	}
	for _, j := range d.Journal {
		if j.Kind == kindBackups && !j.Undone && j.Undo["base_url"] == base && isApplied(j) &&
			j.Undo["password_set"] == "true" && j.Undo["kit_saved"] != "true" && j.Undo["key_removed"] != "true" {
			return true
		}
	}
	return false
}

func automaticOn(c backupConfig) bool { return c.Recurrence != "" && c.Recurrence != "never" }

func scheduleText(c backupConfig) string {
	if !automaticOn(c) {
		return ""
	}
	s := c.Recurrence
	if c.Recurrence == "custom_days" && len(c.Days) > 0 {
		s += " " + strings.Join(c.Days, ",")
	}
	if c.Time != "" {
		s += " " + shortClock(c.Time)
	}
	return s
}

// shortClock shows "04:45:00" as "04:45": the seconds say nothing to a person.
func shortClock(t string) string {
	if len(t) == 8 && t[2] == ':' && t[5] == ':' {
		return t[:5]
	}
	return t
}

// locationKind is what a backup location is, from Home Assistant's agent id
// ("<integration>.<entry>"; the Supervisor's own are "hassio.local" for Home
// Assistant itself and "hassio.<name>" for a network share).
func locationKind(id string) string {
	switch dom, rest, _ := strings.Cut(id, "."); {
	case id == "backup.local", id == "hassio.local":
		return "local"
	case dom == "cloud":
		return "cloud"
	case dom == "onedrive":
		return "onedrive"
	case dom == "google_drive":
		return "google_drive"
	case dom == "hassio" && rest != "":
		return "network"
	}
	return "other"
}

// backupLocations lists where the automatic backups are kept, from Home
// Assistant's own settings, and says whether any place is outside Home
// Assistant itself. A place counts as outside only when Home Assistant lists
// it among the agents it offers now: one that is ticked but not offered (signed
// out of Home Assistant Cloud, a share that is down) is listed as not available
// and does not make the copies "kept outside". Nothing is listed while
// automatic backups are off.
func backupLocations(cfg backupConfig, agents []backupAgent) ([]api.BackupLocation, string) {
	if !automaticOn(cfg) {
		return nil, ""
	}
	names := map[string]string{}
	for _, a := range agents {
		names[a.ID] = a.Name
	}
	var out []api.BackupLocation
	outside := false
	for _, id := range cfg.AgentIDs {
		k := locationKind(id)
		name := names[id]
		if name == "" {
			name = id
		}
		_, offered := names[id]
		available := offered || k == "local"
		out = append(out, api.BackupLocation{ID: id, Name: name, Kind: k, Available: available})
		outside = outside || (k != "local" && available)
	}
	switch {
	case len(out) == 0:
		return nil, ""
	case outside:
		return out, api.WhereOutside
	}
	return out, api.WhereLocalOnly
}

func (e *Engine) backupsView(ctx context.Context, s homeAssistant) (api.BackupsView, error) {
	cfg, err := s.BackupConfig(ctx)
	if err != nil {
		return api.BackupsView{}, err
	}
	agents, err := s.BackupAgents(ctx)
	if err != nil {
		return api.BackupsView{}, err
	}
	e.staleKitProof(ctx, s, e.store.Get().BaseURL)
	d := e.store.Get()
	entry, ours := ourBackupsEntry(d, d.BaseURL)
	// Existing (c): false only for "nothing set up" (with or without our own
	// key) and for our own configuration exactly as we applied it; every
	// other state is settings the wizard leaves alone.
	out := api.BackupsView{Automatic: automaticOn(cfg), Schedule: scheduleText(cfg), Agents: []api.BackupAgent{},
		EmergencyKitNeeded: kitOutstanding(d, cfg, d.BaseURL),
		Encrypted:          cfg.HasPassword && automaticOn(cfg),
		KitWaived:          false,
		Existing:           !nothingSetUp(cfg, d, d.BaseURL) && !(ours && matchesOurs(cfg, entry))}
	out.KitProven, out.KitProvenAt = kitProven(d, d.BaseURL)
	out.KitWaived = !out.KitProven && kitWaived(d, d.BaseURL) // a proof wins over a waiver
	out.Locations, out.Where = backupLocations(cfg, agents)
	for _, a := range agents {
		out.Agents = append(out.Agents, api.BackupAgent{ID: a.ID, Name: a.Name, Selected: slices.Contains(cfg.AgentIDs, a.ID)})
	}
	return *out.Normalize(), nil
}

// BackupsView shows the automatic backup settings and the agents Home
// Assistant offers.
func (e *Engine) BackupsView(ctx context.Context) (api.BackupsView, error) {
	s, err := e.session()
	if err != nil {
		return api.BackupsView{}, err
	}
	v, err := e.backupsView(ctx, s)
	if err != nil {
		return api.BackupsView{}, e.fail(err)
	}
	return v, nil
}

// BackupsApply always lets the step finish:
//   - automatic false and the engine has not configured backups: nothing
//     changes, the step is skipped;
//   - automatic false while the engine's own configuration is in place: the
//     configuration stays (backups are running), so the step is NOT shown as
//     skipped: it stays open until the kit is confirmed, then done (N2; the
//     journalled undo on the last page is the way to remove it);
//   - automatic true and settings already exist that the engine did not
//     make: nothing changes, the step is done;
//   - automatic true and nothing configured: daily backups to the chosen
//     agents plus this Home Assistant, a new encryption key, the "configured"
//     flag, and retention "keep the 3 newest" if none was set. Done once the
//     kit is confirmed;
//   - automatic true and the engine's own entry exists but Home Assistant
//     does not show its settings (an earlier attempt failed half-way): the
//     settings are sent again (ownership by journal, N3).
//
// The emergency kit is never confirmed here: only VerifyKit (backupkit.go),
// which compares what the person holds with the key Home Assistant uses,
// sets the "kit saved" mark. This call only recomputes the step from it.
func (e *Engine) BackupsApply(ctx context.Context, automatic bool, agents []string) (api.BackupsView, error) {
	s, err := e.session()
	if err != nil {
		return api.BackupsView{}, err
	}
	d := e.store.Get()
	if !reachable(d, api.StepBackups) {
		return api.BackupsView{}, errNotReachableAt(blockingStep(d, api.StepBackups))
	}
	if err := e.beginLong(); err != nil {
		return api.BackupsView{}, err
	}
	base := d.BaseURL
	func() {
		defer e.endLong()
		lctx, cancel := e.longCtx(ctx, 2*time.Minute)
		defer cancel()
		err = e.backupsApplyLocked(lctx, s, base, automatic, agents)
	}()
	e.notifyState()
	if err != nil {
		return api.BackupsView{}, e.fail(err)
	}
	return e.BackupsView(ctx)
}

func (e *Engine) backupsApplyLocked(ctx context.Context, s homeAssistant, base string, automatic bool, agents []string) error {
	if automatic {
		if err := e.applyRule(ctx, s, base, agents); err != nil {
			return err
		}
	}
	cfg, err := s.BackupConfig(ctx)
	if err != nil {
		return err
	}
	e.staleKitProof(ctx, s, base)
	// the kit bookkeeping runs on every branch (I2)
	return e.store.Update(func(d *state.Data) {
		if d.BaseURL != base {
			return
		}
		_, oursNow := ourBackupsEntry(*d, base)
		switch {
		case kitOutstanding(*d, cfg, base):
			setStep(d, api.StepBackups, api.StatusTodo) // never skipped or done while the kit is neither proven nor waived
		case !automatic && !oursNow:
			setStep(d, api.StepBackups, api.StatusSkipped)
		default:
			setStep(d, api.StepBackups, api.StatusDone)
		}
	})
}

// applyRule is THE backups rule, checked against Home Assistant's current
// settings at call time, whatever the journal says: settings are sent only
// when Home Assistant has nothing set up (no schedule, no agents, the
// configured flag false), optionally with a key this program generated. In
// every other state nothing is sent.
func (e *Engine) applyRule(ctx context.Context, s homeAssistant, base string, agents []string) error {
	cfg, err := s.BackupConfig(ctx)
	if err != nil {
		return err
	}
	d := e.store.Get()
	entry, ours := ourBackupsEntry(d, base)
	switch {
	case ours && matchesOurs(cfg, entry):
		// Home Assistant shows what we sent: applied (b), never resent
		if !isApplied(entry) {
			e.markApplied(entry.ID)
		}
		return nil
	case nothingSetUp(cfg, d, base):
		want, err := e.chosenAgents(ctx, s, agents)
		if err != nil {
			return err
		}
		if ours {
			// an earlier attempt never reached Home Assistant: close it,
			// then configure fresh
			_ = e.markUndone(entry.ID, noteAttemptRestarted)
		}
		return e.enableBackups(ctx, s, base, cfg, want, cfg.HasPassword)
	case ours && !isApplied(entry):
		// our attempt did not finish, and the settings now there are the
		// user's: close the entry truthfully, send nothing (a)
		return e.markUndone(entry.ID, noteAttemptClosed)
	}
	return nil // someone's settings, or ours changed since: left alone
}

// nothingSetUp: no schedule, no agents, the configured flag false, and no
// key except one this program generated for this instance.
func nothingSetUp(cfg backupConfig, d state.Data, base string) bool {
	if cfg.AutomaticConfigured || len(cfg.AgentIDs) > 0 || automaticOn(cfg) {
		return false
	}
	return !cfg.HasPassword || ourKey(d, base)
}

// ourKey: a backups entry of this instance set a key that was not removed
// again.
func ourKey(d state.Data, base string) bool {
	for _, j := range d.Journal {
		if j.Kind == kindBackups && j.Undo["base_url"] == base && j.Undo["password_set"] == "true" && j.Undo["key_removed"] != "true" {
			return true
		}
	}
	return false
}

// kitConfirmedBefore: the user confirmed the kit for a key of ours on this
// instance (a re-run with that key asks for no kit).
func kitConfirmedBefore(d state.Data, base string) bool {
	for _, j := range d.Journal {
		if j.Kind == kindBackups && j.Undo["base_url"] == base && j.Undo["password_set"] == "true" && j.Undo["kit_saved"] == "true" {
			return true
		}
	}
	return false
}

// isApplied: Home Assistant confirmed the entry's settings. Entries written
// before the "applied" marker existed (no done_text either) were journalled
// only after a successful update, so they count as applied.
func isApplied(j state.Entry) bool {
	if v, ok := j.Undo["applied"]; ok {
		return v == "true"
	}
	return j.Undo["done_text"] == ""
}

// matchesOurs: Home Assistant shows the schedule and agents the entry set.
func matchesOurs(cfg backupConfig, j state.Entry) bool {
	return cfg.Recurrence == j.Undo["set_recurrence"] && strings.Join(sorted(cfg.AgentIDs), ",") == j.Undo["set_agents"] &&
		cfg.AutomaticConfigured
}

// Local backup agents: Home Assistant OS has only hassio.local (the
// Supervisor), Container and Core have backup.local. Read from
// backup/agents/info every time; never guessed.
const (
	agentHassioLocal = "hassio.local"
	agentBackupLocal = "backup.local"
)

// localAgentOf picks this Home Assistant's own backup location.
func localAgentOf(agents []backupAgent) (string, bool) {
	has := map[string]bool{}
	for _, a := range agents {
		has[a.ID] = true
	}
	switch {
	case has[agentHassioLocal]:
		return agentHassioLocal, true
	case has[agentBackupLocal]:
		return agentBackupLocal, true
	}
	return "", false
}

// chosenAgents checks agents against backup/agents/info (Home Assistant
// stores unknown ids) and always includes this Home Assistant's own
// location (the one actually sent is journalled with the entry).
func (e *Engine) chosenAgents(ctx context.Context, s homeAssistant, agents []string) ([]string, error) {
	known, err := s.BackupAgents(ctx)
	if err != nil {
		return nil, err
	}
	local, ok := localAgentOf(known)
	if !ok {
		return nil, &Error{Key: keyNoLocalAgent, Status: http.StatusBadGateway}
	}
	want := []string{local}
	for _, a := range agents {
		ok := false
		for _, k := range known {
			ok = ok || k.ID == a
		}
		if !ok {
			return nil, &Error{Key: keyUnknownAgent, Detail: a, Status: http.StatusBadRequest}
		}
		if !slices.Contains(want, a) {
			want = append(want, a)
		}
	}
	return want, nil
}

// BackupCopiesKept is the retention the engine sets when none is set ("keep
// the 3 newest"). Exported so the server can pass the number to the
// wizard's text (ui.backups.will.keep, {copies}).
const BackupCopiesKept = 3

// compensateTimeout bounds every compensation call (M1).
const compensateTimeout = 30 * time.Second

func compCtx(ctx context.Context) (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.WithoutCancel(ctx), compensateTimeout)
}

// ourUpdate is the update that puts the entry's settings in place.
func ourUpdate(j state.Entry) backupUpdate {
	on := true
	u := backupUpdate{AgentIDs: splitList(j.Undo["set_agents"]), Recurrence: j.Undo["set_recurrence"], Configured: &on}
	if j.Undo["retention_set"] == "true" {
		c := BackupCopiesKept
		u.Retention = &retention{Copies: &c}
	}
	return u
}

// previousUpdate puts back what the entry replaced (schedule, agents, flag,
// retention). clearKey also removes the key (only when backups were never
// made with it: the compensation of a failed configure).
func previousUpdate(j state.Entry, clearKey bool) backupUpdate {
	conf := j.Undo["prev_configured"] == "true"
	u := backupUpdate{AgentIDs: splitList(j.Undo["prev_agents"]), Recurrence: j.Undo["prev_recurrence"],
		Days: splitList(j.Undo["prev_days"]), Configured: &conf, ClearPassword: clearKey && j.Undo["password_set"] == "true" && j.Undo["key_reused"] != "true"}
	if u.Recurrence == "" {
		u.Recurrence = "never"
	}
	if t := j.Undo["prev_time"]; t != "" {
		u.Time = &t
	}
	if j.Undo["retention_set"] == "true" {
		u.Retention = &retention{Copies: strInt(j.Undo["prev_copies"]), Days: strInt(j.Undo["prev_retention_days"])}
	}
	return u
}

// enableBackups journals the intent FIRST (M9: a crash after the key is set
// still leaves an entry undo knows), with a neutral text (m5), then sends the
// settings, then marks the entry applied with its done text. On failure the
// previous values, including the absence of a key, are put back; if that
// fails too, the entry stays active (not applied) so a retry re-sends (N3).
// reuse: keep the key this program set earlier (no new key, no new kit).
func (e *Engine) enableBackups(ctx context.Context, s homeAssistant, base string, cfg backupConfig, agents []string, reuse bool) error {
	retentionSet := cfg.RetentionCopies == nil && cfg.RetentionDays == nil
	params := map[string]string{"count": strconv.Itoa(len(agents)), "schedule": "daily", "encrypted": "true"}
	done := plural("change.backups.done_no_retention", len(agents))
	if retentionSet {
		params["copies"] = strconv.Itoa(BackupCopiesKept)
		done = plural("change.backups.done", len(agents))
	}
	if reuse {
		done = plural("change.backups.done_existing_key_no_retention", len(agents))
		if retentionSet {
			done = plural("change.backups.done_existing_key", len(agents))
		}
	}
	kitBefore := reuse && kitConfirmedBefore(e.store.Get(), base)
	en := e.newEntry(base, kindBackups, "backup_config", "change.backups.started", params, map[string]string{
		"prev_agents": strings.Join(cfg.AgentIDs, ","), "prev_recurrence": cfg.Recurrence, "prev_time": cfg.Time,
		"prev_days": strings.Join(cfg.Days, ","), "prev_configured": boolStr(cfg.AutomaticConfigured),
		"prev_copies": intStr(cfg.RetentionCopies), "prev_retention_days": intStr(cfg.RetentionDays),
		"retention_set": boolStr(retentionSet), "password_set": "true", "key_reused": boolStr(reuse),
		"kit_saved":  boolStr(kitBefore),
		"set_agents": strings.Join(sorted(agents), ","), "set_recurrence": "daily", "done_text": done,
		"local_agent": agents[0], // chosenAgents puts the local agent first
	})
	jid, err := e.appendEntry(en, nil)
	if err != nil {
		return errStateWriteNothing()
	}
	en.ID = jid
	u := ourUpdate(en)
	if !reuse {
		pw, err := newBackupPassword()
		if err != nil {
			return e.compensateBackups(ctx, s, en, err)
		}
		u.Password = pw
		pw = ""
	}
	err = s.UpdateBackupConfig(ctx, u)
	u.Password = ""
	if err != nil {
		return e.compensateBackups(ctx, s, en, err)
	}
	e.markApplied(en.ID)
	return nil
}

// markApplied records that Home Assistant has the entry's settings and
// switches its text to the done sentence.
func (e *Engine) markApplied(id string) {
	_ = e.store.Update(func(d *state.Data) {
		for i := range d.Journal {
			if j := &d.Journal[i]; j.ID == id {
				j.Undo["applied"] = "true"
				if t := j.Undo["done_text"]; t != "" {
					j.Text = t
				}
			}
		}
	})
}

// compensateBackups undoes a failed configure: previous values back, the
// key removed, the entry marked undone. If that fails, the entry stays; if
// Home Assistant then shows no key, no kit is asked for (m11).
func (e *Engine) compensateBackups(ctx context.Context, s homeAssistant, en state.Entry, cause error) error {
	cctx, cancel := compCtx(ctx)
	defer cancel()
	if err := s.UpdateBackupConfig(cctx, previousUpdate(en, true)); err != nil {
		if cfg, rerr := s.BackupConfig(cctx); rerr == nil && !cfg.HasPassword {
			_ = e.store.Update(func(d *state.Data) {
				for i := range d.Journal {
					if d.Journal[i].ID == en.ID {
						d.Journal[i].Undo["key_removed"] = "true"
					}
				}
			})
		}
		return &Error{Key: keyCompBackups, Status: http.StatusBadGateway}
	}
	_ = e.store.Update(func(d *state.Data) {
		for i := range d.Journal {
			if d.Journal[i].ID == en.ID {
				d.Journal[i].Undo["key_removed"] = "true"
				markIn(d, en.ID, noteCompensated)
			}
		}
	})
	return cause
}

func intStr(p *int) string {
	if p == nil {
		return ""
	}
	return strconv.Itoa(*p)
}

func strInt(s string) *int {
	if s == "" {
		return nil
	}
	n, err := strconv.Atoi(s)
	if err != nil {
		return nil
	}
	return &n
}

func splitList(s string) []string {
	if s == "" {
		return []string{}
	}
	return strings.Split(s, ",")
}

func sorted(in []string) []string {
	out := append([]string(nil), in...)
	sort.Strings(out)
	return out
}

func sameSet(a, b []string) bool { return slices.Equal(sorted(a), sorted(b)) }
