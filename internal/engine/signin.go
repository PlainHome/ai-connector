package engine

import (
	"context"
	"net/http"

	"github.com/plainhome/ai-connector/internal/api"
	"github.com/plainhome/ai-connector/internal/state"
)

// SignInBegin returns the URL of Home Assistant's own sign-in page.
func (e *Engine) SignInBegin() (api.SignInBeginResponse, error) {
	d := e.store.Get()
	e.mu.Lock()
	origin := e.origin
	e.mu.Unlock()
	if d.BaseURL == "" || !finished(stepStatus(d, api.StepFind)) {
		return api.SignInBeginResponse{}, &Error{Key: keyNoAddress, Status: http.StatusConflict}
	}
	if origin == "" {
		return api.SignInBeginResponse{}, &Error{Key: keyNoOrigin, Status: http.StatusInternalServerError}
	}
	u, err := e.flow.Begin(d.BaseURL, origin)
	if err != nil {
		return api.SignInBeginResponse{}, &Error{Key: keyInternal, Status: http.StatusInternalServerError}
	}
	return api.SignInBeginResponse{AuthorizeURL: u}, nil
}

// SignInComplete trades the callback's state and code for a session. A wrong
// state is refused and leaves the pending sign-in alive.
func (e *Engine) SignInComplete(ctx context.Context, st, code string) (api.State, error) {
	if e.isBusy() {
		return api.State{}, errBusy() // M2: not while a long call uses the session
	}
	s, err := e.complete(ctx, st, code)
	if err != nil {
		ee := mapErrOS(e.osName(), err)
		if ee.Key == keyInternal || ee.Key == keyUnreachable {
			ee = &Error{Key: keySignInFailed, Status: http.StatusBadGateway}
		}
		return api.State{}, ee
	}
	if d := e.store.Get(); s.BaseURL() != d.BaseURL {
		// begun on one Home Assistant, the address changed since: refuse
		_ = s.Revoke(ctx)
		s.Close()
		return api.State{}, &Error{Key: keySignInOtherHost, Status: http.StatusConflict}
	}
	return e.signedIn(ctx, s)
}

func (e *Engine) signedIn(ctx context.Context, s homeAssistant) (api.State, error) {
	s = withReadRetry(s)
	e.mu.Lock()
	if e.busy {
		// checked again under the lock that swaps the session (m6)
		e.mu.Unlock()
		_ = s.Revoke(ctx)
		s.Close()
		return api.State{}, errBusy()
	}
	old := e.sess
	e.sess = s
	e.facts = nil
	e.mu.Unlock()
	if old != nil && old != s {
		_ = old.Revoke(ctx)
		old.Close()
	}
	// a wizard that was finished for this Home Assistant: the check runs by itself below
	before := e.store.Get()
	wasFinished := wizardFinished(before)
	if err := e.store.Update(func(d *state.Data) {
		setStep(d, api.StepSignin, api.StatusDone)
		// a new sign-in may be another user: Check must pass again
		setStep(d, api.StepCheck, api.StatusTodo)
		d.Current = string(api.StepCheck)
	}); err != nil {
		return api.State{}, e.fail(err)
	}
	if !wasFinished {
		e.notifyState()
		return e.State(), nil
	}
	// The wizard was finished: the check runs by itself, and nothing is announced
	// until it is known where the person lands. Only a clean pass, by the same user
	// as the one whose check passed before, leads to the last page; a state file
	// that knows no user (an older build) leaves the check page, and the check
	// stores the user when it passes.
	res, fp, err := e.check(ctx, true)
	if err == nil && res.OK && fp != "" && fp == before.User {
		if err := e.store.Update(func(d *state.Data) {
			if stepStatus(*d, api.StepCheck) == api.StatusDone && d.Current == string(api.StepCheck) {
				d.Current = string(api.StepDone)
			}
		}); err != nil {
			return api.State{}, e.fail(err)
		}
	}
	// An expired session was already announced by the call that dropped it.
	e.mu.Lock()
	dropped := e.sess == nil
	e.mu.Unlock()
	if !dropped {
		e.notifyState()
	}
	return e.State(), nil
}

// wizardFinished: the last page was reached for this state file and every step
// before it, other than the two a restart resets (sign-in and check), is done or
// skipped. The state file keeps this across a restart in the status of "done".
func wizardFinished(d state.Data) bool {
	return stepStatus(d, api.StepDone) == api.StatusDone && beforeDoneFinished(d)
}

// beforeDoneFinished: every step before the last page, other than sign-in and check,
// is done or skipped, and the safety backup of this Home Assistant is journalled.
func beforeDoneFinished(d state.Data) bool {
	if !safetyBackupFor(d, d.BaseURL) {
		return false
	}
	for _, s := range api.StepOrder {
		if s == api.StepDone {
			break
		}
		if s == api.StepSignin || s == api.StepCheck {
			continue
		}
		if !finished(stepStatus(d, s)) {
			return false
		}
	}
	return true
}
