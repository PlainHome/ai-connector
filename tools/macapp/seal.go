package main

import (
	"bytes"
	"debug/macho"
	"fmt"
	"os"
	"os/exec"
	"strings"
)

// The bundle is sealed with an ad-hoc signature by rcodesign (the apple-codesign
// project), the same result as `codesign --force --deep --sign -` on a Mac:
// identifier = CFBundleIdentifier, flags adhoc, Info.plist and
// _CodeSignature/CodeResources bound in the signature. Without it macOS 26 calls a
// downloaded copy "damaged". The pinned version and its checksum are in SIGNING.md.
const rcodesignVersion = "apple-codesign 0.29.0"

// rcodesignPath is the tool to run: $RCODESIGN, or rcodesign from PATH.
func rcodesignPath() (string, error) {
	if p := os.Getenv("RCODESIGN"); p != "" {
		return p, nil
	}
	p, err := exec.LookPath("rcodesign")
	if err != nil {
		return "", fmt.Errorf("rcodesign is not installed, so the Mac app cannot be sealed and macOS would call it damaged; install %s as described in tools/macapp/SIGNING.md", rcodesignVersion)
	}
	return p, nil
}

// isMachO reports whether b is a Mach-O file (thin or universal). Only a Mach-O
// can be signed; build refuses anything else.
func isMachO(b []byte) bool {
	if f, err := macho.NewFile(bytes.NewReader(b)); err == nil {
		f.Close()
		return true
	}
	if f, err := macho.NewFatFile(bytes.NewReader(b)); err == nil {
		f.Close()
		return true
	}
	return false
}

// seal signs the bundle folder in place. A missing tool or a different version is an
// error: an unsealed or differently sealed bundle is never shipped.
func seal(bundle string) error {
	tool, err := rcodesignPath()
	if err != nil {
		return err
	}
	out, err := exec.Command(tool, "--version").CombinedOutput()
	if err != nil {
		return fmt.Errorf("%s --version failed: %v", tool, err)
	}
	if got := strings.TrimSpace(string(out)); got != rcodesignVersion {
		return fmt.Errorf("rcodesign is %q, want %q (tools/macapp/SIGNING.md)", got, rcodesignVersion)
	}
	// -C /dev/null: no configuration file is read. --timestamp-url none: no time
	// server is asked (an ad-hoc signature has none anyway). No certificate: ad-hoc.
	cmd := exec.Command(tool, "sign", "-C", "/dev/null", "--timestamp-url", "none", bundle)
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("rcodesign could not seal the bundle: %v\n%s", err, out)
	}
	return nil
}
