package state

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Task 3: the place in the install step is two fields of the state file.

func TestInstallPlacePersistsAcrossOpen(t *testing.T) {
	s, dir := open(t)
	if err := s.Update(func(d *Data) { d.InstallWay = "minipc"; d.InstallPage = 10 }); err != nil {
		t.Fatal(err)
	}
	s2, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if d := s2.Get(); d.InstallWay != "minipc" || d.InstallPage != 10 {
		t.Fatalf("%+v", d)
	}
}

func TestInstallPlaceFieldsAreNamedAsTheContractSays(t *testing.T) {
	s, dir := open(t)
	if err := s.Update(func(d *Data) { d.InstallWay = "vm"; d.InstallPage = 1 }); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(filepath.Join(dir, "state.json"))
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatal(err)
	}
	if m["install_way"] != "vm" || m["install_page"] != float64(1) {
		t.Fatalf("keys: %v", m)
	}
}

func TestInstallPlaceOmittedWhenEmpty(t *testing.T) {
	s, dir := open(t)
	if err := s.Update(func(d *Data) { d.InstallWay = "pi"; d.InstallPage = 2 }); err != nil {
		t.Fatal(err)
	}
	if err := s.Update(func(d *Data) { d.InstallWay = ""; d.InstallPage = 0 }); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(filepath.Join(dir, "state.json"))
	if strings.Contains(string(b), "install_") {
		t.Fatalf("an empty place is still written: %s", b)
	}
}

// The file of the version before this one has neither field.
func TestInstallPlaceOldFileLoadsAsNoWay(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "old")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	old := `{"lang":"da","base_url":"http://x:8123","current":"find","steps":{"welcome":"done"},"journal":[]}`
	if err := os.WriteFile(filepath.Join(dir, "state.json"), []byte(old), 0o600); err != nil {
		t.Fatal(err)
	}
	s, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if s.Warning() != nil {
		t.Fatalf("the old file was refused: %v", s.Warning())
	}
	d := s.Get()
	if d.InstallWay != "" || d.InstallPage != 0 || d.Lang != "da" || d.BaseURL != "http://x:8123" || d.Current != "find" {
		t.Fatalf("%+v", d)
	}
}

// A copy of the data is a copy: the place is plain values, so changing the copy
// never changes the store.
func TestInstallPlaceGetIsACopy(t *testing.T) {
	s, _ := open(t)
	if err := s.Update(func(d *Data) { d.InstallWay = "minipc"; d.InstallPage = 3 }); err != nil {
		t.Fatal(err)
	}
	d := s.Get()
	d.InstallWay, d.InstallPage = "vm", 1
	if g := s.Get(); g.InstallWay != "minipc" || g.InstallPage != 3 {
		t.Fatalf("%+v", g)
	}
}
