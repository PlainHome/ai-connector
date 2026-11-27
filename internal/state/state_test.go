package state

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
)

func open(t *testing.T) (*Store, string) {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "sub", "plainhome-ai-connector")
	s, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	return s, dir
}

func TestFreshDefaults(t *testing.T) {
	s, _ := open(t)
	d := s.Get()
	if d.Lang != "en" || d.Current != "welcome" || d.Steps == nil || d.Journal == nil {
		t.Fatalf("%+v", d)
	}
}

func TestPersistsAcrossOpen(t *testing.T) {
	s, dir := open(t)
	if err := s.Update(func(d *Data) { d.Lang = "da"; d.BaseURL = "http://x:8123"; d.Steps["find"] = "done" }); err != nil {
		t.Fatal(err)
	}
	id, err := s.Append(Entry{Kind: "token", Target: "claude_code", Text: "journal.token", Params: map[string]string{"a": "b"}})
	if err != nil {
		t.Fatal(err)
	}
	s2, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	d := s2.Get()
	if d.Lang != "da" || d.BaseURL != "http://x:8123" || d.Steps["find"] != "done" || len(d.Journal) != 1 || d.Journal[0].ID != id || d.Journal[0].Time == "" {
		t.Fatalf("%+v", d)
	}
}

func TestFileModes(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX modes")
	}
	s, dir := open(t)
	if err := s.Update(func(d *Data) { d.Lang = "da" }); err != nil {
		t.Fatal(err)
	}
	di, _ := os.Stat(dir)
	fi, _ := os.Stat(filepath.Join(dir, "state.json"))
	if di.Mode().Perm() != 0o700 || fi.Mode().Perm() != 0o600 {
		t.Fatalf("dir %v file %v", di.Mode().Perm(), fi.Mode().Perm())
	}
	ents, _ := os.ReadDir(dir)
	if len(ents) != 1 {
		t.Fatalf("temp files left behind: %v", ents)
	}
}

func TestUpdateIsAtomic(t *testing.T) {
	s, dir := open(t)
	if err := s.Update(func(d *Data) { d.Lang = "da" }); err != nil {
		t.Fatal(err)
	}
	before, _ := os.ReadFile(filepath.Join(dir, "state.json"))
	s.write = func(string, []byte) error { return errors.New("disk full") }
	if err := s.Update(func(d *Data) { d.Lang = "de" }); err == nil {
		t.Fatal("want error")
	}
	after, _ := os.ReadFile(filepath.Join(dir, "state.json"))
	if string(before) != string(after) {
		t.Fatal("file changed after a failed write")
	}
	if s.Get().Lang != "da" {
		t.Fatal("memory changed after a failed write")
	}
}

func TestWriteAtomicLeavesOldFileOnFailure(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "state.json")
	os.WriteFile(p, []byte("old"), 0o600)
	// target is a directory path component that cannot be renamed over
	bad := filepath.Join(dir, "state.json", "x")
	if err := writeAtomic(bad, []byte("new")); err == nil {
		t.Fatal("want error")
	}
	b, _ := os.ReadFile(p)
	if string(b) != "old" {
		t.Fatal("old file damaged")
	}
}

func TestCorruptFileIsKeptAndWarned(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "state.json"), []byte("{not json"), 0o600)
	s, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	w := s.Warning()
	if w == nil || !strings.Contains(w.MovedTo, "state.json.corrupt-") {
		t.Fatalf("warning = %+v", w)
	}
	b, err := os.ReadFile(w.MovedTo)
	if err != nil || string(b) != "{not json" {
		t.Fatal("corrupt file not preserved")
	}
	if s.Get().Current != "welcome" {
		t.Fatal("did not start fresh")
	}
	if err := s.Update(func(d *Data) { d.Lang = "da" }); err != nil {
		t.Fatal(err)
	}
	s2, _ := Open(dir)
	if s2.Warning() != nil || s2.Get().Lang != "da" {
		t.Fatal("second open should be clean")
	}
}

func TestConcurrentUpdatesAreSerialised(t *testing.T) {
	s, dir := open(t)
	var wg sync.WaitGroup
	for i := 0; i < 40; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := s.Update(func(d *Data) { d.Steps["n"] += "x" }); err != nil {
				t.Error(err)
			}
			if _, err := s.Append(Entry{Kind: "k", Target: "t", Text: "x"}); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	d := s.Get()
	if len(d.Steps["n"]) != 40 || len(d.Journal) != 40 {
		t.Fatalf("lost updates: %d, %d", len(d.Steps["n"]), len(d.Journal))
	}
	ids := map[string]bool{}
	for _, e := range d.Journal {
		ids[e.ID] = true
	}
	if len(ids) != 40 {
		t.Fatal("duplicate ids")
	}
	s2, _ := Open(dir)
	if len(s2.Get().Journal) != 40 {
		t.Fatal("not persisted")
	}
}

func TestGetReturnsCopy(t *testing.T) {
	s, _ := open(t)
	s.Append(Entry{Kind: "k", Target: "t", Text: "x", Params: map[string]string{"a": "1"}})
	d := s.Get()
	d.Steps["z"] = "done"
	d.Journal[0].Params["a"] = "mutated"
	d2 := s.Get()
	if d2.Steps["z"] != "" || d2.Journal[0].Params["a"] != "1" {
		t.Fatal("Get leaked internal state")
	}
}

func TestEmptyObjectGetsDefaults(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "state.json"), []byte("{}"), 0o600)
	s, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if d := s.Get(); d.Lang != "en" || d.Current != "welcome" {
		t.Fatalf("%+v", d)
	}
}

func TestOpenRemovesStaleTempFiles(t *testing.T) {
	dir := t.TempDir()
	stale := filepath.Join(dir, ".state-123.tmp")
	os.WriteFile(stale, []byte("x"), 0o600)
	other := filepath.Join(dir, "keep.txt")
	os.WriteFile(other, []byte("x"), 0o600)
	if _, err := Open(dir); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(stale); err == nil {
		t.Fatal("stale temp file not removed")
	}
	if _, err := os.Stat(other); err != nil {
		t.Fatal("unrelated file removed")
	}
}

// How the address was chosen survives a write and a reopen, and is checked like
// every other value.
func TestBaseHowIsKept(t *testing.T) {
	dir := t.TempDir()
	s, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Update(func(d *Data) { d.BaseURL, d.BaseHow = "http://homeassistant.local:8123", "found" }); err != nil {
		t.Fatal(err)
	}
	if s.Get().BaseHow != "found" {
		t.Fatalf("not kept in memory: %q", s.Get().BaseHow)
	}
	s2, err := Open(dir)
	if err != nil || s2.Get().BaseHow != "found" {
		t.Fatalf("not kept on disk: %v %q", err, s2.Get().BaseHow)
	}
}

func TestThemeIsStoredReopenedAndValidated(t *testing.T) {
	s, dir := open(t)
	if s.Get().Theme != "system" {
		t.Fatalf("default %q", s.Get().Theme)
	}
	if err := s.Update(func(d *Data) { d.Theme = "dark" }); err != nil {
		t.Fatal(err)
	}
	s2, err := Open(dir)
	if err != nil || s2.Get().Theme != "dark" {
		t.Fatalf("reopened: %v %q", err, s2.Get().Theme)
	}
	// A hand-edited value nobody can choose is treated as system.
	if err := os.WriteFile(filepath.Join(dir, fileName), []byte(`{"theme":"blue"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	s3, err := Open(dir)
	if err != nil || s3.Get().Theme != "system" {
		t.Fatalf("blue: %v %q", err, s3.Get().Theme)
	}
}
