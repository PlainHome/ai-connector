package engine

import (
	"errors"
	"testing"

	"github.com/plainhome/ai-connector/internal/api"
	"github.com/plainhome/ai-connector/internal/assistants"
	"github.com/plainhome/ai-connector/internal/state"
)

type fakeApps struct {
	asked []string
	err   error
}

func (f *fakeApps) Start(_ assistants.Env, id string) error {
	f.asked = append(f.asked, id)
	return f.err
}

func openRig(t *testing.T, fa *fakeApps, step string) *rig {
	r := newRig(t)
	r.e.apps = fa
	if err := r.e.store.Update(func(d *state.Data) { d.Current = step }); err != nil {
		t.Fatal(err)
	}
	return r
}

func TestAssistantOpenStartsTheFixedTarget(t *testing.T) {
	fa := &fakeApps{}
	r := openRig(t, fa, "assistants")
	v, err := r.e.AssistantOpen(api.AssistantCodex)
	if err != nil {
		t.Fatal(err)
	}
	if len(fa.asked) != 1 || fa.asked[0] != "codex" {
		t.Fatalf("asked %v", fa.asked)
	}
	if len(v.Assistants) != 3 {
		t.Fatalf("list %+v", v)
	}
}

func TestAssistantOpenRefusals(t *testing.T) {
	fa := &fakeApps{}
	r := openRig(t, fa, "assistants")
	for _, id := range []api.AssistantID{"claude_desktop", "vim", "", "../x"} {
		_, err := r.e.AssistantOpen(id)
		if errKey(t, err) != keyAssistantNotAvail {
			t.Errorf("%q: %v", id, err)
		}
	}
	if len(fa.asked) != 0 {
		t.Fatalf("a program was started for a bad id: %v", fa.asked)
	}
	// only on the assistants page
	r2 := openRig(t, fa, "find")
	if _, err := r2.e.AssistantOpen(api.AssistantCodex); errKey(t, err) != keyNotReachable {
		t.Errorf("other step: %v", err)
	}
	if len(fa.asked) != 0 {
		t.Fatal("started on the wrong step")
	}
}

func TestAssistantOpenErrorKeys(t *testing.T) {
	for _, c := range []struct {
		err  error
		want string
	}{
		{assistants.ErrAppNotFound, keyAppNotFound},
		{errors.New("the system could not open the app"), keyAppStartFailed},
	} {
		r := openRig(t, &fakeApps{err: c.err}, "assistants")
		if _, err := r.e.AssistantOpen(api.AssistantClaudeCode); errKey(t, err) != c.want {
			t.Errorf("%v: %v", c.err, err)
		}
	}
}
