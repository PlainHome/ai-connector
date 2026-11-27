//go:build darwin

package assistants

import (
	"context"
	"errors"
	"os/exec"
	"time"
)

// startLaunch runs /usr/bin/open -a <bundle>. One argument, no shell.
func startLaunch(l Launch) error {
	if l.MacApp == "" {
		return ErrAppNotFound
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	if err := exec.CommandContext(ctx, "/usr/bin/open", "-a", l.MacApp).Run(); err != nil {
		return errors.New("the system could not open the app")
	}
	return nil
}

// openFolder runs /usr/bin/open <folder>: one argument, no shell.
func openFolder(dir string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	if err := exec.CommandContext(ctx, "/usr/bin/open", dir).Run(); err != nil {
		return errors.New("the system could not open the folder")
	}
	return nil
}
