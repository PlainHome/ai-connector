// Command srczip builds the two download zips of a release from the tar stream that
// `git archive HEAD` writes (no history, no .git):
//
//	git archive --worktree-attributes HEAD | go run ./tools/srczip -exe <windows exe> -out <zip> -screens-out <zip>
//
// -out holds plainhome-ai-connector.exe, README.md (from the archive) and source/ (the whole
// archive WITHOUT the image files under docs/screenshots/). -screens-out holds only
// those images that are under a -screens-keep folder (all images when none is given;
// every other image is in neither zip), under source/docs/screenshots/, so that unpacking both zips into one
// folder gives the complete tree. The output is reproducible: entry times come from
// the archive (the commit time), the order is the archive's.
package main

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"
)

const (
	exeName     = "plainhome-ai-connector.exe"
	readmeName  = "README.md"
	screenshots = "docs/screenshots/"
)

var imageExt = map[string]bool{".png": true, ".jpg": true, ".jpeg": true, ".gif": true, ".webp": true}

// isScreenshot: an image file under docs/screenshots/.
func isScreenshot(name string) bool {
	return strings.HasPrefix(name, screenshots) && imageExt[strings.ToLower(path.Ext(name))]
}

// keptScreenshot: true when no prefix is given, or the image is under one of them.
func keptScreenshot(name string, keep []string) bool {
	any := false
	for _, k := range keep {
		if k == "" {
			continue
		}
		any = true
		if strings.HasPrefix(name, k) {
			return true
		}
	}
	return !any
}

type zipOut struct {
	buf bytes.Buffer
	zw  *zip.Writer
}

func newZipOut() *zipOut {
	z := &zipOut{}
	z.zw = zip.NewWriter(&z.buf)
	return z
}

func (z *zipOut) add(name string, mode os.FileMode, mod time.Time, data []byte) error {
	h := &zip.FileHeader{Name: name, Method: zip.Deflate, Modified: mod}
	h.CreatorVersion = 3<<8 | 20 // creator system: Unix, so the mode bits are kept
	h.SetMode(mode)
	w, err := z.zw.CreateHeader(h)
	if err != nil {
		return err
	}
	_, err = w.Write(data)
	return err
}

func (z *zipOut) write(out string) error {
	if err := z.zw.Close(); err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(out), 0o755); err != nil {
		return err
	}
	return os.WriteFile(out, z.buf.Bytes(), 0o644)
}

// build reads the tar stream and writes both zips.
func build(archive io.Reader, exe, out, screensOut string, keep []string) error {
	return buildFrom(archive, exe, out, screensOut, keep, "")
}

// buildFrom is build, and when root is not empty the images under root/docs/screenshots/
// (the working tree) are read from there instead of from the archive: the archive leaves
// docs/ out, the screenshots zip still needs them. A name already in the archive wins.
func buildFrom(archive io.Reader, exe, out, screensOut string, keep []string, root string) error {
	if exe == "" || out == "" || screensOut == "" {
		return errors.New("-exe, -out and -screens-out are required")
	}
	bin, err := os.ReadFile(exe)
	if err != nil {
		return err
	}
	src, screens := newZipOut(), newZipOut()
	var readme []byte
	var newest time.Time
	nSource, nScreens := 0, 0
	seen := map[string]bool{}
	tr := tar.NewReader(archive)
	for {
		h, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return fmt.Errorf("reading the archive: %w", err)
		}
		if h.Typeflag == tar.TypeXGlobalHeader || h.Typeflag == tar.TypeDir {
			continue
		}
		name := path.Clean(h.Name)
		if name == "." || strings.HasPrefix(name, "../") || path.IsAbs(name) || strings.HasPrefix(name, ".git/") {
			return fmt.Errorf("unexpected path %q in the archive", h.Name)
		}
		var data []byte
		mode := os.FileMode(h.Mode) & 0o777
		switch h.Typeflag {
		case tar.TypeReg:
			if data, err = io.ReadAll(tr); err != nil {
				return err
			}
		case tar.TypeSymlink:
			data, mode = []byte(h.Linkname), mode|os.ModeSymlink
		default:
			continue
		}
		if h.ModTime.After(newest) {
			newest = h.ModTime
		}
		if name == readmeName {
			readme = data
		}
		dst := src
		if isScreenshot(name) {
			// Only the images under a `keep` prefix are published (none given: all of them);
			// every other image is left out of both zips.
			if !keptScreenshot(name, keep) {
				continue
			}
			dst = screens
			nScreens++
			seen[name] = true
		} else {
			nSource++
		}
		if err := dst.add("source/"+name, mode, h.ModTime, data); err != nil {
			return err
		}
	}
	if root != "" {
		base := filepath.Join(root, filepath.FromSlash(screenshots))
		err := filepath.WalkDir(base, func(p string, d os.DirEntry, err error) error {
			if err != nil || d.IsDir() || !d.Type().IsRegular() {
				return err
			}
			rel, err := filepath.Rel(root, p)
			if err != nil {
				return err
			}
			name := filepath.ToSlash(rel)
			if seen[name] || !isScreenshot(name) || !keptScreenshot(name, keep) {
				return nil
			}
			data, err := os.ReadFile(p)
			if err != nil {
				return err
			}
			nScreens++
			return screens.add("source/"+name, 0o644, newest, data)
		})
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("reading the screenshots: %w", err)
		}
	}
	if readme == nil {
		return fmt.Errorf("%s is not in the archive", readmeName)
	}
	if nSource == 0 {
		return errors.New("the archive is empty")
	}
	// The program and the README go first for a person who opens the zip; the zip
	// writer keeps entry order, so rebuild with them in front.
	final := newZipOut()
	if err := final.add(exeName, 0o755, newest, bin); err != nil {
		return err
	}
	if err := final.add(readmeName, 0o644, newest, readme); err != nil {
		return err
	}
	if err := src.zw.Close(); err != nil {
		return err
	}
	zr, err := zip.NewReader(bytes.NewReader(src.buf.Bytes()), int64(src.buf.Len()))
	if err != nil {
		return err
	}
	for _, f := range zr.File {
		if err := final.zw.Copy(f); err != nil {
			return err
		}
	}
	if err := final.write(out); err != nil {
		return err
	}
	return screens.write(screensOut)
}

func run(args []string, stdin io.Reader, stderr io.Writer) error {
	fs := flag.NewFlagSet("srczip", flag.ContinueOnError)
	fs.SetOutput(stderr)
	exe := fs.String("exe", "", "the Windows program to put in the zip")
	out := fs.String("out", "", "the download zip to write")
	screensOut := fs.String("screens-out", "", "the zip with only the screenshots")
	keep := fs.String("screens-keep", "", "comma-separated folders (under the archive root, each ending in /); only the images under them go into the screenshots zip, all other images are left out of both zips (default: all images)")
	root := fs.String("screens-root", "", "the working tree to read docs/screenshots/ from (the archive may leave docs/ out); default: only the archive")
	if err := fs.Parse(args); err != nil {
		return err
	}
	return buildFrom(stdin, *exe, *out, *screensOut, strings.Split(*keep, ","), *root)
}

func main() {
	if err := run(os.Args[1:], os.Stdin, os.Stderr); err != nil {
		fmt.Fprintln(os.Stderr, "srczip:", err)
		os.Exit(1)
	}
}
