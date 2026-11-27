//go:build !windows && !darwin

package assistants

// startLaunch: no desktop app is looked for on this system.
func startLaunch(Launch) error { return ErrAppNotFound }

// openFolder: no file manager is started on this system.
func openFolder(string) error { return ErrAppNotFound }
