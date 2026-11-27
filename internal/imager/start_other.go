//go:build !windows && !darwin

package imager

import (
	"errors"
	"os/exec"
	"syscall"
)

// startSystem starts the program directly, detached from this one (for
// development: there is no official Imager download for this system here).
func startSystem(env Env, f Found, listPath string) error {
	name, args := startCommand(env.GOOS, f, listPath)
	cmd := exec.Command(name, args...)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := cmd.Start(); err != nil {
		return errors.New("the Imager could not be started")
	}
	go func() { _ = cmd.Wait() }()
	return nil
}
