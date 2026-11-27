package state

import (
	"encoding/base64"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A token-shaped string, built here so that no such string is committed.
var (
	jwtHeader = base64.RawURLEncoding.EncodeToString([]byte(`{"alg":"HS256","typ":"JWT"}`))
	jwtBody   = base64.RawURLEncoding.EncodeToString([]byte(`{"iss":"abcdef0123456789abcdef0123456789","iat":1763680000,"exp":2079040000}`))
	jwtSig    = base64.RawURLEncoding.EncodeToString([]byte("this_is_not_a_real_signature_just_test_data_12345"))
	fakeJWT   = jwtHeader + "." + jwtBody + "." + jwtSig
)

func TestContainsSecretShape(t *testing.T) {
	allowed := map[string]string{
		"windows config path":  `C:\Users\Anne Hansen\AppData\Roaming\Claude\claude_desktop_config.json`,
		"mac config path":      "/Users/Anne/Library/Application Support/Claude/claude_desktop_config.json",
		"unix path mixed case": "/home/Anne/projects/Foo2/config/assistant/settings",
		"mac long path":        "/Users/Anne2/Library/Developer/CoreSimulator/Devices/config.json",
		"dated copy":           "/home/anne/.claude.json.bak-20261121T101500Z",
		"url":                  "http://homeassistant.local:8123/config/integrations/dashboard/add?domain=mcp_server",
		"url long lower path":  "https://ha.example.com/config/" + strings.Repeat("some-long-lowercase-path/", 4) + "end",
		"url 44 char query":    "http://ha.local:8123/x?name=" + strings.Repeat("abcd", 11),
		"long entity id":       "sensor.this_is_a_very_long_entity_name_for_a_sensor_in_the_kitchen_power",
		"55 char file name":    "claude_desktop_config_backup_before_ha_ai_setup_changes_" + "x",
		"20 entity ids":        strings.TrimSuffix(strings.Repeat("light.living_room_ceiling_lamp,", 20), ","),
		"32 hex id":            "0f8e3a7c91b24d5e8a6f1c2d3b4a5968",
		"63 hex":               strings.Repeat("a", 63),
		"token name":           "plainhome-ai-connector claude_code 2026-11-21",
		"empty":                "",
		"28 char password":     "Zq7-Kp2-Wm9-Xr4-Tb6-Hn3-Vd8", // not caught by shape, by design
		"single case 48":       strings.Repeat("abc123", 8),
	}
	for name, v := range allowed {
		if ContainsSecretShape(v) {
			t.Errorf("%s: wrongly refused: %q", name, v)
		}
	}
	refused := map[string]string{
		"long-lived token":  fakeJWT,
		"access token":      "Bearer " + fakeJWT,
		"jwt prefix only":   jwtHeader + "." + jwtBody[:5],
		"jwt in a sentence": "token is " + jwtHeader + "." + jwtBody + " ok",
		"128 hex refresh":   strings.Repeat("0f3a9c71", 16),
		"64 hex":            strings.Repeat("0f", 32),
		"48 byte base64url": "Xk3_9aQ-LmZp0vB7tYh2WcR8sNd4FgJ6uEo1iAx5Rq7Ts9Vw2Yz4Bc6D",
		"std base64 + / =":  "Xk3+9aQ/LmZp0vB7tYh2WcR8sNd4FgJ6uEo1iAx5Rq7Ts9Vw2Yz4Bc6D8Zw==",
		"run inside a url":  "http://x/cb?code=" + strings.Repeat("Ab1_", 12),
	}
	for name, v := range refused {
		if !ContainsSecretShape(v) {
			t.Errorf("%s: not refused: %q", name, v)
		}
	}
}

func TestEntryTimeValidated(t *testing.T) {
	s, _ := open(t)
	if _, err := s.Append(Entry{Kind: "k", Target: "t", Text: "x", Time: "yesterday"}); err == nil {
		t.Fatal("bad time accepted")
	}
	if _, err := s.Append(Entry{Kind: "k", Target: "t", Text: "x", Time: "2026-11-21T10:15:00Z"}); err != nil {
		t.Fatal(err)
	}
	if err := s.Update(func(d *Data) { d.Journal = append(d.Journal, Entry{ID: "ab", Kind: "k", Time: fakeJWT}) }); err == nil {
		t.Fatal("secret in Time accepted via Update")
	}
}

func TestUpdateChecksOtherFields(t *testing.T) {
	s, _ := open(t)
	bad := map[string]func(*Data){
		"base url jwt":      func(d *Data) { d.BaseURL = "http://ha.local:8123/?t=" + fakeJWT },
		"base url userinfo": func(d *Data) { d.BaseURL = "http://admin:pw@ha.local:8123" },
		"base url user":     func(d *Data) { d.BaseURL = "http://admin@ha.local:8123" },
		"current":           func(d *Data) { d.Current = fakeJWT },
		"lang":              func(d *Data) { d.Lang = strings.Repeat("0f", 32) },
		"step key":          func(d *Data) { d.Steps[fakeJWT] = "done" },
		"step value":        func(d *Data) { d.Steps["find"] = fakeJWT },
	}
	for name, fn := range bad {
		if err := s.Update(fn); err == nil {
			t.Errorf("%s accepted", name)
		}
	}
	if d := s.Get(); d.BaseURL != "" || d.Current != "welcome" || len(d.Steps) != 0 {
		t.Fatalf("state changed: %+v", d)
	}
	if err := s.Update(func(d *Data) { d.BaseURL = "http://ha.local:8123"; d.Current = "find" }); err != nil {
		t.Fatal(err)
	}
}

func TestAppendRefusesSecretShapes(t *testing.T) {
	s, dir := open(t)
	bad := []Entry{
		{Kind: "token", Target: "claude_code", Text: "x", Params: map[string]string{"token": fakeJWT}},
		{Kind: "token", Target: "claude_code", Text: "x", Undo: map[string]string{"previous": fakeJWT}},
		{Kind: "token", Target: fakeJWT, Text: "x"},
		{Kind: "token", Target: "t", Text: "token " + strings.Repeat("aB3", 14)},
		{Kind: "k", Target: "t", Text: "x", Params: map[string]string{strings.Repeat("kK1", 14): "v"}},
	}
	for i, e := range bad {
		if _, err := s.Append(e); err == nil {
			t.Errorf("case %d accepted", i)
		} else if strings.Contains(err.Error(), "eyJ") || strings.Contains(err.Error(), "aB3aB3") {
			t.Errorf("case %d: error leaks the value: %v", i, err)
		}
	}
	if len(s.Get().Journal) != 0 {
		t.Fatal("refused entry was stored")
	}
	if b, err := os.ReadFile(filepath.Join(dir, "state.json")); err == nil && strings.Contains(string(b), "eyJ") {
		t.Fatal("secret reached the file")
	}
}

func TestUpdateRefusesSecretInJournal(t *testing.T) {
	s, _ := open(t)
	err := s.Update(func(d *Data) { d.Journal = append(d.Journal, Entry{ID: "ab", Kind: "k", Text: fakeJWT}) })
	if err == nil || len(s.Get().Journal) != 0 {
		t.Fatal("Update let a secret into the journal")
	}
}

func TestAppendAcceptsRealisticEntry(t *testing.T) {
	s, _ := open(t)
	id, err := s.Append(Entry{
		Kind: "config_file", Target: `C:\Users\Anne\AppData\Roaming\Claude\claude_desktop_config.json`,
		Text:   "journal.config_file",
		Params: map[string]string{"url": "http://ha.local:8123/api/mcp", "entities": "light.a,light.b"},
		Undo:   map[string]string{"backup_copy": `C:\Users\Anne\AppData\Roaming\Claude\claude_desktop_config.json.bak-20261121`, "token_id": "0f8e3a7c91b24d5e8a6f1c2d3b4a5968"},
	})
	if err != nil || len(id) != 8 {
		t.Fatalf("id %q err %v", id, err)
	}
}

func TestMarkUndone(t *testing.T) {
	s, dir := open(t)
	id, _ := s.Append(Entry{Kind: "k", Target: "t", Text: "x"})
	if err := s.MarkUndone(id); err != nil {
		t.Fatal(err)
	}
	if !s.Get().Journal[0].Undone {
		t.Fatal("not marked")
	}
	s2, _ := Open(dir)
	if !s2.Get().Journal[0].Undone {
		t.Fatal("not persisted")
	}
	if err := s.MarkUndone("nope"); err == nil {
		t.Fatal("unknown id accepted")
	}
}
