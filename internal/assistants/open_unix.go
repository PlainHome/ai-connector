//go:build unix

package assistants

import (
	"os"
	"syscall"
)

// openNoFollow opens path read-only without following a symlink and without
// blocking on a FIFO.
func openNoFollow(path string) (*os.File, error) {
	return os.OpenFile(path, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
}
