//go:build unix

package assistants

import (
	"os"
	"syscall"
)

// linkCount reports how many hard links the file has (1 if unknown).
func linkCount(fi os.FileInfo) uint64 {
	if st, ok := fi.Sys().(*syscall.Stat_t); ok {
		return uint64(st.Nlink)
	}
	return 1
}
