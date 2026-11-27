package engine

import (
	"context"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/plainhome/ai-connector/internal/api"
	"github.com/plainhome/ai-connector/internal/state"
)

// Safety backup stage keys (BackupStatus.stage).
const (
	stagePrefix         = "engine.stage."
	stageStarting       = "engine.stage.starting"
	stageWorking        = "engine.stage.working"
	stageDoneUnencrypt  = "engine.stage.done_unencrypted"
	stageDoneAutomatic  = "engine.stage.done_automatic"
	stageDoneKeyNoPlace = "engine.stage.done_unencrypted_key_unused"
	safetyBackupTimeout = 60 * time.Minute
)

// knownStages are Home Assistant's create_backup stages (2026.11) plus ours.
var knownStages = map[string]bool{
	"waiting_other": true, "home_assistant": true, "addons": true, "folders": true,
	"await_addon_restarts": true, "upload_to_agents": true, "cleaning_up": true,
}

func stageKey(raw string) string {
	if knownStages[raw] {
		return stagePrefix + raw
	}
	return stageWorking
}

const kindSafetyBackup = "safety_backup"

// BackupStart starts the safety backup and returns at once with state
// running. Progress and the result arrive as "backup" events; the backup step
// becomes done only when the backup is confirmed in Home Assistant, and only
// for the instance it was started on.
func (e *Engine) BackupStart(ctx context.Context) (api.BackupStatus, error) {
	s, err := e.session()
	if err != nil {
		return api.BackupStatus{}, err
	}
	d := e.store.Get()
	if !reachable(d, api.StepBackup) {
		return api.BackupStatus{}, errNotReachableAt(blockingStep(d, api.StepBackup))
	}
	st := api.BackupStatus{State: api.BackupRunning, Stage: stageStarting}
	if err := e.beginWatchWith(&st); err != nil {
		return api.BackupStatus{}, err
	}
	e.notify("backup", st)
	base := d.BaseURL
	go func() {
		final := e.runSafetyBackup(s, base)
		// the final status and the release of "busy" happen under one lock: no
		// reader can see "done" while the engine still refuses work
		e.mu.Lock()
		if e.backupBase == base {
			e.backup = final
		}
		e.busy = false
		e.mu.Unlock()
		e.watchWG.Done()
		// state first, then release, then tell
		e.notify("backup", e.decorate(final))
		e.notifyState()
	}()
	return st, nil
}

// setBackup records a status for the running backup; notify sends it.
func (e *Engine) setBackup(st api.BackupStatus, start bool) {
	e.mu.Lock()
	if start {
		e.backupBase = e.store.Get().BaseURL
	}
	e.backup = st
	e.mu.Unlock()
	e.notify("backup", st)
}

func (e *Engine) runSafetyBackup(s homeAssistant, base string) api.BackupStatus {
	ctx, cancel := context.WithTimeout(e.life, safetyBackupTimeout)
	defer cancel()
	failed := func(err error) api.BackupStatus {
		ee := e.fail(err)
		key := keyBackupFailed
		switch ee.Key {
		case keySessionExpired, keyBackupNotFound, keyBackupTimeout, keyBackupRefused, keyNoLocalAgent:
			key = ee.Key
		case keyStateNothing:
			key = keyBackupUnrecorded // the backup exists in Home Assistant; only the record failed
		}
		if ctx.Err() == context.DeadlineExceeded {
			key = keyBackupTimeout
		}
		return api.BackupStatus{State: api.BackupFailed, Error: key}
	}
	cfg, err := s.BackupConfig(ctx)
	if err != nil {
		return failed(err)
	}
	// With an encryption key or automatic settings in place, the safety
	// backup uses them (it is then encrypted with the user's own key). With
	// none, it is a plain backup to this Home Assistant only. Home Assistant
	// refuses an automatic backup without a location ("At least one available
	// backup agent must be selected"), so a key without any location also
	// gets the plain backup.
	automatic := (cfg.HasPassword || cfg.AutomaticConfigured) && len(cfg.AgentIDs) > 0
	name := "plainhome-ai-connector safety backup " + e.now().Format("2006-01-02 15:04")
	agents, err := s.BackupAgents(ctx)
	if err != nil {
		return failed(err)
	}
	local, ok := localAgentOf(agents)
	if !ok && !automatic {
		return failed(&Error{Key: keyNoLocalAgent, Status: http.StatusBadGateway})
	}
	res, err := s.RunBackup(ctx, name, automatic, local, func(raw string) {
		e.mu.Lock()
		e.backup = api.BackupStatus{State: api.BackupRunning, Stage: stageKey(raw)}
		st := e.backup
		e.mu.Unlock()
		e.notify("backup", st)
	})
	if err != nil {
		return failed(err)
	}
	stage := stageDoneUnencrypt
	switch {
	case res.UsedSettings:
		stage = stageDoneAutomatic
	case cfg.HasPassword:
		// R4: a key exists but no location, so a plain local backup was made
		stage = stageDoneKeyNoPlace
	}
	params := map[string]string{"backup_file": res.Name, "encrypted": boolStr(res.UsedSettings), "stage": stage}
	// What Home Assistant says about the finished backup (size, protected):
	// the backup step shows it before the person decides on a copy. A failed
	// read only means the page shows less; the backup itself is made.
	if files, derr := s.BackupDetails(ctx, res.ID); derr == nil {
		if _, bf, ok := pickBackupFile(files, local); ok && bf.Size > 0 {
			params["size_bytes"] = strconv.FormatInt(bf.Size, 10)
			params["protected"] = boolStr(bf.Protected)
		}
	}
	en := e.newEntry(base, kindSafetyBackup, res.ID, "change.safety_backup.done", params, nil)
	if _, err := e.appendEntry(en, func(d *state.Data) {
		if d.BaseURL == base {
			setStep(d, api.StepBackup, api.StatusDone)
		}
	}); err != nil {
		return failed(err)
	}
	return api.BackupStatus{State: api.BackupDone, Stage: stage, BackupID: res.ID, Name: res.Name}
}

// BackupStatus returns the safety backup's status. After a restart, a backup
// made earlier in this state file is reported as done.
func (e *Engine) BackupStatus() api.BackupStatus {
	return e.decorate(e.backupStatus())
}

func (e *Engine) backupStatus() api.BackupStatus {
	// the status and the stored state are read under one lock: a backup that
	// starts and ends in between cannot show up as "done" while it still holds
	// the busy flag
	e.mu.Lock()
	st := e.backup
	d := e.store.Get()
	e.mu.Unlock()
	if st.State != api.BackupIdle {
		return st
	}
	if stepStatus(d, api.StepBackup) != api.StatusDone {
		return st
	}
	for i := len(d.Journal) - 1; i >= 0; i-- {
		j := d.Journal[i]
		if j.Kind == kindSafetyBackup && j.Undo["base_url"] == d.BaseURL {
			stage := stageDoneUnencrypt
			if j.Params["encrypted"] == "true" {
				stage = stageDoneAutomatic
			}
			if st := j.Params["stage"]; strings.HasPrefix(st, stagePrefix) {
				stage = st
			}
			return api.BackupStatus{State: api.BackupDone, Stage: stage, BackupID: j.Target, Name: j.Params["backup_file"]}
		}
	}
	return st
}

func boolStr(b bool) string {
	if b {
		return "true"
	}
	return "false"
}
