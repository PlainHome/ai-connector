package engine

// Fix round 6: dated copies after a clean undo; a dropped connection.

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"sort"
	"testing"

	"github.com/plainhome/ai-connector/internal/api"
	"github.com/plainhome/ai-connector/internal/haws"
)

func listing(t *testing.T, dirs ...string) []string {
	t.Helper()
	var out []string
	for _, d := range dirs {
		es, err := os.ReadDir(d)
		if err != nil {
			t.Fatal(err)
		}
		for _, e := range es {
			out = append(out, filepath.Join(d, e.Name()))
		}
	}
	sort.Strings(out)
	return out
}

func assistantDirs(r *rig) []string {
	return []string{r.home, filepath.Join(r.home, ".gemini/config"), filepath.Join(r.home, ".codex")}
}

func TestCleanUndoLeavesFoldersAsBefore(t *testing.T) {
	r := newRig(t)
	r.toConnect()
	before := listing(t, assistantDirs(r)...)
	ctx := context.Background()
	must(r.apply(fullRequest()))
	if len(listing(t, assistantDirs(r)...)) == len(before) {
		t.Fatal("precondition: apply made dated copies")
	}
	must(r.e.Undo(ctx, nil))
	if after := listing(t, assistantDirs(r)...); !slices.Equal(after, before) {
		t.Fatalf("folders after a clean undo:\n%v\nwant\n%v", after, before)
	}
	for _, j := range journalOf(r, kindConfigFile) {
		if j.Params["undo_note"] != noteCopiesRemoved {
			t.Errorf("%s note %q", j.Params["assistant_id"], j.Params["undo_note"])
		}
	}
}

func TestCopiesKeptWhileTokenLives(t *testing.T) {
	r := newRig(t)
	r.toConnect()
	before := listing(t, assistantDirs(r)...)
	ctx := context.Background()
	must(r.apply(api.ConnectRequest{Assistants: []api.AssistantID{api.AssistantClaudeCode}}))
	r.f.fail["DeleteToken"] = &haws.Error{Code: "unknown_error"}
	must(r.e.Undo(ctx, nil))
	if len(listing(t, assistantDirs(r)...)) == len(before) {
		t.Fatal("copies deleted although the token still works")
	}
	if j := journalOf(r, kindConfigFile)[0]; j.Params["undo_note"] != noteCopiesTokenLive {
		t.Fatalf("note %q", j.Params["undo_note"])
	}
	// the token is cancelled later: then the copies go
	delete(r.f.fail, "DeleteToken")
	must(r.e.Undo(ctx, nil))
	if after := listing(t, assistantDirs(r)...); !slices.Equal(after, before) {
		t.Fatalf("copies left after the token was cancelled: %v", after)
	}
}

func TestCopyReplacedBySymlinkIsLeftAlone(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symlinks")
	}
	r := newRig(t)
	r.toConnect()
	ctx := context.Background()
	must(r.apply(api.ConnectRequest{Assistants: []api.AssistantID{api.AssistantClaudeCode}}))
	cfg := journalOf(r, kindConfigFile)[0]
	bak := cfg.Params["backup_file"]
	victim := filepath.Join(r.home, "victim.txt")
	if err := os.WriteFile(victim, []byte("keep me"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(bak); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(victim, bak); err != nil {
		t.Fatal(err)
	}
	must(r.e.Undo(ctx, nil))
	if b, err := os.ReadFile(victim); err != nil || string(b) != "keep me" {
		t.Fatal("symlink target touched")
	}
	if _, err := os.Lstat(bak); err != nil {
		t.Fatal("the symlink was deleted")
	}
	j := journalOf(r, kindConfigFile)[0]
	if j.Params["undo_note"] != noteCopiesPartlyKept || j.Params["kept_copy"] != bak {
		t.Fatalf("note %q kept %q", j.Params["undo_note"], j.Params["kept_copy"])
	}
}

// 2. a dropped connection: reads are retried once, writes never.
func TestDroppedConnectionOnReadIsRetriedOnce(t *testing.T) {
	r := newRig(t)
	r.toConnect()
	r.f.drop = map[string]int{"Entities": 1, "McpEntries": 1, "ListTokens": 1}
	p := must(r.e.ConnectPlan(context.Background(), fullRequest()))
	if len(p.Changes) == 0 {
		t.Fatal("plan empty")
	}
	r.f.drop = map[string]int{"Entities": 2}
	if _, err := r.e.ConnectPlan(context.Background(), fullRequest()); errKey(t, err) != keyConnectionLost {
		t.Fatalf("two drops: %v", err)
	}
}

func TestDroppedConnectionOnWriteIsNotRetried(t *testing.T) {
	r := newRig(t)
	r.toConnect()
	r.f.drop = map[string]int{"CreateToken": 1}
	res := must(r.apply(api.ConnectRequest{Assistants: []api.AssistantID{api.AssistantCodex}}))
	if c := resultFor(res, api.ChangeToken, "codex"); c.Error != keyConnectionLost {
		t.Fatalf("token row %+v", c)
	}
	if n := countCalls(r.f, "CreateToken"); n != 1 {
		t.Fatalf("CreateToken sent %d times", n)
	}
}

func TestLostErrorMapsToConnectionLost(t *testing.T) {
	if k := mapErr(&lostError{call: "get_states"}).Key; k != keyConnectionLost {
		t.Fatalf("key %q", k)
	}
	if k := mapErr(&haCallErr{call: "x", err: &haws.Error{Code: "unknown_error"}}).Key; k != keyHARefused {
		t.Fatalf("a real refusal became %q", k)
	}
}
