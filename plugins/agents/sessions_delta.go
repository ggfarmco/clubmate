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

	ownKeyPrefix = "#"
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

func setClosedRows(infos []sessionInfo, x closedIndex) {
	for i := range infos {
		if u := x.units[infos[i].ID]; u != nil && infos[i].Kind == "" {
			infos[i].ClosedRow, infos[i].ClosedLabel, infos[i].ClosedTime = u.Row, u.Label, u.Time
		}
	}
}

func (p *sessionsPage) withoutClosed() {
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

func (a *app) sessionsPage(ctx context.Context, tracker string, infos []sessionInfo, older []olderMark, st graphState, since string, lean, all bool) sessionsPage {
	items := make(map[string]any, len(infos)+len(older)+2)
	for i := range infos {
		items[infos[i].ID] = &infos[i]
	}
	for _, mark := range older {
		items[mark.ID] = mark
	}
	items[runsKey], items[dockKey] = st.runs, st.dock
	v, err := a.sessionRevs.Observe(ctx, tracker, items, since)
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

// sessionsTracker gives guests a line of changes of their own, since their list has no rows that wait for the owner.
func sessionsTracker(workspaceID string, guest bool) string {
	if guest {
		return "sessions/guest/" + workspaceID
	}
	return "sessions/" + workspaceID
}
