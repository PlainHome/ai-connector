package engine

import (
	"context"
	"errors"
	"io"

	"github.com/plainhome/ai-connector/internal/ha"
)

// homeAssistant is the narrow set of Home Assistant operations the engine
// uses. The real implementation (realHA, hass_real.go) wraps *ha.Session and
// speaks the messages the M0 proofs established; unit tests use a fake. Every
// operation that creates something in Home Assistant is sent exactly once.
type homeAssistant interface {
	// BaseURL is the instance the session belongs to.
	BaseURL() string
	Facts(ctx context.Context) (ha.Facts, error)

	// Long-lived tokens. CreateToken returns the token value: the caller must
	// hand it only to the config writer and the verify call, then drop it.
	ListTokens(ctx context.Context) ([]tokenInfo, error)
	CreateToken(ctx context.Context, clientName string, days int) (string, error)
	DeleteToken(ctx context.Context, id string) error

	// The mcp_server integration.
	McpEntries(ctx context.Context) ([]string, error)
	CreateMcpEntry(ctx context.Context) (string, error)
	DeleteMcpEntry(ctx context.Context, id string) error
	ReadMcpScope(ctx context.Context, id string) (mcpScope, error)
	SetMcpScope(ctx context.Context, id string, s mcpScope) error

	// Exposure to Assist ("conversation").
	Entities(ctx context.Context) ([]entity, error)
	SetExposed(ctx context.Context, ids []string, expose bool) error

	// Backups.
	BackupConfig(ctx context.Context) (backupConfig, error)
	BackupAgents(ctx context.Context) ([]backupAgent, error)
	UpdateBackupConfig(ctx context.Context, u backupUpdate) error
	// RunBackup waits for a backup already running, starts ours (a manual
	// backup named name to the local agent local — backup.local on
	// Container, hassio.local on Home Assistant OS — or one with the
	// automatic settings), reports stages, and returns once it is confirmed
	// in backup/info. A request Home Assistant refuses at once is
	// engine.backup_refused.
	RunBackup(ctx context.Context, name string, automatic bool, local string, stage func(string)) (backupResult, error)

	// BackupDetails reports one backup's size and protection per location
	// (backup/details). It changes nothing.
	BackupDetails(ctx context.Context, id string) (backupFiles, error)
	// DownloadBackup opens the backup's bytes from one location
	// (GET /api/backup/download/<id>?agent_id=<agent>, token in a header). The
	// size is Content-Length, -1 when Home Assistant sent none. The caller
	// closes the reader.
	DownloadBackup(ctx context.Context, id, agent string) (io.ReadCloser, int64, error)
	// KeyMatches reads the backup encryption key Home Assistant uses NOW and
	// hands it to match; the key goes nowhere else and is not returned.
	// hasKey is false when Home Assistant has no key.
	KeyMatches(ctx context.Context, match func(key string) bool) (matched, hasKey bool, err error)

	// VerifyMCP runs initialize + tools/list on /api/mcp with token.
	VerifyMCP(ctx context.Context, token string) (int, error)

	// The Supervisor's apps (supervisor/api passthrough; Home Assistant OS
	// only). Without a Supervisor every call fails with errNoSupervisor().
	// AddonInStore and AddonInfo change nothing (retried once, retry.go);
	// AddonInfo reports Installed false for an app that is not installed.
	AddonInStore(ctx context.Context, slug string) (bool, error)
	AddonInfo(ctx context.Context, slug string) (addonInfo, error)
	// AddonPorts lists the OTHER installed apps (not the SSH app) with the
	// host ports their network maps; it changes nothing and is read once at
	// plan time to find a free port for the SSH app.
	AddonPorts(ctx context.Context) ([]addonPorts, error)
	AddonInstall(ctx context.Context, slug string) error
	AddonUninstall(ctx context.Context, slug string) error
	// AddonConfigure posts body to /addons/<slug>/options: "options" (the
	// complete object), and optionally "network", "boot", "watchdog".
	AddonConfigure(ctx context.Context, slug string, body map[string]any) error
	AddonStart(ctx context.Context, slug string) error
	AddonRestart(ctx context.Context, slug string) error

	Revoke(ctx context.Context) error
	Close()
}

// addonInfo is what /addons/<slug>/info says about an installed app.
type addonInfo struct {
	Installed bool
	State     string // "started", "stopped", ...
	Boot      string
	Watchdog  bool
	Options   map[string]any
	Network   map[string]any
}

// addonPorts is one installed app and the host ports it maps (null values
// of its network are not ports).
type addonPorts struct {
	Slug  string
	Ports []int
}

type tokenInfo struct {
	ID, ClientName, Type string
}

const typeLongLived = "long_lived_access_token"

// mcpScope is the mcp_server entry's options as the options flow shows them.
type mcpScope struct {
	AllAPIs      bool
	APIs         []string
	RequireAdmin bool
	ReadOnly     bool
	HasReadOnly  bool
}

func (s mcpScope) kind() string {
	if s.AllAPIs {
		return "broad"
	}
	if len(s.APIs) == 1 && s.APIs[0] == "assist" {
		return "assist"
	}
	for _, a := range s.APIs {
		if a != "assist" {
			return "broad"
		}
	}
	return "unknown"
}

var assistOnly = func(prev mcpScope) mcpScope {
	return mcpScope{AllAPIs: false, APIs: []string{"assist"}, RequireAdmin: prev.RequireAdmin,
		ReadOnly: prev.ReadOnly, HasReadOnly: prev.HasReadOnly}
}

// errCannotNarrow: this Home Assistant version offers no way to limit the
// mcp_server entry to Assist.
var errCannotNarrow = errors.New("mcp_server entry cannot be narrowed to Assist")

type entity struct {
	ID, Name string
	Exposed  bool
	// from config/entity_registry/list ("" when the entity has no entry)
	Category   string // entity_category: "", "diagnostic" or "config"
	Platform   string // the integration that provides it
	InRegistry bool
	// from the device and area registries ("" when it has none)
	DeviceID, DeviceName string
	AreaID, AreaName     string // the device's room
	// Ungrouped: the device registry could not be read, so the entity's device is not known
	Ungrouped bool
}

type backupConfig struct {
	AutomaticConfigured bool
	HasPassword         bool // whether a password is set; never its value
	AgentIDs            []string
	Recurrence          string
	Time                string
	Days                []string
	RetentionCopies     *int
	RetentionDays       *int
}

type backupAgent struct{ ID, Name string }

// backupFiles is what backup/details says about where one backup lies.
type backupFiles map[string]backupFile

// backupFile is one backup at one location: its size in bytes and whether it
// is protected (encrypted).
type backupFile struct {
	Size      int64
	Protected bool
}

// backupUpdate is one backup/config/update. Agents and schedule are always
// sent; the rest only when set. Password must be dropped by the caller right
// after. Probed on 2026.11.2: omitted fields keep their value, password null
// removes the key, retention {copies,days} accepts nulls.
type backupUpdate struct {
	AgentIDs      []string
	Recurrence    string
	Time          *string // nil: send null (Home Assistant picks a time)
	Days          []string
	Password      string     // non-empty: set this key
	ClearPassword bool       // send password null (remove the key)
	Retention     *retention // nil: not sent
	Configured    *bool      // automatic_backups_configured; nil: not sent
}

// retention is backup retention; nil fields are sent as null.
type retention struct{ Copies, Days *int }

type backupResult struct {
	ID, Name     string
	WaitedOther  bool
	UsedSettings bool
}
