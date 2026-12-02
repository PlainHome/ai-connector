package engine

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"strings"

	"github.com/plainhome/ai-connector/internal/api"
	"github.com/plainhome/ai-connector/internal/ha"
	"github.com/plainhome/ai-connector/internal/links"
	"github.com/plainhome/ai-connector/internal/state"
)

// Home Assistant floor.
// The Model Context Protocol Server entry can be limited only from 2026.10.0 (measured 2026-11-29 on 2026.4.4, 2026.6.4, 2026.8.3, 2026.9.4 and 2026.10.0).
const minYear, minMonth = 2026, 10

// Check reads the facts and decides whether the wizard may go on.
func (e *Engine) Check(ctx context.Context) (api.CheckResult, error) {
	res, _, err := e.check(ctx, false)
	return res, err
}

// userFingerprint is a short hash of who is signed in: the id Home Assistant gives,
// the name only when there is none. It is stored instead of the name.
func userFingerprint(f ha.Facts) string {
	who := "id:" + f.UserID
	if f.UserID == "" {
		if f.UserName == "" {
			return ""
		}
		who = "name:" + f.UserName
	}
	sum := sha256.Sum256([]byte("plainhome-ai-connector user\x00" + who))
	return hex.EncodeToString(sum[:8])
}

// check is Check; it also returns the fingerprint of the signed-in user. quiet leaves
// the telling of the change to the caller (the silent check after a restart).
func (e *Engine) check(ctx context.Context, quiet bool) (api.CheckResult, string, error) {
	s, err := e.session()
	if err != nil {
		return api.CheckResult{}, "", err
	}
	d := e.store.Get()
	if !reachable(d, api.StepCheck) {
		return api.CheckResult{}, "", errNotReachableAt(blockingStep(d, api.StepCheck))
	}
	f, err := s.Facts(ctx)
	if err != nil {
		ee := e.fail(err)
		if ee.Key == keyInternal {
			ee = &Error{Key: keyFactsFailed, Status: http.StatusBadGateway}
		}
		return api.CheckResult{}, "", ee
	}
	facts := api.Facts{Version: f.Version, InstallationType: f.InstallationType, IsAdmin: f.IsAdmin,
		UserName: f.UserName, LocationName: f.LocationName, HasSupervisor: f.HasSupervisor}
	res := api.CheckResult{Facts: facts, Problems: problemsFor(facts, links.Resolve(d.BaseURL, facts.Version))}
	res.OK = true
	for _, p := range res.Problems {
		if p.Severity == api.SeverityBlock {
			res.OK = false
		}
	}
	base := d.BaseURL
	// facts belong to the session's instance and are kept only while that
	// session is still the current one for the stored address (M8)
	e.mu.Lock()
	if e.sess == s && s.BaseURL() == e.store.Get().BaseURL {
		e.facts = &facts
	}
	e.mu.Unlock()
	if s.BaseURL() != base {
		return api.CheckResult{}, "", &Error{Key: keySignInOtherHost, Status: http.StatusConflict}
	}
	fp := userFingerprint(f)
	if err := e.store.Update(func(d *state.Data) {
		if d.BaseURL != base {
			return
		}
		if res.OK {
			setStep(d, api.StepCheck, api.StatusDone)
			// The silent check after a restart passes without a page the person saw: it does not
			// make anybody "the user". The visible check does.
			if !quiet {
				d.User = fp
			}
		} else {
			setStep(d, api.StepCheck, api.StatusBlocked)
		}
	}); err != nil {
		return api.CheckResult{}, "", e.fail(err)
	}
	if !quiet {
		e.notifyState()
	}
	return *res.Normalize(), fp, nil
}

// versionReadable: the version starts with year.month numbers.
func versionReadable(v string) bool {
	return ha.VersionAtLeast(v, 0, 0)
}

// problemsFor is the pure decision of Check.
func problemsFor(f api.Facts, l map[string]string) []api.Problem {
	var out []api.Problem
	if !f.IsAdmin {
		out = append(out, api.Problem{Code: "not_admin", Severity: api.SeverityBlock, Text: "problem.not_admin", Link: l["profile_security"]})
	}
	if !versionReadable(f.Version) {
		out = append(out, api.Problem{Code: "version_unknown", Severity: api.SeverityBlock, Text: "problem.version_unknown", Link: l["updates"]})
	} else if !ha.VersionAtLeast(f.Version, minYear, minMonth) {
		out = append(out, api.Problem{Code: "version_too_old", Severity: api.SeverityBlock, Text: "problem.version_too_old", Link: l["updates"]})
	}
	switch {
	case f.InstallationType == "":
		out = append(out, api.Problem{Code: "install_type_unknown", Severity: api.SeverityInfo, Text: "problem.install_type_unknown"})
	case strings.Contains(strings.ToLower(f.InstallationType), "container"):
		out = append(out, api.Problem{Code: "container_limited", Severity: api.SeverityInfo, Text: "problem.container_limited"})
	case strings.Contains(strings.ToLower(f.InstallationType), "core"):
		out = append(out, api.Problem{Code: "core_limited", Severity: api.SeverityInfo, Text: "problem.core_limited"})
	}
	if out == nil {
		out = []api.Problem{}
	}
	return out
}
