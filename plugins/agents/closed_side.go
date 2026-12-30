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

func closedBranch(row sessionRow) string {
	return path.Base(cmp.Or(row.Rec.ClosedBranch, row.Branch, row.Rec.Worktree))
}
