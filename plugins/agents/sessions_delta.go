package main

import (
	"context"
	"maps"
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
	Groups       []agentsapi.ListGroup   `json:"groups,omitzero"`
}

type listTree struct {
	roots []sessionRow
	kids  map[string][]sessionRow
}

func (t listTree) setRuns(runs []agentsapi.RunRow) {
	steps := map[string][]sessionRow{}
	for _, rows := range t.all() {
		for _, row := range rows {
			if run := runID(*row.Rec); run != "" {
				steps[run] = append(steps[run], row)
			}
		}
	}
	byRun := runsByID(runs)
	for i := range t.roots {
		t.roots[i].RunRow = byRun[runID(*t.roots[i].Rec)]
	}
	for i := range runs {
		n := waitsIn(steps[runs[i].ID], t.kids)
		runs[i].Needs, runs[i].Words = n, needsWords(n)
	}
}

func (t listTree) all() [][]sessionRow {
	return append(slices.Collect(maps.Values(t.kids)), t.roots)
}

func (t listTree) groups(infos []sessionInfo) []agentsapi.ListGroup {
	at := infoIndex(infos)
	rows := map[agentsapi.ListGroup][]sessionRow{}
	for _, row := range t.roots {
		if row.Rec.closed() || row.Rec.restricted() {
			continue
		}
		info := infos[at[row.Rec.ID]]
		row.pausedAs(info)
		key, fold := row.listGroup()
		switch fold {
		case pausedKey:
		case runsGroupKey:
			key = runsListGroup
		default:
			key = info.ListGroupKey
		}
		g := agentsapi.ListGroup{Key: key, Fold: fold}
		rows[g] = append(rows[g], row)
	}
	out := make([]agentsapi.ListGroup, 0, len(rows))
	for g, in := range rows {
		g.Needs = waitsIn(in, t.kids)
		g.Words = needsWords(g.Needs)
		out = append(out, g)
	}
	slices.SortFunc(out, func(x, y agentsapi.ListGroup) int { return strings.Compare(x.Key, y.Key) })
	return out
}

func (t listTree) closedWire(groups []closedGroup) []agentsapi.ClosedGroup {
	draw := closedDraw{rows: make(map[string]sessionRow, len(t.roots))}
	for _, row := range t.roots {
		draw.rows[row.Rec.ID] = row
	}
	out := make([]agentsapi.ClosedGroup, 0, len(groups))
	for _, g := range groups {
		group := agentsapi.ClosedGroup{Key: g.Key, Kind: g.Kind, Label: g.Label, Count: g.Count, Needs: waitsIn(draw.roots(g.Rows...), t.kids)}
		group.Words = needsWords(group.Needs)
		if g.Kind == closedBoard || g.Kind == closedJobs {
			for _, r := range g.Rows {
				row := agentsapi.ClosedRow{Key: r.Key, Label: r.Label, Count: r.Count, Graph: r.Graph, Changed: r.Changed, Needs: waitsIn(draw.roots(r), t.kids)}
				row.Words = needsWords(row.Needs)
				group.Rows = append(group.Rows, row)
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

type olderMark struct {
	ID           string `json:"-"`
	Record       uint64 `json:"record"`
	CannotResume bool   `json:"cannotResume"`
}

func (a *app) olderMarks(workspaceID string, recs []*record, x closedIndex) []olderMark {
	old := make([]*record, 0, len(x.Older))
	for _, rec := range recs {
		if _, ok := x.Older[rec.ID]; ok {
			old = append(old, rec)
		}
	}
	marks := make([]olderMark, len(old))
	for i, sum := range a.roster.sums(workspaceID, old) {
		marks[i] = olderMark{ID: old[i].ID, Record: sum}
	}
	a.uiMu.Lock()
	defer a.uiMu.Unlock()
	for i, rec := range old {
		_, marks[i].CannotResume = a.recoveryLocked(*rec)
	}
	return marks
}

func (a *app) sessionsPage(ctx context.Context, workspaceID string, infos []sessionInfo, older []olderMark, closed []agentsapi.ClosedGroup, st graphState, since string, lean, all bool) sessionsPage {
	items := make(map[string]any, len(infos)+len(older)+len(closed)+2)
	for i := range infos {
		items[infos[i].ID] = &infos[i]
	}
	for _, mark := range older {
		items[mark.ID] = mark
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
		return !found || info.Older && !all
	})
	for _, mark := range older {
		if _, found := slices.BinarySearch(v.Changed, mark.ID); found && !all {
			out.Removed = append(out.Removed, mark.ID)
		}
	}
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
