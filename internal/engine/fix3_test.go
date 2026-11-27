package engine

// Tests for fix round 3 part 1: the curated set of kinds in the picker.

import (
	"context"
	"slices"
	"testing"

	"github.com/plainhome/ai-connector/internal/api"
)

func TestPickerListsOnlyCuratedKinds(t *testing.T) {
	ents := []entity{
		{ID: "stt.whisper", Name: "Whisper"},
		{ID: "zone.home", Name: "Home"},
		{ID: "update.core", Name: "Core update"},
		{ID: "light.kitchen", Name: "Kitchen"},
		{ID: "lock.front", Name: "Front lock"},
		{ID: "media_player.tv", Name: "TV"},
		{ID: "sensor.temp", Name: "Temp", InRegistry: true, Platform: "zha"},
		{ID: "climate.hall", Name: "Hall"},
	}
	v := buildExposeView(ents)
	var doms []string
	for _, g := range v.Other {
		doms = append(doms, g.Domain)
	}
	for _, en := range v.All() {
		if en.EntityID == "stt.whisper" || en.EntityID == "zone.home" || en.EntityID == "update.core" {
			t.Errorf("%s listed", en.EntityID)
		}
	}
	if len(v.Locks.Loose) != 1 || v.Locks.Loose[0].EntityID != "lock.front" {
		t.Errorf("locks group: %+v", v.Locks)
	}
	for _, gone := range []string{"stt", "zone", "update"} {
		if slices.Contains(doms, gone) {
			t.Errorf("%s listed", gone)
		}
	}
	// pre-selected non-risky kinds first, then the rest alphabetically, risky last; locks have their own group
	want := []string{"light", "sensor", "media_player", "climate"}
	if !slices.Equal(doms, want) {
		t.Fatalf("order %v, want %v", doms, want)
	}
}

func TestPlanRefusesKindOutsidePicker(t *testing.T) {
	r := newRig(t)
	r.f.ents = append(r.f.ents, entity{ID: "zone.home", Name: "Home"}, entity{ID: "conversation.chat", Name: "Chat", Exposed: true})
	r.toConnect()
	ctx := context.Background()
	req := api.ConnectRequest{Assistants: []api.AssistantID{api.AssistantCodex}, Expose: []string{"zone.home"}}
	if _, err := r.e.ConnectPlan(ctx, req); errKey(t, err) != keyEntityGone {
		t.Fatalf("crafted zone.home: %v", err)
	}
	// an already exposed entity of another kind is ignored and never touched
	req.Expose = []string{"conversation.chat"}
	p := must(r.e.ConnectPlan(ctx, req))
	for _, c := range p.Changes {
		if c.Kind == api.ChangeExpose {
			t.Fatalf("already exposed other kind planned: %+v", c)
		}
	}
	must(r.apply(fullRequest()))
	must(r.e.Undo(ctx, nil))
	if !slices.Contains(r.f.exposed(), "conversation.chat") {
		t.Fatal("an exposed entity of another kind was changed")
	}
}
