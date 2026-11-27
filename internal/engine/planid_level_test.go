package engine

import (
	"testing"

	"github.com/plainhome/ai-connector/internal/api"
)

func TestPlanIDCoversLevelAndConfirmFull(t *testing.T) {
	base := api.ConnectRequest{Assistants: []api.AssistantID{api.AssistantCodex}}
	id := func(mut func(*api.ConnectRequest)) string {
		r := base
		mut(&r)
		return planID(nil, r)
	}
	empty := id(func(r *api.ConnectRequest) {})
	control := id(func(r *api.ConnectRequest) { r.Level = api.LevelControl })
	full := id(func(r *api.ConnectRequest) { r.Level = api.LevelFull })
	fullConfirmed := id(func(r *api.ConnectRequest) { r.Level = api.LevelFull; r.ConfirmFull = true })
	if empty != control {
		t.Errorf(`"" and control must share a plan id: %s vs %s`, empty, control)
	}
	if control == full {
		t.Error("level control and full must differ")
	}
	if full == fullConfirmed {
		t.Error("confirm_full must change the plan id")
	}
}
