package engine

import (
	"bufio"
	"bytes"
	"encoding/base64"
	"encoding/json"
	"os"
	"regexp"
	"strings"

	"github.com/plainhome/ai-connector/internal/assistants"
)

// Long-lived token settings.
const tokenLifespanDays = 3650

// clientName is how our token for an assistant is named in Home Assistant,
// and how it is found again (long-lived tokens have no client id).
func (e *Engine) clientName(assistantID string) string {
	return "PlainHome AI Connector: " + assistantNames[assistantID] + " on " + e.host
}

// tokenIssuer returns the refresh-token id a Home Assistant access token was
// issued for (its JWT "iss"), without verifying anything. "" if unreadable.
func tokenIssuer(tok string) string {
	parts := strings.Split(tok, ".")
	if len(parts) != 3 {
		return ""
	}
	b, err := base64.RawURLEncoding.DecodeString(strings.TrimRight(parts[1], "="))
	if err != nil {
		return ""
	}
	var c struct {
		Iss string `json:"iss"`
	}
	if json.Unmarshal(b, &c) != nil || !hexID.MatchString(c.Iss) {
		return ""
	}
	return c.Iss
}

var hexID = regexp.MustCompile(`^[0-9a-f]{16,64}$`)

// ourTokens are the long-lived tokens carrying our client name.
func ourTokens(list []tokenInfo, name string) []string {
	var ids []string
	for _, t := range list {
		if t.Type == typeLongLived && t.ClientName == name {
			ids = append(ids, t.ID)
		}
	}
	return ids
}

// readFileToken reads the bearer token from OUR entry in an assistant's
// config file, only to check that it still works. The value is returned to
// the caller, used for one verify call and dropped. "" if not found.
func readFileToken(a assistants.Assistant) string {
	return readFileTokenNamed(a, assistants.ServerName)
}

// readFileTokenNamed is readFileToken for the entry called name.
func readFileTokenNamed(a assistants.Assistant, name string) string {
	raw, err := os.ReadFile(a.ConfigPath)
	if err != nil {
		return ""
	}
	raw = bytes.TrimPrefix(raw, []byte{0xEF, 0xBB, 0xBF})
	var auth string
	if a.ID == assistants.Codex {
		auth = tomlAuth(raw, name)
	} else {
		var doc struct {
			MCP map[string]struct {
				Headers map[string]string `json:"headers"`
			} `json:"mcpServers"`
		}
		if json.Unmarshal(raw, &doc) != nil {
			return ""
		}
		auth = doc.MCP[name].Headers["Authorization"]
	}
	tok, ok := strings.CutPrefix(auth, "Bearer ")
	if !ok {
		return ""
	}
	return tok
}

var tomlAuthRE = regexp.MustCompile(`^\s*http_headers\s*=\s*\{\s*Authorization\s*=\s*"([^"\\]*)"\s*\}\s*$`)

// tomlAuth finds the Authorization header inside our managed block.
func tomlAuth(raw []byte, name string) string {
	begin, end := assistants.MarkersFor(name)
	sc := bufio.NewScanner(bytes.NewReader(raw))
	sc.Buffer(make([]byte, 64*1024), 4<<20)
	in := false
	for sc.Scan() {
		l := strings.TrimRight(sc.Text(), "\r")
		switch {
		case l == begin:
			in = true
		case l == end:
			in = false
		case in:
			if m := tomlAuthRE.FindStringSubmatch(l); m != nil {
				return m[1]
			}
		}
	}
	return ""
}
