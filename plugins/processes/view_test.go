package main

import (
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	internalsdui "clubmate/internal/sdui"
	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/sdui"
)

func TestCoreGroupFirstAndReadOnly(t *testing.T) {
	groups := []group{{ID: "ses_a", Title: "Terminal 1", Owner: "terminals"}, coreGroup("w")}
	nodes := []pluginsdk.ProcessNode{
		{Process: pluginsdk.ProcessInfo{PID: 10, Comm: "zsh"}, SessionID: "ses_a"},
		{Process: pluginsdk.ProcessInfo{PID: 316, Comm: "clubmate-core"}, SessionID: coreID},
		{Process: pluginsdk.ProcessInfo{PID: 324, PPID: 316, Comm: "cm-plugin-agents"}, SessionID: coreID},
	}
	view, _ := mainView(viewModel{nodes: nodes, groups: groups, selected: 324, sort: defaultSort, scope: "All", hist: newHistory()})
	require.NoError(t, internalsdui.Validate(view))
	rows := view.Children[2].Children[0].Props["rows"].([]sdui.TableRow)
	assert.Equal(t, "g:core", rows[0].ID)
	assert.False(t, rows[1].Expanded)
	assert.Len(t, rows, 4)
	strip := view.Children[len(view.Children)-1]
	assert.Equal(t, true, strip.Children[3].Props["disabled"])
	assert.Equal(t, true, strip.Children[2].Props["disabled"])
}

func TestFilterKeepsAncestorsAndMatchesGroupTitles(t *testing.T) {
	groups := []group{{ID: "ses_a", Title: "Terminal 1", Owner: "terminals"}, {ID: "root_c", Title: "Claude · clubmate", Owner: "agents"}}
	nodes := []pluginsdk.ProcessNode{
		{Process: pluginsdk.ProcessInfo{PID: 10, Comm: "zsh"}, SessionID: "ses_a"},
		{Process: pluginsdk.ProcessInfo{PID: 11, PPID: 10, Comm: "make"}, SessionID: "ses_a"},
		{Process: pluginsdk.ProcessInfo{PID: 12, PPID: 11, Comm: "go", Args: []string{"go", "test"}}, SessionID: "ses_a"},
		{Process: pluginsdk.ProcessInfo{PID: 13, PPID: 10, Comm: "vim"}, SessionID: "ses_a"},
		{Process: pluginsdk.ProcessInfo{PID: 30, Comm: "node"}, SessionID: "root_c"},
	}
	pids := func(query string) []int {
		var out []int
		for _, n := range filterNodes(nodes, groups, query) {
			out = append(out, n.Process.PID)
		}
		return out
	}
	assert.Equal(t, []int{10, 11, 12}, pids(" GO TEST "))
	assert.Equal(t, []int{30}, pids("claude"))

	view, _ := mainView(viewModel{nodes: nodes, groups: groups, filter: "nothing", selected: 30, sort: defaultSort, scope: "All", hist: newHistory()})
	assert.Equal(t, "no-match", view.Children[2].ID)
	assert.NotEqual(t, "action-strip", view.Children[len(view.Children)-1].ID)
}

func TestCoreMembersSkipSessionHostsAndTrackedTrees(t *testing.T) {
	procs := []pluginsdk.ProcessInfo{
		{PID: 1, Comm: "launchd"},
		{PID: 316, PPID: 1, Comm: "clubmate-core"},
		{PID: 324, PPID: 316, Comm: "cm-plugin-agents"},
		{PID: 400, PPID: 324, Comm: "claude"},
		{PID: 401, PPID: 400, Comm: "node"},
		{PID: 500, PPID: 316, Comm: sessionHostComm},
		{PID: 501, PPID: 500, Comm: "zsh"},
		{PID: 600, PPID: 1, Comm: "Finder"},
	}
	var got []int
	for _, p := range coreMembers(procs, 316, []pluginsdk.ProcessNode{{Process: pluginsdk.ProcessInfo{PID: 400}}}) {
		got = append(got, p.PID)
	}
	assert.Equal(t, []int{316, 324}, got)
}

func TestProcessTableCapped(t *testing.T) {
	now := time.Now()
	hist := newHistory()
	nodes := make([]pluginsdk.ProcessNode, 2000)
	for i := range nodes {
		nodes[i] = pluginsdk.ProcessNode{Process: pluginsdk.ProcessInfo{PID: i + 2, Comm: fmt.Sprint("p", i), CPU: float64(i % 100), RSSKiB: 1 << 20, StartTime: now}, SessionID: fmt.Sprint("ses_", i%2)}
		for range recentLen {
			hist.push(processKey(nodes[i]), nodes[i].Process.CPU, 1024, now)
		}
	}
	view, _ := mainView(viewModel{nodes: nodes, selected: 2, sort: defaultSort, scope: "All", hist: hist, memKiB: 1 << 24, now: now})
	require.NoError(t, internalsdui.Validate(view))

	groups := []group{{ID: "ses_0", Owner: "terminals"}, {ID: "ses_1", Owner: "agents"}}
	rows, _ := processRows(viewModel{nodes: nodes, groups: groups, sort: defaultSort, hist: hist, now: now})
	require.Len(t, rows, maxRows)
	more := rows[maxRows-1]
	assert.True(t, more.Muted)
	assert.Equal(t, "… 1002 more", more.Cells[len(more.Cells)-1].Text)
}
