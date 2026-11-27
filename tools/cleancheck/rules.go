package main

import (
	"regexp"
	"strings"
)

// The patterns below are assembled from parts (cat) so that this file does not contain the
// words it forbids: the checker is itself part of the published tree and must pass itself.

func cat(parts ...string) string { return strings.Join(parts, "") }

// hit is one finding inside one line (or one string run) of content.
type hit struct {
	rule string
	at   int // byte index inside the line or run
	text string
}

// contentRule is a generic rule that is compiled in. It looks at one line (or one string run
// of a binary) at a time.
type contentRule struct {
	name  string
	find  func(s string) []int // indexes of matches
	about string
}

func reRule(name, about, pattern string) contentRule {
	re := regexp.MustCompile(pattern)
	return contentRule{name: name, about: about, find: func(s string) []int {
		var out []int
		for _, m := range re.FindAllStringIndex(s, -1) {
			out = append(out, m[0])
		}
		return out
	}}
}

// homeUserAllowed lists the user names that may appear after an absolute home folder prefix.
// They are the invented names of the shipped tests and texts (checked against the tree on
// 2026-11-24): single letters, Ann/Anne/Anna/Maja, tester, user, mock, Soeren (a unicode
// name test) and the long made-up name of a length test. Anything else is somebody's real
// account name. A name that is only dots ("C:\Users\...") is an elision, not a name.
var homeUserAllowed = map[string]bool{
	"u": true, "a": true, "x": true, "o": true, "me": true,
	"ann": true, "anna": true, "anne": true, "anne2": true, "maja": true,
	"tester": true, "user": true, "mock": true, "you": true, "name": true, "username": true,
	"søren": true, "shared": true, "public": true, "default": true,
}

var homePathRe = regexp.MustCompile(`(?i)(?:/home/|/Users/|[A-Za-z]:(?:\\{1,2}|/)Users(?:\\{1,2}|/))([^\\/\s"'` + "`" + `)\]<>:;,|*?%$&{}]+)`)

func homeUserOK(name string) bool {
	l := strings.ToLower(name)
	if strings.Trim(l, ".") == "" {
		return true
	}
	if homeUserAllowed[l] {
		return true
	}
	// the long invented name used by a length test
	return strings.HasPrefix(l, cat("username", "with"))
}

func findHomePaths(s string) []int {
	var out []int
	for _, m := range homePathRe.FindAllStringSubmatchIndex(s, -1) {
		if !homeUserOK(s[m[2]:m[3]]) {
			out = append(out, m[0])
		}
	}
	return out
}

// The repository under any owner: the guide (ha), this program (ai-connector), and the
// program's earlier name (ha-ai-setup), so a leftover of the old name is caught too.
var repoOwnerRe = regexp.MustCompile(`(?i)github\.com/([A-Za-z0-9_-]+)/(?:ha(?:-ai-setup)?|ai-connector)(?:[^A-Za-z0-9_-]|$)`)
// The Mac bundle id with any owner in place of the organization: the current form
// (fyi.<owner>.ai-connector) and the earlier one (io.github.<owner>.<old name>).
var bundleOwnerRe = regexp.MustCompile(`(?i)(?:fyi\.([A-Za-z0-9_-]+)\.ai-connector|io\.github\.([A-Za-z0-9_-]+)\.(?:ai-connector|ha-ai-setup))`)

const orgName = "plainhome"

func findForeignOwner(s string) []int {
	var out []int
	for _, re := range []*regexp.Regexp{repoOwnerRe, bundleOwnerRe} {
		for _, m := range re.FindAllStringSubmatchIndex(s, -1) {
			// the owner is the first group that matched
			owner := ""
			for g := 1; 2*g+1 < len(m); g++ {
				if m[2*g] >= 0 {
					owner = s[m[2*g]:m[2*g+1]]
					break
				}
			}
			if strings.ToLower(owner) != orgName {
				out = append(out, m[0])
			}
		}
	}
	return out
}

// genericRules apply to every text line and every string run of a binary.
var genericRules = []contentRule{
	{name: "home-path", about: "absolute home folder of a real account", find: findHomePaths},
	{name: "repo-owner", about: "this project's repository or bundle id under any owner but the organization", find: findForeignOwner},
	reRule("builder-path", "path of a builder or process file that is not published",
		cat(`(?i)(?:\.super`, `powers|docs/super`, `powers|docs/pro`, `ofs/|acceptance/m[0-9]|test/l`, `ab/|\.claude/h`, `ooks|`,
			`settings\.local\.json|guard-pub`, `lish|protect-`, `paths|check-edit\.sh)`)),
	reRule("builder-workflow", "words of the AI-assisted build workflow",
		cat(`(?i)(?:super`, `powers|sub`, `agent|verifier[ -](?:pro`, `mpt|report)|decisions cl`, `aude took|say .?go.? to cl`, `aude|`,
			`(?:rewritten|made stricter|written) by claude)`)),
	// the model names, capitalised and whole: "opus" is an ordinary word in some languages
	reRule("builder-model", "names of the models that built or verified the program",
		cat(`\b(?:Op`, `us|Son`, `net|Hai`, `ku)\b`)),
	reRule("lab-ref", "the author's test machines",
		cat(`(?i)(?:\bthe l`, `ab\b|\bLAB_`, `SSH\b|\bl`, `ab VM\b|\bQEMU l`, `ab\b)`)),
	reRule("author-anecdote", "a sentence about the author's own circumstances",
		cat(`(?i)(?:\bowner'?s (?:own )?(?:pc|computer|machine|house|home|second|builds?)\b|\bonly the owner\b|`,
			`\bone real home\b|\bnot released, and not on github\b|\bproject is not public\b|\bborrows? a mac\b)`)),
}

// forbiddenRoots are tree-root paths that must not be published. A path is matched after
// an optional leading "source/" (the source tree inside the release zip) is removed.
// "CLAUDE.md" and ".claude/" are forbidden only AT THE ROOT: the product legitimately writes
// and talks about the user's own CLAUDE.md and ~/.claude files, in code and texts.
var forbiddenRoots = []string{
	"CLAUDE.md", ".claude/", ".gitattributes", ".git/",
	cat(".super", "powers/"), cat("docs/super", "powers/"), cat("docs/pro", "ofs/"),
	"acceptance/", cat("test/l", "ab/"), "private/",
}

// pathHit reports whether the (already source/-stripped) path is a forbidden published path.
func pathHit(p string) (string, bool) {
	p = strings.TrimPrefix(p, "./")
	for _, f := range forbiddenRoots {
		if strings.HasSuffix(f, "/") {
			if strings.HasPrefix(p, f) || p+"/" == f {
				return f, true
			}
		} else if p == f {
			return f, true
		}
	}
	// the process folder must not hide deeper either
	for _, seg := range strings.Split(p, "/") {
		if seg == cat(".super", "powers") {
			return seg, true
		}
	}
	return "", false
}
