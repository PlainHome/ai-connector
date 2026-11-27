//go:build !darwin && !windows

package window

// Run is not available here; the caller falls back to the browser.
func Run(opts Options) error { return ErrUnsupported }

// Front does nothing on this platform.
func Front() {}

// Close does nothing on this platform.
func Close() {}

// SelfTest is not available on this platform.
func SelfTest() (string, error) { return "", ErrUnsupported }
