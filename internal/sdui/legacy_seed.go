package sdui

import (
	"context"
	"errors"
	"fmt"
	"path"
	"strings"
)

var ErrNotLegacyOwner = errors.New("slot is not a list slot of this plugin")

func (a *Adapter) Seed(ctx context.Context, workspaceID, slot, owner, row string) (bool, error) {
	def, ok := a.legacy.bySlot[slot]
	if _, lists := a.legacy.details[slot]; !ok || !lists || def.Plugin != owner {
		return false, fmt.Errorf("%w: %q", ErrNotLegacyOwner, slot)
	}
	if !usableRow(row) {
		return false, fmt.Errorf("%w: row must be 1 to %d bytes", ErrScreenParams, maxRowBytes)
	}
	if a.kv == nil {
		return false, nil
	}
	u := a.unit(workspaceID, "")
	u.mu.Lock()
	defer u.mu.Unlock()
	if u.dropped {
		return false, nil
	}
	_, found, err := a.kv.Get(ctx, coreStorage, choiceKey(u.unitKey, slot))
	if err != nil || found {
		return false, err
	}
	return true, a.chooseLocked(ctx, u, 0, slot, row)
}

// DropMoved deletes the stored choices of slots that no route backs any more. A slot of a plugin that is not loaded stays.
func (a *Adapter) DropMoved(ctx context.Context, routes *Routes) error {
	if a.kv == nil {
		return nil
	}
	loaded := map[string]bool{}
	for _, def := range routes.List() {
		loaded[def.Plugin] = true
	}
	keys, err := a.kv.List(ctx, coreStorage, legacyPrefix)
	if err != nil {
		return err
	}
	var errs []error
	for _, key := range keys {
		slot := path.Base(key)
		plugin, _, _ := strings.Cut(slot, ".")
		if loaded[plugin] && !a.Backs(slot) {
			errs = append(errs, a.kv.Delete(ctx, coreStorage, key))
		}
	}
	return errors.Join(errs...)
}
