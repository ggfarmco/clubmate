package sdui

import (
	"context"
	"errors"
	"fmt"
)

var ErrNotLegacyOwner = errors.New("slot is not a list slot of this plugin")

func (a *Adapter) Seed(ctx context.Context, workspaceID, slot, owner, row string) (bool, error) {
	def, ok := a.legacy.bySlot[slot]
	if _, lists := a.legacy.details[slot]; !ok || !lists || def.Plugin != owner {
		return false, fmt.Errorf("%w: %q", ErrNotLegacyOwner, slot)
	}
	if !usableRow(row) {
		return false, fmt.Errorf("%w: row must be 1 to %d bytes", ErrScreenParams, maxParamBytes)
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
