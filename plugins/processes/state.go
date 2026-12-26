package main

import (
	"context"
	"maps"
	"slices"
	"strings"

	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/sdui"
)

const autoKillPrefix = "autokill/"

var oldPrefixes = []string{"selected/", "sort/", "options/"}

type screenKey struct {
	workspace, route, params string
}

func keyOf(r pluginsdk.ScreenRequest) screenKey {
	return screenKey{workspace: r.WorkspaceID, route: r.Route, params: sdui.ParamsKey(r.Params)}
}

func (a *app) shows(r pluginsdk.ScreenRequest, depth int) int {
	a.mu.Lock()
	defer a.mu.Unlock()
	key := keyOf(r)
	a.screens[key] = max(a.screens[key], depth)
	return a.screens[key]
}

func (a *app) closed(ctx context.Context, h *pluginsdk.Host, r pluginsdk.ScreenRequest) {
	a.mu.Lock()
	delete(a.screens, keyOf(r))
	a.mu.Unlock()
	logError("draw "+r.Route, h.Invalidate(ctx, r.WorkspaceID, r.Route, r.Params))
}

func (a *app) looked() (present, shown []string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	open := map[string]bool{}
	for key := range a.screens {
		open[key.workspace] = true
	}
	return slices.Sorted(maps.Keys(a.present)), slices.Sorted(maps.Keys(open))
}

func (a *app) setPresent(id string, on bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if on {
		a.present[id] = true
	} else {
		delete(a.present, id)
	}
}

func (a *app) loadAutoKill(ctx context.Context, h *pluginsdk.Host) error {
	a.autoMu.Lock()
	defer a.autoMu.Unlock()
	keys, err := h.StorageList(ctx, autoKillPrefix)
	if err != nil {
		return err
	}
	for _, key := range keys {
		id := strings.TrimPrefix(key, autoKillPrefix)
		if _, err := h.GetWorkspace(ctx, id); err == nil {
			a.mu.Lock()
			a.auto[id] = true
			a.mu.Unlock()
		}
	}
	return nil
}

func (a *app) setAutoKill(ctx context.Context, h *pluginsdk.Host, workspaceID string, on bool) error {
	a.autoMu.Lock()
	defer a.autoMu.Unlock()
	key := autoKillPrefix + workspaceID
	var err error
	if on {
		err = h.StorageSet(ctx, key, true)
	} else {
		err = h.StorageDelete(ctx, key)
	}
	if err != nil {
		return err
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if on {
		a.auto[workspaceID] = true
	} else {
		delete(a.auto, workspaceID)
	}
	return nil
}

func (a *app) autoKills(workspaceID string) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.auto[workspaceID]
}

func (a *app) autoKilled() []string {
	a.mu.Lock()
	defer a.mu.Unlock()
	return slices.Sorted(maps.Keys(a.auto))
}

func (a *app) drop(ctx context.Context, h *pluginsdk.Host, id string) {
	a.setPresent(id, false)
	logError("drop "+id, a.setAutoKill(ctx, h, id, false))
}
