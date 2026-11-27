//go:build windows

package engine

import (
	"fmt"

	"golang.org/x/sys/windows"
)

// osVersion is the Windows version the program runs on, as the system reports it.
func osVersion() string {
	v := windows.RtlGetVersion()
	return fmt.Sprintf("%d.%d build %d", v.MajorVersion, v.MinorVersion, v.BuildNumber)
}
