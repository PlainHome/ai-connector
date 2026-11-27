//go:build windows

package main

import (
	"os"
	"path/filepath"
	"unsafe"

	"golang.org/x/sys/windows"
)

func ownExeName() string {
	p, err := os.Executable()
	if err != nil {
		return ""
	}
	return filepath.Base(p)
}

// terminateProcess ends the process, but only when its program file is named
// like this program (see isOurName): a pid can be reused by something else.
func terminateProcess(pid int) bool {
	if pid <= 4 || pid == os.Getpid() {
		return false
	}
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION|windows.PROCESS_TERMINATE, false, uint32(pid))
	if err != nil {
		return false
	}
	defer windows.CloseHandle(h)
	buf := make([]uint16, 1024)
	n := uint32(len(buf))
	if err := windows.QueryFullProcessImageName(h, 0, &buf[0], &n); err != nil {
		return false
	}
	if !isOurName(filepath.Base(windows.UTF16ToString(buf[:n])), ownExeName()) {
		return false
	}
	return windows.TerminateProcess(h, 1) == nil
}

// endOtherCopies ends every other process whose program file is named like
// this program. It is the last resort for a running copy from a build that
// wrote no pid.
func endOtherCopies() int {
	snap, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return 0
	}
	defer windows.CloseHandle(snap)
	var e windows.ProcessEntry32
	e.Size = uint32(unsafe.Sizeof(e))
	own, n := ownExeName(), 0
	for err = windows.Process32First(snap, &e); err == nil; err = windows.Process32Next(snap, &e) {
		if int(e.ProcessID) == os.Getpid() || !isOurName(windows.UTF16ToString(e.ExeFile[:]), own) {
			continue
		}
		if terminateProcess(int(e.ProcessID)) {
			n++
		}
	}
	return n
}

// crashOutputTo sends what the Go runtime prints when the program crashes to
// f. A program without a console has no other place for it.
func crashOutputTo(f *os.File) {
	_ = windows.SetStdHandle(windows.STD_ERROR_HANDLE, windows.Handle(f.Fd()))
}
