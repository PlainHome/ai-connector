package main

import (
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/plainhome/ai-connector/catalog"
)

// announcePlan decides what the program prints at start. The machine-readable
// JSON line goes out when stdout is not a terminal (the e2e tests and scripts
// read it) or when --no-browser is given (then it is the only way in). A
// person at a terminal whose browser the program opens gets short human text
// and no start code.
func announcePlan(isTerminal, noBrowser bool) (printJSON, human bool) {
	return !isTerminal || noBrowser, isTerminal && !noBrowser
}

// stdoutIsTerminal works on Unix ttys and Windows consoles.
func stdoutIsTerminal() bool {
	fi, err := os.Stdout.Stat()
	return err == nil && fi.Mode()&os.ModeCharDevice != 0
}

// announceStart prints the start announcement to out and opens the browser
// unless noBrowser. texts are the catalogue texts for the stored language.
func announceStart(out io.Writer, isTerminal, noBrowser bool, url, open string, texts map[string]string, opener func(string) error, box func(title, text string)) {
	printJSON, human := announcePlan(isTerminal, noBrowser)
	if printJSON {
		// Field order is fixed by the contract.
		fmt.Fprintf(out, "{\"url\":%q,\"open\":%q}\n", url, open)
	}
	if human {
		for _, k := range []string{"running", "opening", "keep_open", "close"} {
			fmt.Fprintln(out, texts["server.console."+k])
		}
	}
	if noBrowser {
		return
	}
	if err := opener(open); err != nil {
		if box != nil {
			box(texts["server.error.title"], catalog.Format(texts["server.console.manual"], map[string]string{"url": open})+"\n\n"+texts["server.console.manual_note"])
		} else if human {
			fmt.Fprintln(out, catalog.Format(texts["server.console.manual"], map[string]string{"url": open}))
			fmt.Fprintln(out, texts["server.console.manual_note"])
		} else {
			fmt.Fprintln(os.Stderr, "error: could not open browser")
		}
	}
}

// defaultStateDir is where the state lives when --state-dir is not given. On
// Windows the journal holds paths of this computer, so it belongs to the
// machine (%LOCALAPPDATA%), not to the roaming profile. Elsewhere it is the
// user config directory.
func defaultStateDir(goos string, getenv func(string) string, userConfigDir func() (string, error)) (string, error) {
	if goos == "windows" {
		if l := getenv("LOCALAPPDATA"); l != "" {
			return filepath.Join(l, "plainhome-ai-connector"), nil
		}
	}
	cfg, err := userConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(cfg, "plainhome-ai-connector"), nil
}
