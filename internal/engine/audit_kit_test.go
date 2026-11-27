package engine

import (
	"context"
	"testing"

	"github.com/plainhome/ai-connector/internal/api"
)

const rotatedKey = "NEWK-0000-ABCD-WXYZ"

func (r *rig) resetKitTries() {
	r.e.mu.Lock()
	r.e.kitTries = nil
	r.e.mu.Unlock()
}

// MED-01 part 1: the proof belongs to the key that was proven. When the person
// changes the encryption key in Home Assistant, the saved kit no longer opens
// new backups: the page must ask for the kit again, and a proof of the new key
// counts.
func TestAuditKitProofDoesNotSurviveAChangedKey(t *testing.T) {
	r := newRig(t)
	r.toExistingKey()
	ctx := context.Background()
	must(r.e.BackupsApply(ctx, true, nil))
	if res := must(r.e.VerifyKit(ctx, api.KitVerifyRequest{File: kitText(userKey, "Encryption key:")})); !res.OK {
		t.Fatal("right kit refused")
	}
	v := must(r.e.BackupsView(ctx))
	if !v.KitProven || v.EmergencyKitNeeded {
		t.Fatalf("not proven after the proof: %+v", v)
	}
	// the key is changed in Home Assistant
	r.f.mu.Lock()
	r.f.password = rotatedKey
	r.f.mu.Unlock()
	v = must(r.e.BackupsView(ctx))
	if v.KitProven || !v.EmergencyKitNeeded {
		t.Fatalf("the old proof still counts for a new key: proven=%v kit needed=%v", v.KitProven, v.EmergencyKitNeeded)
	}
	// the old kit does not prove the new key; the new one does
	r.resetKitTries()
	if res := must(r.e.VerifyKit(ctx, api.KitVerifyRequest{File: kitText(userKey, "Encryption key:")})); res.OK {
		t.Fatal("the old kit proved the new key")
	}
	r.resetKitTries()
	if res := must(r.e.VerifyKit(ctx, api.KitVerifyRequest{File: kitText(rotatedKey, "Encryption key:")})); !res.OK {
		t.Fatal("the new kit was refused")
	}
	v = must(r.e.BackupsView(ctx))
	if !v.KitProven || v.EmergencyKitNeeded {
		t.Fatalf("not proven after proving the new key: %+v", v)
	}
}

// Guard: with the same key, the proof keeps counting across views

func TestAuditKitProofSurvivesWhenTheKeyIsTheSame(t *testing.T) {
	r := newRig(t)
	r.toExistingKey()
	ctx := context.Background()
	must(r.e.BackupsApply(ctx, true, nil))
	must(r.e.VerifyKit(ctx, api.KitVerifyRequest{File: kitText(userKey, "Encryption key:")}))
	for i := 0; i < 2; i++ {
		v := must(r.e.BackupsView(ctx))
		if !v.KitProven || v.EmergencyKitNeeded || v.KitProvenAt == "" {
			t.Fatalf("view %d: %+v", i, v)
		}
	}
}

// MED-01 part 2: "a proof wins over a waiver": the view never says both.
func TestAuditProvenAndWaivedAreNeverBothReported(t *testing.T) {
	r := newRig(t)
	r.toExistingKey()
	ctx := context.Background()
	must(r.e.BackupsApply(ctx, true, nil))
	must(r.e.KitWaive(ctx, api.KitWaiveRequest{Understood: true}))
	v := must(r.e.BackupsView(ctx))
	if v.KitProven || !v.KitWaived {
		t.Fatalf("after the waiver: %+v", v)
	}
	if res := must(r.e.VerifyKit(ctx, api.KitVerifyRequest{File: kitText(userKey, "Encryption key:")})); !res.OK {
		t.Fatal("right kit refused")
	}
	v = must(r.e.BackupsView(ctx))
	if !v.KitProven {
		t.Fatalf("not proven: %+v", v)
	}
	if v.KitWaived {
		t.Fatalf("proven and waived are both reported: %+v", v)
	}
	if v.EmergencyKitNeeded {
		t.Fatalf("kit still asked for: %+v", v)
	}
}
