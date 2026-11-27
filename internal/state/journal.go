package state

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"net/url"
	"regexp"
	"strings"
	"time"
)

var (
	jwtShape = regexp.MustCompile(`eyJ[A-Za-z0-9_-]{30,}`)
	hexRun   = regexp.MustCompile(`[0-9A-Fa-f]{64,}`)
	tokRun   = regexp.MustCompile(`[A-Za-z0-9+_=-]{40,}`)
	upper    = regexp.MustCompile(`[A-Z]`)
	lower    = regexp.MustCompile(`[a-z]`)
	digit    = regexp.MustCompile(`[0-9]`)
)

// ContainsSecretShape reports whether s looks like a token:
//
//	(a) a JWT shape: "eyJ" followed by 30 or more base64url characters;
//	(b) a run of 64 or more hexadecimal characters (Home Assistant refresh
//	    tokens are 128 hex; a 32-hex id is allowed);
//	(c) a run of 40 or more characters from [A-Za-z0-9+_=-] that contains an
//	    upper-case letter, a lower-case letter and a digit (random tokens are
//	    mixed; entity ids and slugs are single-case).
//
// Everything else passes, so long entity ids and URLs stay storable.
//
// It is a safety net, not a guarantee, and cannot catch: short secrets (such as
// a 28-character backup password), or single-case tokens. '/' is not in the run
// alphabet of (c) so that file paths and URLs are never refused; the cost is
// that base64 with frequent '/' characters can slip past the shape check. The engine must never put a secret in an Entry in the first place.
func ContainsSecretShape(s string) bool {
	if jwtShape.MatchString(s) || hexRun.MatchString(s) {
		return true
	}
	for _, run := range tokRun.FindAllString(s, -1) {
		if upper.MatchString(run) && lower.MatchString(run) && digit.MatchString(run) {
			return true
		}
	}
	return false
}

func checkEntry(e Entry) error {
	fields := []string{e.Kind, e.Target, e.Text, e.ID, e.Time}
	for k, v := range e.Params {
		fields = append(fields, k, v)
	}
	for k, v := range e.Undo {
		fields = append(fields, k, v)
	}
	if err := checkFields(fields...); err != nil {
		return err
	}
	if e.Time != "" {
		if _, err := time.Parse(time.RFC3339, e.Time); err != nil {
			return fmt.Errorf("state: journal entry refused: time is not RFC 3339")
		}
	}
	return nil
}

// checkFields refuses any secret-shaped value. The value is deliberately not
// included in the error.
func checkFields(vals ...string) error {
	for _, v := range vals {
		if ContainsSecretShape(v) {
			return fmt.Errorf("state: refused: a value looks like a secret")
		}
	}
	return nil
}

func checkData(d Data) error {
	vals := []string{d.Lang, d.Theme, d.Current, d.BaseURL, d.BaseHow, d.InstallID, d.User}
	for k, v := range d.Steps {
		vals = append(vals, k, v)
	}
	if err := checkFields(vals...); err != nil {
		return err
	}
	if d.BaseURL != "" {
		u, err := url.Parse(d.BaseURL)
		if err != nil || u.User != nil || strings.Contains(u.Host, "@") {
			return fmt.Errorf("state: refused: base URL is invalid or carries credentials")
		}
	}
	return nil
}

func newID(taken map[string]bool) (string, error) {
	for i := 0; i < 8; i++ {
		var b [4]byte
		if _, err := rand.Read(b[:]); err != nil {
			return "", err
		}
		id := hex.EncodeToString(b[:])
		if !taken[id] {
			return id, nil
		}
	}
	return "", fmt.Errorf("state: could not make a unique journal id")
}

// Append journals e and returns its id (short random hex). Any Entry with a
// secret-shaped value is refused and nothing is written. Time is set if empty.
func (s *Store) Append(e Entry) (string, error) {
	e.ID = ""
	e.Undone = false
	if err := checkEntry(e); err != nil {
		return "", err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	taken := map[string]bool{}
	for _, x := range s.data.Journal {
		taken[x.ID] = true
	}
	id, err := newID(taken)
	if err != nil {
		return "", err
	}
	e.ID = id
	if e.Time == "" {
		e.Time = time.Now().UTC().Format(time.RFC3339)
	}
	e.Params, e.Undo = copyMap(e.Params), copyMap(e.Undo)
	if err := s.updateLocked(func(d *Data) { d.Journal = append(d.Journal, e) }); err != nil {
		return "", err
	}
	return id, nil
}

// MarkUndone flags the entry with id as undone.
func (s *Store) MarkUndone(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	found := false
	for _, e := range s.data.Journal {
		if e.ID == id {
			found = true
		}
	}
	if !found {
		return fmt.Errorf("state: no journal entry %q", id)
	}
	return s.updateLocked(func(d *Data) {
		for i := range d.Journal {
			if d.Journal[i].ID == id {
				d.Journal[i].Undone = true
			}
		}
	})
}
