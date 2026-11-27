//go:build !darwin

package main

import "errors"

// startDetached: only macOS detaches; detachIfNeeded never calls this elsewhere.
func startDetached(string, []string, []string) error {
	return errors.New("not supported on this system")
}
