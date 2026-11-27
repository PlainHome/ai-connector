//go:build !windows && !darwin

package main

import "fmt"

// attachConsole: nothing to do on Linux; there is always a stderr.
func attachConsole() bool { return true }

func showMessageBox(title, text string) error {
	fmt.Println(title + ": " + text)
	return nil
}

// askYesNo: no native question here; the answer is yes (close).
func askYesNo(title, text, yes, no string) (answer, ok bool, err error) { return true, true, nil }
