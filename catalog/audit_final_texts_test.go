package catalog

import (
	"strings"
	"testing"
)

// Final review, Important 1: the new close text for a running backup copy.
// Key (contract): server.window.close.copy_text. Title, yes and no are shared with the existing question.
func TestFinalCopyCloseTextIsTrue(t *testing.T) {
	en := mustLoad(t).Texts("en")
	txt := en["server.window.close.copy_text"]
	if strings.TrimSpace(txt) == "" {
		t.Fatal("server.window.close.copy_text is missing")
	}
	low := strings.ToLower(txt)
	for _, bad := range []string{"finishes the change", "finish the change", "finishes it first", "finishes the copy first", "finish the copy first", "finishes first"} {
		if strings.Contains(low, bad) {
			t.Errorf("the copy text claims the program finishes first: %q", txt)
		}
	}
	// what is true: the copy is not finished, closing stops it, the unfinished file goes, and
	// the backup in Home Assistant is not touched
	for _, w := range []string{"stop", "remove"} {
		if !strings.Contains(low, w) {
			t.Errorf("the copy text must say that closing %ss the copy and its unfinished file (missing %q): %q", w, w, txt)
		}
	}
	if !strings.Contains(low, "home assistant") {
		t.Errorf("the copy text must say the backup in Home Assistant is not affected: %q", txt)
	}
	if strings.Contains(txt, "{") {
		t.Errorf("no placeholder expected: %q", txt)
	}
}

// Important 2: the promise text names every instruction file the unpacking leaves out
// (the list is the test writer's copy of the code's rule: internal/full/untar.go skippedName and
// reInstruction; the review asked for exactly this tie, Minor 5).
func TestFinalWorkdirTextNamesEveryLeftOutInstructionFile(t *testing.T) {
	txt := mustLoad(t).Texts("en")["ui.promise.file.workdir.what"]
	for _, name := range []string{
		".claude", ".codex", ".gemini", ".agents", ".agent", "_agents", "_agent",
		".mcp.json", "mcp_config.json", "hooks.json", "AGENTS.md", "CLAUDE.md", "GEMINI.md",
		"AGENTS.override.md", "CLAUDE.local.md",
	} {
		if !strings.Contains(txt, name) {
			t.Errorf("ui.promise.file.workdir.what does not name %s, which the unpacking leaves out", name)
		}
	}
}

// Important 3: the project page may not exist yet during testing. The English texts must be
// true both before and after the page is public: none says or implies the page is public or can
// be read now; one says it may not be open yet.
//
// Forbidden: the word "public" in any of the four texts (today's wording is "a public project
// page"; no true replacement needs the word, so the claim is forbidden by word), and "can read",
// "you can see", "open to everyone".
// Required (in ui.promise.origin.text, the sentence the privacy page shows): the words "not"
// and "yet" and "test" (for example: "While the program is being tested, the page may not be
// open yet.").
func TestFinalOriginTextsAreTrueBeforeAndAfterThePageIsPublic(t *testing.T) {
	en := mustLoad(t).Texts("en")
	keys := []string{"ui.promise.origin.text", "ui.promise.origin.click", "ui.promise.link.project_origin.who", "ui.promise.link.project_origin.when"}
	for _, k := range keys {
		low := strings.ToLower(en[k])
		if strings.TrimSpace(low) == "" {
			t.Fatalf("missing %s", k)
		}
		for _, bad := range []string{"public", "can read", "you can see", "open to everyone"} {
			if strings.Contains(low, bad) {
				t.Errorf("%s claims the page is open now (%q): %q", k, bad, en[k])
			}
		}
	}
	low := strings.ToLower(en["ui.promise.origin.text"])
	for _, w := range []string{" not ", "yet", "test"} {
		if !strings.Contains(" "+low+" ", w) {
			t.Errorf("ui.promise.origin.text must say the page may not be open yet while the program is tested (missing %q): %q", w, en["ui.promise.origin.text"])
		}
	}
}

// Minor 3: the journal row says the fingerprint belongs to the emergency kit proof (not to the
// "backup safety copy"), and the destination text "sent" does not carry a sentence about what
// the state file keeps (that belongs in the journal row).
func TestFinalPromiseTextsPlaceTheFingerprintWhereItBelongs(t *testing.T) {
	en := mustLoad(t).Texts("en")
	j := strings.ToLower(en["ui.promise.file.journal.what"])
	if strings.Contains(j, "backup safety copy") {
		t.Errorf("journal row ties the key fingerprint to the safety copy: %q", en["ui.promise.file.journal.what"])
	}
	if !strings.Contains(j, "emergency kit") {
		t.Errorf("journal row must say the fingerprint is kept when you prove you have the emergency kit: %q", en["ui.promise.file.journal.what"])
	}
	if s := strings.ToLower(en["ui.promise.dest.home_assistant.sent"]); strings.Contains(s, "state file") {
		t.Errorf("the 'sent' text talks about the state file: %q", en["ui.promise.dest.home_assistant.sent"])
	}
}

// Round 2: every state's close text is literally true for what a confirmed close does.
//
//	backup_text (safety backup alone): the program does not wait; Home Assistant goes on by itself.
//	  Required words: "backup", "home assistant", one of {"goes on", "continues", "carries on",
//	  "by itself", "on its own", "keeps going"}. Forbidden: any claim that the program finishes
//	  first, and anything about removing a copy.
//	change_copy_text (change and copy together): the change is finished first, then the program
//	  stops and the unfinished copy is removed. Required: "change", "first", "copy", "stop",
//	  "remove", "home assistant". Forbidden: that the copy is finished/saved first, and the
//	  backup state's "by itself" claim.
//	copy_text and text keep their round 1 facts; the change text must not mention a copy and the
//	  copy text must not claim anything finishes first.
func TestFinalCloseTextsPerStateAreTrue(t *testing.T) {
	en := mustLoad(t).Texts("en")
	get := func(k string) string {
		v := strings.ToLower(en[k])
		if strings.TrimSpace(v) == "" {
			t.Fatalf("missing %s", k)
		}
		return v
	}
	has := func(k, v string, want ...string) {
		for _, w := range want {
			if !strings.Contains(v, w) {
				t.Errorf("%s must contain %q: %q", k, w, v)
			}
		}
	}
	none := func(k, v string, bad ...string) {
		for _, b := range bad {
			if strings.Contains(v, b) {
				t.Errorf("%s must not contain %q: %q", k, b, v)
			}
		}
	}
	firstClaims := []string{"finishes the change", "finish the change", "finishes it first", "finishes the copy", "finish the copy", "finishes first", "waits for"}

	b := get("server.window.close.backup_text")
	has("backup_text", b, "backup", "home assistant")
	any := false
	for _, w := range []string{"goes on", "continues", "carries on", "by itself", "on its own", "keeps going"} {
		any = any || strings.Contains(b, w)
	}
	if !any {
		t.Errorf("backup_text must say Home Assistant goes on making the backup by itself: %q", b)
	}
	none("backup_text", b, append(firstClaims, "remove", "unfinished copy")...)

	cc := get("server.window.close.change_copy_text")
	has("change_copy_text", cc, "change", "first", "copy", "stop", "remove", "home assistant")
	none("change_copy_text", cc, "finishes the copy", "finish the copy", "copy is finished", "by itself")

	none("copy_text", get("server.window.close.copy_text"), firstClaims...)
	none("text", get("server.window.close.text"), "copy", "remove")
}
