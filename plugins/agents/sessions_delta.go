package main

import (
	"context"
	"slices"
	"strings"

	"clubmate/plugins/internal/agentsapi"
)

const (
	runsKey = "#runs"
	dockKey = "#dock"

	closedGroupKey = "#closed/"
	ownKeyPrefix   = "#"
)

type sessionsPage struct {
	Sessions   []sessionInfo       `json:"sessions"`
	Removed    []string            `json:"removed"`
	Cursor     string              `json:"cursor"`
	Delta      bool                `json:"delta,omitempty"`
	Runs       []agentsapi.RunRow  `json:"runs,omitzero"`
	Dock       []agentsapi.DockRow `json:"dock,omitzero"`
	OlderCount int                 `json:"olderCount,omitempty"`

	ClosedGroups []agentsapi.ClosedGroup `json:"closedGroups,omitempty"`
	ClosedKeys   []string                `json:"closedKeys,omitzero"`
}

func closedWire(groups []closedGroup) []agentsapi.ClosedGroup {
	out := make([]agentsapi.ClosedGroup, 0, len(groups))
	for _, g := range groups {
		group := agentsapi.ClosedGroup{Key: g.Key, Kind: g.Kind, Label: g.Label, Count: g.Count}
		if g.Kind == closedBoard || g.Kind == closedJobs {
			for _, r := range g.Rows {
				group.Rows = append(group.Rows, agentsapi.ClosedRow{Key: r.Key, Label: r.Label, Count: r.Count, Graph: r.Graph, Changed: r.Changed})
			}
		}
		for _, r := range g.Runs {
			group.Runs = append(group.Runs, r.ID)
		}
		out = append(out, group)
	}
	return out
}

func setClosedRows(infos []sessionInfo, x closedIndex) {
	for i := range infos {
		if u := x.units[infos[i].ID]; u != nil && infos[i].Kind == "" {
			infos[i].ClosedRow, infos[i].ClosedLabel, infos[i].ClosedTime = u.Row, u.Label, u.Time
		}
	}
}

func (p *sessionsPage) withoutClosed() {
	p.ClosedGroups, p.ClosedKeys = nil, nil
	for i := range p.Sessions {
		p.Sessions[i].ClosedRow, p.Sessions[i].ClosedLabel, p.Sessions[i].ClosedTime = "", "", ""
	}
}

func (a *app) sessionsPage(ctx context.Context, workspaceID string, infos []sessionInfo, closed []agentsapi.ClosedGroup, st graphState, since string, lean, all bool) sessionsPage {
	items := make(map[string]any, len(infos)+len(closed)+2)
	for i := range infos {
		items[infos[i].ID] = &infos[i]
	}
	items[runsKey], items[dockKey] = st.runs, st.dock
	keys := make([]string, len(closed))
	for i, g := range closed {
		keys[i], items[closedGroupKey+g.Key] = g.Key, g
	}
	v, err := a.sessionRevs.Observe(ctx, sessionsTracker(workspaceID), items, since)
	logError("sessions delta", err)
	out := sessionsPage{Sessions: infos, Removed: []string{}, Cursor: v.Cursor, Runs: st.runs, Dock: st.dock, ClosedGroups: closed, ClosedKeys: keys}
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
	for _, id := range v.Removed {
		if !strings.HasPrefix(id, ownKeyPrefix) {
			out.Removed = append(out.Removed, id)
		}
	}
	out.ClosedGroups = slices.DeleteFunc(closed, func(g agentsapi.ClosedGroup) bool {
		_, found := slices.BinarySearch(v.Changed, closedGroupKey+g.Key)
		return !found
	})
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
