package assistants

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"strings"
	"testing"
	"time"
)

func wantFP(tok string) string {
	s := sha256.Sum256([]byte(tok))
	return hex.EncodeToString(s[:])[:12]
}

// The fingerprint is the first 12 hex characters of SHA-256 of the bearer
// token as written, the same from Write and from Inspect, for all three.
func TestTokenFingerprintStable(t *testing.T) {
	for _, id := range []string{ClaudeCode, Antigravity, Codex} {
		t.Run(id, func(t *testing.T) {
			a := setup(t, id, nil, 0o600)
			a.Installed = true
			if err := os.MkdirAll(dirOf(a.ConfigPath), 0o700); err != nil {
				t.Fatal(err)
			}
			tok := "tok-" + id + "-Abc123xyz"
			wr, err := Write(a, Entry{URL: "http://h:8123/api/mcp", Token: tok}, WriteOptions{Now: time.Now()})
			if err != nil {
				t.Fatal(err)
			}
			info, err := Inspect(a)
			if err != nil {
				t.Fatal(err)
			}
			if wr.TokenFingerprint != wantFP(tok) || info.TokenFingerprint != wantFP(tok) || len(info.TokenFingerprint) != 12 {
				t.Fatalf("write %q inspect %q want %q", wr.TokenFingerprint, info.TokenFingerprint, wantFP(tok))
			}
			// the user types another token into the same entry
			b, _ := os.ReadFile(a.ConfigPath)
			if err := os.WriteFile(a.ConfigPath, []byte(strings.Replace(string(b), tok, "mine-own-Token-9", 1)), 0o600); err != nil {
				t.Fatal(err)
			}
			info, _ = Inspect(a)
			if info.TokenFingerprint != wantFP("mine-own-Token-9") || info.URL != "http://h:8123/api/mcp" {
				t.Fatalf("after hand edit: %+v", info)
			}
		})
	}
}

// A foreign entry without a readable bearer token has no fingerprint.
func TestTokenFingerprintEmptyWithoutToken(t *testing.T) {
	a := setup(t, ClaudeCode, []byte(`{"mcpServers":{"homeassistant":{"type":"http","url":"http://x/api/mcp"}}}`), 0o600)
	info, err := Inspect(a)
	if err != nil || !info.Present || info.TokenFingerprint != "" {
		t.Fatalf("%+v %v", info, err)
	}
	c := setup(t, Codex, []byte("[mcp_servers.homeassistant]\nurl = \"http://x/api/mcp\"\nhttp_headers = { Authorization = \"Bearer abc-Def-123\" }\n"), 0o600)
	info, err = Inspect(c)
	if err != nil || info.TokenFingerprint != wantFP("abc-Def-123") {
		t.Fatalf("foreign codex table: %+v %v", info, err)
	}
}

func dirOf(p string) string {
	i := strings.LastIndexAny(p, `/\`)
	return p[:i]
}
