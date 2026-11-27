//go:build darwin

package engine

import "golang.org/x/sys/unix"

// osVersion is the macOS version the program runs on, as the system reports it.
func osVersion() string {
	if v, err := unix.Sysctl("kern.osproductversion"); err == nil && v != "" {
		return v
	}
	return "unknown"
}
