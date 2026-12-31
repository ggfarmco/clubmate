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

// sessionsTrackers are the lines of changes of a workspace: what one reader does not see gives no change to that reader.
func sessionsTrackers(workspaceID string) []string {
	return []string{sessionsTracker(workspaceID, rowSkip{}), sessionsTracker(workspaceID, rowSkip{guest: true}), sessionsTracker(workspaceID, rowSkip{owner: true})}
}

func sessionsTracker(workspaceID string, reader rowSkip) string {
	switch {
	case reader.guest:
		return "sessions/guest/" + workspaceID
	case reader.owner:
		return "sessions/owner/" + workspaceID
	}
	return "sessions/" + workspaceID
}
