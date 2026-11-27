package full

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// DirState is what the working folder looks like before anything is written.
type DirState int

const (
	DirAbsent DirState = iota // not there
	DirEmpty                  // a folder with nothing in it
	DirInUse                  // anything else: leave it completely alone
)

// WorkdirState looks at path without following a link. A link, a file or a
// folder with content is DirInUse.
func WorkdirState(path string) (DirState, error) {
	fi, err := os.Lstat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return DirAbsent, nil
	}
	if err != nil {
		return DirInUse, err
	}
	if !fi.IsDir() {
		return DirInUse, nil
	}
	entries, err := os.ReadDir(path)
	if err != nil {
		return DirInUse, err
	}
	if len(entries) == 0 {
		return DirEmpty, nil
	}
	return DirInUse, nil
}

const gitignoreText = `.storage/
.ssh/
secrets.yaml
*.db*
*.log*
deps/
tts/
backups/
.cloud/
zigbee2mqtt/log/
.ha_run.lock
`

// WriteGitignore creates dir/.gitignore with the guide's list. It refuses to
// overwrite (ErrExists).
func WriteGitignore(dir string) error {
	return createExcl(filepath.Join(dir, ".gitignore"), []byte(gitignoreText), 0o644)
}

// WriteRules creates dir/AGENTS.md with text and, with withClaude, dir/CLAUDE.md
// holding "@AGENTS.md". Neither is overwritten; nothing is left behind on failure.
func WriteRules(dir, text string, withClaude bool) error {
	names := []string{"AGENTS.md"}
	if withClaude {
		names = append(names, "CLAUDE.md")
	}
	for _, n := range names {
		if _, err := os.Lstat(filepath.Join(dir, n)); err == nil {
			return fmt.Errorf("%w: %s", ErrExists, filepath.Join(dir, n))
		}
	}
	if !strings.HasSuffix(text, "\n") {
		text += "\n"
	}
	agents := filepath.Join(dir, "AGENTS.md")
	if err := createExcl(agents, []byte(text), 0o644); err != nil {
		return err
	}
	if withClaude {
		if err := createExcl(filepath.Join(dir, "CLAUDE.md"), []byte("@AGENTS.md\n"), 0o644); err != nil {
			os.Remove(agents)
			return err
		}
	}
	return nil
}

// ErrGitExists is returned by GitCommit when dir already has a .git.
var ErrGitExists = errors.New("the folder already has a .git")

// gitArgs builds the argument list of one git command: the folder, hooks pointed
// at an empty folder, the file-system monitor off, then the command and its own
// arguments (which may start with more -c options).
func gitArgs(dir, hooksDir string, args ...string) []string {
	return append([]string{"-C", dir, "-c", "core.hooksPath=" + hooksDir, "-c", "core.fsmonitor=false"}, args...)
}

// GitCommit makes dir a repository on branch main and commits everything in one
// commit. It never reads or writes the global git configuration itself. Git is
// asked whether a name and e-mail are configured; when not, an identity is
// passed on the command line for this one commit only. No hook can run: every
// command gets core.hooksPath pointing at an empty folder made for the purpose,
// and init is given that folder as its template, so nothing from a system
// template is copied in either. The file-system monitor is off. Signing is off.
// The ignore list of WriteGitignore is also written to .git/info/exclude, so it
// applies when the folder has a .gitignore of its own.
// A folder that already has a .git is refused before anything runs.
func GitCommit(ctx context.Context, gitPath, dir, message string) error {
	if _, err := os.Lstat(filepath.Join(dir, ".git")); err == nil {
		return ErrGitExists
	} else if !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	empty, err := os.MkdirTemp("", "plainhome-ai-connector-nohooks-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(empty)
	run := func(sub string, args ...string) (string, error) {
		cmd := exec.CommandContext(ctx, gitPath, gitArgs(dir, empty, args...)...)
		cmd.Env = gitEnv()
		var out, errb bytes.Buffer
		cmd.Stdout, cmd.Stderr = &out, &errb
		if err := cmd.Run(); err != nil {
			msg := strings.TrimSpace(errb.String())
			if len(msg) > 300 {
				msg = strings.ToValidUTF8(msg[:300], "") // not through the middle of a character
			}
			return out.String(), fmt.Errorf("git %s failed: %w: %s", sub, err, msg)
		}
		return out.String(), nil
	}
	if _, err := run("init", "init", "--template="+empty, "-b", "main"); err != nil {
		return err
	}
	// The program's ignore list applies even when the fetched configuration
	// brought its own .gitignore (which is never changed): it goes into the
	// repository's own exclude file, which is not part of any commit.
	info := filepath.Join(dir, ".git", "info")
	if err := os.MkdirAll(info, 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(info, "exclude"), []byte(gitignoreText), 0o644); err != nil {
		return err
	}
	if _, err := run("add", "add", "-A"); err != nil {
		return err
	}
	var id []string
	if !gitHas(run, "user.name") || !gitHas(run, "user.email") {
		id = []string{"-c", "user.name=PlainHome AI Connector", "-c", "user.email=plainhome-ai-connector@localhost"}
	}
	_, err = run("commit", append(id, "-c", "commit.gpgsign=false", "commit", "--no-verify", "-m", message)...)
	return err
}

func gitHas(run func(string, ...string) (string, error), key string) bool {
	out, err := run("config", "config", "--get", key)
	return err == nil && strings.TrimSpace(out) != ""
}

func gitEnv() []string {
	var env []string
	for _, e := range os.Environ() {
		switch {
		case strings.HasPrefix(e, "GIT_DIR="), strings.HasPrefix(e, "GIT_WORK_TREE="), strings.HasPrefix(e, "GIT_INDEX_FILE="):
		default:
			env = append(env, e)
		}
	}
	return append(env, "GIT_TERMINAL_PROMPT=0")
}
