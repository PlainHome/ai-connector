//go:build !windows && !darwin

package engine

import (
	"bufio"
	"os"
	"strings"
)

// osVersion is the name of the system from /etc/os-release, when there is one.
func osVersion() string {
	f, err := os.Open("/etc/os-release")
	if err != nil {
		return "unknown"
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		if v, ok := strings.CutPrefix(sc.Text(), "PRETTY_NAME="); ok {
			return strings.Trim(v, `"`)
		}
	}
	return "unknown"
}
