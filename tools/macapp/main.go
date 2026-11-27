// Command macapp wraps a macOS binary in a minimal application bundle and writes it as a zip.
//
//	go run ./tools/macapp -exe <binary> -version <v> -out <zip>
//
// It uses no Apple tool: the bundle is a folder with an Info.plist and the program, sealed
// with an ad-hoc signature by rcodesign (SIGNING.md; a program that is not a Mach-O, or a
// missing rcodesign, is an error and no zip is written), and the zip carries Unix mode bits so Archive Utility restores the
// executable bit. The output is reproducible (fixed order, fixed time). The Info.plist template is read from -plist
// (default packaging/macos/Info.plist.tmpl, relative to where the tool is run).
package main

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"text/template"
	"time"
)

const (
	appName    = "PlainHome AI Connector.app"
	exeName    = "plainhome-ai-connector"
	defaultTpl = "packaging/macos/Info.plist.tmpl"
)

// Fixed modification time: the zip format cannot hold dates before 1980.
var fixedTime = time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)

var versionRe = regexp.MustCompile(`^v?(\d+)(?:\.(\d+))?(?:\.(\d+))?`)

// shortVersion turns "0.2.0-dev+abc1234" into "0.2.0": up to three integers, padded to three.
func shortVersion(v string) (string, error) {
	m := versionRe.FindStringSubmatch(strings.TrimSpace(v))
	if m == nil {
		return "", fmt.Errorf("version %q does not start with a number", v)
	}
	parts := []string{m[1], "0", "0"}
	for i := 2; i <= 3; i++ {
		if m[i] != "" {
			parts[i-1] = m[i]
		}
	}
	return strings.Join(parts, "."), nil
}

func renderPlist(tplPath, version string) ([]byte, error) {
	short, err := shortVersion(version)
	if err != nil {
		return nil, err
	}
	src, err := os.ReadFile(tplPath)
	if err != nil {
		return nil, err
	}
	esc := func(s string) (string, error) {
		var b bytes.Buffer
		if err := xml.EscapeText(&b, []byte(s)); err != nil {
			return "", err
		}
		return b.String(), nil
	}
	t, err := template.New("plist").Funcs(template.FuncMap{"xml": esc}).Parse(string(src))
	if err != nil {
		return nil, err
	}
	var out bytes.Buffer
	err = t.Execute(&out, map[string]string{"Executable": exeName, "Short": short, "Full": strings.TrimSpace(version)})
	return out.Bytes(), err
}

func build(exe, version, out, tplPath string) error {
	if exe == "" {
		return errors.New("-exe is required")
	}
	if version == "" {
		return errors.New("-version is required")
	}
	if out == "" {
		return errors.New("-out is required")
	}
	bin, err := os.ReadFile(exe)
	if err != nil {
		return err
	}
	// Only a Mac program can be sealed, and an unsealed bundle is never packed.
	if !isMachO(bin) {
		return fmt.Errorf("%s is not a Mac program (Mach-O), so it cannot be sealed; build it with GOOS=darwin", exe)
	}
	plist, err := renderPlist(tplPath, version)
	if err != nil {
		return err
	}

	// The bundle is laid out in a scratch folder so that the signing tool can seal it
	// in place; the zip is then made from that folder.
	tmp, err := os.MkdirTemp("", "macapp-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)
	root := filepath.Join(tmp, appName)
	if err := os.MkdirAll(filepath.Join(root, "Contents", "MacOS"), 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(root, "Contents", "Info.plist"), plist, 0o644); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(root, "Contents", "MacOS", exeName), bin, 0o755); err != nil {
		return err
	}
	if err := seal(root); err != nil {
		return err
	}

	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	add := func(name string, mode os.FileMode, data []byte) error {
		h := &zip.FileHeader{Name: name, Method: zip.Deflate, Modified: fixedTime}
		h.CreatorVersion = 3<<8 | 20 // creator system: Unix
		if mode.IsDir() {
			h.Method = zip.Store
		}
		h.SetMode(mode)
		w, err := zw.CreateHeader(h)
		if err != nil {
			return err
		}
		_, err = w.Write(data)
		return err
	}
	// WalkDir goes in lexical order, so the order is fixed: Info.plist, MacOS/,
	// then _CodeSignature/ when the bundle was sealed. Modes are set here, not
	// taken from the disk, so the umask does not change the zip.
	exePath := appName + "/Contents/MacOS/" + exeName
	err = filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(tmp, path)
		if err != nil {
			return err
		}
		name := filepath.ToSlash(rel)
		switch {
		case d.IsDir():
			return add(name+"/", os.ModeDir|0o755, nil)
		case !d.Type().IsRegular():
			return fmt.Errorf("unexpected file in the bundle: %s", name)
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		mode := os.FileMode(0o644)
		if name == exePath {
			mode = 0o755
		}
		return add(name, mode, data)
	})
	if err != nil {
		return err
	}
	if err := zw.Close(); err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(out), 0o755); err != nil {
		return err
	}
	// Written to a temp file next to the output and renamed, so a failed write never
	// leaves a cut-off zip under the real name.
	f, err := os.CreateTemp(filepath.Dir(out), ".macapp-*.zip")
	if err != nil {
		return err
	}
	tmpOut := f.Name()
	_, werr := f.Write(buf.Bytes())
	if cerr := f.Close(); werr == nil {
		werr = cerr
	}
	if werr == nil {
		werr = os.Chmod(tmpOut, 0o644)
	}
	if werr == nil {
		werr = os.Rename(tmpOut, out)
	}
	if werr != nil {
		os.Remove(tmpOut)
		return werr
	}
	return nil
}

func run(args []string, stderr io.Writer) error {
	fs := flag.NewFlagSet("macapp", flag.ContinueOnError)
	fs.SetOutput(stderr)
	exe := fs.String("exe", "", "the macOS binary to wrap")
	version := fs.String("version", "", "version string, e.g. 0.2.0-dev+abc1234")
	out := fs.String("out", "", "zip file to write")
	tpl := fs.String("plist", defaultTpl, "Info.plist template")
	if err := fs.Parse(args); err != nil {
		return err
	}
	return build(*exe, *version, *out, *tpl)
}

func main() {
	if err := run(os.Args[1:], os.Stderr); err != nil {
		fmt.Fprintln(os.Stderr, "macapp:", err)
		os.Exit(1)
	}
}
