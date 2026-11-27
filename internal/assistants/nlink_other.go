//go:build !unix

package assistants

import "os"

func linkCount(os.FileInfo) uint64 { return 1 }
