package main

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"debug/macho"
	"encoding/binary"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"testing"
)

const (
	lcCodeSignature   = 0x1d
	magicSuperBlob    = 0xfade0cc0
	magicCodeDir      = 0xfade0c02
	flagAdhoc         = 0x2
	flagLinkerSigned  = 0x20000
	hashTypeSHA256    = 2
	slotInfoPlist     = 1
	slotResources     = 3
	app               = "PlainHome AI Connector.app/Contents/"
	codeResourcesPath = app + "_CodeSignature/CodeResources"
)

// realMachO builds a tiny Go program for darwin/arm64, as the release does.
func realMachO(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	src := filepath.Join(dir, "main.go")
	if err := os.WriteFile(src, []byte("package main\n\nfunc main() { println(\"hi\") }\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	exe := filepath.Join(dir, "tiny")
	cmd := exec.Command("go", "build", "-o", exe, src)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GOOS=darwin", "GOARCH=arm64", "CGO_ENABLED=0", "GOFLAGS=")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("cannot build the test Mach-O: %v\n%s", err, out)
	}
	return exe
}

func be32(b []byte, off int) uint32 { return binary.BigEndian.Uint32(b[off:]) }

// codeDirectory finds the CodeDirectory in the embedded signature of a Mach-O.
func codeDirectory(t *testing.T, exe []byte) []byte {
	t.Helper()
	f, err := macho.NewFile(bytes.NewReader(exe))
	if err != nil {
		t.Fatalf("executable in the zip is not a Mach-O: %v", err)
	}
	var sig []byte
	for _, l := range f.Loads {
		raw := l.Raw()
		if f.ByteOrder.Uint32(raw[0:4]) == lcCodeSignature {
			off := f.ByteOrder.Uint32(raw[8:12])
			size := f.ByteOrder.Uint32(raw[12:16])
			if uint64(off)+uint64(size) > uint64(len(exe)) {
				t.Fatal("LC_CODE_SIGNATURE points outside the file")
			}
			sig = exe[off : off+size]
		}
	}
	if sig == nil {
		t.Fatal("executable has no LC_CODE_SIGNATURE")
	}
	if len(sig) < 12 || be32(sig, 0) != magicSuperBlob {
		t.Fatal("the signature is not an embedded-signature superblob")
	}
	count := int(be32(sig, 8))
	for i := 0; i < count; i++ {
		typ, off := be32(sig, 12+8*i), int(be32(sig, 16+8*i))
		if typ == 0 { // slot 0: CodeDirectory
			if off+4 > len(sig) || be32(sig, off) != magicCodeDir {
				t.Fatal("slot 0 is not a CodeDirectory")
			}
			return sig[off:]
		}
	}
	t.Fatal("superblob holds no CodeDirectory")
	return nil
}

func TestBundleIsSealed(t *testing.T) {
	exe := realMachO(t)
	dir := t.TempDir()
	out := filepath.Join(dir, "x.zip")
	if err := run([]string{"-exe", exe, "-version", "0.9.9", "-out", out, "-plist", tpl}, io.Discard); err != nil {
		t.Fatalf("build failed (if an outside signing tool such as rcodesign is needed it must be installed; the test does not skip): %v", err)
	}
	b, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	zr, err := zip.NewReader(bytes.NewReader(b), int64(len(b)))
	if err != nil {
		t.Fatal(err)
	}
	files := map[string]*zip.File{}
	for _, f := range zr.File {
		files[f.Name] = f
	}
	read := func(name string) []byte {
		f := files[name]
		if f == nil {
			t.Fatalf("zip has no %s", name)
		}
		return readEntry(t, f)
	}

	// a. the resource seal
	var seal []byte
	if files[codeResourcesPath] == nil {
		t.Errorf("zip has no %s", codeResourcesPath) // keep going: report the signature too
	} else {
		seal = read(codeResourcesPath)
	}
	for _, k := range []string{"<plist", "<key>files2</key>", "<key>rules2</key>"} {
		if !bytes.Contains(seal, []byte(k)) {
			t.Errorf("CodeResources lacks %s (not a version 2 resource seal)", k)
		}
	}

	// c. the executable bit
	exeEntry := files[app+"MacOS/"+exeName]
	if exeEntry == nil {
		t.Fatal("zip has no executable")
	}
	if exeEntry.Mode().Perm()&0o111 != 0o111 {
		t.Errorf("executable mode is %v, want the execute bits kept", exeEntry.Mode())
	}

	// b. the code signature
	plist := read(app + "Info.plist")
	m := regexp.MustCompile(`<key>CFBundleIdentifier</key>\s*<string>([^<]+)</string>`).FindSubmatch(plist)
	if m == nil {
		t.Fatal("no CFBundleIdentifier in Info.plist")
	}
	bundleID := string(m[1])

	cd := codeDirectory(t, readEntry(t, exeEntry))
	flags := be32(cd, 12)
	hashOff, identOff := int(be32(cd, 16)), int(be32(cd, 20))
	nSpecial := int(be32(cd, 24))
	hashSize, hashType := int(cd[36]), cd[37]

	id := cd[identOff:]
	if i := bytes.IndexByte(id, 0); i >= 0 {
		id = id[:i]
	}
	if string(id) != bundleID {
		t.Errorf("CodeDirectory identifier %q, want the bundle id %q", id, bundleID)
	}
	if flags&flagAdhoc == 0 {
		t.Errorf("flags %#x: adhoc (0x2) not set", flags)
	}
	if flags&flagLinkerSigned != 0 {
		t.Errorf("flags %#x: still linker-signed (0x20000)", flags)
	}
	if nSpecial < 3 {
		t.Fatalf("CodeDirectory has %d special slots, want at least 3", nSpecial)
	}
	if hashType != hashTypeSHA256 || hashSize != sha256.Size {
		t.Fatalf("hash type %d size %d, want SHA-256 (2, 32)", hashType, hashSize)
	}
	slot := func(n int) []byte { return cd[hashOff-n*hashSize : hashOff-(n-1)*hashSize] }
	if want := sha256.Sum256(plist); !bytes.Equal(slot(slotInfoPlist), want[:]) {
		t.Error("special slot 1 is not the SHA-256 of Info.plist")
	}
	if want := sha256.Sum256(seal); !bytes.Equal(slot(slotResources), want[:]) {
		t.Error("special slot 3 is not the SHA-256 of CodeResources")
	}
}
