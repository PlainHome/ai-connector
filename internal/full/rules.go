package full

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// RulesAction is what RulesPlan decides for the house rules of a working
// folder the program made in an earlier run.
type RulesAction int

const (
	RulesKeep     RulesAction = iota // AGENTS.md already holds the current text: nothing to do
	RulesAdd                         // there is no AGENTS.md: the current one is written
	RulesReplace                     // AGENTS.md is exactly what the program wrote: replaced
	RulesSideFile                    // AGENTS.md may have been changed (or its origin is not known): the new text goes next to it
	// RulesKeepEdited: AGENTS.md is one the program wrote (its fingerprint is
	// recorded) that the person has changed since. It is kept as it is and stays
	// the rules the assistant follows; the new text goes next to it to compare.
	// Only the house rules get this decision, never ha_ssh.ps1 or ws.py.
	RulesKeepEdited
)

// RulesName is the house rules file the program writes.
const RulesName = "AGENTS.md"

// RulesSideName is the file the new rules are saved as when AGENTS.md is not
// the program's to replace.
const RulesSideName = "AGENTS.new.md"

// timeZero: replaceFile wants a time for a dated copy, and these calls make none.
var timeZero time.Time

// ErrRulesChanged: AGENTS.md changed while the program was working on it.
var ErrRulesChanged = errors.New("AGENTS.md changed while it was being replaced")

func lf(b string) string { return strings.ReplaceAll(b, "\r\n", "\n") }

func rulesText(text string) string {
	if !strings.HasSuffix(text, "\n") {
		text += "\n"
	}
	return text
}

// RulesFingerprint identifies the exact text WriteRules or RulesApply writes.
func RulesFingerprint(text string) string { return fingerprint(rulesText(text)) }

// RulesPlan decides without writing. recordedFP is the fingerprint kept when
// the program wrote AGENTS.md ("" for a folder of an older build, which kept
// none: its file is then never replaced, because nobody can tell whether the
// person changed it).
//
// known holds earlier shipped texts, already filled with this folder's values:
// a file equal to one of them (line endings ignored) is the program's own,
// unchanged, even when no fingerprint was recorded.
func RulesPlan(dir, text, recordedFP string, known []string) (RulesAction, error) {
	act, _, err := rulesDecide(dir, text, recordedFP, known)
	return act, err
}

// RulesSideTarget is the name (inside dir) the new rules are saved under when
// AGENTS.md is not the program's to replace: AGENTS.new.md, or AGENTS.new-2.md,
// -3 ... when a file of that name is there that is not byte-identical to the
// text (a file that cannot be shown to be the program's is never overwritten).
func RulesSideTarget(dir, text string) string { return sideTarget(dir, "AGENTS.md", text) }

// RulesSideTargetFor is the name (inside dir) RulesApply saves the new rules
// under when AGENTS.md is not the program's to replace. It is RulesSideTarget,
// except that a side file holding a text the program is known to have written
// (the recorded fingerprint, or one of known, line endings ignored) is the
// program's own: it is reused and replaced by the current text, so side files
// do not pile up from one version to the next. A side file with any other
// text, a link or a hard-linked file is never overwritten. Only the house rules
// do this; the helpers' side files keep sideTarget's rule.
func RulesSideTargetFor(dir, text, recordedFP string, known []string) string {
	name, _, _ := rulesSide(dir, text, recordedFP, known)
	return name
}

// rulesSide returns the side-file name, whether the file of that name is to be
// replaced (an earlier text of the program's), and its bytes when it is.
func rulesSide(dir, text, recordedFP string, known []string) (string, bool, []byte) {
	text = rulesText(text)
	for n := 1; ; n++ {
		name := "AGENTS.new.md"
		if n > 1 {
			name = fmt.Sprintf("AGENTS.new-%d.md", n)
		}
		p := filepath.Join(dir, name)
		fi, err := os.Lstat(p)
		if errors.Is(err, fs.ErrNotExist) {
			return name, false, nil
		}
		if err != nil {
			return name, false, nil // cannot be looked at: RulesApply reports the error
		}
		if !fi.Mode().IsRegular() || linkCount(fi) != 1 {
			continue
		}
		b, err := readRegularNoFollow(p)
		if err != nil {
			continue
		}
		if string(b) == text {
			return name, false, nil
		}
		if programText(string(b), text, recordedFP, known) {
			return name, true, b
		}
	}
}

// programText: cur is, line endings ignored, the current text, the text whose
// fingerprint was recorded, or one of the known earlier texts.
func programText(cur, text, recordedFP string, known []string) bool {
	c := lf(cur)
	if c == lf(text) {
		return true
	}
	if recordedFP != "" && (fingerprint(cur) == recordedFP || fingerprint(c) == recordedFP) {
		return true
	}
	for _, k := range known {
		if c == lf(rulesText(k)) {
			return true
		}
	}
	return false
}

// sideTarget is the side-file name for the file name inside dir: AGENTS.md
// gives AGENTS.new.md, AGENTS.new-2.md ...; ha_ssh.ps1 gives ha_ssh.new.ps1 ...
func sideTarget(dir, fileName, text string) string {
	text = rulesText(text)
	ext := filepath.Ext(fileName)
	stem := strings.TrimSuffix(fileName, ext)
	for n := 1; ; n++ {
		name := stem + ".new" + ext
		if n > 1 {
			name = fmt.Sprintf("%s.new-%d%s", stem, n, ext)
		}
		fi, err := os.Lstat(filepath.Join(dir, name))
		if errors.Is(err, fs.ErrNotExist) {
			return name
		}
		if err == nil && fi.Mode().IsRegular() && linkCount(fi) == 1 {
			if b, err := readRegularNoFollow(filepath.Join(dir, name)); err == nil && string(b) == text {
				return name
			}
		}
	}
}

// rulesDecide is fileDecide for AGENTS.md, with one more outcome: a regular
// file (one link, not a symbolic link: cur is read only then) that matches no
// text of the program while the program has its record of having written
// AGENTS.md in this folder (recordedFP) is the person's own edit, RulesKeepEdited.
// Without a record the file stays RulesSideFile, since nobody can tell who wrote it.
func rulesDecide(dir, text, recordedFP string, known []string) (RulesAction, []byte, error) {
	act, cur, err := fileDecide(dir, RulesName, text, recordedFP, known)
	if err == nil && act == RulesSideFile && recordedFP != "" && cur != nil {
		return RulesKeepEdited, cur, nil
	}
	return act, cur, err
}

// fileDecide is the ownership rule for one file of the program in a working
// folder (AGENTS.md, ha_ssh.ps1, ws.py).
func fileDecide(dir, fileName, text, recordedFP string, known []string) (RulesAction, []byte, error) {
	text = rulesText(text)
	p := filepath.Join(dir, fileName)
	fi, err := os.Lstat(p)
	if errors.Is(err, fs.ErrNotExist) {
		return RulesAdd, nil, nil
	}
	if err != nil {
		return RulesKeep, nil, err
	}
	if !fi.Mode().IsRegular() || linkCount(fi) > 1 {
		return RulesSideFile, nil, nil
	}
	cur, err := readRegularNoFollow(p)
	if err != nil {
		return RulesKeep, nil, err
	}
	switch {
	case string(cur) == text:
		return RulesKeep, cur, nil
	case recordedFP != "" && fingerprint(string(cur)) == recordedFP:
		return RulesReplace, cur, nil
	}
	if c := lf(string(cur)); c == lf(text) {
		return RulesReplace, cur, nil // the current text with other line endings: written again as the program writes it
	} else {
		for _, k := range known {
			if c == lf(rulesText(k)) {
				return RulesReplace, cur, nil
			}
		}
	}
	return RulesSideFile, cur, nil
}

// RulesApply does what RulesPlan decides at this moment and returns it. A
// file that is not the program's (see RulesPlan) is never changed; with
// RulesSideFile and RulesKeepEdited the new text is saved as AGENTS.new.md
// (AGENTS.md itself is left byte for byte as it is). withClaude also makes
// CLAUDE.md ("@AGENTS.md") when there is none. Nothing is left behind on a
// failure.
func RulesApply(dir, text, recordedFP string, known []string, withClaude bool) (RulesAction, string, error) {
	text = rulesText(text)
	act, cur, err := rulesDecide(dir, text, recordedFP, known)
	if err != nil {
		return act, "", err
	}
	side := ""
	agents := filepath.Join(dir, "AGENTS.md")
	switch act {
	case RulesAdd:
		if err := createExcl(agents, []byte(text), 0o644); err != nil {
			return act, side, err
		}
	case RulesReplace:
		fi, err := os.Lstat(agents)
		if err != nil {
			return act, side, err
		}
		if _, err := replaceFile(agents, fi, cur, []byte(text), fi.Mode().Perm(), false, timeZero); err != nil {
			if errors.Is(err, ErrProfileChanged) {
				return act, side, ErrRulesChanged
			}
			return act, side, err
		}
	case RulesSideFile, RulesKeepEdited:
		var replace bool
		var old []byte
		side, replace, old = rulesSide(dir, text, recordedFP, known)
		p := filepath.Join(dir, side)
		fi, err := os.Lstat(p)
		switch {
		case errors.Is(err, fs.ErrNotExist):
			if err := createExcl(p, []byte(text), 0o644); err != nil {
				return act, side, err
			}
		case err != nil:
			return act, side, err
		case replace:
			// an earlier text of the program's own, unchanged: the current one replaces it
			if _, err := replaceFile(p, fi, old, []byte(text), fi.Mode().Perm(), false, timeZero); err != nil {
				if errors.Is(err, ErrProfileChanged) {
					return act, side, ErrRulesChanged
				}
				return act, side, err
			}
		} // else: byte-identical already
	}
	if withClaude && act != RulesKeep {
		c := filepath.Join(dir, "CLAUDE.md")
		if _, err := os.Lstat(c); errors.Is(err, fs.ErrNotExist) {
			if err := createExcl(c, []byte("@AGENTS.md\n"), 0o644); err != nil && !errors.Is(err, ErrExists) {
				return act, side, err
			}
		}
	}
	return act, side, nil
}
