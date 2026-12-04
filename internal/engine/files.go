package engine

import (
	"time"

	"github.com/plainhome/ai-connector/internal/assistants"
)

// configFiles is what the engine needs from internal/assistants, in the shape
// of that package's reviewed API (Inspect -> EntryInfo, Write/Remove with
// options). realFiles (files_adapter.go) is the only place that calls the
// package, so a change there touches one file.
type configFiles interface {
	All(env assistants.Env) []assistants.Assistant
	Inspect(a assistants.Assistant) (entryInfo, error)
	// InspectName is Inspect for the entry called name ("" = the plain name).
	InspectName(a assistants.Assistant, name string) (entryInfo, error)
	// Names lists the server names in a's settings file.
	Names(a assistants.Assistant) ([]string, error)
	Write(a assistants.Assistant, e assistants.Entry, o writeOptions) (writeResult, error)
	Remove(a assistants.Assistant, o removeOptions) (removeResult, error)
	// DeleteCopy deletes one dated copy this program made of a's file, after
	// the package's own checks (same folder, exact name, plain single-link
	// regular file, no symlink followed).
	DeleteCopy(a assistants.Assistant, path string) error
}

// entryInfo: whether a "homeassistant" entry is present and its URL. Never the token.
type entryInfo struct {
	Present          bool
	URL              string
	TokenFingerprint string // first 12 hex of SHA-256 of the bearer token in the file, "" if none
}

type writeOptions struct {
	Replace, KeepPrevious bool
	Now                   time.Time
}

type writeResult struct {
	Path, BackupPath string
	Created          bool
	CreatedContainer bool
	PreviousPath     string
	TokenFingerprint string
}

type removeOptions struct {
	Name          string // the entry to remove; "" = the plain name
	DropContainer bool
	RestoreFrom   string
	Now           time.Time
}

type removeResult struct {
	Changed    bool
	BackupPath string // the dated copy made before the removal
}
