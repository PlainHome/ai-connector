package main

import "testing"

// Behaviour test for the close question (makeCanCloseKind exists now; no build tag is needed).
// Contract: see audit_final_close_test.go. Round 2 adds: "backup" asks server.window.close.backup_text,
// "change_copy" asks server.window.close.change_copy_text.
func TestFinalCloseQuestionTextKeyPerState(t *testing.T) {
	texts := func() map[string]string {
		return map[string]string{
			"server.window.close.title": "T", "server.window.close.text": "CHANGE",
			"server.window.close.copy_text": "COPY", "server.window.close.backup_text": "BACKUP",
			"server.window.close.change_copy_text": "CHANGECOPY",
			"server.window.close.yes":              "Y", "server.window.close.no": "N",
		}
	}
	logf := func(string, ...any) {}
	run := func(kind string, answer bool) (closed bool, asked []string) {
		ask := func(title, text, yes, no string) (bool, bool, error) {
			asked = append(asked, title+"|"+text+"|"+yes+"|"+no)
			return answer, true, nil
		}
		return makeCanCloseKind(func() string { return kind }, ask, texts, logf)(), asked
	}
	if closed, asked := run("", false); !closed || len(asked) != 0 {
		t.Fatalf("idle: closed=%v asked=%v", closed, asked)
	}
	if closed, asked := run("change", false); closed || len(asked) != 1 || asked[0] != "T|CHANGE|Y|N" {
		t.Fatalf("change running: closed=%v asked=%v", closed, asked)
	}
	if closed, asked := run("copy", false); closed || len(asked) != 1 || asked[0] != "T|COPY|Y|N" {
		t.Fatalf("copy running, answer no: closed=%v asked=%v", closed, asked)
	}
	if closed, asked := run("backup", false); closed || len(asked) != 1 || asked[0] != "T|BACKUP|Y|N" {
		t.Fatalf("safety backup running: closed=%v asked=%v", closed, asked)
	}
	if closed, asked := run("change_copy", false); closed || len(asked) != 1 || asked[0] != "T|CHANGECOPY|Y|N" {
		t.Fatalf("change and copy running: closed=%v asked=%v", closed, asked)
	}
	if closed, asked := run("copy", true); !closed || len(asked) != 1 {
		t.Fatalf("copy running, answer yes: closed=%v asked=%v", closed, asked)
	}
}
