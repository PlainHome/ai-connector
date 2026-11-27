package ha

import (
	"context"
	"encoding/json"
	"errors"
	"strconv"
	"strings"
	"time"

	"github.com/plainhome/ai-connector/internal/haws"
)

// Facts is what the wizard shows and decides on about an instance.
type Facts struct {
	Version          string // e.g. "2026.11.2"
	InstallationType string // e.g. "Home Assistant Container"; "" if Home Assistant did not say
	UserName         string // the signed-in user's display name
	UserID           string // the id Home Assistant gives that user; never shown, only fingerprinted
	LocationName     string
	IsAdmin          bool
	HasSupervisor    bool // the hassio integration is loaded (false on Container and Core)
}

var (
	installTypeTimeout = 20 * time.Second
	factsTimeout       = 30 * time.Second
)

// ReadFacts reads the facts over a fresh short-lived websocket: get_config
// (version, location, components), auth/current_user (name, admin) and the
// system_health/info subscription (bounded to 20 s; the whole call to 30 s) (installation type, which arrives in the
// first event that carries homeassistant.info). A missing installation type
// is not an error (InstallationType stays ""): the system_health integration
// may be off; every other failure is.
func ReadFacts(ctx context.Context, s *Session) (Facts, error) {
	var f Facts
	ctx, cancelAll := context.WithTimeout(ctx, factsTimeout)
	defer cancelAll()
	c, err := s.dialWS(ctx)
	if err != nil {
		return f, err
	}
	defer c.Close()

	raw, err := c.Call(ctx, map[string]any{"type": "get_config"})
	if err != nil {
		return f, errors.New("get_config failed")
	}
	var cfg struct {
		Version      string   `json:"version"`
		LocationName string   `json:"location_name"`
		Components   []string `json:"components"`
	}
	if json.Unmarshal(raw, &cfg) != nil {
		return f, errors.New("get_config: bad reply")
	}
	f.Version, f.LocationName = cfg.Version, cfg.LocationName
	for _, comp := range cfg.Components {
		if comp == "hassio" {
			f.HasSupervisor = true
		}
	}

	raw, err = c.Call(ctx, map[string]any{"type": "auth/current_user"})
	if err != nil {
		return f, errors.New("auth/current_user failed")
	}
	var u struct {
		ID      string `json:"id"`
		Name    string `json:"name"`
		IsAdmin bool   `json:"is_admin"`
	}
	if json.Unmarshal(raw, &u) != nil {
		return f, errors.New("auth/current_user: bad reply")
	}
	f.UserName, f.IsAdmin, f.UserID = u.Name, u.IsAdmin, u.ID

	sctx, cancel := context.WithTimeout(ctx, installTypeTimeout)
	defer cancel()
	err = c.Subscribe(sctx, map[string]any{"type": "system_health/info"}, func(raw json.RawMessage) bool {
		var ev struct {
			Data map[string]json.RawMessage `json:"data"`
		}
		if json.Unmarshal(raw, &ev) != nil {
			return false
		}
		d, ok := ev.Data["homeassistant"]
		if !ok {
			return false
		}
		var dom struct {
			Info map[string]json.RawMessage `json:"info"`
		}
		if json.Unmarshal(d, &dom) != nil {
			return false
		}
		var str string
		if v, ok := dom.Info["installation_type"]; ok && json.Unmarshal(v, &str) == nil {
			f.InstallationType = str
			return true // a pending value is an object, not a string: keep waiting
		}
		return false
	})
	if err != nil {
		var he *haws.Error
		if ctx.Err() != nil {
			return f, ctx.Err()
		}
		if !errors.As(err, &he) && sctx.Err() == nil {
			return f, errors.New("system_health/info failed")
		}
	}
	return f, nil
}

// VersionAtLeast reports whether version ("2026.11.2", "2026.12.0b1") is at
// or after year.month. Anything that does not start with two numbers is false.
func VersionAtLeast(version string, year, month int) bool {
	parts := strings.SplitN(strings.TrimSpace(version), ".", 3)
	if len(parts) < 2 {
		return false
	}
	y, err := strconv.Atoi(parts[0])
	if err != nil {
		return false
	}
	m, ok := leadingInt(parts[1])
	if !ok {
		return false
	}
	return y > year || (y == year && m >= month)
}

func leadingInt(s string) (int, bool) {
	i := 0
	for i < len(s) && s[i] >= '0' && s[i] <= '9' {
		i++
	}
	if i == 0 {
		return 0, false
	}
	n, err := strconv.Atoi(s[:i])
	return n, err == nil
}
