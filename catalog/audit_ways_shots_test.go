package catalog

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"image"
	_ "image/png"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"
)

// Plan 2026-12-02-install-ways, Task 4: the pictures. The shot files live in
// wizard/public/shots/ (Vite copies them into dist, which the program embeds).
//
// Image sizes are read with the standard library only: image.DecodeConfig for
// PNG, and a small RIFF parser below for WebP (the three layouts VP8, VP8L and
// VP8X), because Go's standard library has no WebP decoder and no module may
// be added.

const shotsDir = "wizard/public/shots"

func shotPath(file string) string {
	return filepath.Join(repoRoot, filepath.FromSlash(shotsDir), file)
}

// webpSize returns the pixel size from a WebP file's RIFF header.
func webpSize(b []byte) (w, h int, err error) {
	if len(b) < 20 || string(b[0:4]) != "RIFF" || string(b[8:12]) != "WEBP" {
		return 0, 0, fmt.Errorf("not a RIFF/WEBP file")
	}
	data := b[20:]
	switch string(b[12:16]) {
	case "VP8 ": // lossy: 3-byte frame tag, start code 9d 01 2a, then 14-bit width and height
		if len(data) < 10 || !bytes.Equal(data[3:6], []byte{0x9d, 0x01, 0x2a}) {
			return 0, 0, fmt.Errorf("VP8 start code missing")
		}
		return int(binary.LittleEndian.Uint16(data[6:8]) & 0x3fff), int(binary.LittleEndian.Uint16(data[8:10]) & 0x3fff), nil
	case "VP8L": // lossless: signature 0x2f, then 14 bits of width-1 and 14 bits of height-1
		if len(data) < 5 || data[0] != 0x2f {
			return 0, 0, fmt.Errorf("VP8L signature missing")
		}
		bits := binary.LittleEndian.Uint32(data[1:5])
		return int(bits&0x3fff) + 1, int((bits>>14)&0x3fff) + 1, nil
	case "VP8X": // extended: flags, 3 reserved bytes, then 24-bit width-1 and height-1
		if len(data) < 10 {
			return 0, 0, fmt.Errorf("VP8X header short")
		}
		return (int(data[4]) | int(data[5])<<8 | int(data[6])<<16) + 1, (int(data[7]) | int(data[8])<<8 | int(data[9])<<16) + 1, nil
	}
	return 0, 0, fmt.Errorf("unknown WebP chunk %q", b[12:16])
}

// imageSize reads the real size of a shot file, whatever its extension says it is.
func imageSize(t *testing.T, file string) (int, int) {
	t.Helper()
	b, err := os.ReadFile(shotPath(file))
	if err != nil {
		t.Fatalf("shot file %s: %v", file, err)
	}
	switch strings.ToLower(filepath.Ext(file)) {
	case ".png":
		cfg, _, err := image.DecodeConfig(bytes.NewReader(b))
		if err != nil {
			t.Fatalf("%s is not a PNG: %v", file, err)
		}
		return cfg.Width, cfg.Height
	case ".webp":
		w, h, err := webpSize(b)
		if err != nil {
			t.Fatalf("%s is not a WebP: %v", file, err)
		}
		return w, h
	}
	t.Fatalf("%s: only .webp and .png are allowed", file)
	return 0, 0
}

// The reader above must itself be right: a tiny lossless WebP (1x1 and 5x3)
// and a lossy header built by hand, so a broken parser cannot pass the tests below.
func TestWebpSizeReaderReadsKnownHeaders(t *testing.T) {
	riff := func(fourcc string, payload []byte) []byte {
		out := []byte("RIFF\x00\x00\x00\x00WEBP" + fourcc + "\x00\x00\x00\x00")
		return append(out, payload...)
	}
	lossless := func(w, h int) []byte {
		bits := uint32(w-1) | uint32(h-1)<<14
		p := []byte{0x2f, 0, 0, 0, 0}
		binary.LittleEndian.PutUint32(p[1:], bits)
		return riff("VP8L", p)
	}
	if w, h, err := webpSize(lossless(5, 3)); err != nil || w != 5 || h != 3 {
		t.Errorf("VP8L 5x3 read as %dx%d, %v", w, h, err)
	}
	if w, h, err := webpSize(lossless(1000, 625)); err != nil || w != 1000 || h != 625 {
		t.Errorf("VP8L 1000x625 read as %dx%d, %v", w, h, err)
	}
	lossy := riff("VP8 ", []byte{0, 0, 0, 0x9d, 0x01, 0x2a, 0xe8, 0x03, 0x71, 0x02}) // 1000 x 625
	if w, h, err := webpSize(lossy); err != nil || w != 1000 || h != 625 {
		t.Errorf("VP8 1000x625 read as %dx%d, %v", w, h, err)
	}
	ext := riff("VP8X", []byte{0, 0, 0, 0, 0xe7, 0x03, 0x00, 0x70, 0x02, 0x00}) // 1000 x 625
	if w, h, err := webpSize(ext); err != nil || w != 1000 || h != 625 {
		t.Errorf("VP8X 1000x625 read as %dx%d, %v", w, h, err)
	}
	if _, _, err := webpSize([]byte("not an image at all, not an image at all")); err == nil {
		t.Error("garbage was read as a WebP")
	}
}

// Every Page.Shot has an InstallShot entry, every entry is used by some page,
// and the file exists in wizard/public/shots/ and nowhere else.
func TestEveryShotIdHasAFile(t *testing.T) {
	c := mustLoad(t)
	shots := map[string]InstallShot{}
	for _, s := range c.InstallShots() {
		if _, dup := shots[s.ID]; dup {
			t.Errorf("shot id %s appears twice", s.ID)
		}
		shots[s.ID] = s
	}
	if len(shots) != 8 {
		t.Errorf("%d shots in the data, want eight (pc_bootmenu was dropped: no real picture of a PC's boot menu)", len(shots))
	}
	if _, ok := shots["pc_bootmenu"]; ok {
		t.Error("shot pc_bootmenu must not exist")
	}
	used := map[string]bool{}
	for _, w := range c.InstallWays() {
		for _, p := range w.Pages {
			if p.Shot == "" {
				continue
			}
			used[p.Shot] = true
			if _, ok := shots[p.Shot]; !ok {
				t.Errorf("way %s page %s names shot %q, which has no InstallShot entry", w.ID, p.ID, p.Shot)
			}
		}
	}
	for id := range shots {
		if !used[id] {
			t.Errorf("shot %s is in the data but no page uses it", id)
		}
	}
	for id, s := range shots {
		if s.File == "" || s.File != filepath.Base(s.File) || strings.ContainsAny(s.File, `/\:`) {
			t.Errorf("shot %s: file %q must be a plain file name", id, s.File)
			continue
		}
		fi, err := os.Stat(shotPath(s.File))
		if err != nil {
			t.Errorf("shot %s: no file %s/%s on disk (%v)", id, shotsDir, s.File, err)
			continue
		}
		if fi.Size() == 0 {
			t.Errorf("shot %s: %s is empty", id, s.File)
			continue
		}
		w, h := imageSize(t, s.File)
		if s.Width != w || s.Height != h {
			t.Errorf("shot %s: data says %dx%d, the file %s is %dx%d", id, s.Width, s.Height, s.File, w, h)
		}
	}
	// no stray file in the folder that no entry names
	named := map[string]bool{}
	for _, s := range shots {
		named[s.File] = true
	}
	entries, err := os.ReadDir(filepath.Join(repoRoot, filepath.FromSlash(shotsDir)))
	if err != nil {
		t.Fatalf("no folder %s: %v", shotsDir, err)
	}
	for _, e := range entries {
		if !named[e.Name()] {
			t.Errorf("%s/%s is in the folder but no shot names it (it would ship in the program)", shotsDir, e.Name())
		}
	}
}

func TestEveryShotHasAltAndCredit(t *testing.T) {
	c := mustLoad(t)
	en := c.Texts("en")
	for _, s := range c.InstallShots() {
		key := "ui.install.shot." + s.ID + ".alt"
		if strings.TrimSpace(en[key]) == "" {
			t.Errorf("no English text %s (or it is empty)", key)
		}
		switch s.Credit {
		case "hai", "windows":
			if strings.TrimSpace(en["ui.install.shot.credit."+s.Credit]) == "" {
				t.Errorf("shot %s has credit %s but ui.install.shot.credit.%s is missing or empty", s.ID, s.Credit, s.Credit)
			}
		default:
			t.Errorf("shot %s has credit %q, want hai or windows", s.ID, s.Credit)
		}
	}
	if _, ok := en["ui.install.shot.pc_bootmenu.alt"]; ok {
		t.Error("the English text ui.install.shot.pc_bootmenu.alt must not exist (the shot is dropped)")
	}
}

func TestShotFilesWithinBudget(t *testing.T) {
	var total int64
	var names []string
	for _, s := range mustLoad(t).InstallShots() {
		ext := strings.ToLower(filepath.Ext(s.File))
		if ext != ".webp" && ext != ".png" {
			t.Errorf("%s: extension %q, want .webp or .png", s.File, ext)
			continue
		}
		fi, err := os.Stat(shotPath(s.File))
		if err != nil {
			t.Errorf("%s: %v", s.File, err)
			continue
		}
		names = append(names, s.File)
		total += fi.Size()
		if fi.Size() > 150*1024 {
			t.Errorf("%s is %d bytes, the limit is %d", s.File, fi.Size(), 150*1024)
		}
		w, h := imageSize(t, s.File)
		if w > 1000 {
			t.Errorf("%s is %d px wide, the limit is 1000", s.File, w)
		}
		if w < 1 || h < 1 {
			t.Errorf("%s has size %dx%d", s.File, w, h)
		}
		if s.Width > 1000 {
			t.Errorf("shot %s records width %d, over 1000", s.ID, s.Width)
		}
	}
	sort.Strings(names)
	if len(names) == 0 {
		t.Fatal("no shot files found")
	}
	if total > 1<<20 {
		t.Errorf("the pictures together are %d bytes, the limit is %d", total, 1<<20)
	}
}

// Only Shot.tsx may write an <img>, with a relative same-origin source; no
// remote or data: source anywhere in the wizard's code. This runs the same
// rule as TestPromiseWizardSourceIsListed (wizardEmbedProblems) and also
// demands that the one component exists, so the rule cannot pass by default.
func TestNoImageOutsideShot(t *testing.T) {
	src := wizardSources(t)
	const shot = "wizard/src/components/shots/Shot.tsx"
	text, ok := src[shot]
	if !ok {
		t.Fatalf("%s does not exist: the picture component is the one place an <img> may be", shot)
	}
	if n := strings.Count(text, "<img"); n != 1 {
		t.Errorf("%s has %d <img> tags, want exactly 1", shot, n)
	}
	for file, text := range src {
		for _, p := range wizardEmbedProblems(file, text) {
			t.Errorf("%s: %s", file, p)
		}
		if file != shot && regexp.MustCompile(`<img\b|\bImage\(`).MatchString(text) {
			t.Errorf("%s writes an <img> or an Image(): only %s may", file, shot)
		}
		for _, m := range regexp.MustCompile(`(?i)\b(src|srcset|poster)\s*=\s*\{?\s*[\x60'"]\s*(https?:|//|data:|blob:|file:)`).FindAllString(text, -1) {
			t.Errorf("%s has a remote, data: or blob: source %q", file, m)
		}
	}
	// the rule itself must refuse what it is there to refuse
	bad := map[string]string{
		"an img in another file":     "<img src=\"/shots/a.webp\" />",
		"a remote source":            "<img src=\"https://x.example/a.png\" />",
		"a protocol-relative source": "<img src={`//x.example/a.png`} />",
		"a data source":              "<img src=\"data:image/png;base64,AAAA\" />",
		"a relative path":            "<img src=\"shots/a.png\" />",
		"a srcset":                   "<img src=\"/shots/a.webp\" srcSet=\"/shots/b.webp 2x\" />",
		"new Image":                  "const i = new Image(); i.src = '/shots/a.webp'",
		"a script tag":               "<script src=\"/x.js\"></script>",
	}
	for name, text := range bad {
		file := "wizard/src/steps/X.tsx"
		if name == "a remote source" || name == "a protocol-relative source" || name == "a data source" || name == "a relative path" || name == "a srcset" {
			file = shot
		}
		if len(wizardEmbedProblems(file, text)) == 0 {
			t.Errorf("the embed rule accepts %s", name)
		}
	}
	good := "<img src={`/shots/${file}`} alt={alt} width={w} height={h} />"
	if p := wizardEmbedProblems(shot, good); len(p) != 0 {
		t.Errorf("the embed rule refuses the allowed form: %v", p)
	}
}
