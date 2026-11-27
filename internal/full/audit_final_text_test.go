package full

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Round 2, item 3: the privacy text must never fall behind the unpacking rule. The list of left
// out names is DERIVED from the code by asking skippedName about candidates: every instruction
// name the regex can match (three stems x {"", .override, .local}) and every fixed name. The code
// has no exported list, so the fixed names and the stems are candidates of the test; a name the
// code skips that the test did not think of cannot be found, but one the code stops skipping
// drops out of the requirement.
//
// The text (ui.promise.file.workdir.what, English) must:
//   - name literally, case-insensitively, each skipped fixed name and each skipped
//     <stem>[.override|.local].md (so tightening the code's regex is as good as editing the text);
//   - mention ".new" at least once if the code skips any ".new" side name (side names may be
//     described in words, e.g. "or any of these names with .new, .new-1 ... before .md"), and
//     mention ".new-1" or "numbered" so the numbered form is covered.
func TestAuditFinalWorkdirTextCoversWhatTheCodeSkips(t *testing.T) {
	b, err := os.ReadFile(filepath.Join("..", "..", "catalog", "locales", "en", "promise.json"))
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]string
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatal(err)
	}
	text := strings.ToLower(m["ui.promise.file.workdir.what"])
	if text == "" {
		t.Fatal("text missing")
	}
	var candidates []string
	for _, n := range []string{".ssh", ".cloud", ".claude", ".mcp.json", ".gemini", ".codex", ".agents", ".agent", "_agents", "_agent", "mcp_config.json", "hooks.json"} {
		candidates = append(candidates, n)
	}
	for _, stem := range []string{"agents", "claude", "gemini"} {
		for _, q := range []string{"", ".override", ".local"} {
			candidates = append(candidates, stem+q+".md")
		}
	}
	for _, c := range candidates {
		if !skippedName([]string{"sub", c}) {
			continue
		}
		if !strings.Contains(text, strings.ToLower(c)) {
			t.Errorf("the code leaves out %s in every subfolder, but the text does not name it", c)
		}
	}
	if skippedName([]string{"sub", "AGENTS.new.md"}) || skippedName([]string{"sub", "claude.new-3.md"}) {
		if !strings.Contains(text, ".new") {
			t.Error("the code leaves out the .new side names, but the text does not mention them (.new)")
		}
		if !strings.Contains(text, ".new-1") && !strings.Contains(text, "numbered") {
			t.Error("the code leaves out the numbered .new-N side names, but the text does not say so (.new-1 or numbered)")
		}
	}
}
