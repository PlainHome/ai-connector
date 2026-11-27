//go:build !windows

package main

import (
	"os"
	"runtime/debug"
	"syscall"
)

// terminateProcess asks the process to stop (SIGTERM runs its orderly quit).
// The pid comes from instance.json, which only the holder of the folder's
// lock writes.
func terminateProcess(pid int) bool {
	if pid <= 1 || pid == os.Getpid() {
		return false
	}
	return syscall.Kill(pid, syscall.SIGTERM) == nil
}

// endOtherCopies: only Windows ever had builds that wrote no pid.
func endOtherCopies() int { return 0 }

// crashOutputTo sends what the Go runtime prints when the program crashes to f. On macOS
// a program started from Finder (or the copy it starts) has /dev/null as stderr, so
// without this a crash leaves no trace. SetCrashOutput duplicates the descriptor.
func crashOutputTo(f *os.File) {
	if f != nil {
		_ = debug.SetCrashOutput(f, debug.CrashOptions{})
	}
}
