package dossier

import (
	"context"
	"fmt"
)

// Files is the stored list of the files that the card changed when it landed. LoadFiles reads it first.
func (m *Module) Files(ws, card string) (FileList, bool) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	l := m.files[filesKey(ws, card)]
	return l.clone(), l.Commit != ""
}

// LoadFiles reads the record of one card once. A card with no record is remembered too.
func (m *Module) LoadFiles(ctx context.Context, ws, card string) error {
	key := filesKey(ws, card)
	m.mu.RLock()
	_, known := m.files[key]
	m.mu.RUnlock()
	if known {
		return nil
	}
	var l FileList
	if _, err := m.storage.StorageGet(ctx, key, &l); err != nil {
		return fmt.Errorf("read %s: %w", key, err)
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, known := m.files[key]; !known {
		m.files[key] = l
	}
	return nil
}

func (m *Module) KeepFiles(ctx context.Context, ws, card string, l FileList) error {
	if card == "" {
		return errNoCard
	}
	defer m.lock(ws, card)()
	l = l.clone().capped()
	if err := m.storage.StorageSet(ctx, filesKey(ws, card), l); err != nil {
		return fmt.Errorf("store the changed files: %w", err)
	}
	m.mu.Lock()
	m.files[filesKey(ws, card)] = l
	m.mu.Unlock()
	return nil
}

func filesKey(ws, card string) string {
	return "files/" + ws + "/" + card
}
