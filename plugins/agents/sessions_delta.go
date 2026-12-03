package main

import (
	"context"
	"slices"

	"clubmate/plugins/internal/agentsapi"
)

const (
	runsKey = "#runs"
	dockKey = "#dock"
)

type sessionsPage struct {
	Sessions   []sessionInfo       `json:"sessions"`
	Removed    []string            `json:"removed"`
	Cursor     string              `json:"cursor"`
	Delta      bool                `json:"delta,omitempty"`
	Runs       []agentsapi.RunRow  `json:"runs,omitzero"`
	Dock       []agentsapi.DockRow `json:"dock,omitzero"`
	OlderCount int                 `json:"olderCount,omitempty"`
}

func (a *app) sessionsPage(ctx context.Context, workspaceID string, infos []sessionInfo, st graphState, since string, lean, all bool) sessionsPage {
	items := make(map[string]any, len(infos)+2)
	for i := range infos {
		items[infos[i].ID] = &infos[i]
	}
	items[runsKey], items[dockKey] = st.runs, st.dock
	v, err := a.sessionRevs.Observe(ctx, sessionsTracker(workspaceID), items, since)
	logError("sessions delta", err)
	out := sessionsPage{Sessions: infos, Removed: []string{}, Cursor: v.Cursor, Runs: st.runs, Dock: st.dock}
	if v.Full {
		if !all {
			out.Sessions = slices.DeleteFunc(infos, func(info sessionInfo) bool { return info.Older })
		}
		return out
	}
	out.Delta = true
	out.Sessions = slices.DeleteFunc(infos, func(info sessionInfo) bool {
		_, found := slices.BinarySearch(v.Changed, info.ID)
		if found && info.Older && !all {
			out.Removed = append(out.Removed, info.ID)
			return true
		}
		return !found
	})
	out.Removed = append(out.Removed, v.Removed...)
	if !lean {
		return out
	}
	if _, found := slices.BinarySearch(v.Changed, runsKey); !found {
		out.Runs = nil
	}
	if _, found := slices.BinarySearch(v.Changed, dockKey); !found {
		out.Dock = nil
	}
	return out
}

func sessionsTracker(workspaceID string) string {
	return "sessions/" + workspaceID
}
