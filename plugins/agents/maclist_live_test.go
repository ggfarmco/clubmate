package main

import (
	"encoding/json"
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"clubmate/pkg/contract"
	"clubmate/pkg/sdui"
	"clubmate/plugins/agents/graphs"
	"clubmate/plugins/internal/agentsapi"
)

// The whole list of 10,000 sessions did not fit one screen. The base and each part must, also when a part has grown to its limit.
func TestListPartsFitOneScreen(t *testing.T) {
	const size = 10_000
	now := time.Now()
	recs := make([]*record, 0, size)
	for i := range size {
		r := &record{}
		r.ID, r.Workspace, r.Status, r.Title = fmt.Sprintf("agt_%016x", i), "workspace", statusClosed, fmt.Sprintf("Session about a subject %d", i)
		r.CreatedAt, r.UpdatedAt = now.Add(-time.Duration(i)*time.Minute), now.Add(-time.Duration(i)*time.Minute)
		switch i % 4 {
		case 0:
			r.CronJob = "job_1"
		case 1:
			r.Card = &agentsapi.Card{ID: fmt.Sprintf("fc_%d", i/8), Board: "fb_1", BoardTitle: "Board", Title: "Card", Number: i / 8, Step: "Developer"}
		case 2:
			r.ParentSession = "agt_0000000000000003"
		}
		if i < 40 {
			r.Status = statusDone
		}
		recs = append(recs, r)
	}
	x := (&listIndexes{}).of("workspace", "", recs, nil, func(string, []*record, []graphs.RunSnapshot) closedIndex {
		return indexClosed(closedFacts{Recs: recs, Now: now, Cutoff: now.Add(-72 * time.Hour)})
	})
	draw := func(key, count string) sdui.Node {
		part, ok := partOf(key, count)
		require.True(t, ok, key)
		p, ok := x.pick(part, nil)
		require.True(t, ok, key)
		var rows []sessionRow
		for _, rec := range recs {
			if p.rows[rec.ID] {
				rows = append(rows, sessionRow{Rec: rec, Menu: &objectFacts{Rec: *rec}})
			}
		}
		d := newMacDraw(x, p, rows, nil, sidebarPlus{label: spaceFolders{}.label})
		d.now = now
		return d.tree(nil, nil)
	}
	seen := map[string]bool{"": true}
	keys := []string{""}
	add := func(key string) {
		if key != "" && !seen[key] {
			seen[key], keys = true, append(keys, key)
		}
	}
	for len(keys) > 0 {
		key := keys[0]
		keys = keys[1:]
		tree := draw(key, "100")
		body, err := json.Marshal(tree)
		require.NoError(t, err)
		require.Less(t, len(body), 256<<10, key)
		require.Less(t, treeWeight(tree), 2000, key)
		var visit func([]sdui.TreeItem)
		visit = func(items []sdui.TreeItem) {
			for _, item := range items {
				add(item.Part)
				visit(item.Children)
			}
		}
		visit(tree.Props["items"].([]sdui.TreeItem))
		groups, _ := tree.Props["phoneGroups"].([]phoneGroup)
		for _, g := range groups {
			add(g.Part)
			for _, s := range g.Sources {
				add(s.Part)
			}
		}
		if key != "" {
			_, err = sdui.CompileScreen(sdui.Screen{Tree: sdui.VStack(draw(key, "1000"))}, nil, nil)
			require.NoError(t, err, key)
		}
	}
	require.Empty(t, slices.DeleteFunc([]string{"list:closed", "list:older", "list:cards", "under:agt_0000000000000003", "past:cron:job_1", "phone:older", "phone:src:cron:job_1", "board:fb_1"}, func(key string) bool { return seen[key] }))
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
	d := macDraw{index: &listIndex{}, rows: map[string]sessionRow{rec.ID: row}, now: time.Now()}
	item, _, _, ok := d.asker(inboxAsk{ID: rec.ID, Words: "How many workers?"})
	require.True(t, ok)
	require.Equal(t, "How many workers?", item.Second)
	require.Equal(t, "exclamationmark.circle", item.TouchIcon)
	require.Empty(t, item.Icon)
	rec.Status = statusDone
	item = d.nested(row)
	require.Equal(t, "checkmark.circle", item.TouchIcon)
	require.Empty(t, item.Second)
}
