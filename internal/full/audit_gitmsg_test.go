package full

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"unicode/utf8"
)

// MED-07 part 3 (reviewer-written): the git message in the error is cut at 300
// bytes, never through the middle of a character. A fake "git" prints 299 plain
// bytes and then a two-byte character on stderr, and fails.
func TestAuditGitCommitErrorMessageIsCutOnACharacter(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("needs a shell script as the fake git")
	}
	dir := t.TempDir()
	fake := filepath.Join(t.TempDir(), "git")
	script := "#!/bin/sh\nprintf '%s' '" + strings.Repeat("a", 299) + "\xc3\xa9\xc3\xa9' >&2\nexit 1\n"
	if err := os.WriteFile(fake, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	err := GitCommit(context.Background(), fake, dir, "m")
	if err == nil {
		t.Fatal("expected an error")
	}
	if !utf8.ValidString(err.Error()) {
		t.Errorf("error text is not valid UTF-8: %q", err.Error())
	}
	if !strings.Contains(err.Error(), strings.Repeat("a", 299)) {
		t.Errorf("the message was cut too early")
	}
}
