package engine

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/plainhome/ai-connector/internal/api"
	"github.com/plainhome/ai-connector/internal/state"
)

// The emergency kit is proven, not ticked (design 5.2 step 9). The person
// gives one of two proofs, and the program compares it with the key Home
// Assistant uses at that moment. The key is read by the Home Assistant layer
// (KeyMatches) and handed to a comparison function that lives only for that
// call; it is never stored, returned, logged, journalled, put in an error or
// an event. Only yes or no comes back.
//
// What Home Assistant's kit file holds (measured 2026-11-23 on 2026.11.2):
// a UTF-8 text file, LF line ends, named home_assistant_backup_emergency_kit_
// <date>.txt: a title, a description, the date, the instance name, the URL, a
// translated label "Encryption key:" and then the key on a line of its own,
// and a link. The label is translated, so the match does not depend on it:
// the key must stand as a whole whitespace-separated word in the text, never
// as a piece of a longer one.
const (
	// KitMaxBytes bounds the proof (a kit file is under 500 bytes).
	KitMaxBytes = 64 << 10
	kitTries    = 5
	kitWindow   = time.Minute

	kindKitProof = "kit_proof"

	keyKitRate  = "engine.kit_rate_limited"
	keyKitNoKey = "engine.kit_no_key"
)

// keyInText reports whether key stands in text as a whole word. Every word is
// compared and there is no early exit on a match; subtle.ConstantTimeCompare
// itself returns at once for a word of another length, so this is not constant
// time for the lengths (harmless: the file is the person's own, only yes or no
// leaves).
func keyInText(text string) func(key string) bool {
	words := strings.Fields(text)
	return func(key string) bool {
		found := 0
		for _, w := range words {
			found |= subtle.ConstantTimeCompare([]byte(w), []byte(key))
		}
		return found == 1
	}
}

// keyEndsWith reports whether the last four characters of key are four.
func keyEndsWith(four string) func(key string) bool {
	return func(key string) bool {
		if utf8.RuneCountInString(four) != 4 || utf8.RuneCountInString(key) < 4 {
			return false
		}
		r := []rune(key)
		return subtle.ConstantTimeCompare([]byte(string(r[len(r)-4:])), []byte(four)) == 1
	}
}

// kitAttempt counts one try against the limit (five a minute). It returns the
// seconds to wait when the limit is reached.
func (e *Engine) kitAttempt() (wait int, ok bool) {
	now := e.now()
	e.mu.Lock()
	defer e.mu.Unlock()
	keep := e.kitTries[:0]
	for _, t := range e.kitTries {
		if now.Sub(t) < kitWindow {
			keep = append(keep, t)
		}
	}
	e.kitTries = keep
	if len(e.kitTries) >= kitTries {
		w := int((kitWindow - now.Sub(e.kitTries[0])).Seconds()) + 1
		if w < 1 {
			w = 1
		}
		return w, false
	}
	e.kitTries = append(e.kitTries, now)
	return 0, true
}

// VerifyKit checks one proof (the text of the kit file, or the last four
// characters of the key) against the key Home Assistant uses now. On yes it
// sets the "kit saved" mark, exactly as the old tick did. It answers only yes
// or no; a wrong proof is a normal answer, not an error.
func (e *Engine) VerifyKit(ctx context.Context, req api.KitVerifyRequest) (api.KitVerifyResult, error) {
	var match func(string) bool
	switch {
	case req.File != "" && req.Last4 == "":
		if len(req.File) > KitMaxBytes {
			return api.KitVerifyResult{}, errBadInput("file")
		}
		match = keyInText(req.File)
	case req.Last4 != "" && req.File == "":
		four := strings.TrimSpace(req.Last4)
		if utf8.RuneCountInString(four) != 4 {
			return api.KitVerifyResult{}, errBadInput("last4")
		}
		match = keyEndsWith(four)
	default:
		return api.KitVerifyResult{}, errBadInput("proof")
	}
	s, err := e.session()
	if err != nil {
		return api.KitVerifyResult{}, err
	}
	d := e.store.Get()
	// the proof is offered from the safety backup step on (the backup must exist)
	if !reachable(d, api.StepBackup) || !safetyBackupFor(d, d.BaseURL) {
		return api.KitVerifyResult{}, errNotReachableAt(blockingStep(d, api.StepBackups))
	}
	if wait, ok := e.kitAttempt(); !ok {
		return api.KitVerifyResult{}, &Error{Key: keyKitRate, Detail: strconv.Itoa(wait), Status: http.StatusTooManyRequests}
	}
	base := d.BaseURL
	// the callback sees the key, so the fingerprint is made there; only the
	// short fingerprint leaves it (never the key)
	var fp string
	matched, hasKey, err := s.KeyMatches(ctx, func(key string) bool {
		fp = keyFingerprint(d.InstallID, key)
		return match(key)
	})
	if err != nil {
		return api.KitVerifyResult{}, e.fail(err)
	}
	if !hasKey {
		return api.KitVerifyResult{}, &Error{Key: keyKitNoKey, Status: http.StatusConflict}
	}
	if matched {
		// the mark is per Home Assistant: a journal entry of its own (kept, never
		// undone) and, for a key of ours, the old kit_saved flag
		now := e.store.Get()
		if proof, ok := kitProof(now, base, "proven"); ok && proof.Undo["key_fp"] == fp {
			if err := e.store.Update(func(d *state.Data) {
				if d.BaseURL == base {
					markKitSaved(d, base)
				}
			}); err != nil {
				return api.KitVerifyResult{}, e.fail(err)
			}
		} else {
			en := e.newEntry(base, kindKitProof, "emergency_kit", "change.kit_proof.proven", nil, map[string]string{"state": "proven", "key_fp": fp})
			if _, err := e.appendEntry(en, func(d *state.Data) {
				if d.BaseURL == base {
					markKitSaved(d, base)
				}
			}); err != nil {
				return api.KitVerifyResult{}, e.fail(err)
			}
		}
	}
	return api.KitVerifyResult{OK: matched}, nil
}

// KitWaive records the one deliberate way out: the person goes on without
// proving the emergency kit and says they understand what that means. It is
// journalled ("went on without proving the kit") and shown on the last page.
func (e *Engine) KitWaive(ctx context.Context, req api.KitWaiveRequest) (api.KitVerifyResult, error) {
	if !req.Understood {
		return api.KitVerifyResult{}, errBadInput("understood")
	}
	if _, err := e.session(); err != nil {
		return api.KitVerifyResult{}, err
	}
	d := e.store.Get()
	if !reachable(d, api.StepBackups) {
		return api.KitVerifyResult{}, errNotReachableAt(blockingStep(d, api.StepBackups))
	}
	base := d.BaseURL
	if kitWaived(d, base) {
		return api.KitVerifyResult{OK: true}, nil
	}
	en := e.newEntry(base, kindKitProof, "emergency_kit", "change.kit_proof.waived", nil, map[string]string{"state": "waived"})
	if _, err := e.appendEntry(en, nil); err != nil {
		return api.KitVerifyResult{}, e.fail(err)
	}
	return api.KitVerifyResult{OK: true}, nil
}

// kitProof is the newest kit_proof entry of this instance with state st.
func kitProof(d state.Data, base, st string) (state.Entry, bool) {
	for i := len(d.Journal) - 1; i >= 0; i-- {
		if j := d.Journal[i]; j.Kind == kindKitProof && j.Undo["base_url"] == base && j.Undo["state"] == st {
			return j, true
		}
	}
	return state.Entry{}, false
}

// keyFingerprint is a short scrambled form of the backup key (8 hex
// characters of a SHA-256 with a fixed prefix). The state file keeps it so that
// a proof is known to belong to one key; it cannot be turned back into the key.
func keyFingerprint(installID, key string) string {
	sum := sha256.Sum256([]byte("plainhome-ai-connector kit proof\x00" + installID + "\x00" + key))
	return hex.EncodeToString(sum[:4])
}

// staleKitProof checks the proof against the key Home Assistant uses now. A
// proof made for another key (the key was changed or removed) no longer counts:
// its entry is marked "stale" and the kit is asked for again. A proof without a
// fingerprint (made before this) learns the current key on the first look. Nothing is stored when Home
// Assistant cannot be asked.
func (e *Engine) staleKitProof(ctx context.Context, s homeAssistant, base string) {
	proof, ok := kitProof(e.store.Get(), base, "proven")
	if !ok {
		return
	}
	var now string
	if proof.Undo["key_fp"] == "" {
		// a proof from before fingerprints existed is honoured, and the key in use
		// at the first look is taken as the one it proved; a later change is noticed
		_, hasKey, err := s.KeyMatches(ctx, func(key string) bool {
			now = keyFingerprint(e.store.Get().InstallID, key)
			return false
		})
		if err != nil || !hasKey || now == "" {
			return
		}
		_ = e.store.Update(func(d *state.Data) {
			if d.BaseURL != base {
				return
			}
			for i := range d.Journal {
				j := &d.Journal[i]
				if j.Kind == kindKitProof && j.Undo["base_url"] == base && j.Undo["state"] == "proven" && j.Undo["key_fp"] == "" {
					j.Undo["key_fp"] = now
				}
			}
		})
		return
	}
	_, hasKey, err := s.KeyMatches(ctx, func(key string) bool {
		now = keyFingerprint(e.store.Get().InstallID, key)
		return false
	})
	if err != nil || (hasKey && now == proof.Undo["key_fp"]) {
		return
	}
	_ = e.store.Update(func(d *state.Data) {
		if d.BaseURL != base {
			return
		}
		for i := range d.Journal {
			j := &d.Journal[i]
			if j.Kind == kindKitProof && j.Undo["base_url"] == base && j.Undo["state"] == "proven" && j.Undo["key_fp"] != now {
				j.Undo["state"] = "stale"
			}
		}
		// the old "kit saved" mark belonged to the old key as well
		for i := range d.Journal {
			j := &d.Journal[i]
			if j.Kind == kindBackups && j.Undo["base_url"] == base && j.Undo["password_set"] == "true" {
				delete(j.Undo, "kit_saved")
			}
		}
	})
}

// kitProven: the person proved they hold the key of this Home Assistant (by a
// kit_proof entry, or the older kit_saved flag of a key this program set),
// and when.
func kitProven(d state.Data, base string) (bool, string) {
	if j, ok := kitProof(d, base, "proven"); ok {
		return true, j.Time
	}
	for _, j := range d.Journal {
		if j.Kind == kindBackups && j.Undo["base_url"] == base && j.Undo["password_set"] == "true" && j.Undo["kit_saved"] == "true" {
			return true, j.Time
		}
	}
	return false, ""
}

// kitWaived: the person went on without proving the kit (a waiver is recorded).
// This does not look at a later proof: callers ask kitProven first, and a proof
// wins over a waiver.
func kitWaived(d state.Data, base string) bool {
	_, ok := kitProof(d, base, "waived")
	return ok
}

// kitOutstanding: the emergency kit is asked for and neither proven nor
// waived. It holds for a key this program set up (not yet confirmed) and for
// encrypted automatic backups that were already there and are left alone: a
// backup without its key is the same danger whoever set the key up.
func kitOutstanding(d state.Data, cfg backupConfig, base string) bool {
	if kitWaived(d, base) {
		return false
	}
	if kitNeeded(d, base) {
		return true
	}
	proven, _ := kitProven(d, base)
	return cfg.HasPassword && automaticOn(cfg) && !proven
}
