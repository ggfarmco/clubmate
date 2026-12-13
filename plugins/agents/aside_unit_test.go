package main

import (
	"strconv"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/pkg/sdui"
)

func TestAsideNotRestricted(t *testing.T) {
	t.Parallel()
	assert.False(t, record{Aside: &asideInfo{}, DisallowedTools: asideDenied}.restricted())
}

func asideRows(n int) []sessionRow {
	at := time.Date(2026, 11, 16, 12, 0, 0, 0, time.UTC)
	parent := record{ID: "p", Worktree: "/w", Title: "Parent", Status: statusDone, CreatedAt: at}
	rows := []sessionRow{{Rec: &parent}, {Rec: &record{ID: "c", Worktree: "/w", Title: "Child", Status: statusDone, ParentSession: "p", CreatedAt: at.Add(time.Minute)}}}
	for i := range n {
		an := asideAnchor{Option: "Option " + strconv.Itoa(i)}
		rows = append(rows, sessionRow{Rec: &record{ID: "a" + strconv.Itoa(i), Worktree: "/w", Title: asideLabel(an), Status: statusIdle, ParentSession: "p", Aside: &asideInfo{Anchor: an}, CreatedAt: at.Add(time.Duration(2+i) * time.Minute)}})
	}
	return rows
}

func treeItems(t *testing.T, rows []sessionRow, collapsed map[string]bool) []sdui.TreeItem {
	t.Helper()
	view := sidebarView(rows, "", collapsed, time.Now(), "/w", nil, sidebarSearch{}, 0, sidebarPlus{}, nil)
	items, ok := view.Children[len(view.Children)-1].Props["items"].([]sdui.TreeItem)
	require.True(t, ok)
	return items
}
