package main

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/plainhome/ai-connector/internal/trail"
)

const (
	logName    = "plainhome-ai-connector.log"
	logMaxSize = 256 << 10
	// when a large log is trimmed, this much of its end is kept
	logKeep = 32 << 10
)

// runLog is a small text file in the state folder that says what the program
// did at start and why it stopped. On Windows the program has no window to
// print to, so without it a start that shows nothing cannot be explained. It
// never holds an address with a start code, a key or anything from Home
// Assistant. A nil *runLog is valid and writes nothing.
type runLog struct {
	mu      sync.Mutex
	f       *os.File
	version string
	now     func() time.Time
}

// openLog appends to the log. It never shortens it: a start that finds the folder
// taken by a running program must leave that program's log alone. Trim does that,
// once the folder is held.
func openLog(dir, version string) *runLog {
	if os.MkdirAll(dir, 0o700) != nil {
		return nil
	}
	p := filepath.Join(dir, logName)
	f, err := os.OpenFile(p, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return nil
	}
	return &runLog{f: f, version: version, now: time.Now}
}

func (l *runLog) Printf(format string, a ...any) {
	if l == nil {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	fmt.Fprintf(l.f, "%s pid=%d %s  %s\n", l.now().UTC().Format(time.RFC3339), os.Getpid(), l.version, trail.Scrub(fmt.Sprintf(format, a...)))
}

// Trim keeps a log that has grown past logMaxSize from growing on: only its last
// logKeep bytes, from the start of a line, stay. Call it only while holding the
// state folder's lock. The file is open for append (on Windows that handle has no
// right to truncate), so it is shortened by its path, which opens its own handle,
// and the kept part is written through the open one. A line another program wrote
// between the read and the cut can be lost; the cut is skipped when the size changed.
func (l *runLog) Trim() {
	if l == nil {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	fail := func(what string, err error) {
		fmt.Fprintf(l.f, "%s pid=%d %s  could not shorten the log (%s): %v\n", l.now().UTC().Format(time.RFC3339), os.Getpid(), l.version, what, trail.Scrub(err.Error()))
	}
	p := l.f.Name()
	st, err := os.Stat(p)
	if err != nil || st.Size() <= logMaxSize {
		return
	}
	src, err := os.Open(p)
	if err != nil {
		fail("open", err)
		return
	}
	tail := make([]byte, logKeep)
	n, rerr := src.ReadAt(tail, st.Size()-logKeep)
	src.Close()
	if rerr != nil && n != len(tail) {
		fail("read", rerr)
		return
	}
	if i := bytes.IndexByte(tail, '\n'); i >= 0 {
		tail = tail[i+1:]
	} else {
		for len(tail) > 0 && tail[0]&0xC0 == 0x80 { // no line start: at least a whole character
			tail = tail[1:]
		}
	}
	if st2, err := os.Stat(p); err != nil || st2.Size() != st.Size() {
		return // someone wrote meanwhile; the next start trims
	}
	if err := os.Truncate(p, 0); err != nil {
		fail("cut", err)
		return
	}
	if _, err := l.f.Write(tail); err != nil { // append mode: lands at the start
		fail("write", err)
	}
}
