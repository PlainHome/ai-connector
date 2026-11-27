package engine

// Tests for fix round 4 (the independent verification): G1, G2.

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/plainhome/ai-connector/internal/api"
	"github.com/plainhome/ai-connector/internal/assistants"
	"github.com/plainhome/ai-connector/internal/state"
)

// G1: an assistant that needs no change is still part of the approved plan.
func TestPlanIDCoversRequestedAssistants(t *testing.T) {
	r := newRig(t)
	r.toConnect()
	ctx := context.Background()
	must(r.apply(api.ConnectRequest{Assistants: []api.AssistantID{api.AssistantCodex}})) // codex: keep from now on
	p := must(r.e.ConnectPlan(ctx, api.ConnectRequest{Assistants: []api.AssistantID{api.AssistantClaudeCode}}))
	req := api.ConnectRequest{Assistants: []api.AssistantID{api.AssistantClaudeCode, api.AssistantCodex}, PlanID: p.PlanID}
	if _, err := r.e.ConnectApply(ctx, req); errKey(t, err) != keyPlanChanged {
		t.Fatalf("apply with an extra assistant: %v", err)
	}
	// the same for confirm_risky and replace_foreign
	base := api.ConnectRequest{Assistants: []api.AssistantID{api.AssistantClaudeCode}}
	id0 := must(r.e.ConnectPlan(ctx, base)).PlanID
	for _, alt := range []api.ConnectRequest{
		{Assistants: base.Assistants, ConfirmRisky: []string{"lock"}},
		{Assistants: base.Assistants, ReplaceForeign: []api.AssistantID{api.AssistantAntigravity}},
		{Assistants: base.Assistants, Expose: []string{"light.hall"}}, // already exposed: no change, still part of the request
	} {
		if must(r.e.ConnectPlan(ctx, alt)).PlanID == id0 {
			t.Errorf("plan id ignores %+v", alt)
		}
	}
	// order does not matter
	a := must(r.e.ConnectPlan(ctx, api.ConnectRequest{Assistants: []api.AssistantID{api.AssistantCodex, api.AssistantClaudeCode}})).PlanID
	b := must(r.e.ConnectPlan(ctx, api.ConnectRequest{Assistants: []api.AssistantID{api.AssistantClaudeCode, api.AssistantCodex}})).PlanID
	if a != b {
		t.Error("plan id depends on the order of assistants")
	}
}

// G2: a token typed into our entry by hand is left alone by undo.
func TestUndoLeavesHandTypedToken(t *testing.T) {
	r := newRig(t)
	r.toConnect()
	ctx := context.Background()
	must(r.apply(api.ConnectRequest{Assistants: []api.AssistantID{api.AssistantClaudeCode}}))
	if j := journalOf(r, kindConfigFile)[0]; len(r.e.store.Get().Journal) == 0 || j.ID == "" {
		t.Fatal("precondition")
	}
	p := filepath.Join(r.home, ".claude.json")
	b := r.readFile(p)
	tok := readFileToken(assistants.Assistant{ID: assistants.ClaudeCode, ConfigPath: p})
	hand := strings.Replace(string(b), tok, "my-Own-Token-123", 1)
	if err := os.WriteFile(p, []byte(hand), 0o600); err != nil {
		t.Fatal(err)
	}
	res := must(r.e.Undo(ctx, nil))
	cfg := journalOf(r, kindConfigFile)[0]
	for _, x := range res.Results {
		if x.ID == cfg.ID && x.Error != keyUndoSkipped {
			t.Fatalf("config undo %+v", x)
		}
	}
	if string(r.readFile(p)) != hand {
		t.Fatal("the hand-edited entry was changed")
	}
	if cfg.Params["undo_note"] != keyUndoSkipped {
		t.Fatalf("note %q", cfg.Params["undo_note"])
	}
	if r.f.liveTokens() != 0 {
		t.Fatal("our token's own undo did not run")
	}
}

func TestUndoRemovesUnchangedEntryAndKeepsLegacyBehaviour(t *testing.T) {
	r := newRig(t)
	r.toConnect()
	ctx := context.Background()
	must(r.apply(api.ConnectRequest{Assistants: []api.AssistantID{api.AssistantClaudeCode}}))
	if fp := r.e.store.Get().Journal[len(r.e.store.Get().Journal)-1].Undo["token_fp"]; len(fp) != 12 {
		t.Fatalf("fingerprint not journalled: %q", fp)
	}
	// legacy entry (no fingerprint), hand-typed token, same URL: removed as before
	_ = r.e.store.Update(func(d *state.Data) {
		for i := range d.Journal {
			delete(d.Journal[i].Undo, "token_fp")
		}
	})
	p := filepath.Join(r.home, ".claude.json")
	tok := readFileToken(assistants.Assistant{ID: assistants.ClaudeCode, ConfigPath: p})
	_ = os.WriteFile(p, []byte(strings.Replace(string(r.readFile(p)), tok, "my-Own-Token-123", 1)), 0o600)
	must(r.e.Undo(ctx, nil))
	if string(r.readFile(p)) != claudeJSON {
		t.Fatal("legacy entry not removed by URL as before")
	}
	// unchanged entry with a fingerprint: removed
	r2 := newRig(t)
	r2.toConnect()
	must(r2.apply(api.ConnectRequest{Assistants: []api.AssistantID{api.AssistantClaudeCode}}))
	must(r2.e.Undo(ctx, nil))
	if string(r2.readFile(filepath.Join(r2.home, ".claude.json"))) != claudeJSON {
		t.Fatal("unchanged entry not removed")
	}
}
