//go:build !windows

package engine

import "golang.org/x/sys/unix"

// diskFree is the number of bytes a normal user can still write in dir's disk.
func diskFree(dir string) (uint64, error) {
	var st unix.Statfs_t
	if err := unix.Statfs(dir, &st); err != nil {
		return 0, err
	}
	return uint64(st.Bavail) * uint64(st.Bsize), nil
}
