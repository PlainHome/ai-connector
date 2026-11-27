//go:build !windows

package imager

import (
	"context"
	"os/exec"
	"time"
)

// registryAppPathSystem: there is no registry outside Windows.
func registryAppPathSystem() string { return "" }

// knownProgramFiles: only Windows has the folder.
func knownProgramFiles() string { return "" }

// running asks pgrep for a process named exactly rpi-imager (the bundle's
// program on macOS has the same name). No pgrep, or any other failure, means
// "not running": the Imager's own second-copy message is the backstop.
func running(Env) bool {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	return exec.CommandContext(ctx, "pgrep", "-x", imagerLinux).Run() == nil
}
