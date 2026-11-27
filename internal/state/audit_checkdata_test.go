package state

import (
	"testing"
)

// MED-07 part 4: every string field of Data goes through the secret-shape check,
// the install id and the user fingerprint included. The audit's second thought is
// right that these are short by design (a six-character id, a 12-character hash,
// which never match the 64-hex or 40-mixed-character shapes), so checking them
// refuses nothing that is stored today. Nothing here depends on a 32-character id.
func TestAuditInstallIDAndUserAreChecked(t *testing.T) {
	for name, set := range map[string]func(d *Data, v string){
		"install id": func(d *Data, v string) { d.InstallID = v },
		"user":       func(d *Data, v string) { d.User = v },
	} {
		s, err := Open(t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		if err := s.Update(func(d *Data) { set(d, fakeJWT) }); err == nil {
			t.Errorf("%s: a token-shaped value was stored", name)
		}
		if got := s.Get(); got.InstallID != "" || got.User != "" {
			t.Errorf("%s: the refused value is in the state: %+v", name, got)
		}
	}
}

// Guard: the values these fields really hold are stored.
func TestAuditInstallIDAndUserNormalValuesStored(t *testing.T) {
	s, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Update(func(d *Data) {
		d.InstallID = "k3x9ma"  // six characters
		d.User = "0f8e3a7c91b2" // 12 hex, a short fingerprint
	}); err != nil {
		t.Fatalf("normal values refused: %v", err)
	}
	// a 32-hex id (an install id from a discovery uuid) is allowed too, as in ContainsSecretShape
	if err := s.Update(func(d *Data) { d.InstallID = "0f8e3a7c91b24d5e8a6f1c2d3b4a5968" }); err != nil {
		t.Fatalf("32-hex id refused: %v", err)
	}
}
