//go:build windows

package main

import (
	"os"
	"runtime"
	"strings"
	"syscall"
	"unsafe"
)

var (
	kernel32       = syscall.NewLazyDLL("kernel32.dll")
	user32         = syscall.NewLazyDLL("user32.dll")
	pAttachConsole = kernel32.NewProc("AttachConsole")
	pMessageBoxW   = user32.NewProc("MessageBoxW")
)

const attachParentProcess = ^uint32(0) // ATTACH_PARENT_PROCESS

func handleOK(std int) bool {
	h, err := syscall.GetStdHandle(std)
	if err != nil || h == 0 || h == syscall.InvalidHandle {
		return false
	}
	t, err := syscall.GetFileType(h)
	return err == nil && t != 0 // FILE_TYPE_UNKNOWN
}

// attachConsole runs first thing in main. The release binary is a GUI-subsystem
// program (-H windowsgui), so a double-click shows no console window. Started
// from a terminal it has no console of its own, so it attaches to the parent's
// and re-opens stdout/stderr on CONOUT$, but only for a handle that was not
// inherited: a pipe or file (scripts, tests) is left exactly as it came. The
// result says whether there is anything to print to.
func attachConsole() bool {
	outOK, errOK := handleOK(syscall.STD_OUTPUT_HANDLE), handleOK(syscall.STD_ERROR_HANDLE)
	if !needsAttach(outOK, errOK) {
		return true
	}
	attached := false
	if r, _, _ := pAttachConsole.Call(uintptr(attachParentProcess)); r != 0 {
		if f, err := os.OpenFile("CONOUT$", os.O_RDWR, 0); err == nil {
			attached = true
			if !outOK {
				os.Stdout = f
			}
			if !errOK {
				os.Stderr = f
			}
		}
	}
	return attached || outOK || errOK
}

// utf16Z converts text for a box. A NUL inside the text would make the conversion fail
// (and, with the error ignored, show an empty box): the text is cut there instead.
func utf16Z(s string) *uint16 {
	if i := strings.IndexByte(s, 0); i >= 0 {
		s = s[:i]
	}
	p, _ := syscall.UTF16PtrFromString(s)
	return p
}

// showMessageBox shows a plain OK box.
func showMessageBox(title, text string) error {
	t, x := utf16Z(title), utf16Z(text)
	// OK button, information icon, in front of every other window: a box
	// behind the browser is a program that seems to do nothing.
	const flags = 0x40 | 0x10000 | 0x40000 // MB_ICONINFORMATION | MB_SETFOREGROUND | MB_TOPMOST
	r, _, e := pMessageBoxW.Call(0, uintptr(unsafe.Pointer(x)), uintptr(unsafe.Pointer(t)), flags)
	runtime.KeepAlive(x)
	runtime.KeepAlive(t)
	if r == 0 {
		return e
	}
	return nil
}

// askYesNo shows a Yes/No box. Windows writes the button words itself (in the
// language of the system), so yes and no are not used here. Yes is the answer
// to close; the box is in front of every other window.
func askYesNo(title, text, yes, no string) (answer, ok bool, err error) {
	t, x := utf16Z(title), utf16Z(text)
	// MB_YESNO | MB_ICONQUESTION | MB_DEFBUTTON2 (No: Return alone never closes) | MB_SETFOREGROUND | MB_TOPMOST
	const flags = 0x4 | 0x20 | 0x100 | 0x10000 | 0x40000
	r, _, e := pMessageBoxW.Call(0, uintptr(unsafe.Pointer(x)), uintptr(unsafe.Pointer(t)), flags)
	runtime.KeepAlive(x)
	runtime.KeepAlive(t)
	switch r {
	case 6: // IDYES
		return true, true, nil
	case 7: // IDNO
		return false, true, nil
	}
	return false, false, e
}
