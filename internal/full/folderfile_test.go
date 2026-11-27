package full

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func helperVars() HelperVars {
	return HelperVars{ConfigPath: `C:\Users\anne\.ssh\ha_ssh_config`, ProfilePath: `C:\Users\anne\.profile`}
}

func TestHelperPS1HoldsNoSecretAndGuardsSSH(t *testing.T) {
	s, err := HelperPS1(helperVars())
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		`$haConfig = 'C:\Users\anne\.ssh\ha_ssh_config'`, `$haProfile = 'C:\Users\anne\.profile'`, "$haAlias = 'plainhome-ai-connector-helper'",
		`System32\OpenSSH\ssh.exe`, "PositionalBinding = $false",
		// the option guard: -F settings, then `--` before the destination, so nothing after it is an option
		"& $ssh -F $haConfig -- $haAlias @Cmd", "Get-Content -Raw -LiteralPath $File | & $ssh -F $haConfig -- $haAlias @Cmd",
		"$File.StartsWith('-')", "([string]$Cmd[0]).StartsWith('-')",
		"[switch]$Check",
	} {
		if !strings.Contains(s, want) {
			t.Errorf("missing %q", want)
		}
	}
	if !strings.HasPrefix(s, utf8BOM) {
		t.Error("no byte order mark")
	}
	// nothing that could reach ssh before the guard, and nothing that prints the key
	for _, bad := range []string{"StrictHostKeyChecking", "-o ", "-i ", "Select-String", "Write-Host", "Write-Output", "Write-Error $tok", "echo "} {
		if strings.Contains(s, bad) {
			t.Errorf("the script holds %q", bad)
		}
	}
	// the access key is read only inside -Check, and only the three answers are printed
	i := strings.Index(s, "if ($Check) {")
	j := strings.Index(s, "$ssh = Join-Path")
	check := s[i:j]
	for _, want := range []string{"'access key: works'", "'access key: refused ('", "'access key: no answer'", "$tok = $null"} {
		if !strings.Contains(check, want) {
			t.Errorf("-Check lacks %q", want)
		}
	}
	if strings.Count(s, "HA_TOKEN") != 1 || strings.Index(s, "HA_TOKEN") < i || strings.Index(s, "HA_TOKEN") > j {
		t.Error("the access key is read outside -Check")
	}
	// no line of -Check writes a variable out: every answer is a literal
	for _, l := range strings.Split(check, "\n") {
		if tl := strings.TrimSpace(l); tl == "$tok" || tl == "$url" || strings.HasPrefix(tl, "$tok;") || strings.HasPrefix(tl, "Write-") {
			t.Errorf("a line may print the key: %q", tl)
		}
	}
}

func TestHelperPS1QuotesOddPaths(t *testing.T) {
	v := HelperVars{ConfigPath: `C:\Users\O'Brien and Sons\.ssh\ha_ssh_config`, ProfilePath: `C:\Users\Søren \u2019x\.profile`}
	s, err := HelperPS1(v)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(s, `$haConfig = 'C:\Users\O''Brien and Sons\.ssh\ha_ssh_config'`) {
		t.Errorf("apostrophe not doubled:\n%s", s)
	}
	if !strings.Contains(s, `Søren`) {
		t.Error("accented letter lost")
	}
	for _, bad := range []HelperVars{
		{ConfigPath: "C:\\Users\\x\n$(calc)", ProfilePath: `C:\p`},
		{ConfigPath: `/home/x`, ProfilePath: `C:\p`},
		{ConfigPath: `C:\c`, ProfilePath: ""},
	} {
		if _, err := HelperPS1(bad); err == nil {
			t.Errorf("accepted %+v", bad)
		}
	}
}

func TestPsQuote(t *testing.T) {
	if got := psQuote("a'b"); got != "'a''b'" {
		t.Fatal(got)
	}
	if got := psQuote("$x `y"); got != "'$x `y'" {
		t.Fatal(got)
	}
}

func TestWSScriptIsTheVerifiedOne(t *testing.T) {
	for _, line := range []string{
		`s=socket.create_connection(("supervisor",80))`,
		`rx();tx({"type":"auth","access_token":os.environ["SUPERVISOR_TOKEN"]});print(rx())`,
		`tx({"id":1,"type":"config_entries/flow/progress"});print(rx())`,
	} {
		if !strings.Contains(WSScript, line) {
			t.Errorf("missing %q", line)
		}
	}
	if strings.Contains(WSScript, "HA_TOKEN") {
		t.Error("the script uses the access key")
	}
}

func TestFolderFileApply(t *testing.T) {
	const old, newer = "old\n", "new\n"
	oldFP := FolderFileFingerprint(old)
	write := func(d, n, c string) { os.WriteFile(filepath.Join(d, n), []byte(c), 0o644) }
	read := func(d, n string) string { b, _ := os.ReadFile(filepath.Join(d, n)); return string(b) }

	t.Run("created when missing", func(t *testing.T) {
		d := t.TempDir()
		if a, _ := FolderFilePlan(d, "ws.py", newer, ""); a != RulesAdd {
			t.Fatal(a)
		}
		if a, _, err := FolderFileApply(d, "ws.py", newer, ""); a != RulesAdd || err != nil || read(d, "ws.py") != newer {
			t.Fatal(a, err)
		}
	})
	t.Run("unchanged file of ours is replaced", func(t *testing.T) {
		d := t.TempDir()
		write(d, "ha_ssh.ps1", old)
		if a, _, err := FolderFileApply(d, "ha_ssh.ps1", newer, oldFP); a != RulesReplace || err != nil || read(d, "ha_ssh.ps1") != newer {
			t.Fatal(a, err)
		}
	})
	t.Run("the same text is kept", func(t *testing.T) {
		d := t.TempDir()
		write(d, "ws.py", newer)
		if a, side, err := FolderFileApply(d, "ws.py", newer, ""); a != RulesKeep || side != "" || err != nil {
			t.Fatal(a, side, err)
		}
	})
	t.Run("a changed file is never overwritten: side file", func(t *testing.T) {
		d := t.TempDir()
		write(d, "ha_ssh.ps1", old+"mine\n")
		a, side, err := FolderFileApply(d, "ha_ssh.ps1", newer, oldFP)
		if a != RulesSideFile || err != nil || side != "ha_ssh.new.ps1" {
			t.Fatal(a, side, err)
		}
		if read(d, "ha_ssh.ps1") != old+"mine\n" || read(d, side) != newer {
			t.Fatal("wrong files")
		}
		// a side file that is not ours is not overwritten either
		d2 := t.TempDir()
		write(d2, "ws.py", "mine\n")
		write(d2, "ws.new.py", "theirs\n")
		_, side, err = FolderFileApply(d2, "ws.py", newer, "")
		if err != nil || side != "ws.new-2.py" || read(d2, "ws.new.py") != "theirs\n" || read(d2, side) != newer {
			t.Fatal(side, err)
		}
	})
	t.Run("no fingerprint: a different file is never replaced", func(t *testing.T) {
		d := t.TempDir()
		write(d, "ws.py", old)
		if a, _, _ := FolderFileApply(d, "ws.py", newer, ""); a != RulesSideFile {
			t.Fatal(a)
		}
	})
	t.Run("a link is never followed", func(t *testing.T) {
		if runtime.GOOS == "windows" {
			t.Skip("links need rights on Windows")
		}
		d := t.TempDir()
		target := filepath.Join(t.TempDir(), "elsewhere")
		os.WriteFile(target, []byte("precious\n"), 0o644)
		if err := os.Symlink(target, filepath.Join(d, "ws.py")); err != nil {
			t.Skip(err)
		}
		a, side, err := FolderFileApply(d, "ws.py", newer, FolderFileFingerprint("precious\n"))
		if a != RulesSideFile || err != nil || side == "" {
			t.Fatal(a, side, err)
		}
		if b, _ := os.ReadFile(target); string(b) != "precious\n" {
			t.Fatal("the link target was written")
		}
	})
}

func TestHelperPS1PutAndGetSendBytesAsBase64NotText(t *testing.T) {
	s, err := HelperPS1(helperVars())
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"[string]$Put, [string]$Get",
		"[IO.File]::ReadAllBytes($local)", "[Convert]::ToBase64String($bytes)", "[IO.File]::WriteAllBytes($tmp, $bytes)",
		"[Convert]::FromBase64String(",
		// the remote command is fixed; the path and the data are inside the script text, never in a shell command
		"| & $ssh -F $haConfig -- $haAlias 'python3 -'",
		"Move-Item -LiteralPath $tmp -Destination $full -Force",
		"function Test-HaPath", `'^/config/[^\r\n''"\\]+$'`, `\.storage`, `secrets\.yaml`,
		// never silent: every way out is a line that starts with FAILED: or OK:
		"'FAILED: that path is not allowed", "'FAILED: the local file could not be read'", "'FAILED: Home Assistant did not confirm the file",
		"'FAILED: Home Assistant did not give the file", "'FAILED: the file arrived damaged", "'FAILED: the file could not be saved here'",
		"$last.StartsWith('OK:') -and $last.EndsWith($want)", "'OK: read '", "Get-HaSha",
		PutPython[:60], GetPython[:60],
	} {
		if !strings.Contains(s, want) {
			t.Errorf("missing %q", want)
		}
	}
	// the remote scripts in the helper are exactly the tested ones
	if !strings.Contains(s, strings.TrimSuffix(PutPython, "\n")) || !strings.Contains(s, strings.TrimSuffix(GetPython, "\n")) {
		t.Error("the embedded remote scripts differ from PutPython and GetPython")
	}
	// file content is never piped as text: no Get-Content on a -Put file, no Out-File, no Set-Content
	i := strings.Index(s, "if ($Put -or $Get)")
	j := strings.Index(s, "if ($File) {")
	block := s[i:j]
	for _, bad := range []string{"Get-Content", "Set-Content", "Out-File", "Add-Content", "| Out-String", ">"} {
		if strings.Contains(strings.ReplaceAll(strings.ReplaceAll(block, "->", ""), "'@", ""), bad) && bad != ">" {
			t.Errorf("-Put/-Get block holds %q", bad)
		}
	}
	// the path is never part of the remote command line: the only ssh call of the -Put/-Get way is the fixed one
	if strings.Count(block, "& $ssh") != 0 || strings.Count(s, "function Send-HaScript") != 1 {
		t.Error("the -Put/-Get block starts ssh itself instead of through the fixed call")
	}
	fn := s[strings.Index(s, "function Send-HaScript"):strings.Index(s, "if ($Put -or $Get)")]
	if strings.Count(fn, "& $ssh") != 1 || strings.Count(fn, "'python3 -'") != 1 || strings.Contains(fn, "$remote") && !strings.Contains(fn, "ToBase64String") {
		t.Errorf("the remote command is not one fixed command:\n%s", fn)
	}
}

// The remote scripts are run for real (python3), against a stand-in for /config.
func runRemote(t *testing.T, tpl, root, remotePath string, data []byte) (string, int) {
	t.Helper()
	py, err := exec.LookPath("python3")
	if err != nil {
		t.Skip("no python3")
	}
	src := strings.NewReplacer("@ROOT@", root, "@PATH@", base64.StdEncoding.EncodeToString([]byte(remotePath)), "@DATA@", base64.StdEncoding.EncodeToString(data)).Replace(tpl)
	cmd := exec.Command(py, "-")
	cmd.Stdin = strings.NewReader(src)
	out, err := cmd.Output()
	code := 0
	if ee, ok := err.(*exec.ExitError); ok {
		code = ee.ExitCode()
	} else if err != nil {
		t.Fatal(err)
	}
	return string(out), code
}

func sha(b []byte) string { h := sha256.Sum256(b); return hex.EncodeToString(h[:]) }

// root is reached through a symbolic link, as /config is inside the SSH app of Home Assistant OS
// (a link to /homeassistant).
func linkedRoot(t *testing.T) (link, real string) {
	t.Helper()
	base, _ := filepath.EvalSymlinks(t.TempDir())
	real = filepath.Join(base, "homeassistant")
	link = filepath.Join(base, "config")
	os.MkdirAll(real, 0o755)
	if err := os.Symlink(real, link); err != nil {
		t.Skip(err)
	}
	return link, real
}

func TestRemotePutAndGetAreByteExactAlsoWhenTheRootIsALink(t *testing.T) {
	for _, linked := range []bool{false, true} {
		var root, real string
		if linked {
			root, real = linkedRoot(t)
		} else {
			real, _ = filepath.EvalSymlinks(t.TempDir())
			root = real
		}
		os.MkdirAll(filepath.Join(real, "packages", "mit hus"), 0o755)
		big := make([]byte, 2<<20)
		rand.Read(big)
		for name, data := range map[string][]byte{
			"æøå.yaml":                  []byte("navn: Sæbe på ø Å\n\xe2\x82\xac\r\nlinje\n"),
			"packages/mit hus/lys.yaml": []byte("light: []\n"),
			"binary.bin":                {0, 1, 2, 0xff, 0xfe, '\r', '\n', 0},
			"empty.txt":                 {},
			"big.bin":                   big,
		} {
			p := root + "/" + name
			out, code := runRemote(t, PutPython, root, p, data)
			want := fmt.Sprintf("OK: wrote %d bytes to %s, sha256 %s\n", len(data), p, sha(data))
			if code != 0 || out != want {
				t.Fatalf("linked=%v put %s: exit %d, %q want %q", linked, name, code, out, want)
			}
			if got, _ := os.ReadFile(filepath.Join(real, name)); !bytes.Equal(got, data) {
				t.Errorf("%s: the file on the other side differs (%d vs %d bytes)", name, len(got), len(data))
			}
			out, code = runRemote(t, GetPython, root, p, nil)
			lines := strings.Split(strings.TrimSuffix(out, "\n"), "\n")
			if code != 0 || len(lines) != 2 || lines[0] != fmt.Sprintf("OK: read %d bytes from %s, sha256 %s", len(data), p, sha(data)) {
				t.Fatalf("linked=%v get %s: exit %d, head %q", linked, name, code, lines[0])
			}
			back, err := base64.StdEncoding.DecodeString(lines[1])
			if err != nil || !bytes.Equal(back, data) {
				t.Errorf("%s: get does not give the bytes back", name)
			}
			if m, _ := filepath.Glob(filepath.Join(real, name) + ".plainhome-ai-connector-tmp"); len(m) != 0 {
				t.Errorf("%s: a temporary file was left", name)
			}
		}
		// an existing file keeps its mode, and is replaced as a whole
		p := root + "/mode.yaml"
		os.WriteFile(filepath.Join(real, "mode.yaml"), []byte("old"), 0o600)
		os.Chmod(filepath.Join(real, "mode.yaml"), 0o640)
		if out, code := runRemote(t, PutPython, root, p, []byte("new")); code != 0 || !strings.HasPrefix(out, "OK: ") {
			t.Fatal(out, code)
		}
		if fi, _ := os.Stat(filepath.Join(real, "mode.yaml")); fi.Mode().Perm() != 0o640 {
			t.Errorf("mode %v", fi.Mode().Perm())
		}
	}
}

// Every way out says so: FAILED: and why, exit 3; nothing outside the root is touched.
func TestRemotePutAndGetNeverFailInSilence(t *testing.T) {
	link, real := linkedRoot(t)
	base := filepath.Dir(real)
	outside := filepath.Join(base, "outside")
	os.MkdirAll(outside, 0o755)
	os.MkdirAll(filepath.Join(real, ".storage"), 0o755)
	os.WriteFile(filepath.Join(outside, "target.txt"), []byte("outside"), 0o644)
	os.WriteFile(filepath.Join(real, "secrets.yaml"), []byte("k: v"), 0o644)
	os.WriteFile(filepath.Join(real, ".storage", "auth"), []byte("tok"), 0o644)
	os.MkdirAll(filepath.Join(real, "adir"), 0o755)
	os.Symlink(outside, filepath.Join(real, "linkdir"))
	os.Symlink(filepath.Join(outside, "target.txt"), filepath.Join(real, "linkfile"))
	cases := []struct {
		name, path, why string
		put, get        bool
	}{
		{"outside the root", outside + "/x.txt", "not allowed", true, true},
		{"a sibling by prefix", link + "2/x.txt", "not allowed", true, true},
		{"the root itself", link, "not allowed", true, true},
		{"through a link folder", link + "/linkdir/x.txt", "not allowed", true, true},
		{"secrets.yaml", link + "/secrets.yaml", "not allowed", true, true},
		{".storage", link + "/.storage/auth", "not allowed", true, true},
		{"a new line", link + "/a\nb.txt", "not allowed", true, true},
		{"a link to a file outside", link + "/linkfile", "not allowed", false, true},
		{"a missing file", link + "/none.txt", "the file is missing", false, true},
		{"a folder", link + "/adir", "", true, true},
		{"a missing folder", link + "/nodir/x.txt", "could not write", true, false},
	}
	for _, c := range cases {
		for _, tpl := range []struct {
			name, text string
			on         bool
			data       []byte
		}{{"put", PutPython, c.put, []byte("x")}, {"get", GetPython, c.get, nil}} {
			if !tpl.on {
				continue
			}
			out, code := runRemote(t, tpl.text, link, c.path, tpl.data)
			lines := strings.Split(strings.TrimSuffix(out, "\n"), "\n")
			if code != 3 || len(lines) != 1 || !strings.HasPrefix(lines[0], "FAILED: ") || !strings.Contains(lines[0], c.why) {
				t.Errorf("%s %s: exit %d, output %q", tpl.name, c.name, code, out)
			}
		}
	}
	if b, _ := os.ReadFile(filepath.Join(outside, "target.txt")); string(b) != "outside" {
		t.Error("a file outside the root was changed")
	}
	if _, err := os.Stat(filepath.Join(outside, "x.txt")); err == nil {
		t.Error("a file was made outside the root")
	}
	if b, _ := os.ReadFile(filepath.Join(real, "secrets.yaml")); string(b) != "k: v" {
		t.Error("secrets.yaml was changed")
	}
	// the one write failure a test can make without special rights: a request that cannot be read
	if out, code := runRemote(t, PutPython, link, link+"/x.txt", []byte("x")); code != 0 || !strings.HasPrefix(out, "OK: ") {
		t.Fatalf("control: %q %d", out, code)
	}
	if !strings.Contains(PutPython, "no room left on Home Assistant") {
		t.Error("the no-room case has no words")
	}
}

// No room and a folder that is not writable have their own words; this needs a user that is not root.
func TestRemotePutSaysWhenTheFolderCannotBeWritten(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root writes anywhere")
	}
	link, real := linkedRoot(t)
	ro := filepath.Join(real, "ro")
	os.MkdirAll(ro, 0o755)
	os.Chmod(ro, 0o555)
	defer os.Chmod(ro, 0o755)
	out, code := runRemote(t, PutPython, link, link+"/ro/x.txt", []byte("x"))
	if code != 3 || !strings.HasPrefix(out, "FAILED: could not write the file") {
		t.Fatalf("%d %q", code, out)
	}
}

// runWS runs WSScript with python3 against a loopback server on port 80 stand-in: the script
// connects to ("supervisor",80), so the test replaces that address in a copy of the text.
// serve gets the accepted connection after the request was read.
func runWS(t *testing.T, serve func(c net.Conn)) (out, errOut string, code int, took time.Duration) {
	t.Helper()
	py, err := exec.LookPath("python3")
	if err != nil {
		t.Skip("python3 is not installed")
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	go func() {
		c, err := ln.Accept()
		if err != nil {
			return
		}
		defer c.Close()
		buf := make([]byte, 4096)
		c.Read(buf) // the upgrade request
		serve(c)
	}()
	port := ln.Addr().(*net.TCPAddr).Port
	src := strings.Replace(WSScript, `("supervisor",80)`, fmt.Sprintf(`("127.0.0.1",%d)`, port), 1)
	if src == WSScript {
		t.Fatal("the connect line was not found")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, py, "-I", "-")
	cmd.Stdin = strings.NewReader(src)
	cmd.Env = append(os.Environ(), "SUPERVISOR_TOKEN=test-not-a-key")
	var so, se strings.Builder
	cmd.Stdout, cmd.Stderr = &so, &se
	start := time.Now()
	err = cmd.Run()
	took = time.Since(start)
	if ctx.Err() != nil {
		t.Fatalf("the script did not end in time (it hangs): stdout=%q", so.String())
	}
	if ee, ok := err.(*exec.ExitError); ok {
		code = ee.ExitCode()
	} else if err != nil {
		t.Fatal(err)
	}
	return so.String(), se.String(), code, took
}

const wsUpgrade = "HTTP/1.1 101 Switching Protocols\r\nUpgrade: websocket\r\nConnection: Upgrade\r\n\r\n"

func wsFrame(op byte, payload []byte) []byte {
	b := []byte{0x80 | op}
	switch n := len(payload); {
	case n < 126:
		b = append(b, byte(n))
	case n < 65536:
		b = append(b, 126, byte(n>>8), byte(n))
	default:
		b = append(b, 127, 0, 0, 0, 0, byte(n>>24), byte(n>>16), byte(n>>8), byte(n))
	}
	return append(b, payload...)
}

// a server that reads the client's frames is not needed: the script writes small frames and
// the test only checks what it prints and how it ends.
func TestWSScriptEnds(t *testing.T) {
	t.Run("end of stream before the headers finish", func(t *testing.T) {
		_, _, code, _ := runWS(t, func(c net.Conn) { c.Write([]byte("HTTP/1.1 101 Switching")) })
		if code == 0 {
			t.Fatal("it must end with an error")
		}
	})
	t.Run("end of stream right away", func(t *testing.T) {
		_, _, code, _ := runWS(t, func(c net.Conn) {})
		if code == 0 {
			t.Fatal("it must end with an error")
		}
	})
	t.Run("status 502", func(t *testing.T) {
		out, _, code, _ := runWS(t, func(c net.Conn) {
			c.Write([]byte("HTTP/1.1 502 Bad Gateway\r\nContent-Length: 3\r\n\r\n" + "abc"))
			time.Sleep(300 * time.Millisecond)
		})
		if code == 0 || out != "" {
			t.Fatalf("code %d, out %q", code, out)
		}
	})
	t.Run("end of stream after the headers", func(t *testing.T) {
		_, _, code, _ := runWS(t, func(c net.Conn) { c.Write([]byte(wsUpgrade)) })
		if code == 0 {
			t.Fatal("it must end with an error")
		}
	})
	good := func(c net.Conn, extraBeforeResult ...[]byte) {
		c.Write([]byte(wsUpgrade))
		c.Write(wsFrame(1, []byte(`{"type":"auth_required"}`)))
		// the client's auth frame, then ours
		time.Sleep(100 * time.Millisecond)
		c.Write(wsFrame(1, []byte(`{"type":"auth_ok"}`)))
		time.Sleep(100 * time.Millisecond)
		for _, e := range extraBeforeResult {
			c.Write(e)
		}
	}
	t.Run("a ping before the answer", func(t *testing.T) {
		out, _, code, _ := runWS(t, func(c net.Conn) {
			good(c, wsFrame(9, []byte("hi")))
			c.Write(wsFrame(1, []byte(`{"id":1,"type":"result","success":true,"result":[]}`)))
			time.Sleep(300 * time.Millisecond)
		})
		want := "{\"type\":\"auth_ok\"}\n{\"id\":1,\"type\":\"result\",\"success\":true,\"result\":[]}\n"
		if code != 0 || out != want {
			t.Fatalf("code %d, out %q", code, out)
		}
	})
	t.Run("an answer of 70 kB", func(t *testing.T) {
		big := `{"id":1,"result":"` + strings.Repeat("x", 70000) + `"}`
		out, _, code, _ := runWS(t, func(c net.Conn) {
			good(c)
			c.Write(wsFrame(1, []byte(big)))
			time.Sleep(300 * time.Millisecond)
		})
		if code != 0 || !strings.HasSuffix(out, big+"\n") {
			t.Fatalf("code %d, out length %d", code, len(out))
		}
	})
}

// A target that is itself a link is refused, as GetPython and the Go file layer do: the write
// would otherwise replace the link with a plain file (MED-12).
func TestRemotePutRefusesALinkAsTarget(t *testing.T) {
	root, _ := filepath.EvalSymlinks(t.TempDir())
	os.WriteFile(filepath.Join(root, "real.yaml"), []byte("a: 1\n"), 0o644)
	if err := os.Symlink(filepath.Join(root, "real.yaml"), filepath.Join(root, "link.yaml")); err != nil {
		t.Skip(err)
	}
	out, code := runRemote(t, PutPython, root, root+"/link.yaml", []byte("b: 2\n"))
	if code == 0 || !strings.HasPrefix(out, "FAILED: ") {
		t.Fatalf("%q %d", out, code)
	}
	if fi, err := os.Lstat(filepath.Join(root, "link.yaml")); err != nil || fi.Mode()&os.ModeSymlink == 0 {
		t.Error("the link was replaced")
	}
	if b, _ := os.ReadFile(filepath.Join(root, "real.yaml")); string(b) != "a: 1\n" {
		t.Error("the target was changed")
	}
}
