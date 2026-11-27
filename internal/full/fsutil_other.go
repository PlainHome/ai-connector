//go:build !unix

package full

import (
	"errors"
	"os"
)

// openNoFollow opens path and then checks, against Lstat, that it is the same
// file and not a symlink.
func openNoFollow(path string) (*os.File, error) {
	l, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !l.Mode().IsRegular() {
		return nil, errors.New("not a regular file")
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	if fi, err := f.Stat(); err != nil || !os.SameFile(l, fi) {
		f.Close()
		return nil, errors.New("file changed")
	}
	return f, nil
}

// linkCount is 1 here: Windows file information carries no link count. A hard link is
// then not refused, but the program only ever replaces a file by rename, which
// breaks such a link and loses nothing.
func linkCount(os.FileInfo) uint64 { return 1 }
