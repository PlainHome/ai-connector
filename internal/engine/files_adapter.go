package engine

import "github.com/plainhome/ai-connector/internal/assistants"

// realFiles calls internal/assistants.
type realFiles struct{}

func (realFiles) All(env assistants.Env) []assistants.Assistant { return assistants.All(env) }

func (f realFiles) Inspect(a assistants.Assistant) (entryInfo, error) { return f.InspectName(a, "") }

func (realFiles) Names(a assistants.Assistant) ([]string, error) { return assistants.Names(a) }

func (realFiles) InspectName(a assistants.Assistant, name string) (entryInfo, error) {
	info, err := assistants.InspectNamed(a, name)
	if err != nil {
		return entryInfo{}, err
	}
	return entryInfo{Present: info.Present, URL: info.URL, TokenFingerprint: info.TokenFingerprint}, nil
}

func (realFiles) Write(a assistants.Assistant, e assistants.Entry, o writeOptions) (writeResult, error) {
	r, err := assistants.Write(a, e, assistants.WriteOptions{Replace: o.Replace, KeepPrevious: o.KeepPrevious, Now: o.Now})
	return writeResult{Path: r.Path, BackupPath: r.BackupPath, Created: r.Created,
		CreatedContainer: r.CreatedContainer, PreviousPath: r.PreviousPath, TokenFingerprint: r.TokenFingerprint}, err
}

func (realFiles) Remove(a assistants.Assistant, o removeOptions) (removeResult, error) {
	r, err := assistants.RemoveWithResult(a, assistants.RemoveOptions{Name: o.Name, DropContainer: o.DropContainer, RestoreFrom: o.RestoreFrom, Now: o.Now})
	return removeResult{Changed: r.Changed, BackupPath: r.BackupPath}, err
}

func (realFiles) DeleteCopy(a assistants.Assistant, path string) error {
	return assistants.DeleteOwnCopy(a, path)
}
