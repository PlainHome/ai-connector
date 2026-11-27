//go:build windows

package imager

import (
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

const appPathsKey = `SOFTWARE\Microsoft\Windows\CurrentVersion\App Paths\rpi-imager.exe`

// registryAppPathSystem reads the default value of the Imager's App Paths key
// (the installer writes it; the value is the full path of the program).
func registryAppPathSystem() string {
	k, err := registry.OpenKey(registry.LOCAL_MACHINE, appPathsKey, registry.QUERY_VALUE)
	if err != nil {
		return ""
	}
	defer k.Close()
	v, typ, err := k.GetStringValue("")
	if err != nil {
		return ""
	}
	// Variables such as %ProgramFiles% are expanded only for a value the
	// registry itself marks as expandable; Find then applies the same rule
	// to the result as to any other value.
	if typ == registry.EXPAND_SZ {
		if x, err := registry.ExpandString(v); err == nil {
			return x
		}
		return ""
	}
	return v
}

// running walks the process list for rpi-imager.exe.
func running(Env) bool {
	snap, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return false
	}
	defer windows.CloseHandle(snap)
	var e windows.ProcessEntry32
	e.Size = uint32(unsafe.Sizeof(e))
	for err = windows.Process32First(snap, &e); err == nil; err = windows.Process32Next(snap, &e) {
		if isImagerProcess(windows.UTF16ToString(e.ExeFile[:])) {
			return true
		}
	}
	return false
}

// knownProgramFiles is the system's Program Files folder, from the known
// folder API rather than the environment variable a process can be started
// with. "" on failure (Find then uses C:\Program Files).
func knownProgramFiles() string {
	p, err := windows.KnownFolderPath(windows.FOLDERID_ProgramFiles, 0)
	if err != nil {
		return ""
	}
	return p
}
