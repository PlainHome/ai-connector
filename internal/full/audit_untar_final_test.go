package full

import "testing"

// Final review, Important 2: two more instruction files the assistants read.
// Codex reads AGENTS.override.md; Claude Code reads CLAUDE.local.md. Skipped at every depth
// (also the top), in any letter case, and with the ".new" / ".new-N" side names the other
// instruction files have. Only exact names count: similar names arrive, as with the others.
func TestAuditUntarFinalOverrideAndLocalInstructionFiles(t *testing.T) {
	blocked := []string{
		"AGENTS.override.md", "agents.override.md", "Agents.Override.MD",
		"CLAUDE.local.md", "claude.local.md", "Claude.Local.Md",
		"sub/AGENTS.override.md", "a/b/c/CLAUDE.local.md", "custom_components/x/agents.OVERRIDE.md",
		"www/CLAUDE.LOCAL.MD", "./AGENTS.override.md", "x/./CLAUDE.local.md",
		"AGENTS.override.new.md", "CLAUDE.local.new.md", "sub/AGENTS.override.new-2.md", "sub/CLAUDE.local.new-3.md",
	}
	legit := []string{
		"my-agents.override.md", "agents.override.md.bak", "CLAUDE.local.md.txt", "agents.override.yaml",
		"claude.local.yaml", "notes/my-claude.local.md", "xagents.override.md", "agents_override.md",
		"sub/AGENTS.overrides.md", "claude.locale.md",
		"configuration.yaml", "custom_components/x/manifest.json",
	}
	files, st := auditUnpack(t, append(append([]string{}, blocked...), legit...))
	set := map[string]bool{}
	for _, b := range blocked {
		set[finalLower(finalCleanRel(b))] = true
	}
	for _, f := range files {
		if set[finalLower(f)] {
			t.Errorf("instruction file was written: %s", f)
		}
	}
	for _, l := range legit {
		if !has(files, l) {
			t.Errorf("ordinary file was skipped: %s", l)
		}
	}
	// skipped files are counted like the others
	if st.Skipped < len(blocked) {
		t.Errorf("Skipped=%d, want at least %d", st.Skipped, len(blocked))
	}
	if st.Files != len(legit) {
		t.Errorf("Files=%d, want %d", st.Files, len(legit))
	}
	if len(st.Own) != 0 {
		t.Errorf("Own=%v: the program never writes these names, so they are not 'own' names", st.Own)
	}
}

func finalLower(s string) string {
	b := []byte(s)
	for i, c := range b {
		if c >= 'A' && c <= 'Z' {
			b[i] = c + 32
		}
	}
	return string(b)
}

func finalCleanRel(n string) string {
	out := ""
	for _, el := range splitName(n) {
		if out != "" {
			out += "/"
		}
		out += el
	}
	return out
}
