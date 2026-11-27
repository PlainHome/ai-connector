//go:build unix

package assistants

import (
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

func TestRestoreFrom_fifo_does_not_block(t *testing.T) {
	a, _, good := sidecarFor(t, ClaudeCode)
	fifo := good + "x"
	fifo = filepath.Join(filepath.Dir(good), filepath.Base(a.ConfigPath)+".plainhome-ai-connector-previous-fifo.json")
	if err := syscall.Mkfifo(fifo, 0o600); err != nil {
		t.Skip(err)
	}
	done := make(chan error, 1)
	go func() {
		_, err := Remove(a, RemoveOptions{RestoreFrom: fifo, Now: testNow})
		done <- err
	}()
	select {
	case err := <-done:
		if errKey(err) != KeyPreviousMissing {
			t.Errorf("err %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("Remove blocked on a FIFO")
	}
}
