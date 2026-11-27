package engine

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/plainhome/ai-connector/internal/api"
)

// MED-02: once the wizard can see that the safety backup has ended (the "backup"
// event, or the backup status), the next click must not meet engine.busy.

// watchTerminal records, for every terminal "backup" event, whether the engine
// was still busy at that moment and what the next engine action answered.
type busySeen struct {
	mu     sync.Mutex
	busy   []bool
	next   []string // the key the next action was refused with, "" for accepted
	events int
}

func TestAuditNothingBusyWhenTheBackupEndsEvent(t *testing.T) {
	for i := 0; i < 40; i++ {
		r := newRig(t)
		ctx := context.Background()
		r.toSignedIn()
		must(r.e.Check(ctx))
		must(r.e.Goto(api.StepBackup))
		seen := &busySeen{}
		done := make(chan struct{}, 1)
		r.e.opts.Notify = func(ev string, p any) {
			if ev != "backup" {
				return
			}
			st, ok := p.(api.BackupStatus)
			if !ok || (st.State != api.BackupDone && st.State != api.BackupFailed) {
				return
			}
			b := r.e.isBusy()
			// what the wizard does next: start another long action
			_, err := r.e.Check(ctx)
			key := ""
			if err != nil {
				key = errKey(t, err)
			}
			seen.mu.Lock()
			seen.busy = append(seen.busy, b)
			seen.next = append(seen.next, key)
			seen.mu.Unlock()
			select {
			case done <- struct{}{}:
			default:
			}
		}
		must(r.e.BackupStart(ctx))
		<-done
		seen.mu.Lock()
		if len(seen.busy) == 0 || seen.busy[0] || seen.next[0] == keyBusy {
			t.Fatalf("round %d: at the terminal event busy=%v, next action refused with %q", i, seen.busy, seen.next)
		}
		seen.mu.Unlock()
		r.waitBackup(api.BackupDone)
	}
}

// Reading the status is also how the wizard learns the result (a reload, or a
// poll): a status that says done must not come while the engine is still busy.
// The window is a few instructions wide, so several readers hammer the status
// while the backup ends, round after round.
func TestAuditStatusDoneNeverComesWhileBusy(t *testing.T) {
	const rounds, readers = 600, 6
	var bad int32
	for i := 0; i < rounds; i++ {
		r := newRig(t)
		ctx := context.Background()
		r.toSignedIn()
		must(r.e.Check(ctx))
		must(r.e.Goto(api.StepBackup))
		var wg sync.WaitGroup
		stop := make(chan struct{})
		for k := 0; k < readers; k++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				for {
					select {
					case <-stop:
						return
					default:
					}
					if r.e.BackupStatus().State == api.BackupDone && r.e.isBusy() {
						atomic.AddInt32(&bad, 1)
					}
				}
			}()
		}
		must(r.e.BackupStart(ctx))
		r.waitBackup(api.BackupDone)
		close(stop)
		wg.Wait()
	}
	if bad > 0 {
		t.Fatalf("the status said done while the engine was still busy %d times", bad)
	}
}
