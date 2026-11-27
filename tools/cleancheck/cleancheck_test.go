package main

import (
	"archive/zip"
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf16"
)

// Only invented words are used here: "zorbax" and "quuxle" stand for personal words.
// Generic builder words are assembled from parts so this file passes its own check.

func mkzip(t *testing.T, files map[string][]byte) []byte {
	t.Helper()
	var b bytes.Buffer
	zw := zip.NewWriter(&b)
	for name, data := range files {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write(data); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func write(t *testing.T, dir, name string, data []byte) string {
	t.Helper()
	p := filepath.Join(dir, name)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, data, 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

func words(t *testing.T, list string) []privateWord {
	t.Helper()
	w, err := parseWords(list)
	if err != nil {
		t.Fatal(err)
	}
	return w
}

func scan(t *testing.T, w []privateWord, paths ...string) *Scanner {
	t.Helper()
	s := &Scanner{Words: w}
	for _, p := range paths {
		s.ScanPath(p)
	}
	return s
}

func rules(s *Scanner) []string {
	var out []string
	for _, f := range s.Findings {
		out = append(out, f.Rule)
	}
	return out
}

func has(s *Scanner, rule, whereContains string) bool {
	for _, f := range s.Findings {
		if f.Rule == rule && strings.Contains(f.Where+":"+f.Pos, whereContains) {
			return true
		}
	}
	return false
}

func TestZipInZip(t *testing.T) {
	dir := t.TempDir()
	inner := mkzip(t, map[string][]byte{"App.app/Contents/Info.txt": []byte("line one\nthe Zorbax word\n")})
	outer := mkzip(t, map[string][]byte{"readme.txt": []byte("fine\n"), "mac/app.zip": inner})
	p := write(t, dir, "release.zip", outer)
	s := scan(t, words(t, "zorbax\n"), p)
	if len(s.Errors) > 0 {
		t.Fatal(s.Errors)
	}
	if !has(s, "private:L1", "release.zip!/mac/app.zip!/App.app/Contents/Info.txt:2") {
		t.Fatalf("not found in the inner zip with its line number: %v", s.Findings)
	}
	if len(s.Findings) != 1 {
		t.Fatalf("want exactly one hit, got %v", s.Findings)
	}
}

func TestUTF16AndASCIIStringsInABinary(t *testing.T) {
	u := utf16.Encode([]rune("CompanyName Zorbax Ltd"))
	var bin []byte
	bin = append(bin, 0x7f, 'E', 'L', 'F', 0, 0, 1, 2, 0, 0)
	bin = append(bin, 0, 0xff) // an odd alignment for the UTF-16 run
	for _, c := range u {
		bin = append(bin, byte(c), byte(c>>8))
	}
	bin = append(bin, 0, 0, 0xff, 0)
	bin = append(bin, []byte("path /opt/zorbax/bin")...)
	bin = append(bin, 0, 1, 2)
	p := write(t, t.TempDir(), "prog.exe", bin)
	s := scan(t, words(t, "zorbax"), p)
	if len(s.Findings) != 2 {
		t.Fatalf("want an ASCII and a UTF-16 hit, got %v", s.Findings)
	}
	var utf, ascii bool
	for _, f := range s.Findings {
		utf = utf || strings.Contains(f.Pos, "(utf16)")
		ascii = ascii || (strings.HasPrefix(f.Pos, "@0x") && !strings.Contains(f.Pos, "utf16"))
	}
	if !utf || !ascii {
		t.Fatalf("utf16=%v ascii=%v: %v", utf, ascii, s.Findings)
	}
}

func TestBinaryRepeatsAreMerged(t *testing.T) {
	var bin []byte
	for i := 0; i < 50; i++ {
		bin = append(bin, []byte("module zorbax/pkg.Type")...)
		bin = append(bin, 0)
	}
	s := scan(t, words(t, "zorbax"), write(t, t.TempDir(), "b.bin", bin))
	if len(s.Findings) != 1 || !strings.Contains(s.Findings[0].String(), "(x50)") {
		t.Fatalf("%v", s.Findings)
	}
}

func TestWordListSyntax(t *testing.T) {
	w := words(t, "# comment\n\nzorbax !! azorbaxa !! zorbaxes\n=quuxle\nflib @@ locales/ @@ docs/\n")
	if len(w) != 3 {
		t.Fatalf("%d entries", len(w))
	}
	// allow-context: the excused spelling passes, the same word elsewhere on the line does not
	if got := w[0].find("azorbaxa and ZORBAXES"); len(got) != 0 {
		t.Errorf("excused contexts were reported: %v", got)
	}
	if got := w[0].find("azorbaxa then Zorbax"); len(got) != 1 || got[0] != 14 {
		t.Errorf("the bare word on the same line must still be found: %v", got)
	}
	// whole word
	if len(w[1].find("quuxles")) != 0 || len(w[1].find("xquuxle")) != 0 || len(w[1].find("a-QUUXLE_")) != 0 {
		t.Error("whole-word entry matched inside a longer word")
	}
	if len(w[1].find("hello, Quuxle's")) != 1 {
		t.Error("whole-word entry missed a real word")
	}
	// path allowance, through the scanner
	dir := t.TempDir()
	write(t, dir, "locales/da.json", []byte(`{"a":"flib"}`))
	write(t, dir, "src/a.go", []byte("// flib\n"))
	s := scan(t, w, dir)
	if len(s.Findings) != 1 || !strings.Contains(s.Findings[0].Where, "src/a.go") {
		t.Fatalf("%v", s.Findings)
	}
	// a bad list is refused
	for _, bad := range []string{"zorbax !! unrelated\n", "!! x\n", "zorbax @@\n", "zorbax !!\n"} {
		if _, err := parseWords(bad); err == nil {
			t.Errorf("accepted %q", bad)
		}
	}
}

func TestPrivateWordsAlsoMatchFileNames(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, "notes-zorbax.txt", []byte("nothing\n"))
	s := scan(t, words(t, "zorbax"), dir)
	if !has(s, "private:L1", ":path") {
		t.Fatalf("%v", s.Findings)
	}
}

func TestRootCLAUDEmdIsForbiddenProductTextsAreNot(t *testing.T) {
	dir := t.TempDir()
	product := `// the program writes ~/.claude.json and ~/.claude/CLAUDE.md and AGENTS.md and GEMINI.md for the user
text := "Open the Claude app. The file .claude/settings.json is the user's own."` + "\n"
	// ship a tree: product code and texts, a nested CLAUDE.md fixture and a nested .claude folder
	z := mkzip(t, map[string][]byte{
		"README.md":                                          []byte("Works with Claude, Codex and Antigravity.\n"),
		"source/internal/assistants/claude.go":               []byte(product),
		"source/internal/assistants/testdata/CLAUDE.md":      []byte("# fixture\n"),
		"source/internal/assistants/testdata/.claude/x.json": []byte("{}\n"),
		"source/catalog/rules/en/CLAUDE.md":                  []byte("rules for the user's assistant\n"),
	})
	s := scan(t, nil, write(t, dir, "ok.zip", z))
	if len(s.Errors) > 0 || len(s.Findings) != 0 {
		t.Fatalf("legitimate product files were flagged: %v %v", s.Findings, s.Errors)
	}
	for _, bad := range []string{"source/CLAUDE.md", "CLAUDE.md", "source/.claude/settings.json", cat(".claude/", "hooks/a.sh")} {
		z := mkzip(t, map[string][]byte{"README.md": []byte("hi\n"), bad: []byte("x\n")})
		s := scan(t, nil, write(t, dir, "bad.zip", z))
		if !has(s, "forbidden-path", "!/"+bad) {
			t.Errorf("%s was not refused: %v", bad, s.Findings)
		}
	}
	// the same through a directory tree
	d2 := t.TempDir()
	write(t, d2, "CLAUDE.md", []byte("x\n"))
	write(t, d2, "pkg/CLAUDE.md", []byte("x\n"))
	s = scan(t, nil, d2)
	if len(s.Findings) != 1 || !strings.HasSuffix(s.Findings[0].Where, "/CLAUDE.md") || strings.Contains(s.Findings[0].Where, "pkg") {
		t.Fatalf("%v", s.Findings)
	}
}

func TestOtherBuilderFilesAreForbiddenAtTheRoot(t *testing.T) {
	for _, p := range []string{
		cat("docs/super", "powers/plans/a.md"), cat("docs/pro", "ofs/x.md"), cat("acceptance/", "m0-1.sh"), cat("test/l", "ab/run.sh"),
		cat(".super", "powers/sdd/x.md"), ".gitattributes", "private/forbidden-words.txt", ".git/config",
	} {
		if _, bad := pathHit(p); !bad {
			t.Errorf("%s is not refused", p)
		}
		if _, bad := pathHit("pkg/" + strings.TrimPrefix(p, "/")); bad && !strings.Contains(p, cat(".super", "powers")) {
			t.Errorf("a nested pkg/%s must not be refused", p)
		}
	}
	for _, p := range []string{"docs/README.md", "docs/screenshots/a.png", "test/harness/x.go", "e2e/a.ts", "acceptance.txt", "claude.go"} {
		if _, bad := pathHit(p); bad {
			t.Errorf("%s is refused", p)
		}
	}
}

func TestHomePaths(t *testing.T) {
	ok := []string{
		`/home/anne/.claude.json`, `C:\Users\tester\AppData`, `C:\\Users\\Anne\\x`, `/Users/anna/Library`, `/home/u/`,
		`%USERPROFILE%\.claude`, `C:\Users\<you>\x`, `/home/<user>/x`, `~/.profile`, `/home/$USER/x`, `C:\Users\...`,
		`/home/me/`, `C:\Users\O'Brien and Sons\x`,
	}
	for _, s := range ok {
		if got := findHomePaths(s); len(got) != 0 {
			t.Errorf("%q flagged", s)
		}
	}
	bad := []string{cat("/ho", "me/qwerty/projects/x"), cat(`C:\Us`, `ers\Qwerty\Desktop`), cat(`C:\\Us`, `ers\\qwerty\\x`), cat("see /Us", "ers/qwerty/Library"), cat("C:/Us", "ers/qwerty/x")}
	for _, s := range bad {
		if got := findHomePaths(s); len(got) != 1 {
			t.Errorf("%q not flagged: %v", s, got)
		}
	}
}

func TestRepoOwner(t *testing.T) {
	for _, s := range []string{"https://github.com/PlainHome/ai-connector", "github.com/plainhome/ai-connector/internal/api", "fyi.plainhome.ai-connector", "Contents/MacOS/plainhome-ai-connector", "plainhome-ai-connector-windows-amd64.exe", "github.com/home-assistant/core", "github.com/wailsapp/go-webview2"} {
		if len(findForeignOwner(s)) != 0 {
			t.Errorf("%q flagged", s)
		}
	}
	for _, s := range []string{cat("github.com/", "zorbax/ai-connector"), cat("https://github.com/", "zorbax/ha"), cat("fyi.", "zorbax.ai-connector"), cat("io.github.", "zorbax.ai-connector"), cat("module github.com/", "Zorbax/ai-connector/proofs"),
		// the earlier name under a foreign owner is still caught
		cat("github.com/", "zorbax/ha-ai-", "setup"), cat("io.github.", "zorbax.ha-ai-", "setup")} {
		if len(findForeignOwner(s)) != 1 {
			t.Errorf("%q not flagged", s)
		}
	}
}

func TestGenericWordsBuiltFromParts(t *testing.T) {
	for _, line := range []string{
		"see " + cat("docs/pro", "ofs/hands-on.md"),
		cat("# ", "super", "powers:", "writing-plans"),
		"asked a " + cat("sub", "agent"),
		"a " + cat("Son", "net") + " review",
		cat("the l", "ab VM"),
		"on the " + cat("owner", "'s own PC"),
		cat(".claude/", "hooks/guard-", "publish.sh"),
	} {
		found := false
		for _, r := range genericRules {
			if len(r.find(line)) > 0 {
				found = true
			}
		}
		if !found {
			t.Errorf("no generic rule fires on %q", line)
		}
	}
	for _, line := range []string{"Write ~/.claude.json for the Claude desktop app", "the owner of the account", "a sonnet, a haiku, an opus", "the laboratory"} {
		for _, r := range genericRules {
			if len(r.find(line)) > 0 {
				t.Errorf("rule %s fires on the ordinary text %q", r.name, line)
			}
		}
	}
}

func TestUnreadableThingsExitTwo(t *testing.T) {
	var out, errb bytes.Buffer
	dir := t.TempDir()
	good := write(t, dir, "good.txt", []byte("fine\n"))
	cases := map[string][]string{
		"missing path":     {filepath.Join(dir, "nope.zip")},
		"corrupt zip":      {write(t, dir, "bad.zip", []byte("PK\x03\x04 not really a zip"))},
		"not a zip at all": {write(t, dir, "plain.zip", []byte("hello"))},
		"empty directory":  {t.TempDir()},
		"empty zip":        {write(t, dir, "empty.zip", mkzip(t, nil))},
		"missing words":    {"-words", filepath.Join(dir, "none.txt"), good},
		"bad words":        {"-words", write(t, dir, "w.txt", []byte("abc !! xyz\n")), good},
		"no arguments":     {},
	}
	for name, args := range cases {
		out.Reset()
		errb.Reset()
		if code := run(args, &out, &errb); code != 2 {
			t.Errorf("%s: exit %d, want 2 (out %q err %q)", name, code, out.String(), errb.String())
		}
		if errb.Len() == 0 {
			t.Errorf("%s: no message", name)
		}
	}
	// a hit and an unreadable path together: not valid, still exit 2
	out.Reset()
	hit := write(t, dir, "hit.txt", []byte("zorbax\n"))
	wf := write(t, dir, "ok-words.txt", []byte("zorbax\n"))
	if code := run([]string{"-words", wf, hit, filepath.Join(dir, "gone")}, &out, &errb); code != 2 {
		t.Errorf("exit %d", code)
	}
}

func TestExitCodesAndOutput(t *testing.T) {
	dir := t.TempDir()
	good := write(t, dir, "good.txt", []byte("fine\nnothing\n"))
	bad := write(t, dir, "bad.txt", []byte("fine\nthe zorbax line\n"))
	wf := write(t, dir, "words.txt", []byte("zorbax\n"))
	var out, errb bytes.Buffer
	if code := run([]string{"-words", wf, good}, &out, &errb); code != 0 || !strings.HasPrefix(out.String(), "clean: 1 files checked") {
		t.Fatalf("exit %d: %q %q", code, out.String(), errb.String())
	}
	out.Reset()
	if code := run([]string{"-words", wf, good, bad}, &out, &errb); code != 1 {
		t.Fatalf("exit %d", code)
	}
	line := strings.TrimSpace(out.String())
	if !strings.HasSuffix(strings.Split(line, ": [")[0], "bad.txt:2") || !strings.Contains(line, "[private:L1] the zorbax line") {
		t.Fatalf("line format: %q", line)
	}
}

func TestEmptyWordListStillRunsTheGenericRules(t *testing.T) {
	dir := t.TempDir()
	wf := write(t, dir, "words.txt", []byte("# nothing yet\n\n"))
	write(t, dir, "tree/a.go", []byte("var p = \""+cat("/ho", "me/qwerty/x")+"\"\n"))
	var out, errb bytes.Buffer
	if code := run([]string{"-words", wf, filepath.Join(dir, "tree")}, &out, &errb); code != 1 || !strings.Contains(out.String(), "[home-path]") {
		t.Fatalf("exit %d: %q", code, out.String())
	}
	write(t, dir, "tree2/a.go", []byte("var p = \"/home/anne/x\"\n"))
	out.Reset()
	if code := run([]string{"-words", wf, filepath.Join(dir, "tree2")}, &out, &errb); code != 0 || !strings.Contains(out.String(), "the word list is empty") {
		t.Fatalf("exit %d: %q", code, out.String())
	}
}

func TestUTF16TextFileWithByteOrderMark(t *testing.T) {
	b := []byte{0xFF, 0xFE}
	for _, c := range utf16.Encode([]rune("first\nthe zorbax line\n")) {
		b = append(b, byte(c), byte(c>>8))
	}
	s := scan(t, words(t, "zorbax"), write(t, t.TempDir(), "res.rc", b))
	if len(s.Findings) != 1 || s.Findings[0].Pos != "2" {
		t.Fatalf("%v", s.Findings)
	}
}

// The checker is part of the published tree: it must pass its own generic rules.
func TestCheckerPassesItself(t *testing.T) {
	s := scan(t, nil, ".")
	if len(s.Errors) > 0 || len(s.Findings) > 0 {
		t.Fatalf("%v %v", s.Findings, s.Errors)
	}
	_ = rules
}

func TestReadmeLinksMustResolveInsideTheArchive(t *testing.T) {
	readme := "# T\n![shot](docs/shot.png)\nsee [the code](cmd/main.go), [a folder](cmd/), [web](https://example.org/x), [anchor](#top),\n" +
		"[spaced](my%20file.txt) and <img src=\"docs/missing.png\"> and [gone](docs/gone.md#part)\n"
	z := mkzip(t, map[string][]byte{
		"README.md":     []byte(readme),
		"cmd/main.go":   []byte("package main\n"),
		"my file.txt":   []byte("x\n"),
		"docs/shot.png": []byte("\x89PNG\x00"),
		"src/README.md": []byte("[up](../README.md) [none](nothing.md)\n"),
	})
	s := scan(t, nil, write(t, t.TempDir(), "a.zip", z))
	var got []string
	for _, f := range s.Findings {
		if f.Rule == "dangling-link" {
			got = append(got, f.Where[strings.LastIndex(f.Where, "!/")+2:]+":"+f.Pos)
		}
	}
	if len(got) != 3 {
		t.Fatalf("want three dangling links (missing.png, gone.md, nothing.md), got %v / %v", got, s.Findings)
	}
}
