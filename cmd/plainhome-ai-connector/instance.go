package main

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

// errLocked: another program already uses this state folder.
var errLocked = errors.New("state folder in use")

const (
	lockName     = "instance.lock"
	instanceName = "instance.json"
)

// instanceLock is the exclusive OS lock on a state folder. The OS drops it
// when the process dies, so a crash never blocks the next start; the files
// left behind are reused or overwritten.
type instanceLock struct {
	f    *os.File
	dir  string
	once sync.Once
}

// instanceInfo is instance.json: how a later start reaches the running
// program. Version and PID are absent in files written by early builds.
type instanceInfo struct {
	Port    int    `json:"port"`
	Key     string `json:"key"`
	Version string `json:"version,omitempty"`
	PID     int    `json:"pid,omitempty"`
}

// retry runs f a few times with a short pause. On Windows a file that another
// process is reading at that instant cannot be renamed over or removed; a
// waiting start reads instance.json several times a second.
func retry(f func() error) error {
	var err error
	for i := 0; i < 10; i++ {
		if err = f(); err == nil || os.IsNotExist(err) {
			return err
		}
		time.Sleep(20 * time.Millisecond)
	}
	return err
}

// acquireInstance takes the lock, or returns errLocked. With the lock in hand
// it removes an instance.json a crashed run left behind, so whoever finds the
// folder locked never reads the details of a dead program.
func acquireInstance(dir string) (*instanceLock, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(filepath.Join(dir, lockName), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	if err := tryLock(f); err != nil {
		f.Close()
		return nil, err
	}
	_ = retry(func() error { return os.Remove(filepath.Join(dir, instanceName)) })
	return &instanceLock{f: f, dir: dir}, nil
}

// Publish writes instance.json: the port, a random 32-byte key for this run,
// the version and the process id. It holds no Home Assistant credential and
// is not the state file.
func (l *instanceLock) Publish(port int, version string) (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	key := hex.EncodeToString(b)
	data, _ := json.Marshal(instanceInfo{Port: port, Key: key, Version: version, PID: os.Getpid()})
	tmp := filepath.Join(l.dir, instanceName+".tmp")
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return "", err
	}
	if err := retry(func() error { return os.Rename(tmp, filepath.Join(l.dir, instanceName)) }); err != nil {
		_ = os.Remove(tmp)
		return "", err
	}
	return key, nil
}

// Release removes instance.json and drops the lock. Safe to call twice.
func (l *instanceLock) Release() {
	if l == nil {
		return
	}
	l.once.Do(func() {
		_ = retry(func() error { return os.Remove(filepath.Join(l.dir, instanceName)) })
		_ = l.f.Close() // closing releases the OS lock; the lock file itself stays
	})
}

func readInstance(dir string) (instanceInfo, error) {
	var v instanceInfo
	b, err := os.ReadFile(filepath.Join(dir, instanceName))
	if err != nil {
		return v, err
	}
	if err := json.Unmarshal(b, &v); err != nil || v.Port < 1 || v.Port > 65535 || v.Key == "" {
		return instanceInfo{}, errors.New("instance.json is not usable")
	}
	return v, nil
}

// internalPost sends one keyed POST to the running program. The request
// carries no Origin, Referer or Fetch-Metadata header, and never goes through
// a proxy. status is 0 when nothing answered.
func internalPost(in instanceInfo, path string, timeout time.Duration) (status int, body []byte, err error) {
	req, err := http.NewRequest(http.MethodPost, "http://127.0.0.1:"+strconv.Itoa(in.Port)+path, nil)
	if err != nil {
		return 0, nil, err
	}
	req.Header.Set("X-Reopen-Key", in.Key)
	c := &http.Client{Timeout: timeout, Transport: &http.Transport{Proxy: nil, DisableKeepAlives: true}}
	resp, err := c.Do(req)
	if err != nil {
		return 0, nil, errors.New("no answer from the running program")
	}
	defer resp.Body.Close()
	body, _ = io.ReadAll(io.LimitReader(resp.Body, 4096))
	return resp.StatusCode, body, nil
}

// startCode is the shape of a one-time start code (base64url of 32 bytes).
// Nothing else is ever handed to the system to open.
var startCode = regexp.MustCompile(`^[A-Za-z0-9_-]{16,128}$`)

// requestReopen asks the running program for a fresh start address. 200 gives
// the address (it must be a start address of that very program, nothing else
// is ever opened); 204 means one was handed out a moment ago, so there is
// nothing to open. Everything else is an error.
func requestReopen(in instanceInfo, timeout time.Duration) (startURL string, err error) {
	status, body, err := internalPost(in, "/internal/reopen", timeout)
	if err != nil {
		return "", err
	}
	switch status {
	case http.StatusNoContent:
		return "", nil
	case http.StatusOK:
		var v struct {
			Open string `json:"open"`
		}
		prefix := "http://127.0.0.1:" + strconv.Itoa(in.Port) + "/start?code="
		if json.Unmarshal(body, &v) != nil || !strings.HasPrefix(v.Open, prefix) || !startCode.MatchString(v.Open[len(prefix):]) {
			return "", errors.New("the running program gave no usable start address")
		}
		return v.Open, nil
	}
	return "", fmt.Errorf("the running program answered %d", status)
}

// requestQuit asks the running program to stop in an orderly way. status is
// what it answered (204: it is stopping), 0 when nothing answered.
func requestQuit(in instanceInfo, timeout time.Duration) int {
	status, _, _ := internalPost(in, "/internal/quit", timeout)
	return status
}

// errCopyRunning: the running program is older or newer and is saving the
// person's backup copy, so it refused to stop and was left alone.
var errCopyRunning = errors.New("the running program is saving a backup copy")

// errNotAnswering: a running program holds the folder and neither answered
// nor went away.
var errNotAnswering = errors.New("the running program does not answer")

// handover is what a start does when another program holds the state folder.
//
// The same version: ask it for a start address and open the tab here (this
// process was started by the person, so its browser window may come to the
// front). Another version, or no answer: ask it to stop, wait for the folder,
// and as a last resort end it; then this start runs the wizard itself.
//
// Only the program this start actually spoke to is ever ended: the one whose
// instance.json (same key) is still in place. A program that holds the folder
// without an instance.json is still starting and is only waited for.
type handover struct {
	dir       string
	version   string
	open      func(startURL string) error
	terminate func(pid int) bool // end that process if it is this program
	endOthers func() int         // early builds wrote no pid: end other copies by name
	logf      func(format string, a ...any)

	answerWait time.Duration // how long a same-version program gets to answer
	startWait  time.Duration // how long a program without instance.json gets to finish starting
	quitWait   time.Duration // wait for the folder when the quit was not acknowledged
	busyWait   time.Duration // wait when it was (it may be finishing a change)
	killWait   time.Duration // wait after ending the process
	step       time.Duration
	reqTimeout time.Duration
}

func newHandover(dir, version string, open func(string) error, logf func(string, ...any)) *handover {
	return &handover{
		dir: dir, version: version, open: open, terminate: terminateProcess, endOthers: endOtherCopies, logf: logf,
		answerWait: 4 * time.Second, startWait: 30 * time.Second, quitWait: 8 * time.Second, busyWait: 100 * time.Second,
		killWait: 4 * time.Second, step: 150 * time.Millisecond, reqTimeout: 3 * time.Second,
	}
}

func (h *handover) waitLock(d time.Duration) *instanceLock {
	deadline := time.Now().Add(d)
	for {
		if l, err := acquireInstance(h.dir); err == nil {
			return l
		}
		if !time.Now().Before(deadline) {
			return nil
		}
		time.Sleep(h.step)
	}
}

// run returns a lock when this start must run the wizard itself, or nil and
// no error when the running program was handed the job. manualURL is set when
// the tab could not be opened here: the person has to open it by hand.
func (h *handover) run() (lock *instanceLock, manualURL string, err error) {
	// A second round only when the program in the folder turned out to be
	// another one than the one this start spoke to (someone else took over).
	for round := 0; round < 3; round++ {
		var again bool
		lock, manualURL, again, err = h.attempt()
		if !again {
			return lock, manualURL, err
		}
	}
	return nil, "", errNotAnswering
}

func (h *handover) attempt() (lock *instanceLock, manualURL string, again bool, err error) {
	var in instanceInfo
	have := false
	begin := time.Now()
	var firstSeen time.Time
	for {
		if l, lerr := acquireInstance(h.dir); lerr == nil {
			h.logf("the other program has gone; starting")
			return l, "", false, nil
		} else if !errors.Is(lerr, errLocked) {
			return nil, "", false, lerr
		}
		var rerr error
		in, rerr = readInstance(h.dir)
		have = rerr == nil
		if have && firstSeen.IsZero() {
			firstSeen = time.Now()
		}
		if have && in.Version != h.version {
			h.logf("a program of version %q is running (pid %d); this is %q: taking over", in.Version, in.PID, h.version)
			break
		}
		if have {
			u, qerr := requestReopen(in, h.reqTimeout)
			if qerr == nil {
				if u == "" {
					h.logf("the running program (pid %d) handed out a start address a moment ago; nothing to do", in.PID)
					return nil, "", false, nil
				}
				if oerr := h.open(u); oerr != nil {
					h.logf("the running program (pid %d) answered; the browser could not be opened: %v", in.PID, oerr)
					return nil, u, false, nil
				}
				h.logf("the running program (pid %d) answered; tab opened", in.PID)
				return nil, "", false, nil
			}
			h.logf("the running program (pid %d) did not hand over: %v", in.PID, qerr)
			if time.Since(firstSeen) >= h.answerWait {
				break
			}
		} else if time.Since(begin) >= h.startWait {
			h.logf("a program holds the folder and has not finished starting")
			return nil, "", false, errNotAnswering
		}
		time.Sleep(h.step)
	}
	wait := h.quitWait
	switch status := requestQuit(in, h.reqTimeout); {
	case status == http.StatusNoContent:
		h.logf("the running program is stopping")
		wait = h.busyWait
	case status == http.StatusConflict && in.Version != "":
		// it is saving the backup copy: ending it would remove the copy. Tell the
		// person at once; nothing is waited for and the program is never ended.
		h.logf("the running program is saving a backup copy and did not stop; leaving it alone")
		return nil, "", false, errCopyRunning
	case status != 0 && in.Version == "":
		h.logf("the running program is from an early build and cannot be asked to stop (answer %d)", status)
		wait = 0 // alive, and waiting changes nothing
	case status != 0:
		h.logf("the running program refused the request to stop (answer %d)", status)
	default:
		h.logf("the running program did not answer the request to stop")
	}
	if l := h.waitLock(wait); l != nil {
		h.logf("the folder is free; starting")
		return l, "", false, nil
	}
	// End it, but only the program this start spoke to.
	cur, cerr := readInstance(h.dir)
	if cerr != nil || cur.Key != in.Key {
		h.logf("another program has taken the folder meanwhile; asking that one")
		return nil, "", true, nil
	}
	if cur.PID > 0 {
		h.logf("ending the running program (pid %d): %v", cur.PID, h.terminate(cur.PID))
	} else {
		h.logf("ending other copies of the program by name: %d", h.endOthers())
	}
	if l := h.waitLock(h.killWait); l != nil {
		h.logf("the folder is free; starting")
		return l, "", false, nil
	}
	return nil, "", false, errNotAnswering
}
