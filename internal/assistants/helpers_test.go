package assistants

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

// errNoTOMLChecker means "this machine cannot check TOML" (no python3, or a python3 older
// than 3.11 without tomllib). It is not a failure of the code under test.
var errNoTOMLChecker = errors.New("no TOML checker: python3 with tomllib is not available")

var (
	tomlProbeOnce   sync.Once
	tomlProbeReason string // empty when the checker works

	parseMu       sync.Mutex
	parseFailures []string
	noteOnce      sync.Once
)

func tomlCheckerReason() string {
	tomlProbeOnce.Do(func() {
		if out, err := exec.Command("python3", "-c", "import tomllib").CombinedOutput(); err != nil {
			tomlProbeReason = fmt.Sprintf("python3 with tomllib is not usable (%v: %s)", err, bytes.TrimSpace(out))
		}
	})
	return tomlProbeReason
}

// TestMain turns a recorded parse failure into a failed package run. mustParse has no *testing.T
// to hand, and it used to panic, which ends every test in the package.
func TestMain(m *testing.M) {
	code := m.Run()
	parseMu.Lock()
	defer parseMu.Unlock()
	if len(parseFailures) > 0 {
		fmt.Fprintln(os.Stderr, "FAIL: output of Write does not parse:")
		for _, f := range parseFailures {
			fmt.Fprintln(os.Stderr, "  "+f)
		}
		code = 1
	}
	os.Exit(code)
}

// wr is Write with the old positional style, and it validates every output:
// a file we wrote that does not parse is a failure of the whole package.
func wr(a Assistant, e Entry, replace bool, now time.Time) (WriteResult, error) {
	res, err := Write(a, e, WriteOptions{Replace: replace, Now: now})
	if err == nil {
		mustParse(a)
	}
	return res, err
}

func rmd(a Assistant, drop bool) (bool, error) {
	return Remove(a, RemoveOptions{DropContainer: drop, Now: testNow})
}

func rm(a Assistant) (bool, error) { return rmd(a, true) }

func inspectState(a Assistant) (string, error) {
	i, err := Inspect(a)
	if err != nil {
		return "", err
	}
	if i.Present {
		return "present", nil
	}
	return "absent", nil
}

func mustParse(a Assistant) {
	err := parseErr(a.ID, a.ConfigPath)
	if errors.Is(err, errNoTOMLChecker) {
		noteOnce.Do(func() {
			fmt.Fprintln(os.Stderr, "NOTE: TOML output is NOT syntax-checked on this machine:", tomlCheckerReason())
		})
		return
	}
	if err != nil {
		parseMu.Lock()
		parseFailures = append(parseFailures, fmt.Sprintf("%s (%s): %v", a.ID, a.ConfigPath, err))
		parseMu.Unlock()
	}
}

func parseErr(id, path string) error {
	raw, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	raw = bytes.TrimPrefix(raw, []byte{0xEF, 0xBB, 0xBF})
	if id != Codex {
		var v any
		return json.Unmarshal(raw, &v)
	}
	if tomlCheckerReason() != "" {
		return errNoTOMLChecker
	}
	tmp := filepath.Join(os.TempDir(), fmt.Sprintf("tomlcheck-%d.toml", time.Now().UnixNano()))
	if err := os.WriteFile(tmp, raw, 0o600); err != nil {
		return err
	}
	defer os.Remove(tmp)
	out, err := exec.Command("python3", "-c", `import sys,tomllib; tomllib.load(open(sys.argv[1],"rb"))`, tmp).CombinedOutput()
	if err != nil {
		return fmt.Errorf("python3 tomllib check failed (python3 with tomllib is required for these tests): %v: %s", err, out)
	}
	return nil
}
