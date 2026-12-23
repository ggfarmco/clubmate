package main

import (
	"cmp"
	"fmt"
	"path"
	"slices"
	"strconv"
	"strings"
	"time"

	"clubmate/pkg/sdui"
	"clubmate/plugins/internal/agentsapi"
)

const (
	moreRowsID = groupPrefix + "more:"
	ownShown   = 10
	cardsShown = 25
	runsShown  = 10

	closedJobIcon = "clock"
)

type closedSide struct {
	groups []sideGroup
	hide   map[string]bool
}

type sideGroup struct {
	closedGroup
	open bool
	left int
	rows []sideRow
}

type sideRow struct {
	closedRow
	open bool
	left int
}

func sideOf(x closedIndex, collapsed map[string]bool, more map[string]int, selected string) closedSide {
	unfolded := func(key string) bool {
		folded, ok := collapsed[key]
		return ok && !folded
	}
	side := closedSide{hide: map[string]bool{}}
	for _, u := range x.units {
		for _, id := range u.IDs {
			side.hide[id] = u.Quiet
		}
	}
	pick := x.unitOf(selected)
	for _, g := range x.Groups {
		sg := sideGroup{closedGroup: g, open: unfolded(g.Key)}
		if !sg.open {
			side.groups = append(side.groups, sg)
			continue
		}
		rows := g.Rows
		if g.Kind == closedBoard {
			rows, sg.left = pageOf(rows, cardsShown+more[g.Key], func(r closedRow) bool { return pick != nil && r.Key == pick.Row })
		}
		for _, r := range rows {
			sr := sideRow{closedRow: r, open: r.Key == g.Key || unfolded(r.Key)}
			if sr.open {
				sr.Entries, sr.left = pageOf(r.Entries, r.first()+more[r.Key], func(e closedEntry) bool { return slices.Contains(e.Units, pick) })
				for _, e := range sr.Entries {
					for _, u := range e.Units {
						for _, id := range u.IDs {
							side.hide[id] = false
						}
					}
				}
			}
			sg.rows = append(sg.rows, sr)
		}
		side.groups = append(side.groups, sg)
	}
	return side
}

func (r closedRow) first() int {
	switch {
	case r.Rising:
		return len(r.Entries)
	case strings.HasPrefix(r.Key, jobRowPrefix):
		return runsShown
	}
	return ownShown
}

func pageOf[T any](all []T, n int, picked func(T) bool) ([]T, int) {
	if n >= len(all) {
		return all, 0
	}
	shown := all[:n:n]
	for _, one := range all[n:] {
		if picked(one) {
			shown = append(shown, one)
			break
		}
	}
	return shown, len(all) - len(shown)
}

type closedDraw struct {
	rows      map[string]sessionRow
	kids      map[string][]sessionRow
	collapsed map[string]bool
	oldest    map[string]time.Time
	now       time.Time
}

func (side closedSide) items(d closedDraw) []sdui.TreeItem {
	var out []sdui.TreeItem
	for _, g := range side.groups {
		var children []sdui.TreeItem
		for _, r := range g.rows {
			if r.Key == g.Key {
				children = append(children, d.entries(r)...)
				continue
			}
			row := groupItem(r.Key, r.Label, closedRowIcon(g.Kind, r.Graph), d.entries(r), r.open)
			row.Detail = strconv.Itoa(r.Count)
			children = append(children, withWaits(row, d.roots(r.closedRow), d.kids))
		}
		children = append(children, moreItem(g.Key, g.left)...)
		children = append(children, emptiedItems(g.Runs)...)
		group := groupItem(g.Key, g.Label, closedGroupIcon(g.Kind), children, g.open)
		group.Detail, group.Help = strconv.Itoa(g.Count), g.Help
		out = append(out, withWaits(group, d.roots(g.Rows...), d.kids))
	}
	return out
}

func emptiedItems(runs []agentsapi.RunRow) []sdui.TreeItem {
	out := make([]sdui.TreeItem, 0, len(runs))
	for _, r := range runs {
		out = append(out, sdui.TreeItem{ID: runPrefix + r.ID, Label: cmp.Or(r.Title, graphRun), Icon: graphIcon, Help: r.Detail, Faint: true, Open: openRun, Menu: runMenu(r)})
	}
	return out
}

func closedGroupIcon(kind string) string {
	switch kind {
	case closedOlder:
		return olderIcon
	case closedBoard:
		return boardIcon
	case closedJobs:
		return graphIcon
	}
	return statusIcons[statusClosed]
}

func closedRowIcon(kind string, graph bool) string {
	switch {
	case kind == closedBoard:
		return cardIcon
	case graph:
		return graphIcon
	}
	return closedJobIcon
}

func moreItem(key string, left int) []sdui.TreeItem {
	if left <= 0 {
		return nil
	}
	label := fmt.Sprintf(closedMore, left)
	if left > closedBatch {
		label = fmt.Sprintf(closedLeft, closedBatch, left)
	}
	return []sdui.TreeItem{{ID: moreRowsID + key, Label: label, Faint: true, Action: true}}
}

func (d closedDraw) entries(r sideRow) []sdui.TreeItem {
	if !r.open {
		return nil
	}
	var out []sdui.TreeItem
	for _, e := range r.Entries {
		if len(e.Units) > 1 {
			out = append(out, d.run(e))
			continue
		}
		u := e.Units[0]
		if row, ok := d.rows[u.Root.ID]; ok {
			item := d.item(row, u)
			item.Detail = cmp.Or(item.Detail, u.Time)
			if r.Rising {
				item.Truncate = "middle"
			}
			out = append(out, item)
		}
	}
	return append(out, moreItem(r.Key, r.left)...)
}

func (d closedDraw) roots(in ...closedRow) []sessionRow {
	var out []sessionRow
	for _, r := range in {
		for _, e := range r.Entries {
			out = append(out, d.units(e)...)
		}
	}
	return out
}

func (d closedDraw) units(e closedEntry) []sessionRow {
	var rows []sessionRow
	for _, u := range e.Units {
		if row, ok := d.rows[u.Root.ID]; ok {
			rows = append(rows, row)
		}
	}
	return rows
}

func (d closedDraw) run(e closedEntry) sdui.TreeItem {
	rows := d.units(e)
	id := runPrefix + e.ID
	folded, ok := d.collapsed[expandPrefix+id]
	run := sdui.TreeItem{ID: id, Label: e.Time, Icon: graphIcon, Detail: strconv.Itoa(len(e.Units)), HasChildren: true, Expanded: ok && !folded, Open: openRun, Help: runActivity(rows, d.now)}
	if len(rows) > 0 && rows[0].RunRow != nil {
		run.Help, run.Menu = rows[0].RunRow.Detail, runMenu(*rows[0].RunRow)
	}
	run = withWaits(run, rows, d.kids)
	if run.Expanded {
		for _, u := range e.Units {
			if row, ok := d.rows[u.Root.ID]; ok {
				run.Children = append(run.Children, d.item(row, u))
			}
		}
	}
	return run
}

func closedBranch(row sessionRow) string {
	return path.Base(cmp.Or(row.Rec.ClosedBranch, row.Branch, row.Rec.Worktree))
}

func (d closedDraw) item(row sessionRow, u *closedUnit) sdui.TreeItem {
	item := nestedItem(row, d.kids, d.collapsed, d.now, map[string]bool{}, d.oldest)
	item.Label, item.Badges = u.Label, nil
	item.Help = strings.Join(nonEmpty(cmp.Or(u.Root.Title, newSessionText), closedBranch(row), closedHelp(u.Root.CreatedAt, u.Root.UpdatedAt, d.now), row.AgentWords), "\n")
	return item
}
