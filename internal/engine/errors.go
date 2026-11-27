package engine

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"syscall"

	"github.com/plainhome/ai-connector/internal/api"
	"github.com/plainhome/ai-connector/internal/assistants"
	"github.com/plainhome/ai-connector/internal/ha"
	"github.com/plainhome/ai-connector/internal/haws"
)

// Error is every error the engine returns. Key is a text key in
// catalog/locales/en/engine.json (or config.* from internal/assistants);
// Detail is optional and secret-free (method, path, status, a Home Assistant
// error code); Status is the HTTP status the server should answer with.
type Error struct {
	Key    string
	Detail string
	Status int
	// Params fill the placeholders of the text ({step}); secret-free.
	Params map[string]string
}

func (e *Error) Error() string {
	if e.Detail != "" {
		return e.Key + " (" + e.Detail + ")"
	}
	return e.Key
}

// Error keys.
const (
	keyBusy             = "engine.busy"
	keyQuitting         = "engine.quitting"
	keyCopyRunning      = "engine.copy_running"
	keyBadInput         = "engine.bad_input"
	keyBadAddress       = "engine.bad_address"
	keyNotHA            = "engine.not_home_assistant"
	keyTryHTTPS         = "engine.try_https"
	keyUnreachable      = "engine.unreachable"
	keyOffNetwork       = "engine.off_network"
	keyMacLocalNetwork  = "engine.mac_local_network"
	keyNotOnboarded     = "engine.not_onboarded"
	keyNoAddress        = "engine.no_address"
	keyNoOrigin         = "engine.no_origin"
	keyNotSignedIn      = "engine.not_signed_in"
	keySessionExpired   = "engine.session_expired"
	keySignInBadState   = "engine.signin_bad_state"
	keySignInNotStarted = "engine.signin_not_started"
	keySignInExpired    = "engine.signin_expired"
	keySignInFailed     = "engine.signin_failed"
	keyNotReachable     = "engine.step_not_reachable"
	keyNotReachableStep = "engine.step_not_reachable.step"
	keyNotSignedInGoto  = "engine.not_signed_in.goto"
	keyHARefused        = "engine.ha_refused"
	keyInternal         = "engine.internal"
	// The journal could not be written (N5: one key per true sentence).
	keyStateNothing     = "engine.state_write_failed.nothing_changed"
	keyStateReverted    = "engine.state_write_failed.reverted"
	keyStateStale       = "engine.state_write_failed.list_stale"
	keyBackupUnrecorded = "engine.backup_not_recorded"
	keyDiscoverFailed   = "engine.discover_failed"
	keyFactsFailed      = "engine.facts_failed"

	keyBackupFailed      = "engine.backup_failed"
	keyBackupNotFound    = "engine.backup_not_found"
	keyBackupRefused     = "engine.backup_refused"
	keyConnectionLost    = "engine.connection_lost"
	keyNoLocalAgent      = "engine.no_local_backup_location"
	keyBackupTimeout     = "engine.backup_timeout"
	keyNoAssistant       = "engine.no_assistant"
	keyAssistantNotAvail = "engine.assistant_not_available"
	keyEntityGone        = "engine.entity_gone"
	keyPathNotStorable   = "config.path_not_storable"
	keyMcpSeveral        = "engine.mcp_several_entries"
	keyMcpUnreadable     = "engine.mcp_scope_unreadable"
	keyKeepCheckFailed   = "engine.keep_check_failed"
	keyPlanChanged       = "engine.plan_changed"
	// Taking a change back after a failure did not work: what is left, per kind.
	keyCompMcpEntry            = "engine.compensation_failed.mcp_entry"
	keyCompMcpNarrow           = "engine.compensation_failed.mcp_entry_narrow"
	keyCompMcpScope            = "engine.compensation_failed.mcp_scope"
	keyCompExpose              = "engine.compensation_failed.expose"
	keyCompToken               = "engine.compensation_failed.token"
	keyCompConfig              = "engine.compensation_failed.config_file"
	keyCompBackups             = "engine.compensation_failed.backups"
	keyMcpRemovedAgain         = "engine.mcp_entry_removed_again"
	keyTokenUnrecorded         = "engine.token_unrecorded"
	keySignInOtherHost         = "engine.signin_other_host"
	keyUndoOtherHost           = "engine.undo_other_host"
	keyUndoSuperseded          = "engine.undo_superseded"
	keyUndoSafetyBackup        = "engine.undo_safety_backup"
	keyUndoFileUnknown         = "engine.undo_file_unknown"
	keyRiskyNotConfirmed       = "engine.risky_not_confirmed"
	keyNotAttempted            = "engine.not_attempted"
	keyMcpCannotNarrowNew      = "engine.mcp_cannot_narrow.new"
	keyMcpCannotNarrowExisting = "engine.mcp_cannot_narrow.existing"
	keyConfigNotConfirm        = "engine.config_not_confirmed"
	keyTokenRolledBack         = "engine.token_rolled_back"
	keyUnknownAgent            = "engine.unknown_agent"
	keyUnknownJournal          = "engine.unknown_journal_id"
	keyUndoSkipped             = "engine.undo_skipped_changed"
	keyUndoNotPossible         = "engine.undo_not_possible"

	// The Full helper level.
	keyFullNeedsSupervisor    = "engine.full_needs_supervisor"
	keyFullNotConfirmed       = "engine.full_not_confirmed"
	keyFullPathNotStorable    = "engine.full_path_not_storable"
	keySSHAppNotInStore       = "engine.ssh_app_not_in_store"
	keySSHKeyInTheWay         = "engine.ssh_key_in_the_way"
	keySSHKeyFailed           = "engine.ssh_key_failed"
	keyProfileDamaged         = "engine.profile_damaged"
	keyProfileLink            = "engine.profile_link"
	keyProfileUnreadable      = "engine.profile_unreadable"
	keyProfileForeign         = "engine.profile_foreign_block"
	keyRulesFailed            = "engine.rules_failed"
	keyProfileWriteFailedGone = "engine.profile_write_failed.key_removed"
	keyTokenFailedGone        = "engine.token_failed.key_removed"
	keyTokenDeleteRefused     = "engine.token_delete_refused"
	keyProfileWriteFailed     = "engine.profile_write_failed"
	keySSHAppInstall          = "engine.ssh_app_install_failed"
	keySSHAppConfig           = "engine.ssh_app_config_failed"
	keySSHAppNotStarted       = "engine.ssh_app_not_started"
	keySSHAppUnusable         = "engine.ssh_app_unusable"
	keySSHUnreachable         = "engine.ssh_unreachable"
	keySSHLoginRefused        = "engine.ssh_login_refused"
	keySSHLoginFailed         = "engine.ssh_login_failed"
	keySSHHostKeyChanged      = "engine.ssh_host_key_changed"
	keyWorkdirChanged         = "engine.workdir_changed"
	keyWorkdirFetch           = "engine.workdir_fetch_failed"
	keyWorkdirTooBig          = "engine.workdir_too_big"
	keyWorkdirKeptSuffix      = ".kept"
	keyCompSSHKey             = "engine.compensation_failed.ssh_key"
	keyCompSSHApp             = "engine.compensation_failed.ssh_app"
	keyCompProfile            = "engine.compensation_failed.profile"
	keyCompWorkdir            = "engine.compensation_failed.workdir"
	keyCompInstructions       = "engine.compensation_failed.instructions"
	keyUndoWorkdir            = "engine.undo_workdir"
	keyUndoNoSupervisor       = "engine.undo_ssh_app_no_supervisor"
	keyWorkdirUnrecorded      = "engine.workdir_unrecorded"
	keyUndoSSHKeyFailed       = "engine.undo_ssh_key_failed"
	keyUndoProfileFailed      = "engine.undo_profile_failed"
	keyHelperNotPossible      = "engine.helper_not_possible"
	keyHelpersFailed          = "engine.helpers_failed"
	keySSHConfigInTheWay      = "engine.ssh_config_in_the_way"
	keyUndoSSHConfigFailed    = "engine.undo_ssh_config_failed"
	keyInstructionsFailed     = "engine.instructions_failed"
	keyUndoInstructionsFailed = "engine.undo_instructions_failed"
	keyFolderMissing          = "engine.folder_missing"
	keyFolderOpenFailed       = "engine.folder_open_failed"
	keyReportFailed           = "engine.report_failed"
	keyReportNone             = "engine.report_none"
	keyReportFolderFailed     = "engine.report_folder_failed"
	keyTriedNotConnected      = "engine.tried_not_connected"
	keyFolderNotOurs          = "engine.folder_not_ours"
	keyFolderLive             = "engine.folder_live"
	keyFolderBusy             = "engine.folder_busy"

	// fix wave of the Full level
	keyUndoKnownHostsFailed   = "engine.undo_known_hosts_failed"
	keySSHPortsTaken          = "engine.ssh_ports_taken"
	keySSHAppLoginUnsupported = "engine.ssh_app_login_unsupported"

	keyVerifyUnauthorized = "engine.verify.unauthorized"
	keyVerifyNoMCP        = "engine.verify.mcp_missing"
	keyVerifyNoTools      = "engine.verify.no_tools"
	keyVerifyFailed       = "engine.verify.failed"
)

func errBusy() *Error         { return &Error{Key: keyBusy, Status: http.StatusConflict} }
func errQuitting() *Error     { return &Error{Key: keyQuitting, Status: http.StatusConflict} }
func errNotSignedIn() *Error  { return &Error{Key: keyNotSignedIn, Status: http.StatusUnauthorized} }
func errNotReachable() *Error { return &Error{Key: keyNotReachable, Status: http.StatusConflict} }

// errNotSignedInToGo: a step after Sign in was asked for without a sign-in.
func errNotSignedInToGo() *Error {
	return &Error{Key: keyNotSignedInGoto, Status: http.StatusUnauthorized}
}

// errNotReachableAt names the step to finish first (an id, shown by the
// wizard as the step's title). Without one the text stays general.
func errNotReachableAt(step api.StepID) *Error {
	if step == "" {
		return errNotReachable()
	}
	return &Error{Key: keyNotReachableStep, Status: http.StatusConflict, Params: map[string]string{"step": string(step)}}
}

// errNoSupervisor: Home Assistant has no Supervisor (Container, Core), so
// the Full helper level cannot be set up.
func errNoSupervisor() *Error {
	return &Error{Key: keyFullNeedsSupervisor, Status: http.StatusConflict}
}
func errBadInput(f string) *Error {
	return &Error{Key: keyBadInput, Detail: f, Status: http.StatusBadRequest}
}

// mapErr turns any error into an *Error with a distinct key. It never puts an
// error's text into Detail unless the type is known to be secret-free.
func mapErr(err error) *Error {
	if err == nil {
		return nil
	}
	var ee *Error
	if errors.As(err, &ee) {
		return ee
	}
	var ae *assistants.Error
	if errors.As(err, &ae) {
		st := http.StatusInternalServerError
		if ae.Key == assistants.KeyForeignEntry {
			st = http.StatusBadRequest
		}
		return &Error{Key: ae.Key, Status: st}
	}
	switch {
	case errors.Is(err, errOffNetwork):
		// first: the typed cause survives every layer, and nothing else may be reported this way
		return &Error{Key: keyOffNetwork, Status: http.StatusBadGateway}
	case errors.Is(err, ha.ErrSessionExpired), errors.Is(err, ha.ErrSessionClosed):
		return &Error{Key: keySessionExpired, Status: http.StatusUnauthorized}
	case errors.Is(err, ha.ErrNotHomeAssistant):
		return &Error{Key: keyNotHA, Status: http.StatusBadGateway}
	case errors.Is(err, ha.ErrTryHTTPS):
		return &Error{Key: keyTryHTTPS, Status: http.StatusBadRequest}
	case errors.Is(err, ha.ErrBadState):
		return &Error{Key: keySignInBadState, Status: http.StatusBadRequest}
	case errors.Is(err, ha.ErrNoPendingSignIn):
		return &Error{Key: keySignInNotStarted, Status: http.StatusConflict}
	case errors.Is(err, ha.ErrSignInExpired):
		return &Error{Key: keySignInExpired, Status: http.StatusBadRequest}
	}
	var he *haws.Error
	if errors.As(err, &he) {
		return &Error{Key: keyHARefused, Detail: "code " + he.Code, Status: http.StatusBadGateway}
	}
	var le *lostError
	if errors.As(err, &le) {
		return &Error{Key: keyConnectionLost, Detail: le.call, Status: http.StatusBadGateway}
	}
	var hc *haCallErr
	if errors.As(err, &hc) && !isTransport(err) && !errors.Is(err, context.DeadlineExceeded) && !errors.Is(err, context.Canceled) {
		var ne net.Error
		if !errors.As(err, &ne) {
			return &Error{Key: keyHARefused, Detail: hc.call, Status: http.StatusBadGateway}
		}
	}
	var se *ha.StatusError
	if errors.As(err, &se) {
		return &Error{Key: keyHARefused, Detail: se.Error(), Status: http.StatusBadGateway}
	}
	var ne net.Error
	if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) || errors.As(err, &ne) ||
		errors.Is(err, haws.ErrRedirect) || isTransport(err) {
		return &Error{Key: keyUnreachable, Status: http.StatusBadGateway}
	}
	return &Error{Key: keyInternal, Status: http.StatusInternalServerError}
}

// macLocalNetwork: on macOS a program that has not been allowed to reach the
// local network (or has not been asked yet) fails at once with "no route to
// host", also for a computer that is plainly there. On the other systems the
// same error keeps its old meaning. A secret-free, fixed answer.
func macLocalNetwork(goos string, err error) *Error {
	if goos == "darwin" && errors.Is(err, syscall.EHOSTUNREACH) {
		return &Error{Key: keyMacLocalNetwork, Status: http.StatusBadGateway}
	}
	return nil
}

// mapErrOS is mapErr with the macOS local network refusal told apart. It
// leaves an expired session and the like alone.
func mapErrOS(goos string, err error) *Error {
	ee := mapErr(err)
	if ee.Key == keySessionExpired || ee.Key == keyNotHA || ee.Key == keyTryHTTPS {
		return ee
	}
	if m := macLocalNetwork(goos, err); m != nil {
		return m
	}
	return ee
}

// sshUnreachable is the answer for an SSH connection that could not be made.
func sshUnreachable(goos, host string, err error) *Error {
	if errors.Is(err, errOffNetwork) {
		return &Error{Key: keyOffNetwork, Status: http.StatusBadGateway}
	}
	if m := macLocalNetwork(goos, err); m != nil {
		return m
	}
	return &Error{Key: keySSHUnreachable, Status: http.StatusBadGateway, Params: map[string]string{"host": host}}
}

// transportError marks errors from the real Home Assistant client that mean
// "no usable answer" (ha's errors are plain strings like "GET /x: request failed").
type transportError struct {
	what    string
	noRoute bool // the failure was "no route to host"
}

func (t *transportError) Error() string { return t.what + ": no answer" }

// Is answers for the one cause that matters (macOS refusing the local
// network). There is no Unwrap: the errno is a net.Error and would change the
// mapping on every system.
func (t *transportError) Is(target error) bool { return t.noRoute && target == syscall.EHOSTUNREACH }

func isTransport(err error) bool {
	var te *transportError
	return errors.As(err, &te)
}

// lostError: the connection to Home Assistant dropped, closed or timed out
// while a call was in flight. Whether a change call took effect is unknown;
// it is never resent. Read-only calls are retried once (retry.go).
type lostError struct{ call string }

func (l *lostError) Error() string { return l.call + ": connection lost" }

// haCallErr marks a failure of one named Home Assistant call so the detail
// can name it. Only the call name goes into Detail.
type haCallErr struct {
	call string
	err  error
}

func (h *haCallErr) Error() string { return fmt.Sprintf("%s: %v", h.call, h.err) }
func (h *haCallErr) Unwrap() error { return h.err }

func newTransportError(what string, err error) *transportError {
	t := &transportError{what: what}
	if errors.Is(err, syscall.EHOSTUNREACH) {
		t.noRoute = true
	}
	return t
}
