package engine

import (
	"context"
	"errors"

	"github.com/plainhome/ai-connector/internal/ha"
)

// readRetry wraps a session: calls that change nothing are retried ONCE when
// the connection dropped (lostError); calls that change something are passed
// through untouched and never retried (they may have taken effect).
type readRetry struct{ homeAssistant }

func withReadRetry(s homeAssistant) homeAssistant {
	if _, ok := s.(readRetry); ok || s == nil {
		return s
	}
	return readRetry{s}
}

func lost(err error) bool {
	var le *lostError
	return errors.As(err, &le)
}

func retry1[T any](f func() (T, error)) (T, error) {
	v, err := f()
	if lost(err) {
		return f()
	}
	return v, err
}

func (r readRetry) Facts(ctx context.Context) (ha.Facts, error) {
	return retry1(func() (ha.Facts, error) { return r.homeAssistant.Facts(ctx) })
}

func (r readRetry) ListTokens(ctx context.Context) ([]tokenInfo, error) {
	return retry1(func() ([]tokenInfo, error) { return r.homeAssistant.ListTokens(ctx) })
}

func (r readRetry) McpEntries(ctx context.Context) ([]string, error) {
	return retry1(func() ([]string, error) { return r.homeAssistant.McpEntries(ctx) })
}

func (r readRetry) ReadMcpScope(ctx context.Context, id string) (mcpScope, error) {
	return retry1(func() (mcpScope, error) { return r.homeAssistant.ReadMcpScope(ctx, id) })
}

func (r readRetry) Entities(ctx context.Context) ([]entity, error) {
	return retry1(func() ([]entity, error) { return r.homeAssistant.Entities(ctx) })
}

func (r readRetry) BackupConfig(ctx context.Context) (backupConfig, error) {
	return retry1(func() (backupConfig, error) { return r.homeAssistant.BackupConfig(ctx) })
}

func (r readRetry) BackupAgents(ctx context.Context) ([]backupAgent, error) {
	return retry1(func() ([]backupAgent, error) { return r.homeAssistant.BackupAgents(ctx) })
}

func (r readRetry) AddonInStore(ctx context.Context, slug string) (bool, error) {
	return retry1(func() (bool, error) { return r.homeAssistant.AddonInStore(ctx, slug) })
}

func (r readRetry) AddonInfo(ctx context.Context, slug string) (addonInfo, error) {
	return retry1(func() (addonInfo, error) { return r.homeAssistant.AddonInfo(ctx, slug) })
}

func (r readRetry) AddonPorts(ctx context.Context) ([]addonPorts, error) {
	return retry1(func() ([]addonPorts, error) { return r.homeAssistant.AddonPorts(ctx) })
}
