// Package imager helps hand over to Raspberry Pi Imager: it builds the list
// of images the Imager is started with, finds the program, tells whether it is
// already running and starts it. It never writes a disk, formats anything or
// chooses a drive; the Imager does all of that, in its own window.
package imager

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
	"unicode"
)

// ListURL is Home Assistant's own list of images for the Raspberry Pi
// Imager. It is the only address this package ever contacts, and only to read
// that one file. A test replaces it with a local server.
var ListURL = "https://version.home-assistant.io/rpi-imager-haos.json"

const (
	// MaxListBytes is the most the list may hold. The real file is about 4 kB.
	MaxListBytes = 2 << 20
	// releasePrefix is where every image the list may name lives.
	releaseHost   = "github.com"
	releasePrefix = "/home-assistant/operating-system/releases/download/"
	maxFieldRunes = 200
)

// fetchTimeout bounds the whole read of the list, body included.
var fetchTimeout = 15 * time.Second

// ErrEmptyList means the source held no image for a Raspberry Pi 5, 4 or 3.
var ErrEmptyList = errors.New("the list holds no Home Assistant OS image for a Raspberry Pi")

// Entry is one image of the list, with the fields that are kept. Icons and
// anything else the source holds are dropped.
type Entry struct {
	Name              string   `json:"name"`
	Description       string   `json:"description,omitempty"`
	URL               string   `json:"url"`
	ExtractSize       int64    `json:"extract_size,omitempty"`
	ExtractSHA256     string   `json:"extract_sha256,omitempty"`
	ReleaseDate       string   `json:"release_date,omitempty"`
	ImageDownloadSize int64    `json:"image_download_size,omitempty"`
	ImageDownloadSHA  string   `json:"image_download_sha256,omitempty"`
	Website           string   `json:"website,omitempty"`
	Devices           []string `json:"devices"`
	InitFormat        string   `json:"init_format"`
	Capabilities      []string `json:"capabilities"`
}

// Device is one board of the Imager's first page. The block below is the one
// proven with the real Imager (2.0.12 on Windows): without it
// the device page stays empty.
type Device struct {
	Name         string   `json:"name"`
	Tags         []string `json:"tags"`
	Default      bool     `json:"default"`
	Description  string   `json:"description"`
	MatchingType string   `json:"matching_type"`
	Capabilities []string `json:"capabilities"`
}

var devices = []Device{
	{Name: "Raspberry Pi 5", Tags: []string{"pi5-64bit", "pi5-32bit"}, Description: "Raspberry Pi 5, 500 / 500+, and Compute Module 5", MatchingType: "exclusive"},
	{Name: "Raspberry Pi 4", Tags: []string{"pi4-64bit", "pi4-32bit"}, Description: "Raspberry Pi 4 Model B, 400, and Compute Module 4 / 4S", MatchingType: "inclusive"},
	{Name: "Raspberry Pi 3", Tags: []string{"pi3-64bit", "pi3-32bit"}, Description: "Raspberry Pi 3 Model A+ / B / B+ and Compute Module 3 / 3+", MatchingType: "inclusive"},
}

// boardOf maps a device tag to its board's index in devices, or -1.
func boardOf(tag string) int {
	for i, d := range devices {
		for _, t := range d.Tags {
			if t == tag {
				return i
			}
		}
	}
	return -1
}

type sourceList struct {
	OSList []json.RawMessage `json:"os_list"`
}

// BuildList turns Home Assistant's list into the file the Imager is started
// with: the images for a Raspberry Pi 5, 4/400 and 3 only (one device tag, an
// address under Home Assistant's own release downloads, a file called
// haos_rpi...), each without customisation, plus the fixed device block. An
// entry that does not fit is dropped; nothing left is ErrEmptyList.
func BuildList(src []byte) ([]byte, error) {
	var in sourceList
	if err := json.Unmarshal(src, &in); err != nil {
		return nil, errors.New("the list is not valid JSON")
	}
	var out []Entry
	seen := map[int]bool{} // one entry per board: the first valid one
	for _, raw := range in.OSList {
		if e, ok := keep(raw); ok {
			if b := boardOf(e.Devices[0]); !seen[b] {
				seen[b] = true
				out = append(out, e)
			}
		}
	}
	if len(out) == 0 {
		return nil, ErrEmptyList
	}
	res := struct {
		Imager struct {
			Devices []Device `json:"devices"`
		} `json:"imager"`
		OSList []Entry `json:"os_list"`
	}{OSList: out}
	res.Imager.Devices = devices
	for i := range res.Imager.Devices {
		res.Imager.Devices[i].Capabilities = []string{}
	}
	return json.MarshalIndent(res, "", "  ")
}

type sourceEntry struct {
	Name              string   `json:"name"`
	Description       string   `json:"description"`
	URL               string   `json:"url"`
	ExtractSize       int64    `json:"extract_size"`
	ExtractSHA256     string   `json:"extract_sha256"`
	ReleaseDate       string   `json:"release_date"`
	ImageDownloadSize int64    `json:"image_download_size"`
	ImageDownloadSHA  string   `json:"image_download_sha256"`
	Website           string   `json:"website"`
	Devices           []string `json:"devices"`
}

func keep(raw json.RawMessage) (Entry, bool) {
	var s sourceEntry
	if json.Unmarshal(raw, &s) != nil {
		return Entry{}, false
	}
	if !releaseURL(s.URL) || clean(s.Name) == "" || len(s.Devices) != 1 || !boardMatchesFile(s.Devices[0], s.URL) {
		return Entry{}, false
	}
	// The Imager verifies what it writes against these hashes, so an entry
	// without a valid one is dropped, not kept with the hash emptied. The
	// download hash is required when the source gives a download size, and a
	// hash given without a size must still be valid.
	if hexOnly(s.ExtractSHA256) == "" {
		return Entry{}, false
	}
	if (s.ImageDownloadSize != 0 || s.ImageDownloadSHA != "") && hexOnly(s.ImageDownloadSHA) == "" {
		return Entry{}, false
	}
	e := Entry{
		Name: clean(s.Name), Description: clean(s.Description), URL: s.URL,
		ExtractSize: nonNeg(s.ExtractSize), ExtractSHA256: s.ExtractSHA256,
		ReleaseDate: clean(s.ReleaseDate), ImageDownloadSize: nonNeg(s.ImageDownloadSize), ImageDownloadSHA: s.ImageDownloadSHA,
		Devices: []string{s.Devices[0]}, InitFormat: "none", Capabilities: []string{},
	}
	if homeAssistantSite(s.Website) {
		e.Website = clean(s.Website)
	}
	return e, true
}

// releaseURL accepts only an https address on github.com, under Home
// Assistant's own release downloads, naming an image for a Raspberry Pi.
func releaseURL(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.User != nil || u.Host != releaseHost || u.RawQuery != "" || u.Fragment != "" {
		return false
	}
	p := u.Path
	if !strings.HasPrefix(p, releasePrefix) || strings.Contains(p, "..") || strings.Contains(p, "//") {
		return false
	}
	file := p[strings.LastIndex(p, "/")+1:]
	return strings.HasPrefix(file, "haos_rpi") && strings.HasSuffix(file, ".img.xz")
}

// boardMatchesFile: the board of the device tag must be the board the file is
// for (pi5 with haos_rpi5-..., pi4 with haos_rpi4-..., pi3 with haos_rpi3-...).
func boardMatchesFile(tag, rawURL string) bool {
	b := boardOf(tag)
	if b < 0 {
		return false
	}
	file := rawURL[strings.LastIndex(rawURL, "/")+1:]
	return strings.HasPrefix(file, [...]string{"haos_rpi5-", "haos_rpi4-", "haos_rpi3-"}[b])
}

// homeAssistantSite accepts only an https address on www.home-assistant.io
// itself (host compared exactly, no user info).
func homeAssistantSite(raw string) bool {
	u, err := url.Parse(raw)
	return err == nil && u.Scheme == "https" && u.User == nil && u.Host == "www.home-assistant.io"
}

func clean(s string) string {
	var b strings.Builder
	n := 0
	for _, r := range s {
		if !unicode.IsPrint(r) {
			continue
		}
		if n >= maxFieldRunes {
			break
		}
		b.WriteRune(r)
		n++
	}
	return strings.TrimSpace(b.String())
}

func nonNeg(n int64) int64 {
	if n < 0 {
		return 0
	}
	return n
}

// hexOnly keeps a hash only when it looks like one.
func hexOnly(s string) string {
	if len(s) != 64 {
		return ""
	}
	for _, r := range s {
		if !(r >= '0' && r <= '9' || r >= 'a' && r <= 'f' || r >= 'A' && r <= 'F') {
			return ""
		}
	}
	return s
}

// FetchList reads the list at address with c (nil: a plain client). The whole
// call, body included, takes at most fetchTimeout, and the body at most
// MaxListBytes. A redirect to another host or to a scheme other than the
// first is not followed.
func FetchList(ctx context.Context, c *http.Client, address string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, fetchTimeout)
	defer cancel()
	u, err := url.Parse(address)
	if err != nil {
		return nil, errors.New("the list address is not valid")
	}
	var cp http.Client
	if c != nil {
		cp = *c
	}
	cp.CheckRedirect = func(req *http.Request, via []*http.Request) error {
		if req.URL.Host != u.Host || req.URL.Scheme != u.Scheme || len(via) >= 3 {
			return http.ErrUseLastResponse
		}
		return nil
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return nil, errors.New("the list address is not valid")
	}
	resp, err := cp.Do(req)
	if err != nil {
		return nil, errors.New("the list could not be fetched")
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("the list answered with status %d", resp.StatusCode)
	}
	if resp.ContentLength > MaxListBytes {
		return nil, errors.New("the list is too large")
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, MaxListBytes+1))
	if err != nil {
		return nil, errors.New("the list could not be read")
	}
	if len(b) > MaxListBytes {
		return nil, errors.New("the list is too large")
	}
	return bytes.TrimSpace(b), nil
}
