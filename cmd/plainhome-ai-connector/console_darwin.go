//go:build darwin

package main

import (
	"context"
	"os"
	"os/exec"
	"time"

	"github.com/plainhome/ai-connector/internal/window"
)

// dialogLimit: a forgotten dialog must not hold the process forever.
const dialogLimit = 10 * time.Minute

// attachConsole: a program started from Finder or by `open` has /dev/null as
// stdout and stderr; from Terminal, over SSH, in a script or in a test it has a terminal,
// a pipe or a file. Nothing is attached or re-opened.
func attachConsole() bool { return consoleAvailable(os.Stdout, os.Stderr) }

// showMessageBox shows a plain OK dialog and waits for the click, like the
// Windows message box. Title and text go in the environment (dialogCommand).
func showMessageBox(title, text string) error {
	argv, env := dialogCommand(title, text)
	ctx, cancel := context.WithTimeout(context.Background(), dialogLimit)
	defer cancel()
	c := exec.CommandContext(ctx, argv[0], argv[1:]...)
	c.Env = append(os.Environ(), env...)
	return c.Run()
}

// askYesNo is the close question: a native alert shown by the window package
// on the main thread (CanClose runs there). Not osascript: a subprocess waited
// on from the main thread freezes the window and its dialog can open behind it.
// osascript stays for the start-up error box, where no window exists.
func askYesNo(title, text, yes, no string) (answer, ok bool, err error) {
	return window.Confirm(title, text, yes, no), true, nil
}
