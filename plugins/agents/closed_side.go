package main

import (
	"cmp"
	"path"
)

func closedBranch(row sessionRow) string {
	return path.Base(cmp.Or(row.Rec.ClosedBranch, row.Branch, row.Rec.Worktree))
}
