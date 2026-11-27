package engine

import (
	"context"
	"testing"

	"github.com/plainhome/ai-connector/internal/api"
	"github.com/plainhome/ai-connector/internal/state"
)

// Final review, Minor 2: a kit proof made before key fingerprints existed (a 0.6 proof, no
// key_fp) is honoured on upgrade, but the first time the program looks at the key with such a
// proof it takes the current key as the one proven (trust on first use). A key change after
// that is noticed and the kit is asked for again.
func TestFinalOldKitProofLearnsTheKeyAndNoticesALaterChange(t *testing.T) {
	r := newRig(t)
	r.toExistingKey()
	ctx := context.Background()
	must(r.e.BackupsApply(ctx, true, nil))
	must(r.e.VerifyKit(ctx, api.KitVerifyRequest{File: kitText(userKey, "Encryption key:")}))
	if r.kitNeeded() {
		t.Fatal("kit still needed after the proof")
	}
	// make it a 0.6 proof: no fingerprint
	must0(t, r.e.store.Update(func(d *state.Data) {
		for i := range d.Journal {
			if d.Journal[i].Kind == kindKitProof {
				delete(d.Journal[i].Undo, "key_fp")
			}
		}
	}))
	// upgrade: honoured, the kit is not asked for again
	if r.kitNeeded() {
		t.Fatal("an old proof must be honoured on upgrade")
	}
	// the key is changed in Home Assistant afterwards: the program must notice
	r.f.mu.Lock()
	r.f.password = "a-different-key-" + userKey
	r.f.mu.Unlock()
	if !r.kitNeeded() {
		t.Fatal("a key change after the first look was not noticed: the old proof still counts")
	}
}

func must0(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}
