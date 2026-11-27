package full

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Independent tests for audit finding HIGH-02 (written without reading the fix).

func auditUnpack(t *testing.T, names []string) ([]string, UntarStats) {
	t.Helper()
	var ents []ent
	for _, n := range names {
		if strings.HasSuffix(n, "/") {
			ents = append(ents, ent{name: n, typ: '5'})
		} else {
			ents = append(ents, ent{name: n, body: "x: 1\n"})
		}
	}
	dest := t.TempDir()
	st, err := Untar(bytes.NewReader(mkTar(t, ents)), dest, 1<<20)
	if err != nil {
		t.Fatal(err)
	}
	var files []string
	for _, p := range listAll(t, dest) {
		if fi, e := os.Stat(filepath.Join(dest, p)); e == nil && !fi.IsDir() {
			files = append(files, p)
		}
	}
	return files, st
}

func has(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

func TestAuditUntarBlocksAssistantConfigEverywhere(t *testing.T) {
	blocked := []string{
		".gemini/settings.json", ".GEMINI/settings.json", ".Gemini/x/y/z.json",
		".codex/config.toml", ".Codex/config.toml",
		".agents/hooks.json", ".agent/rules/a.md", "_agents/x.md", "_agent/x.md", "_AGENTS/x.md",
		"hooks.json", "Hooks.JSON", "mcp_config.json", "MCP_Config.json",
		"GEMINI.md", "gemini.md", "Gemini.md",
		"custom_components/hacs/AGENTS.md", "a/b/c/d/e/CLAUDE.md", "www/agents.md", "x/Claude.MD", "x/GEMINI.md",
		"AGENTS.new.md", "CLAUDE.new-3.md", "GEMINI.new.md", "GEMINI.new-12.md",
		"sub/AGENTS.new.md", "sub/deep/CLAUDE.new-2.md", "sub/GEMINI.new.md",
		"custom_components/x/.gemini/settings.json", "www/.codex/config.toml", "a/b/.agents/hooks.json",
		"a/_agent/hooks.json", "pkg/.claude/settings.json", "pkg/.mcp.json",
		".codex", "pkg/.gemini", // names as plain files
	}
	legit := []string{
		"configuration.yaml", "automations.yaml", "scripts.yaml", "scenes.yaml", "secrets_example.yaml",
		"custom_components/x/manifest.json", "custom_components/x/__init__.py",
		"www/community/card/card.js", "blueprints/automation/a/b.yaml",
		"packages/hooks_helper.yaml", "agents_list.yaml", "codex.yaml", "agent.yaml", "notes/gemini-notes.md",
		"hooks.yaml", "mcp.yaml", "notes/README.md", "docs/agents.md.txt", "my_agents/x.yaml", "agents_x/y.yaml",
		"custom_components/x/translations/en.json",
	}
	files, st := auditUnpack(t, append(append([]string{}, blocked...), legit...))
	for _, b := range blocked {
		if has(files, b) {
			t.Errorf("hostile name was written: %s", b)
		}
	}
	for _, l := range legit {
		if !has(files, l) {
			t.Errorf("legitimate file was skipped: %s", l)
		}
	}
	if st.Skipped < len(blocked) {
		t.Errorf("Skipped=%d, want at least %d", st.Skipped, len(blocked))
	}
}

func TestAuditUntarBlockedDirectoryHoldsNothing(t *testing.T) {
	// a directory entry for a blocked name, then files inside it, and a dir whose name is an instruction file
	names := []string{".gemini/", ".gemini/a.json", ".codex/", ".codex/sub/", ".codex/sub/b.toml", "x/_agents/", "x/_agents/y.md",
		"configuration.yaml"}
	dest := t.TempDir()
	var ents []ent
	for _, n := range names {
		if strings.HasSuffix(n, "/") {
			ents = append(ents, ent{name: n, typ: '5'})
		} else {
			ents = append(ents, ent{name: n, body: "a"})
		}
	}
	if _, err := Untar(bytes.NewReader(mkTar(t, ents)), dest, 1<<20); err != nil {
		t.Fatal(err)
	}
	for _, p := range listAll(t, dest) {
		lp := strings.ToLower(p)
		if strings.Contains(lp, ".gemini") || strings.Contains(lp, ".codex") || strings.Contains(lp, "_agents") {
			t.Errorf("blocked tree left something: %s", p)
		}
	}
	if _, err := os.Stat(filepath.Join(dest, "configuration.yaml")); err != nil {
		t.Error("configuration.yaml missing")
	}
}

func TestAuditUntarDotPrefixedAndLeadingDotSlash(t *testing.T) {
	// tar from `tar -C /config .` writes names as ./name
	files, _ := auditUnpack(t, []string{"./.gemini/s.json", "./sub/./AGENTS.md", "./configuration.yaml", "./custom_components/x/manifest.json", "./hooks.json"})
	if len(files) != 2 || !has(files, "configuration.yaml") || !has(files, "custom_components/x/manifest.json") {
		t.Errorf("got %v", files)
	}
}

func TestAuditUntarStorageAsBefore(t *testing.T) {
	files, _ := auditUnpack(t, []string{".storage/core.config_entries", ".storage/auth"})
	t.Logf(".storage unpacked: %v", files) // recorded, compared against the unfixed behaviour in the review
}
