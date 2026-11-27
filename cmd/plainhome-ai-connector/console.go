package main

import (
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/plainhome/ai-connector/catalog"
)

// needsAttach: a standard handle that was not inherited (a double-click, or a
// GUI-subsystem program started from a terminal without redirection) is the
// only case where the parent's console is worth attaching.
func needsAttach(stdoutOK, stderrOK bool) bool { return !stdoutOK || !stderrOK }

// useMessageBox: on Windows and macOS a program with no console and no pipe
// has nowhere to print, so problems go in a message box. On Linux stderr is
// used.
func useMessageBox(goos string, hasConsole bool) bool {
	return (goos == "windows" || goos == "darwin") && !hasConsole
}

const (
	dialogMsgEnv   = "PLAINHOME_AI_CONNECTOR_MSG"
	dialogTitleEnv = "PLAINHOME_AI_CONNECTOR_TITLE"
	// A dialog cannot be scrolled: a taller text hides its OK button.
	dialogMaxText  = 1000
	dialogMaxTitle = 200
	// the script text is constant: the message and the title are read from the
	// environment, so nothing in them can be run or break the script.
	dialogScript = `display dialog (system attribute "` + dialogMsgEnv + `") with title (system attribute "` + dialogTitleEnv +
		`") buttons {"OK"} default button 1 with icon note`
)

// cleanDialogText makes a text fit a dialog and an environment entry.
func cleanDialogText(s string, limit int) string {
	s = strings.ReplaceAll(s, "\x00", "") // an environment entry cannot hold NUL
	if r := []rune(s); len(r) > limit {
		s = string(r[:limit]) + "…"
	}
	return s
}

// dialogCommand is the macOS message box: a fixed command line, and the title
// and the text as extra environment entries. It is pure so it is tested on
// every system.
func dialogCommand(title, text string) (argv, env []string) {
	return []string{"/usr/bin/osascript", "-e", dialogScript},
		[]string{dialogMsgEnv + "=" + cleanDialogText(text, dialogMaxText), dialogTitleEnv + "=" + cleanDialogText(title, dialogMaxTitle)}
}

// confirmClose asks the question and decides. When the dialog fails the answer
// is yes (close), and the failure is logged.
func confirmClose(ask func(title, text, yes, no string) (answer, ok bool, err error), logf func(string, ...any), title, text, yes, no string) bool {
	answer, ok, err := ask(title, text, yes, no)
	if !ok {
		if logf != nil {
			logf("the close question could not be shown (%v); closing", err)
		}
		return true
	}
	return answer
}

// stderrUsable: is there anything to print to? A terminal, a pipe or a file
// is; /dev/null (what Finder gives a program it starts) and a closed handle
// are not.
func stderrUsable(f *os.File) bool {
	if f == nil {
		return false
	}
	fi, err := f.Stat()
	if err != nil {
		return false
	}
	if null, err := os.Stat(os.DevNull); err == nil && os.SameFile(fi, null) {
		return false
	}
	return true
}

// consoleAvailable: is there anything to print to? Only when stdout AND stderr
// are both gone (/dev/null or closed) is there no console, as on Windows with
// both handles. `serve 2>/dev/null | head -1` still has a stdout.
func consoleAvailable(out, errf *os.File) bool { return stderrUsable(out) || stderrUsable(errf) }

// showWithFallback shows a dialog; when that fails the person must not be left
// with nothing: the failure is logged (never the text, which can hold an
// address with a start code) and the text goes to stderr.
func showWithFallback(show func(title, text string) error, logf func(string, ...any), errw io.Writer, title, text string) {
	err := show(title, text)
	if err == nil {
		return
	}
	if logf != nil {
		logf("the dialog could not be shown: %v", err)
	}
	fmt.Fprintln(errw, title+": "+text)
}

// reporter shows a problem to the person: a message box or stderr.
type reporter struct {
	box   bool
	texts map[string]string
	errw  io.Writer
	msg   func(title, text string)
	logf  func(format string, a ...any) // may be nil
}

func (r *reporter) fail(key, detail string) {
	if r.logf != nil {
		r.logf("problem shown to the person: %s %s", key, detail)
	}
	text := r.texts[key]
	if text == "" {
		text = key
	}
	if r.box && r.msg != nil {
		if detail != "" {
			text += "\n\n" + detail
		}
		r.msg(r.texts["server.error.title"], text)
		return
	}
	fmt.Fprintln(r.errw, "error:", strings.TrimSpace(text+" "+detail))
}

// manual tells the person to open the address by hand: the browser could not
// be started. The address is never logged.
func (r *reporter) manual(startURL string) {
	text := catalog.Format(r.texts["server.console.manual"], map[string]string{"url": startURL}) + "\n\n" + r.texts["server.console.manual_note"]
	if r.logf != nil {
		r.logf("problem shown to the person: server.console.manual")
	}
	if r.box && r.msg != nil {
		r.msg(r.texts["server.error.title"], text)
		return
	}
	fmt.Fprintln(r.errw, text)
}
