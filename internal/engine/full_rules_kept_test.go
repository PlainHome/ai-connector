package engine

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/plainhome/ai-connector/internal/api"
	"github.com/plainhome/ai-connector/internal/full"
	"github.com/plainhome/ai-connector/internal/state"
)

// The owner's decision (2026-11-26): people must be able to change their house
// rules and keep them. An AGENTS.md the program wrote in an earlier run (its
// fingerprint is in the working folder's journal entry, Undo["rules_fp"]) that
// the person then edited stays AGENTS.md, byte for byte, AND stays the file the
// assistants' note names. The program's current rules are saved beside it as
// AGENTS.new.md for comparison.
//
// Names the fixer is expected to add (the tests match on the substring
// "kept_edited" so either spelling fits):
//   - full.RulesKeepEdited (a RulesAction value)
//   - text keys change.workdir.rules_kept_edited.plan and
//     change.workdir.rules_kept_edited.done (with Params["side"] = the side file)
//
// A file the program has no record of (it was there before the program's first
// run, or an older build wrote it) keeps today's behaviour: AGENTS.new.md, and
// the note names AGENTS.new.md (TestGlobalNoteNamesTheRulesFileThatWasWritten,
// TestRulesWithoutARecordStillNameTheSideFile).

const keptMark = "kept_edited"

// keptRig: a Full rig whose note says which rules file it names, in a form that
// can be found in the assistants' instruction files.
func keptRig(t *testing.T) (*fullRig, *[]map[string]string) {
	t.Helper()
	fr := newFullRig(t)
	notes := &[]map[string]string{}
	fr.e.opts.GlobalNote = func(lang string, p map[string]string) string {
		*notes = append(*notes, p)
		return "Folder " + p["folder"] + "\nRead " + p["rules"] + " there."
	}
	fr.e.opts.GlobalNoteTemplates = func() []string { return []string{"Folder {folder}\nRead {rules} there."} }
	return fr, notes
}

// workdirRow is the row of the working folder (not the helper scripts' row).
func workdirRow[T interface{ api.Change | api.AppliedChange }](t *testing.T, rows []T, get func(T) (api.ChangeKind, string)) T {
	t.Helper()
	for _, r := range rows {
		if k, target := get(r); k == api.ChangeWorkdir && target != "helpers" {
			return r
		}
	}
	t.Fatal("no row for the working folder")
	var zero T
	return zero
}

func instructionFiles(t *testing.T, fr *fullRig) []string {
	t.Helper()
	var out []string
	for _, e := range activeOf(fr.rig, kindInstructions) {
		out = append(out, e.Target)
	}
	if len(out) == 0 {
		t.Fatal("no instruction file was written")
	}
	return out
}

func noteNames(t *testing.T, files []string, want string) {
	t.Helper()
	for _, p := range files {
		b, err := os.ReadFile(p)
		if err != nil {
			t.Fatalf("%s: %v", p, err)
		}
		if !strings.Contains(string(b), "Read "+want+" there.") {
			t.Errorf("%s does not name %s:\n%s", p, want, b)
		}
		if want == full.RulesName && strings.Contains(string(b), "AGENTS.new") {
			t.Errorf("%s still names a side file:\n%s", p, b)
		}
	}
}

// keptSetup: run 1 writes AGENTS.md, the person appends a rule, run 2 keeps it.
// It returns the program's rules text and the person's text.
func keptSetup(t *testing.T, fr *fullRig, notes *[]map[string]string) (program, mine string) {
	t.Helper()
	ctx := context.Background()
	okAll(t, must(fr.apply(fullReq())))
	agents := filepath.Join(fr.workdir(), full.RulesName)
	program = string(fr.readFile(agents))
	if wj := activeOf(fr.rig, kindWorkdir); len(wj) != 1 || wj[0].Undo["rules_fp"] == "" {
		t.Fatalf("run 1 kept no record of the rules it wrote: %+v", wj)
	}
	mine = program + "13. My own rule.\n"
	if err := os.WriteFile(agents, []byte(mine), 0o644); err != nil {
		t.Fatal(err)
	}

	// the plan says the person's own rules are kept
	p := must(fr.e.ConnectPlan(ctx, fullReq()))
	pr := workdirRow(t, p.Changes, func(c api.Change) (api.ChangeKind, string) { return c.Kind, c.Target })
	if !strings.Contains(pr.Text, keptMark) || !strings.HasSuffix(pr.Text, ".plan") || pr.Params["side"] != full.RulesSideName {
		t.Fatalf("plan row %+v (want a change.workdir.rules_kept_edited.plan row with side %s)", pr, full.RulesSideName)
	}
	if n := (*notes)[len(*notes)-1]; n["rules"] != full.RulesName {
		t.Fatalf("the plan's note names %q, want %s", n["rules"], full.RulesName)
	}

	req := fullReq()
	req.PlanID = p.PlanID
	res := must(fr.e.ConnectApply(ctx, req))
	okAll(t, res)
	rr := workdirRow(t, res.Changes, func(c api.AppliedChange) (api.ChangeKind, string) { return c.Kind, c.Target })
	if !strings.Contains(rr.Text, keptMark) || !strings.HasSuffix(rr.Text, ".done") {
		t.Fatalf("result row %+v (want change.workdir.rules_kept_edited.done)", rr)
	}
	if wj := activeOf(fr.rig, kindWorkdir); len(wj) != 1 || !strings.Contains(wj[0].Text, keptMark) || wj[0].Undo["rules_fp"] == "" {
		t.Fatalf("the list of changes does not say the person's rules were kept, or lost the record: %+v", wj)
	}
	return program, mine
}

// 1. The person edited the AGENTS.md the program wrote: it is kept, the note
// names it, and the program's rules are saved beside it.
func TestRulesEditedByThePersonAreKeptAndNamed(t *testing.T) {
	fr, notes := keptRig(t)
	program, mine := keptSetup(t, fr, notes)
	if got := string(fr.readFile(filepath.Join(fr.workdir(), full.RulesName))); got != mine {
		t.Fatalf("AGENTS.md is not the person's version:\n%q", got)
	}
	if got := string(fr.readFile(filepath.Join(fr.workdir(), full.RulesSideName))); got != program {
		t.Fatalf("AGENTS.new.md is not the program's current rules:\n%q\nwant\n%q", got, program)
	}
	noteNames(t, instructionFiles(t, fr), full.RulesName)
}

// 2. A third run with nothing changed in between writes nothing new.
func TestRulesEditedByThePersonThirdRunWritesNothing(t *testing.T) {
	fr, notes := keptRig(t)
	keptSetup(t, fr, notes)
	files := instructionFiles(t, fr)
	before := snapshot(t, fr.workdir())
	beforeNotes := map[string]string{}
	for _, p := range files {
		beforeNotes[p] = string(fr.readFile(p))
	}

	res := must(fr.apply(fullReq()))
	okAll(t, res)
	rr := workdirRow(t, res.Changes, func(c api.AppliedChange) (api.ChangeKind, string) { return c.Kind, c.Target })
	if strings.Contains(rr.Text, "rules_side") || strings.Contains(rr.Text, "rules_replace") {
		t.Errorf("third run row %+v", rr)
	}
	sameSnapshot(t, before, snapshot(t, fr.workdir()))
	if _, err := os.Lstat(filepath.Join(fr.workdir(), "AGENTS.new-2.md")); err == nil {
		t.Error("AGENTS.new-2.md made")
	}
	for _, p := range files {
		if got := string(fr.readFile(p)); got != beforeNotes[p] {
			t.Errorf("%s changed on the third run:\n%s", p, got)
		}
	}
	if n := (*notes)[len(*notes)-1]; n["rules"] != full.RulesName {
		t.Fatalf("the note names %q", n["rules"])
	}
	noteNames(t, files, full.RulesName)
}

// 3. Control, with the files: a file with no record is left alone, the rules go
// to AGENTS.new.md, and the note names AGENTS.new.md.
func TestRulesWithoutARecordStillNameTheSideFile(t *testing.T) {
	fr, notes := keptRig(t)
	okAll(t, must(fr.apply(fullReq())))
	program := string(fr.readFile(filepath.Join(fr.workdir(), full.RulesName)))
	// no record: as for a file that was there before the program's first run
	// (or one an older build wrote, which kept no fingerprint)
	_ = fr.e.store.Update(func(d *state.Data) {
		for i := range d.Journal {
			delete(d.Journal[i].Undo, "rules_fp")
		}
	})
	mine := program + "13. My own rule.\n"
	os.WriteFile(filepath.Join(fr.workdir(), full.RulesName), []byte(mine), 0o644)
	res := must(fr.apply(fullReq()))
	okAll(t, res)
	rr := workdirRow(t, res.Changes, func(c api.AppliedChange) (api.ChangeKind, string) { return c.Kind, c.Target })
	if rr.Text != "change.workdir.rules_side.done" {
		t.Fatalf("result row %+v", rr)
	}
	if string(fr.readFile(filepath.Join(fr.workdir(), full.RulesName))) != mine {
		t.Fatal("the file was changed")
	}
	if string(fr.readFile(filepath.Join(fr.workdir(), full.RulesSideName))) != program {
		t.Fatal("AGENTS.new.md is not the program's rules")
	}
	if n := (*notes)[len(*notes)-1]; n["rules"] != full.RulesSideName {
		t.Fatalf("the note names %q", n["rules"])
	}
	noteNames(t, instructionFiles(t, fr), full.RulesSideName)
}

// 4. Undo after case 1: the note is removed; the person's AGENTS.md and the
// program's AGENTS.new.md stay as they are, because Undo keeps the working
// folder (README, "The working folder": "Kept. Undo does not delete it.").
func TestRulesEditedByThePersonSurviveUndo(t *testing.T) {
	fr, notes := keptRig(t)
	program, mine := keptSetup(t, fr, notes)
	files := instructionFiles(t, fr)
	must(fr.e.Undo(context.Background(), nil))
	if got := string(fr.readFile(filepath.Join(fr.workdir(), full.RulesName))); got != mine {
		t.Fatalf("AGENTS.md after undo: %q", got)
	}
	if got := string(fr.readFile(filepath.Join(fr.workdir(), full.RulesSideName))); got != program {
		t.Fatalf("AGENTS.new.md after undo: %q", got)
	}
	for _, p := range files {
		b, err := os.ReadFile(p)
		if err == nil && strings.Contains(string(b), "Read ") {
			t.Errorf("%s still holds the note after undo:\n%s", p, b)
		}
	}
}

// Review round (final-review.md I3): the row tells a person who did not change the
// file to delete AGENTS.md and run the program again. That must be true: with the
// record present, a deleted AGENTS.md gets the program's current rules, and the
// note names AGENTS.md.
func TestRulesDeletedAfterAKeptEditAreWrittenAgain(t *testing.T) {
	fr, notes := keptRig(t)
	program, _ := keptSetup(t, fr, notes)
	if err := os.Remove(filepath.Join(fr.workdir(), full.RulesName)); err != nil {
		t.Fatal(err)
	}
	okAll(t, must(fr.apply(fullReq())))
	if got := string(fr.readFile(filepath.Join(fr.workdir(), full.RulesName))); got != program {
		t.Fatalf("AGENTS.md %q, want the program's current rules", got)
	}
	if n := (*notes)[len(*notes)-1]; n["rules"] != full.RulesName {
		t.Fatalf("the note names %q", n["rules"])
	}
	noteNames(t, instructionFiles(t, fr), full.RulesName)
	// and the next run is quiet: the file is the program's again
	rows := fullRows(must(fr.e.ConnectPlan(context.Background(), fullReq())).Changes)
	if w := rows[len(rows)-1]; w.Kind == api.ChangeWorkdir && w.Text != "change.workdir.earlier.plan" {
		t.Errorf("after: %+v", w)
	}
}

// Review round (Minor 1), engine level: after a kept edit, a release with new
// rules replaces the side file that holds the earlier shipped text; no -2.
func TestRulesSideFileFollowsANewRelease(t *testing.T) {
	ctx := context.Background()
	fr, notes := keptRig(t)
	program, mine := keptSetup(t, fr, notes) // AGENTS.new.md = program (v1)
	v2 := func(p map[string]string) string { return "# Rules, release 2\nFolder: " + p["folder"] + "\n" }
	fr.e.opts.Rules = func(lang string, p map[string]string) string { return v2(p) }
	// the earlier shipped text is known as such (as catalog.LegacyRules does)
	fr.e.opts.LegacyRules = func(p map[string]string) []string { return []string{program} }
	p := must(fr.e.ConnectPlan(ctx, fullReq()))
	pr := workdirRow(t, p.Changes, func(c api.Change) (api.ChangeKind, string) { return c.Kind, c.Target })
	if pr.Params["side"] != full.RulesSideName {
		t.Fatalf("plan row %+v (want side %s)", pr, full.RulesSideName)
	}
	req := fullReq()
	req.PlanID = p.PlanID
	okAll(t, must(fr.e.ConnectApply(ctx, req)))
	want := v2(map[string]string{"folder": fr.workdir()})
	if got := string(fr.readFile(filepath.Join(fr.workdir(), full.RulesSideName))); got != want {
		t.Fatalf("AGENTS.new.md %q, want release 2", got)
	}
	if _, err := os.Lstat(filepath.Join(fr.workdir(), "AGENTS.new-2.md")); err == nil {
		t.Error("AGENTS.new-2.md made")
	}
	if string(fr.readFile(filepath.Join(fr.workdir(), full.RulesName))) != mine {
		t.Error("the person's AGENTS.md changed")
	}
	noteNames(t, instructionFiles(t, fr), full.RulesName)
}
