package engine

import (
	"crypto/rand"
	"encoding/hex"
	"net/http"

	"github.com/plainhome/ai-connector/internal/state"
)

// Journal discipline (fix round 1):
//   - every entry records the instance in Undo["base_url"] (and, for the
//     wizard's texts, Params["address"]);
//   - an entry whose content is knowable before a change is checked with
//     storable() BEFORE the change;
//   - an append and any change to earlier entries happen in ONE store.Update,
//     so a failure changes neither;
//   - if the append still fails after the change, the caller compensates.

// newEntry builds a journal entry for the current instance.
func (e *Engine) newEntry(base, kind, target, text string, params, undo map[string]string) state.Entry {
	p := map[string]string{"address": base}
	for k, v := range params {
		p[k] = v
	}
	u := map[string]string{"base_url": base}
	for k, v := range undo {
		u[k] = v
	}
	return state.Entry{Kind: kind, Target: target, Text: text, Params: p, Undo: u, Time: e.nowRFC()}
}

// storable reports whether every value of en passes the state package's
// secret-shape check (which would otherwise refuse the append).
func storable(en state.Entry) bool {
	vals := []string{en.Kind, en.Target, en.Text}
	for k, v := range en.Params {
		vals = append(vals, k, v)
	}
	for k, v := range en.Undo {
		vals = append(vals, k, v)
	}
	for _, v := range vals {
		if state.ContainsSecretShape(v) {
			return false
		}
	}
	return true
}

// errStateWriteNothing: the journal write failed before any change.
func errStateWriteNothing() *Error {
	return &Error{Key: keyStateNothing, Status: http.StatusInternalServerError}
}

// errStateWriteReverted: the journal write failed after a change, and the
// change was taken back.
func errStateWriteReverted() *Error {
	return &Error{Key: keyStateReverted, Status: http.StatusInternalServerError}
}

// errComp: the change could not be taken back; key names what is left.
func errComp(key string) *Error {
	return &Error{Key: key, Status: http.StatusInternalServerError}
}

// noteCompensated: an entry whose change was taken back right after a failure.
const noteCompensated = "engine.note.compensated"

// plural picks base+".one" or base+".other" by n (English and Danish both
// have exactly these two forms). Every text with a count goes through it.
func plural(base string, n int) string {
	if n == 1 {
		return base + ".one"
	}
	return base + ".other"
}

// appendEntry appends en and applies also (changes to earlier entries) in
// one atomic update. It returns the new entry's id.
func (e *Engine) appendEntry(en state.Entry, also func(d *state.Data)) (string, error) {
	if e.failAppend != nil && e.failAppend(en.Kind) {
		return "", errStateWriteNothing() // test seam: a journal write that fails
	}
	if !storable(en) {
		return "", errStateWriteNothing()
	}
	var id string
	err := e.store.Update(func(d *state.Data) {
		taken := map[string]bool{}
		for _, j := range d.Journal {
			taken[j.ID] = true
		}
		for id == "" || taken[id] {
			var b [4]byte
			_, _ = rand.Read(b[:])
			id = hex.EncodeToString(b[:])
		}
		en.ID = id
		en.Undone = false
		d.Journal = append(d.Journal, en)
		if also != nil {
			also(d)
		}
	})
	if err != nil {
		return "", errStateWriteNothing()
	}
	return id, nil
}

// markUndone flags entry id undone (with an optional note in its params).
func (e *Engine) markUndone(id, note string) error {
	return e.store.Update(func(d *state.Data) { markIn(d, id, note) })
}

func markIn(d *state.Data, id, note string) {
	for i := range d.Journal {
		if d.Journal[i].ID != id {
			continue
		}
		d.Journal[i].Undone = true
		if note != "" {
			if d.Journal[i].Params == nil {
				d.Journal[i].Params = map[string]string{}
			}
			d.Journal[i].Params["undo_note"] = note
		}
	}
}
