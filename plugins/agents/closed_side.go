package main

import (
	"cmp"
	"fmt"
	"path"

	"clubmate/pkg/sdui"
)

const (
	moreRowsID = groupPrefix + "more:"
	ownShown   = 10
	cardsShown = 25
	runsShown  = 10
)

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
	rows map[string]sessionRow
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

func closedBranch(row sessionRow) string {
	return path.Base(cmp.Or(row.Rec.ClosedBranch, row.Branch, row.Rec.Worktree))
}
