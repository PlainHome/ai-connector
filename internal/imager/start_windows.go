//go:build windows

package imager

import "golang.org/x/sys/windows"

// startSystem hands the program to the shell. The Imager's manifest asks for
// administrator rights, so a plain process start fails with error 740; the
// shell shows the permission question instead. Answering no is error 1223,
// which Start maps to ErrDeclined.
func startSystem(_ Env, f Found, listPath string) error {
	verb, err := windows.UTF16PtrFromString("open")
	if err != nil {
		return err
	}
	file, err := windows.UTF16PtrFromString(f.Path)
	if err != nil {
		return err
	}
	args, err := windows.UTF16PtrFromString(windowsArgs(listPath))
	if err != nil {
		return err
	}
	return windows.ShellExecute(0, verb, file, args, nil, windows.SW_NORMAL)
}
