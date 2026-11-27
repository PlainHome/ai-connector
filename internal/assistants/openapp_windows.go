//go:build windows

package assistants

import (
	"errors"
	"runtime"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	seeMaskFlagNoUI = 0x00000400 // SEE_MASK_FLAG_NO_UI: Windows shows no box of its own
	seeMaskNoAsync  = 0x00000100 // SEE_MASK_NOASYNC
)

// shellExecuteInfo is SHELLEXECUTEINFOW.
type shellExecuteInfo struct {
	cbSize         uint32
	fMask          uint32
	hwnd           uintptr
	lpVerb         *uint16
	lpFile         *uint16
	lpParameters   *uint16
	lpDirectory    *uint16
	nShow          int32
	hInstApp       uintptr
	lpIDList       uintptr
	lpClass        *uint16
	hkeyClass      uintptr
	dwHotKey       uint32
	hIconOrMonitor uintptr
	hProcess       uintptr
}

var procShellExecuteEx = syscall.NewLazyDLL("shell32.dll").NewProc("ShellExecuteExW")

// startLaunch starts the app. AppLaunch has already proved that it is there
// (the executable's path exists, or the Store package folder does), so a
// failure here is a real failure: Windows is told to show no box of its own,
// and both the call's result and its instance value are checked.
func startLaunch(l Launch) error {
	target := l.Exe
	if target == "" {
		if l.AUMID == "" {
			return ErrAppNotFound
		}
		target = `shell:AppsFolder\` + l.AUMID
	}
	verb, err := windows.UTF16PtrFromString("open")
	if err != nil {
		return err
	}
	file, err := windows.UTF16PtrFromString(target)
	if err != nil {
		return err
	}
	// The shell's namespace wants COM on the calling thread.
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	// S_FALSE (the thread already had COM, same mode) also counts a reference that
	// CoUninitialize must give back; only a real failure (a different mode) must not.
	if err := windows.CoInitializeEx(0, windows.COINIT_APARTMENTTHREADED|windows.COINIT_DISABLE_OLE1DDE); err == nil || err == syscall.Errno(windows.S_FALSE) {
		defer windows.CoUninitialize()
	}
	info := shellExecuteInfo{
		fMask:  seeMaskFlagNoUI | seeMaskNoAsync,
		lpVerb: verb,
		lpFile: file,
		nShow:  windows.SW_NORMAL,
	}
	info.cbSize = uint32(unsafe.Sizeof(info))
	r, _, callErr := procShellExecuteEx.Call(uintptr(unsafe.Pointer(&info)))
	runtime.KeepAlive(verb) // the pointers inside info are only known to Go through info
	runtime.KeepAlive(file)
	if r == 0 {
		if callErr != nil && callErr != syscall.Errno(0) {
			return callErr
		}
		return errors.New("the app could not be started")
	}
	if info.hInstApp != 0 && info.hInstApp <= 32 {
		return errors.New("the app could not be started")
	}
	return nil
}

// openFolder asks the shell to open the folder (it opens in Explorer).
func openFolder(dir string) error { return startLaunch(Launch{Exe: dir}) }
