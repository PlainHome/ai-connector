package full

import (
	"bytes"
	"encoding/binary"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

// Independent tests for audit findings HIGH-03 and MED-12 (written without reading the fix).

func auFrame(op byte, p []byte) []byte {
	var b bytes.Buffer
	b.WriteByte(0x80 | op)
	switch {
	case len(p) < 126:
		b.WriteByte(byte(len(p)))
	case len(p) < 65536:
		b.WriteByte(126)
		binary.Write(&b, binary.BigEndian, uint16(len(p)))
	default:
		b.WriteByte(127)
		binary.Write(&b, binary.BigEndian, uint64(len(p)))
	}
	b.Write(p)
	return b.Bytes()
}

func auReadReq(c net.Conn) {
	c.SetReadDeadline(time.Now().Add(5 * time.Second))
	buf := make([]byte, 0, 2048)
	one := make([]byte, 1)
	for !bytes.HasSuffix(buf, []byte("\r\n\r\n")) {
		if _, err := c.Read(one); err != nil {
			return
		}
		buf = append(buf, one[0])
	}
}

const au101 = "HTTP/1.1 101 Switching Protocols\r\nUpgrade: websocket\r\nConnection: Upgrade\r\n\r\n"

func auRun(t *testing.T, serve func(c net.Conn)) (out, errOut string, code int, took time.Duration) {
	t.Helper()
	py, err := exec.LookPath("python3")
	if err != nil {
		t.Skip("no python3")
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Skip(err)
	}
	defer ln.Close()
	go func() {
		c, err := ln.Accept()
		if err != nil {
			return
		}
		defer c.Close()
		serve(c)
	}()
	port := ln.Addr().(*net.TCPAddr).Port
	src := strings.Replace(WSScript, `("supervisor",80)`, `("127.0.0.1",`+strconv.Itoa(port)+`)`, 1)
	if src == WSScript {
		t.Fatal("cannot point the script at the test server: connect line not found")
	}
	cmd := exec.Command(py, "-")
	cmd.Stdin = strings.NewReader(src)
	cmd.Env = append(os.Environ(), "SUPERVISOR_TOKEN=t")
	var so, se bytes.Buffer
	cmd.Stdout, cmd.Stderr = &so, &se
	start := time.Now()
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	select {
	case err = <-done:
	case <-time.After(45 * time.Second):
		cmd.Process.Kill()
		t.Fatalf("script hung (did not end within 45 s); stdout so far %d bytes", so.Len())
	}
	took = time.Since(start)
	if ee, ok := err.(*exec.ExitError); ok {
		code = ee.ExitCode()
	}
	return so.String(), se.String(), code, took
}

// a normal conversation: header, auth_required, wait for the client, result frames
func auConv(extra ...[]byte) func(c net.Conn) {
	return func(c net.Conn) {
		auReadReq(c)
		io.WriteString(c, au101)
		c.Write(auFrame(1, []byte(`{"type":"auth_required"}`)))
		buf := make([]byte, 4096)
		c.SetReadDeadline(time.Now().Add(5 * time.Second))
		c.Read(buf)
		for _, e := range extra {
			c.Write(e)
		}
		time.Sleep(200 * time.Millisecond)
	}
}

func TestAuditWSNormalConversation(t *testing.T) {
	out, _, code, _ := auRun(t, auConv(auFrame(1, []byte(`{"type":"auth_ok"}`)), auFrame(1, []byte(`{"id":1,"result":[]}`))))
	if code != 0 || !strings.Contains(out, "auth_ok") || !strings.Contains(out, `"result":[]`) {
		t.Fatalf("code %d out %q", code, out)
	}
}

func TestAuditWSEndOfStreamBeforeHeader(t *testing.T) {
	_, _, code, took := auRun(t, func(c net.Conn) { auReadReq(c) })
	if code == 0 || took > 5*time.Second {
		t.Fatalf("code %d took %v", code, took)
	}
}

func TestAuditWSEndOfStreamInsideHeader(t *testing.T) {
	_, _, code, _ := auRun(t, func(c net.Conn) {
		auReadReq(c)
		io.WriteString(c, "HTTP/1.1 101 Switching Protocols\r\nUpgrade: websocket\r\n")
	})
	if code == 0 {
		t.Fatal("exit 0 on a header that never ended")
	}
}

func TestAuditWSNon101(t *testing.T) {
	out, _, code, _ := auRun(t, func(c net.Conn) {
		auReadReq(c)
		io.WriteString(c, "HTTP/1.1 502 Bad Gateway\r\nContent-Length: 20\r\n\r\n<html>bad gateway</html>")
	})
	if code == 0 {
		t.Fatalf("exit 0 on 502; out %q", out)
	}
	if strings.Contains(out, "<html>") {
		t.Fatalf("html body printed as an answer: %q", out)
	}
}

func TestAuditWSPingBeforeAnswers(t *testing.T) {
	out, _, code, _ := auRun(t, func(c net.Conn) {
		auReadReq(c)
		io.WriteString(c, au101)
		c.Write(auFrame(9, []byte("hi"))) // ping first
		c.Write(auFrame(1, []byte(`{"type":"auth_required"}`)))
		buf := make([]byte, 4096)
		c.SetReadDeadline(time.Now().Add(5 * time.Second))
		c.Read(buf)
		c.Write(auFrame(9, nil))
		c.Write(auFrame(1, []byte(`{"type":"auth_ok"}`)))
		c.Write(auFrame(10, []byte("pong")))
		c.Write(auFrame(1, []byte(`{"id":1,"success":true}`)))
		time.Sleep(200 * time.Millisecond)
	})
	if code != 0 || !strings.Contains(out, "auth_ok") || !strings.Contains(out, `"success":true`) || strings.Contains(out, "pong") {
		t.Fatalf("code %d out %q", code, out)
	}
}

func TestAuditWSLongAnswers(t *testing.T) {
	for _, n := range []int{300, 65535, 65536, 70000} {
		big := `{"id":1,"result":"` + strings.Repeat("a", n) + `"}`
		out, _, code, _ := auRun(t, auConv(auFrame(1, []byte(`{"type":"auth_ok"}`)), auFrame(1, []byte(big))))
		if code != 0 || !strings.Contains(out, big) {
			t.Fatalf("n=%d code %d, out len %d", n, code, len(out))
		}
	}
}

func TestAuditWSCloseFrame(t *testing.T) {
	out, _, code, _ := auRun(t, auConv(auFrame(1, []byte(`{"type":"auth_ok"}`)), auFrame(8, []byte{0x03, 0xe8})))
	if code == 0 {
		t.Fatalf("exit 0 after a close frame; out %q", out)
	}
	_, _, code, _ = auRun(t, func(c net.Conn) { auReadReq(c); io.WriteString(c, au101); c.Write(auFrame(8, nil)) })
	if code == 0 {
		t.Fatal("exit 0 on close frame before the first answer")
	}
}

func TestAuditWSEndOfStreamMidFrame(t *testing.T) {
	_, _, code, _ := auRun(t, auConv(auFrame(1, []byte(`{"type":"auth_ok"}`)), auFrame(1, []byte(strings.Repeat("a", 200)))[:100]))
	if code == 0 {
		t.Fatal("exit 0 on a truncated frame")
	}
	_, _, code, _ = auRun(t, auConv([]byte{0x81}))
	if code == 0 {
		t.Fatal("exit 0 on a one-byte frame head")
	}
}

// ---- MED-12

func TestAuditPutRefusesSymlinkTargets(t *testing.T) {
	for _, kind := range []string{"inside", "outside", "dangling"} {
		t.Run(kind, func(t *testing.T) {
			base, _ := filepath.EvalSymlinks(t.TempDir())
			root := filepath.Join(base, "config")
			os.MkdirAll(root, 0o755)
			outside := filepath.Join(base, "elsewhere.txt")
			os.WriteFile(outside, []byte("OUTSIDE"), 0o600)
			os.WriteFile(filepath.Join(root, "real.yaml"), []byte("REAL"), 0o644)
			var tgt string
			switch kind {
			case "inside":
				tgt = filepath.Join(root, "real.yaml")
			case "outside":
				tgt = outside
			default:
				tgt = filepath.Join(root, "nothing-here")
			}
			link := filepath.Join(root, "foo.yaml")
			if err := os.Symlink(tgt, link); err != nil {
				t.Skip(err)
			}
			out, code := runRemote(t, PutPython, root, root+"/foo.yaml", []byte("NEW"))
			if code == 0 || !strings.Contains(out, "FAILED:") || strings.Contains(out, "not allowed") {
				t.Fatalf("code %d out %q", code, out)
			}
			t.Logf("refusal text: %q", out)
			if b, _ := os.ReadFile(filepath.Join(root, "real.yaml")); string(b) != "REAL" {
				t.Error("target of the link changed")
			}
			if b, _ := os.ReadFile(outside); string(b) != "OUTSIDE" {
				t.Error("file outside changed")
			}
			if fi, err := os.Lstat(link); err != nil || fi.Mode()&os.ModeSymlink == 0 {
				t.Error("the link was replaced")
			}
			left, _ := filepath.Glob(filepath.Join(root, "*tmp*"))
			if len(left) > 0 {
				t.Errorf("temporary files left: %v", left)
			}
		})
	}
}

func TestAuditPutStillWritesPlainAndNewFiles(t *testing.T) {
	base, _ := filepath.EvalSymlinks(t.TempDir())
	root := filepath.Join(base, "config")
	os.MkdirAll(root, 0o755)
	os.WriteFile(filepath.Join(root, "a.yaml"), []byte("old"), 0o640)
	for _, p := range []string{"a.yaml", "new.yaml"} {
		out, code := runRemote(t, PutPython, root, root+"/"+p, []byte("data-"+p))
		if code != 0 || !strings.HasPrefix(strings.TrimSpace(out), "OK:") {
			t.Fatalf("%s: code %d out %q", p, code, out)
		}
		if b, _ := os.ReadFile(filepath.Join(root, p)); string(b) != "data-"+p {
			t.Errorf("%s content %q", p, b)
		}
	}
	if fi, _ := os.Stat(filepath.Join(root, "a.yaml")); fi.Mode().Perm() != 0o640 {
		t.Errorf("mode not kept: %v", fi.Mode().Perm())
	}
}

func TestAuditPutAndGetThroughLinkedRootStillWork(t *testing.T) {
	link, real := linkedRoot(t)
	out, code := runRemote(t, PutPython, link, link+"/x.yaml", []byte("hello"))
	if code != 0 {
		t.Fatalf("%d %q", code, out)
	}
	if b, _ := os.ReadFile(filepath.Join(real, "x.yaml")); string(b) != "hello" {
		t.Error("not written")
	}
	out, code = runRemote(t, GetPython, link, link+"/x.yaml", nil)
	if code != 0 || !strings.HasPrefix(out, "OK:") {
		t.Fatalf("get %d %q", code, out)
	}
}

// The audit says Get already refuses links; it does not, but it resolves them and checks the
// resolved target, which is safe. What must hold: a link may never lead to secrets.yaml, .storage
// or outside the root.
func TestAuditGetNeverFollowsALinkOutOfBounds(t *testing.T) {
	base, _ := filepath.EvalSymlinks(t.TempDir())
	root := filepath.Join(base, "config")
	os.MkdirAll(filepath.Join(root, ".storage"), 0o755)
	os.WriteFile(filepath.Join(root, "secrets.yaml"), []byte("S"), 0o644)
	os.WriteFile(filepath.Join(root, ".storage", "auth"), []byte("A"), 0o644)
	os.WriteFile(filepath.Join(base, "outside"), []byte("O"), 0o644)
	os.Symlink(filepath.Join(root, "secrets.yaml"), filepath.Join(root, "l1.yaml"))
	os.Symlink(filepath.Join(root, ".storage", "auth"), filepath.Join(root, "l2.yaml"))
	os.Symlink(filepath.Join(base, "outside"), filepath.Join(root, "l3.yaml"))
	for _, n := range []string{"l1.yaml", "l2.yaml", "l3.yaml"} {
		out, code := runRemote(t, GetPython, root, root+"/"+n, nil)
		if code == 0 || !strings.Contains(out, "FAILED:") {
			t.Errorf("%s: %d %q", n, code, out)
		}
	}
}

func TestAuditWSSilentServerEndsWithinTheTimeout(t *testing.T) {
	if os.Getenv("AUDIT_SLOW") == "" {
		t.Skip("takes about 30 s: set AUDIT_SLOW=1")
	}
	_, _, code, took := auRun(t, func(c net.Conn) { auReadReq(c); io.WriteString(c, au101); time.Sleep(40 * time.Second) })
	if code == 0 {
		t.Fatal("exit 0 on a silent server")
	}
	t.Logf("ended after %v", took)
}

func TestAuditPS1GetRefusesAFolderBeforeWriting(t *testing.T) {
	s, err := HelperPS1(HelperVars{ConfigPath: `C:\Users\x\ssh\config`, ProfilePath: `C:\Users\x\.profile`})
	if err != nil {
		t.Fatal(err)
	}
	get := s[strings.Index(s, "$full ="):]
	ci := strings.Index(get, "-PathType Container")
	wi := strings.Index(get, "WriteAllBytes")
	mi := strings.Index(get, "Move-Item")
	if ci < 0 {
		t.Fatal("no folder check in the -Get branch")
	}
	if ci > wi || ci > mi {
		t.Error("folder check comes after the write")
	}
	line := get[ci:]
	if !strings.Contains(line[:strings.Index(line, "\n")], "exit") {
		t.Error("folder check does not exit")
	}
	if strings.Contains(s, ".part-") {
		t.Error("old .part-<pid> name still present")
	}
}
