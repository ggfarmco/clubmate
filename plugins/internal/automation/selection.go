package automation

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"clubmate/pkg/pluginsdk"
)

func SelectedKey(workspace string) string {
	return "selected/" + workspace
}

func OpenKey(action, workspace string) string {
	return action + "/" + workspace
}

func ReadOpen(ctx context.Context, h *pluginsdk.Host, workspace, id string) (Open, error) {
	var open Open
	for _, o := range []struct {
		action string
		on     *bool
	}{{ActJSON, &open.JSON}, {ActEdit, &open.Edit}, {ActRunJSON, &open.RunJSON}} {
		var current string
		if _, err := h.StorageGet(ctx, OpenKey(o.action, workspace), &current); err != nil {
			return Open{}, err
		}
		*o.on = id != "" && current == id
	}
	return open, nil
}

func IsToggle(action string) bool {
	return action == ActJSON || action == ActEdit || action == ActRunJSON
}

func Close(ctx context.Context, h *pluginsdk.Host, action, workspace string) (bool, error) {
	var current string
	if found, err := h.StorageGet(ctx, OpenKey(action, workspace), &current); err != nil || !found {
		return false, err
	}
	return true, h.StorageDelete(ctx, OpenKey(action, workspace))
}

func CloseFor(ctx context.Context, h *pluginsdk.Host, action, workspace, id string) (bool, error) {
	var current string
	found, err := h.StorageGet(ctx, OpenKey(action, workspace), &current)
	if err != nil || !found || current != id {
		return false, err
	}
	return true, h.StorageDelete(ctx, OpenKey(action, workspace))
}

func Show(ctx context.Context, h *pluginsdk.Host, action, workspace, id string) error {
	return h.StorageSet(ctx, OpenKey(action, workspace), id)
}

func Toggle(ctx context.Context, h *pluginsdk.Host, action, workspace, id string) error {
	var current string
	if _, err := h.StorageGet(ctx, OpenKey(action, workspace), &current); err != nil {
		return err
	}
	if current == id {
		return h.StorageDelete(ctx, OpenKey(action, workspace))
	}
	return h.StorageSet(ctx, OpenKey(action, workspace), id)
}

func Selection[P Entry[P]](ctx context.Context, h *pluginsdk.Host, workspace string, items []P) (P, string, error) {
	var current P
	var selected string
	if _, err := h.StorageGet(ctx, SelectedKey(workspace), &selected); err != nil {
		return current, "", err
	}
	if resolved := resolve(items, selected); resolved != selected {
		if err := persist(ctx, h, workspace, resolved); err != nil {
			return current, "", err
		}
		selected = resolved
	}
	if i := slices.IndexFunc(items, func(p P) bool { return p.Action().ID == selected }); i >= 0 {
		current = items[i]
	}
	return current, selected, nil
}

func resolve[P Entry[P]](items []P, selected string) string {
	if slices.ContainsFunc(items, func(p P) bool { return p.Action().ID == selected }) {
		return selected
	}
	if len(items) > 0 {
		return items[0].Action().ID
	}
	return ""
}

func persist(ctx context.Context, h *pluginsdk.Host, workspace, id string) error {
	if id == "" {
		return h.StorageDelete(ctx, SelectedKey(workspace))
	}
	return h.StorageSet(ctx, SelectedKey(workspace), id)
}

type legacySeed struct {
	WorkspaceID string `json:"workspaceId"`
	Slot        string `json:"slot"`
	Row         string `json:"row"`
}

func MoveSelections(ctx context.Context, h *pluginsdk.Host, slot string) error {
	keys, err := h.StorageList(ctx, SelectedKey(""))
	if err != nil || len(keys) == 0 {
		return err
	}
	workspaces, err := h.ListWorkspaces(ctx)
	if err != nil {
		return err
	}
	for _, key := range keys {
		var row string
		if _, err := h.StorageGet(ctx, key, &row); err != nil {
			return err
		}
		workspace := strings.TrimPrefix(key, SelectedKey(""))
		live := slices.ContainsFunc(workspaces, func(w pluginsdk.Workspace) bool { return w.ID == workspace })
		if row != "" && live {
			seed := legacySeed{WorkspaceID: workspace, Slot: slot, Row: row}
			if err := h.Call(ctx, "ui.legacy.seed", seed, nil); err != nil {
				return fmt.Errorf("move the selection of %s: %w", seed.WorkspaceID, err)
			}
		}
		if err := h.StorageDelete(ctx, key); err != nil {
			return err
		}
	}
	return nil
}
