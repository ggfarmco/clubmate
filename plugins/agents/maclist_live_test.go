package main

import (
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"clubmate/pkg/contract"
	"clubmate/pkg/sdui"
)

func TestHistoryWithMenusFitsOneLiveTree(t *testing.T) {
	const size = 3770
	now := time.Now()
	recs := make([]*record, 0, size)
	rows := make([]sessionRow, 0, size)
	for i := range size {
		r := &record{}
		r.ID, r.Workspace, r.Status = fmt.Sprintf("agt_%016x", i), "workspace", statusClosed
		r.CreatedAt, r.UpdatedAt = now.Add(-time.Hour), now
		recs = append(recs, r)
		rows = append(rows, sessionRow{Rec: r, Menu: &objectFacts{Rec: *r}})
	}
	c := indexClosed(closedFacts{Recs: recs, Now: now, Cutoff: now.Add(-72 * time.Hour)})
	roots, kids := sidebarTree(rows)
	d := newMacDraw(rows, roots, kids, nil, sidebarPlus{index: macIndexOf(recs, c, nil), label: spaceFolders{}.label})
	d.now = now
	tree := d.completeTree(rows, nil, nil)
	menus := tree.Props["historyMenus"].([]historyMenu)
	require.Len(t, menus, 1)
	require.Len(t, menus[0].Items, size)
	require.NotEmpty(t, menus[0].Menu)
	_, err := sdui.CompileScreen(sdui.Screen{Tree: sdui.VStack(tree)}, nil, nil)
	require.NoError(t, err)
}

func TestViewedSessionsCombineWindows(t *testing.T) {
	shown := viewedSessions([]contract.ClientScreen{
		{Device: "mac", Route: routeSession, Params: sdui.Params{"session": "a"}},
		{Device: "phone", Route: routeNew, Params: sdui.Params{"from": "b"}},
		{Device: "mac", Route: routeAside, Params: sdui.Params{"session": "a", "aside": "c"}},
	})
	require.Equal(t, map[string]bool{"a": true, "b": true, "c": true}, shown)
}

func TestQuestionAndAnswerKeepTheirTouchGlyphs(t *testing.T) {
	rec := &record{}
	rec.ID, rec.Title, rec.Status = "beta", "Beta", statusWaiting
	row := sessionRow{Rec: rec}
	d := macDraw{rows: map[string]sessionRow{rec.ID: row}, now: time.Now()}
	item, _, ok := d.asker(inboxAsk{ID: rec.ID, Words: "How many workers?"})
	require.True(t, ok)
	require.Equal(t, "How many workers?", item.Second)
	require.Equal(t, "exclamationmark.circle", item.TouchIcon)
	require.Empty(t, item.Icon)
	rec.Status = statusDone
	item = d.nested(row)
	require.Equal(t, "checkmark.circle", item.TouchIcon)
	require.Empty(t, item.Second)
}

func TestPhoneOlderLoadsOnlyWhenOpened(t *testing.T) {
	now := time.Now()
	r := &record{}
	r.ID, r.Workspace, r.Status = "agt_1234567890abcdef", "workspace", statusClosed
	r.CreatedAt, r.UpdatedAt = now.Add(-100*time.Hour), now.Add(-90*time.Hour)
	recs := []*record{r}
	rows := []sessionRow{{Rec: r, Menu: &objectFacts{Rec: *r}}}
	c := indexClosed(closedFacts{Recs: recs, Now: now, Cutoff: now.Add(-72 * time.Hour)})
	roots, kids := sidebarTree(rows)
	d := newMacDraw(rows, roots, kids, nil, sidebarPlus{index: macIndexOf(recs, c, nil), label: spaceFolders{}.label})
	d.now = now
	for _, key := range []string{"summary", "older", "summary"} {
		d.history = key
		tree := d.completeTree(rows, nil, nil)
		groups := tree.Props["phoneGroups"].([]phoneGroup)
		older := groups[len(groups)-1]
		require.Equal(t, 1, older.Count)
		if key == "older" {
			require.Equal(t, []string{r.ID}, older.Rows)
		} else {
			require.Empty(t, older.Rows)
			require.Empty(t, tree.Props["items"])
		}
	}
}
