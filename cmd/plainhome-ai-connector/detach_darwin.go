//go:build darwin

package main

import (
	"os/exec"
	"syscall"
)

// startDetached starts exe with no standard handles and in a session of its
// own, and lets go of it.
func startDetached(exe string, args, env []string) error {
	c := exec.Command(exe, args...)
	c.Env = env
	c.Stdin, c.Stdout, c.Stderr = nil, nil, nil // the null device
	c.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := c.Start(); err != nil {
		return err
	}
	return c.Process.Release()
}
