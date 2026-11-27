package engine

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/plainhome/ai-connector/internal/api"
)

const copyName = "home-assistant-safety-backup-2026-11-22.tar"

// toBackedUp walks to a finished safety backup (the engine's clock is
// 2026-11-22) and returns the Downloads folder that the copy will use.
func (r *rig) toBackedUp(withDownloads bool) string {
	r.t.Helper()
	dl := filepath.Join(r.home, "Downloads")
	if withDownloads {
		if err := os.MkdirAll(dl, 0o755); err != nil {
			r.t.Fatal(err)
		}
	} else {
		dl = r.home
	}
	r.toConnect()
	return dl
}

// waitCopy waits for the copy to leave "running".
func (r *rig) waitCopy(want api.BackupState) api.BackupCopy {
	r.t.Helper()
	deadline := time.After(10 * time.Second)
	for {
		st := r.e.BackupStatus()
		if st.Copy != nil && st.Copy.State == want {
			return *st.Copy
		}
		select {
		case <-deadline:
			r.t.Fatalf("copy state %+v, want %s", st.Copy, want)
		case <-time.After(5 * time.Millisecond):
		}
	}
}

func listDir(t *testing.T, dir string) []string {
	t.Helper()
	ents, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, e := range ents {
		out = append(out, e.Name())
	}
	return out
}

func copyFiles(t *testing.T, dir string) []string {
	t.Helper()
	var out []string
	for _, n := range listDir(t, dir) {
		if strings.HasPrefix(n, "home-assistant-safety-backup") {
			out = append(out, n)
		}
	}
	return out
}

func TestCopyDownloadsIntoDownloads(t *testing.T) {
	r := newRig(t)
	dl := r.toBackedUp(true)
	ctx := context.Background()
	st := r.e.BackupStatus()
	if st.Size != 3000 || st.Encrypted || st.Copy == nil || st.Copy.State != api.BackupIdle || st.Copy.Folder != dl {
		t.Fatalf("status before the copy: %+v copy %+v", st, st.Copy)
	}
	if got := must(r.e.BackupCopy(ctx)); got.Copy == nil || (got.Copy.State != api.BackupRunning && got.Copy.State != api.BackupDone) {
		t.Fatalf("start answered %+v", got.Copy)
	}
	c := r.waitCopy(api.BackupDone)
	want := filepath.Join(dl, copyName)
	if c.Path != want || c.Total != 3000 || c.Done != 3000 {
		t.Fatalf("copy %+v, want path %s", c, want)
	}
	if !bytes.Equal(r.readFile(want), fakeBackupBytes(3000)) {
		t.Fatal("the saved bytes differ from the backup")
	}
	if runtime.GOOS != "windows" {
		if fi, _ := os.Stat(want); fi.Mode().Perm() != 0o600 {
			t.Fatalf("mode %v", fi.Mode().Perm())
		}
	}
	if names := copyFiles(t, dl); len(names) != 1 {
		t.Fatalf("files %v (a .part is left?)", names)
	}
	// one journal entry of its own kind, with the path and the size
	var found bool
	for _, j := range r.e.Journal().Entries {
		if j.Kind == kindBackupCopy {
			found = true
			if j.Text != "change.backup_copy.done" || j.Params["path"] != want || j.Params["size"] != "3.0 kB" {
				t.Fatalf("entry %+v", j)
			}
		}
	}
	if !found {
		t.Fatal("no journal entry for the copy")
	}
	// the last event carries the done copy
	var last api.BackupStatus
	for len(r.events) > 0 {
		if ev := <-r.events; ev.name == "backup" {
			last = ev.payload.(api.BackupStatus)
		}
	}
	if last.Copy == nil || last.Copy.State != api.BackupDone {
		t.Fatalf("last backup event: %+v", last)
	}
}

func TestCopyFallsBackToTheHomeFolder(t *testing.T) {
	r := newRig(t)
	home := r.toBackedUp(false)
	must(r.e.BackupCopy(context.Background()))
	c := r.waitCopy(api.BackupDone)
	if c.Path != filepath.Join(home, copyName) {
		t.Fatalf("path %s", c.Path)
	}
}

func TestCopyNeverOverwrites(t *testing.T) {
	r := newRig(t)
	dl := r.toBackedUp(true)
	mine := []byte("my own file, not a backup")
	for _, n := range []string{copyName, "home-assistant-safety-backup-2026-11-22-2.tar"} {
		if err := os.WriteFile(filepath.Join(dl, n), mine, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	// a stale .part with the next name is skipped too, and left alone
	stale := filepath.Join(dl, "home-assistant-safety-backup-2026-11-22-3.tar.part")
	if err := os.WriteFile(stale, mine, 0o600); err != nil {
		t.Fatal(err)
	}
	must(r.e.BackupCopy(context.Background()))
	c := r.waitCopy(api.BackupDone)
	if c.Path != filepath.Join(dl, "home-assistant-safety-backup-2026-11-22-4.tar") {
		t.Fatalf("path %s", c.Path)
	}
	for _, n := range []string{copyName, "home-assistant-safety-backup-2026-11-22-2.tar", filepath.Base(stale)} {
		if !bytes.Equal(r.readFile(filepath.Join(dl, n)), mine) {
			t.Fatalf("%s was touched", n)
		}
	}
}

func TestCopyNeedsFreeSpace(t *testing.T) {
	r := newRig(t)
	dl := r.toBackedUp(true)
	r.e.freeSpace = func(string) (uint64, error) { return 3000 + 100<<20 - 1, nil }
	must(r.e.BackupCopy(context.Background()))
	c := r.waitCopy(api.BackupFailed)
	if c.Error != keyCopyNoSpace || c.Params["need"] != "104.9 MB" || c.Params["free"] == "" || c.Params["folder"] != dl {
		t.Fatalf("copy %+v", c)
	}
	if r.f.dlCalls != 0 || len(copyFiles(t, dl)) != 0 {
		t.Fatal("a download was started without room")
	}
	// exactly enough is enough
	r.e.freeSpace = func(string) (uint64, error) { return 3000 + 100<<20, nil }
	must(r.e.BackupCopy(context.Background()))
	r.waitCopy(api.BackupDone)
}

func TestCopyWrongSizeFailsAndRemovesItsPart(t *testing.T) {
	for name, set := range map[string]func(f *fakeHA){
		"length header": func(f *fakeHA) { f.dlShort = 10 },
		"no header":     func(f *fakeHA) { f.dlShort, f.dlNoLength = 10, true },
	} {
		t.Run(name, func(t *testing.T) {
			r := newRig(t)
			dl := r.toBackedUp(true)
			mine := filepath.Join(dl, "notes.txt")
			if err := os.WriteFile(mine, []byte("x"), 0o600); err != nil {
				t.Fatal(err)
			}
			set(r.f)
			must(r.e.BackupCopy(context.Background()))
			c := r.waitCopy(api.BackupFailed)
			if c.Error != keyCopySize || c.Params["expected"] != "3.0 kB" {
				t.Fatalf("copy %+v", c)
			}
			if got := listDir(t, dl); len(got) != 1 || got[0] != "notes.txt" {
				t.Fatalf("folder holds %v: only the person's own file may remain", got)
			}
			for _, j := range r.e.Journal().Entries {
				if j.Kind == kindBackupCopy {
					t.Fatal("a failed copy was journalled")
				}
			}
			// a retry after the fault is gone works
			r.f.dlShort, r.f.dlNoLength = 0, false
			must(r.e.BackupCopy(context.Background()))
			r.waitCopy(api.BackupDone)
		})
	}
}

func TestCopyStopsCleanlyWhenTheProgramQuits(t *testing.T) {
	r := newRig(t)
	dl := r.toBackedUp(true)
	r.f.dlBlock = make(chan struct{})
	must(r.e.BackupCopy(context.Background()))
	// wait until the part file has its first half
	deadline := time.Now().Add(5 * time.Second)
	for {
		if p := filepath.Join(dl, copyName+".part"); fileSize(p) == 1500 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("no half-written part: %v", listDir(t, dl))
		}
		time.Sleep(5 * time.Millisecond)
	}
	if err := r.e.Quit(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got := listDir(t, dl); len(got) != 0 {
		t.Fatalf("after quit the folder holds %v", got)
	}
}

func fileSize(p string) int64 {
	fi, err := os.Stat(p)
	if err != nil {
		return -1
	}
	return fi.Size()
}

func TestCopyHasATwoHourLimitOfItsOwn(t *testing.T) {
	if copyTimeout != 2*time.Hour {
		t.Fatalf("copy time limit %v", copyTimeout)
	}
	r := newRig(t)
	r.toBackedUp(true)
	r.f.dlBlock = make(chan struct{})
	defer close(r.f.dlBlock)
	must(r.e.BackupCopy(context.Background()))
	r.waitCopy(api.BackupRunning)
	// the download was opened with a deadline of its own
	deadline := time.Now().Add(5 * time.Second)
	for {
		r.f.mu.Lock()
		left, had := r.f.lastLeft["DownloadBackup"], r.f.deadlines["DownloadBackup"]
		r.f.mu.Unlock()
		if had {
			if left > 2*time.Hour || left < time.Hour+55*time.Minute {
				t.Fatalf("time left %v", left)
			}
			return
		}
		if time.Now().After(deadline) {
			t.Fatal("download never started")
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func TestCopyIsIdempotent(t *testing.T) {
	r := newRig(t)
	dl := r.toBackedUp(true)
	ctx := context.Background()
	must(r.e.BackupCopy(ctx))
	first := r.waitCopy(api.BackupDone)
	st := must(r.e.BackupCopy(ctx))
	if st.Copy == nil || st.Copy.State != api.BackupDone || st.Copy.Path != first.Path {
		t.Fatalf("second start: %+v", st.Copy)
	}
	if r.f.dlCalls != 1 || len(copyFiles(t, dl)) != 1 {
		t.Fatalf("downloaded %d times, files %v", r.f.dlCalls, copyFiles(t, dl))
	}
	// after a restart of the program the copy is still reported, from the journal
	e2 := r.open()
	if c := e2.BackupStatus().Copy; c == nil || c.State != api.BackupDone || c.Path != first.Path {
		t.Fatalf("after restart: %+v", c)
	}
	// a file that no longer has the size it had is not a copy any more
	if err := os.Truncate(first.Path, 10); err != nil {
		t.Fatal(err)
	}
	if c := e2.BackupStatus().Copy; c == nil || c.State != api.BackupIdle {
		t.Fatalf("a truncated file counted as a copy: %+v", c)
	}
}

func TestUndoLeavesTheCopyAlone(t *testing.T) {
	r := newRig(t)
	r.toBackedUp(true)
	ctx := context.Background()
	must(r.e.BackupCopy(ctx))
	c := r.waitCopy(api.BackupDone)
	id := ""
	for _, j := range r.e.Journal().Entries {
		if j.Kind == kindBackupCopy {
			id = j.ID
		}
	}
	if id == "" {
		t.Fatal("no entry")
	}
	res := must(r.e.Undo(ctx, []string{id}))
	if len(res.Results) != 1 || res.Results[0].OK || res.Results[0].Error != keyUndoBackupCopy {
		t.Fatalf("explicit undo: %+v", res.Results)
	}
	res = must(r.e.Undo(ctx, nil))
	for _, x := range res.Results {
		if x.ID == id {
			t.Fatalf("undo everything touched the copy: %+v", x)
		}
	}
	if !bytes.Equal(r.readFile(c.Path), fakeBackupBytes(3000)) {
		t.Fatal("the copy changed")
	}
	for _, j := range r.e.Journal().Entries {
		if j.ID == id && j.Undone {
			t.Fatal("the copy's entry was marked undone")
		}
	}
}

func TestCopyRefusedBeforeABackupExists(t *testing.T) {
	r := newRig(t)
	r.toSignedIn()
	if _, err := r.e.BackupCopy(context.Background()); errKey(t, err) != keyNotReachable {
		t.Fatalf("got %v", err)
	}
}

func TestCopyShowsEncryptedWhenHomeAssistantSaysSo(t *testing.T) {
	r := newRig(t)
	r.f.password = "SomeKeyHeldByTheFake"
	r.f.bcfg.AgentIDs = []string{"backup.local"}
	r.f.bcfg.AutomaticConfigured = true
	r.toBackedUp(true)
	if st := r.e.BackupStatus(); !st.Encrypted || st.Size != 3000 {
		t.Fatalf("status %+v", st)
	}
}

// ---- fix round 1

func TestCopyIsBoundedByTheReportedSize(t *testing.T) {
	for name, set := range map[string]func(f *fakeHA){
		"header too long":   func(f *fakeHA) { f.dlExtra = 5000 },
		"chunked, too much": func(f *fakeHA) { f.dlExtra, f.dlNoLength = 5000, true },
		"chunked, one byte": func(f *fakeHA) { f.dlExtra, f.dlNoLength = 1, true },
	} {
		t.Run(name, func(t *testing.T) {
			r := newRig(t)
			dl := r.toBackedUp(true)
			set(r.f)
			var most int64
			r.e.copyWriter = func(w io.Writer) io.Writer { return &countWriter{w: w, most: &most} }
			must(r.e.BackupCopy(context.Background()))
			c := r.waitCopy(api.BackupFailed)
			if c.Error != keyCopySize {
				t.Fatalf("copy %+v", c)
			}
			if most > 3000 {
				t.Fatalf("%d bytes were written for a backup of 3000", most)
			}
			if got := listDir(t, dl); len(got) != 0 {
				t.Fatalf("folder holds %v", got)
			}
		})
	}
}

type countWriter struct {
	w    io.Writer
	most *int64
}

func (c *countWriter) Write(p []byte) (int, error) {
	*c.most += int64(len(p))
	return c.w.Write(p)
}

func TestCopyWriteErrorMidStreamLeavesNothing(t *testing.T) {
	r := newRig(t)
	dl := r.toBackedUp(true)
	r.f.backupSize = 1 << 20 // several chunks
	n := 0
	r.e.copyWriter = func(w io.Writer) io.Writer {
		return writerFunc(func(p []byte) (int, error) {
			n++
			if n == 2 {
				return 0, errors.New("disk full")
			}
			return w.Write(p)
		})
	}
	must(r.e.BackupCopy(context.Background()))
	c := r.waitCopy(api.BackupFailed)
	if c.Error != keyCopyWrite || c.Params["folder"] != dl {
		t.Fatalf("copy %+v", c)
	}
	if n < 2 {
		t.Fatal("the failure was not mid-stream")
	}
	if got := listDir(t, dl); len(got) != 0 {
		t.Fatalf("folder holds %v", got)
	}
}

type writerFunc func(p []byte) (int, error)

func (f writerFunc) Write(p []byte) (int, error) { return f(p) }

func TestCopyNeedsASizeFromHomeAssistant(t *testing.T) {
	r := newRig(t)
	dl := r.toBackedUp(true)
	r.f.noSize = true
	must(r.e.BackupCopy(context.Background()))
	c := r.waitCopy(api.BackupFailed)
	if c.Error != keyCopyNoSize || r.f.dlCalls != 0 || len(listDir(t, dl)) != 0 {
		t.Fatalf("copy %+v, downloads %d", c, r.f.dlCalls)
	}
}

func TestCopyStopsWhenFreeSpaceCannotBeRead(t *testing.T) {
	r := newRig(t)
	dl := r.toBackedUp(true)
	r.e.freeSpace = func(string) (uint64, error) { return 0, errors.New("no such volume") }
	must(r.e.BackupCopy(context.Background()))
	c := r.waitCopy(api.BackupFailed)
	if c.Error != keyCopyFreeUnk || c.Params["folder"] != dl || r.f.dlCalls != 0 {
		t.Fatalf("copy %+v, downloads %d", c, r.f.dlCalls)
	}
}

func TestCopyNeverReplacesAFileThatAppearsAtTheLastMoment(t *testing.T) {
	r := newRig(t)
	dl := r.toBackedUp(true)
	mine := []byte("a file made while the copy was finishing")
	r.e.copyBeforeFinal = func(final string) {
		if err := os.WriteFile(final, mine, 0o600); err != nil {
			t.Error(err)
		}
	}
	must(r.e.BackupCopy(context.Background()))
	c := r.waitCopy(api.BackupFailed)
	if c.Error != keyCopyWrite {
		t.Fatalf("copy %+v", c)
	}
	if !bytes.Equal(r.readFile(filepath.Join(dl, copyName)), mine) {
		t.Fatal("the person's file was replaced")
	}
	if got := listDir(t, dl); len(got) != 1 {
		t.Fatalf("folder holds %v (a .part is left?)", got)
	}
}

func TestPublishNeverReplaces(t *testing.T) {
	dir := t.TempDir()
	part, final := filepath.Join(dir, "a.part"), filepath.Join(dir, "a.tar")
	if err := os.WriteFile(part, []byte("new"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(final, []byte("old"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := publish(part, final); err == nil {
		t.Fatal("replaced an existing file")
	}
	if b, _ := os.ReadFile(final); string(b) != "old" {
		t.Fatal("content changed")
	}
	_ = os.Remove(final)
	if err := publish(part, final); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(final); string(b) != "new" || fileSize(part) != -1 {
		t.Fatal("not published cleanly")
	}
}

func TestCopyDeletedByThePersonIsNoCopyAnyMore(t *testing.T) {
	r := newRig(t)
	r.toBackedUp(true)
	ctx := context.Background()
	must(r.e.BackupCopy(ctx))
	c := r.waitCopy(api.BackupDone)
	if err := os.Remove(c.Path); err != nil {
		t.Fatal(err)
	}
	if st := r.e.BackupStatus(); st.Copy == nil || st.Copy.State != api.BackupIdle {
		t.Fatalf("a deleted file still counts: %+v", st.Copy)
	}
	// the button works again, and so does a file of another size
	must(r.e.BackupCopy(ctx))
	c = r.waitCopy(api.BackupDone)
	if err := os.Truncate(c.Path, 5); err != nil {
		t.Fatal(err)
	}
	if st := r.e.BackupStatus(); st.Copy == nil || st.Copy.State != api.BackupIdle {
		t.Fatalf("a changed file still counts: %+v", st.Copy)
	}
}
