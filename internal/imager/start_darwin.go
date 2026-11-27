//go:build darwin

package imager

import (
	"context"
	"errors"
	"os/exec"
)

// startSystem runs /usr/bin/open: -n for a new copy, the bundle, then the
// arguments for the Imager. Every argument is a separate argv entry; no shell.
func startSystem(env Env, f Found, listPath string) error {
	ctx, cancel := context.WithTimeout(context.Background(), macOpenTimeout)
	defer cancel()
	name, args := startCommand("darwin", f, listPath)
	if err := exec.CommandContext(ctx, name, args...).Run(); err != nil {
		return errors.New("the system could not open the Imager")
	}
	return nil
}
