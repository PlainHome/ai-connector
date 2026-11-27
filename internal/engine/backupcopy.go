package engine

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"sync"
	"time"

	"github.com/plainhome/ai-connector/catalog"
	"github.com/plainhome/ai-connector/internal/api"
	"github.com/plainhome/ai-connector/internal/state"
)

// "Save a copy on this computer" (design 5.2 step 4): the person presses a
// button and the finished safety backup is downloaded from Home Assistant
// into the Downloads folder. Measured on Home Assistant 2026.11.2 (Part 0 of
// task C): GET /api/backup/download/<backup id>?agent_id=<location> with the
// token in the Authorization header answers the raw tar with Content-Length;
// without the header it answers 401; an encrypted backup comes down still
// encrypted (the program never has the key to open it).
const (
	kindBackupCopy = "backup_copy"

	copyTimeout             = 2 * time.Hour
	copyReserve       int64 = 100 << 20 // free space left over after the copy
	copyFileName            = "home-assistant-safety-backup-"
	copyProgressEvery       = 300 * time.Millisecond

	keyCopyFailed     = "engine.copy_failed"
	keyCopyNoSpace    = "engine.copy_no_space"
	keyCopySize       = "engine.copy_size_mismatch"
	keyCopyTimeout    = "engine.copy_timeout"
	keyCopyWrite      = "engine.copy_cannot_write"
	keyCopyStopped    = "engine.copy_stopped"
	keyCopyNoSize     = "engine.copy_no_size"
	keyCopyFreeUnk    = "engine.copy_free_unknown"
	keyUndoBackupCopy = "engine.undo_backup_copy"
	keyUndoKitProof   = "engine.undo_kit_proof"
)

// copyRun is the engine's memory of the copy of the current safety backup.
type copyRun struct {
	mu   sync.Mutex
	base string // the instance
	id   string // the backup
	st   api.BackupCopy
}

// saveDir is where a copy goes: <home>/Downloads when that folder exists,
// otherwise the home folder.
func (e *Engine) saveDir() string {
	e.mu.Lock()
	home := e.env.Home
	e.mu.Unlock()
	dl := filepath.Join(home, "Downloads")
	if fi, err := os.Stat(dl); err == nil && fi.IsDir() {
		return dl
	}
	return home
}

// humanSize writes n in SI units (1 kB = 1000 bytes) with one decimal, in the
// number style of lang (a decimal comma where the language uses one).
func humanSize(n int64, lang string) string { return catalog.FormatSize(n, lang) }

// lang is the language the person has chosen, "en" before any choice.
func (e *Engine) lang() string {
	if l := e.store.Get().Lang; l != "" {
		return l
	}
	return "en"
}

// pickBackupFile chooses where to read a backup from: this Home Assistant's
// own location when the backup lies there, else the first other one.
func pickBackupFile(files backupFiles, local string) (string, backupFile, bool) {
	if f, ok := files[local]; ok && local != "" {
		return local, f, true
	}
	ids := make([]string, 0, len(files))
	for a := range files {
		ids = append(ids, a)
	}
	sort.Strings(ids)
	if len(ids) == 0 {
		return "", backupFile{}, false
	}
	return ids[0], files[ids[0]], true
}

// decorate adds what the backup step shows about a finished backup: its size
// (as Home Assistant reported it when the backup was made), whether it is
// encrypted, and the state of the copy on this computer.
func (e *Engine) decorate(st api.BackupStatus) api.BackupStatus {
	if st.State != api.BackupDone || st.BackupID == "" {
		return st
	}
	d := e.store.Get()
	for i := len(d.Journal) - 1; i >= 0; i-- {
		j := d.Journal[i]
		if j.Kind != kindSafetyBackup || j.Target != st.BackupID || j.Undo["base_url"] != d.BaseURL {
			continue
		}
		if n, err := strconv.ParseInt(j.Params["size_bytes"], 10, 64); err == nil && n > 0 {
			st.Size = n
		}
		st.Encrypted = j.Params["encrypted"] == "true"
		if p, ok := j.Params["protected"]; ok {
			st.Encrypted = p == "true"
		}
		break
	}
	st.KitProven, _ = kitProven(d, d.BaseURL)
	c := e.copyView(d, st.BackupID)
	st.Copy = &c
	return st
}

// copyView is the state of the copy of backup id: this run's, else one
// journalled earlier whose file is still there with the size it had.
func (e *Engine) copyView(d state.Data, id string) api.BackupCopy {
	e.copy.mu.Lock()
	if e.copy.base == d.BaseURL && e.copy.id == id && e.copy.st.State != api.BackupIdle {
		c := e.copy.st
		e.copy.mu.Unlock()
		if c.State != api.BackupDone {
			return c
		}
		// done in memory: only while the file is still there with its size
		if fi, err := os.Stat(c.Path); err == nil && fi.Mode().IsRegular() && fi.Size() == c.Total {
			return c
		}
	} else {
		e.copy.mu.Unlock()
	}
	folder := e.saveDir()
	for i := len(d.Journal) - 1; i >= 0; i-- {
		j := d.Journal[i]
		if j.Kind != kindBackupCopy || j.Undone || j.Target != id || j.Undo["base_url"] != d.BaseURL {
			continue
		}
		want, err := strconv.ParseInt(j.Undo["size_bytes"], 10, 64)
		p := j.Undo["path"]
		if err != nil || p == "" {
			continue
		}
		if fi, serr := os.Stat(p); serr == nil && fi.Mode().IsRegular() && fi.Size() == want {
			return api.BackupCopy{State: api.BackupDone, Folder: folder, Path: p, Done: want, Total: want}
		}
	}
	return api.BackupCopy{State: api.BackupIdle, Folder: folder}
}

// BackupCopy starts saving a copy of the finished safety backup on this
// computer, in the background, and returns at once. Progress and the result
// arrive as "backup" events (BackupStatus.Copy). A copy that is already made
// (the file is there with the right size) is reported as done and not
// downloaded again; one that is running is not started a second time.
func (e *Engine) BackupCopy(ctx context.Context) (api.BackupStatus, error) {
	s, err := e.session()
	if err != nil {
		return api.BackupStatus{}, err
	}
	st := e.BackupStatus()
	d := e.store.Get()
	if st.State != api.BackupDone || st.BackupID == "" {
		return api.BackupStatus{}, errNotReachable()
	}
	base, id := d.BaseURL, st.BackupID
	e.mu.Lock()
	if e.quitting {
		e.mu.Unlock()
		return api.BackupStatus{}, errQuitting()
	}
	e.mu.Unlock()
	switch c := e.copyView(d, id); c.State {
	case api.BackupDone, api.BackupRunning:
		return e.BackupStatus(), nil
	}
	e.mu.Lock()
	if e.quitting {
		e.mu.Unlock()
		return api.BackupStatus{}, errQuitting()
	}
	e.watchWG.Add(1)
	e.mu.Unlock()
	e.copy.mu.Lock()
	e.copy.base, e.copy.id = base, id
	e.copy.st = api.BackupCopy{State: api.BackupRunning, Folder: e.saveDir(), Total: st.Size}
	e.copy.mu.Unlock()
	go func() {
		defer e.watchWG.Done()
		final := e.runCopy(s, base, id)
		e.copy.mu.Lock()
		if e.copy.base == base && e.copy.id == id {
			e.copy.st = final
		}
		e.copy.mu.Unlock()
		e.notify("backup", e.BackupStatus())
	}()
	return e.BackupStatus(), nil
}

// setProgress records bytes done and tells the wizard.
func (e *Engine) setProgress(base, id string, done, total int64) {
	e.copy.mu.Lock()
	if e.copy.base != base || e.copy.id != id || e.copy.st.State != api.BackupRunning {
		e.copy.mu.Unlock()
		return
	}
	e.copy.st.Done, e.copy.st.Total = done, total
	e.copy.mu.Unlock()
	e.notify("backup", e.BackupStatus())
}

// runCopy does the download. It returns the final state; on any failure the
// .part file it made is removed and nothing else.
func (e *Engine) runCopy(s homeAssistant, base, id string) api.BackupCopy {
	ctx, cancel := context.WithTimeout(e.life, copyTimeout)
	defer cancel()
	dir := e.saveDir()
	failed := func(key string, params map[string]string) api.BackupCopy {
		return api.BackupCopy{State: api.BackupFailed, Folder: dir, Error: key, Params: params}
	}
	failErr := func(err error) api.BackupCopy {
		switch {
		case errors.Is(ctx.Err(), context.DeadlineExceeded):
			return failed(keyCopyTimeout, nil)
		case e.life.Err() != nil:
			return failed(keyCopyStopped, nil)
		}
		ee := e.fail(err)
		switch ee.Key {
		case keySessionExpired, keyBackupNotFound, keyConnectionLost, keyUnreachable, keyNotSignedIn, keyOffNetwork:
			return failed(ee.Key, nil)
		}
		return failed(keyCopyFailed, nil)
	}
	agents, err := s.BackupAgents(ctx)
	if err != nil {
		return failErr(err)
	}
	local, _ := localAgentOf(agents)
	files, err := s.BackupDetails(ctx, id)
	if err != nil {
		return failErr(err)
	}
	agent, bf, ok := pickBackupFile(files, local)
	if !ok {
		return failed(keyBackupNotFound, nil)
	}
	if bf.Size <= 0 {
		// the free-space check and the bound on the download both need the size
		return failed(keyCopyNoSize, nil)
	}
	total := bf.Size
	need := total + copyReserve
	free, ferr := e.freeSpace(dir)
	if ferr != nil {
		return failed(keyCopyFreeUnk, map[string]string{"folder": dir}) // never skip the check
	}
	if free < uint64(need) {
		return failed(keyCopyNoSpace, map[string]string{"need": humanSize(need, e.lang()), "free": humanSize(int64(free), e.lang()), "folder": dir})
	}
	rc, cl, err := s.DownloadBackup(ctx, id, agent)
	if err != nil {
		return failErr(err)
	}
	defer rc.Close()
	if cl >= 0 && cl != total {
		return failed(keyCopySize, map[string]string{"expected": humanSize(total, e.lang()), "got": humanSize(cl, e.lang())})
	}
	f, part, final, err := createPart(dir, copyFileName+e.now().Format("2006-01-02"))
	if err != nil {
		return failed(keyCopyWrite, map[string]string{"folder": dir})
	}
	complete := false
	defer func() {
		if !complete {
			_ = f.Close()
			_ = os.Remove(part) // only the file this run made
		}
	}()
	var out io.Writer = f
	if e.copyWriter != nil {
		out = e.copyWriter(f) // test seam
	}
	buf := make([]byte, 256<<10)
	var done int64
	last := time.Now()
	for {
		n, rerr := rc.Read(buf)
		if n > 0 {
			if done+int64(n) > total {
				// more than Home Assistant said it holds: stop before writing it
				return failed(keyCopySize, map[string]string{"expected": humanSize(total, e.lang()), "got": humanSize(done+int64(n), e.lang())})
			}
			if _, werr := out.Write(buf[:n]); werr != nil {
				return failed(keyCopyWrite, map[string]string{"folder": dir})
			}
			done += int64(n)
			if time.Since(last) >= copyProgressEvery {
				last = time.Now()
				e.setProgress(base, id, done, total)
			}
		}
		if rerr == io.EOF {
			break
		}
		if rerr != nil {
			return failErr(rerr)
		}
		if ctx.Err() != nil {
			return failErr(ctx.Err())
		}
	}
	if err := f.Sync(); err != nil {
		return failed(keyCopyWrite, map[string]string{"folder": dir})
	}
	if err := f.Close(); err != nil {
		return failed(keyCopyWrite, map[string]string{"folder": dir})
	}
	fi, err := os.Stat(part)
	if err != nil || fi.Size() != total {
		got := int64(0)
		if err == nil {
			got = fi.Size()
		}
		return failed(keyCopySize, map[string]string{"expected": humanSize(total, e.lang()), "got": humanSize(got, e.lang())})
	}
	if e.copyBeforeFinal != nil {
		e.copyBeforeFinal(final) // test seam: a file appears at the last moment
	}
	if err := publish(part, final); err != nil {
		return failed(keyCopyWrite, map[string]string{"folder": dir})
	}
	complete = true
	en := e.newEntry(base, kindBackupCopy, id, "change.backup_copy.done",
		map[string]string{"path": final, "size": humanSize(total, e.lang())},
		map[string]string{"path": final, "size_bytes": strconv.FormatInt(total, 10)})
	// the file is made either way; a journal that cannot be written only means
	// no entry on the last page
	_, _ = e.appendEntry(en, nil)
	return api.BackupCopy{State: api.BackupDone, Folder: dir, Path: final, Done: total, Total: total}
}

// publish gives the finished part file its final name and never replaces an
// existing file, on every system. First a hard link (it fails when the name
// exists), then the part name is removed. Where links are not possible (some
// file systems), the final name is created empty with O_EXCL (so it must not
// exist) and only that empty file of ours is renamed over.
func publish(part, final string) error {
	err := os.Link(part, final)
	if err == nil {
		_ = os.Remove(part)
		return nil
	}
	if os.IsExist(err) {
		return err
	}
	f, cerr := os.OpenFile(final, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if cerr != nil {
		return cerr
	}
	_ = f.Close()
	if rerr := os.Rename(part, final); rerr != nil {
		_ = os.Remove(final) // our own empty file
		return rerr
	}
	return nil
}

// createPart opens "<stem>[-n].tar.part" for writing (mode 0600, never an
// existing file) and returns it with the part's and the final path. A name is
// skipped when its final file or its part file already exists.
func createPart(dir, stem string) (*os.File, string, string, error) {
	for n := 1; n < 10000; n++ {
		name := stem
		if n > 1 {
			name = fmt.Sprintf("%s-%d", stem, n)
		}
		final := filepath.Join(dir, name+".tar")
		if _, err := os.Lstat(final); err == nil {
			continue
		}
		part := final + ".part"
		f, err := os.OpenFile(part, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
		if err != nil {
			if os.IsExist(err) {
				continue
			}
			return nil, "", "", err
		}
		return f, part, final, nil
	}
	return nil, "", "", errors.New("no free file name")
}
