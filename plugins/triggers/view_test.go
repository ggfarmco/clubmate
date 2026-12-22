package main

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	isdui "clubmate/internal/sdui"
	"clubmate/pkg/sdui"
	"clubmate/plugins/internal/agentpick"
	"clubmate/plugins/internal/automation"
	"clubmate/plugins/internal/shortcuttest"
)

func TestGraphTriggersGroupUnderTheirRun(t *testing.T) {
	titles := map[string]string{"agt_1": "Review loop · Coder", "agt_2": "Review loop · Reviewer", "gr_1": "Review loop"}
	edge := &Trigger{
		Item: automation.Item{
			ID:      "tr_1",
			Name:    "Review loop: Coder done → Reviewer",
			Enabled: true,
			Command: automation.PromptCommand,
			Args:    json.RawMessage(`{"session":"agt_2","text":"Review the last commit."}`),
		},
		Run:      "gr_1",
		RunTitle: "Review loop",
		On:       "agents.turn",
		Match:    json.RawMessage(`{"session":"agt_1","status":"done"}`),
	}
	fails := &Trigger{
		Item: automation.Item{
			ID:      "tr_3",
			Name:    "Review loop: Coder fails → Reviewer",
			Enabled: true,
			Command: automation.PromptCommand,
			Args:    json.RawMessage(`{"session":"agt_2","text":"Fix it."}`),
		},
		Run:      "gr_1",
		RunTitle: "Review loop",
		On:       "agents.turn",
		Match:    json.RawMessage(`{"session":"agt_1","status":"error"}`),
	}
	mine := &Trigger{Item: automation.Item{ID: "tr_2", Name: "Nightly", Enabled: true, Command: automation.PromptCommand}, On: "event.nightly"}

	side := sidebarView([]*Trigger{edge, mine}, "tr_2", nil, titles)
	require.NoError(t, isdui.Validate(side))
	items, ok := side.Props["items"].([]sdui.TreeItem)
	require.True(t, ok)
	require.Len(t, items, 3)
	assert.Equal(t, []string{automation.HelpID, "tr_2"}, []string{items[0].ID, items[1].ID})
	assert.Equal(t, []string{"from graph Review loop", "1"}, []string{items[2].Label, items[2].Detail})
	assert.False(t, items[2].Expanded)
	assert.True(t, items[2].Action)
	assert.Equal(t, "Coder done → Reviewer", items[2].Children[0].Label)
	assert.True(t, sidebarView([]*Trigger{edge, mine}, "tr_1", nil, titles).Props["items"].([]sdui.TreeItem)[2].Expanded)
	assert.False(t, sidebarView([]*Trigger{edge, mine}, "tr_1", map[string]bool{"graph:gr_1": false}, titles).Props["items"].([]sdui.TreeItem)[2].Expanded)

	shape := &graphShape{
		Nodes: []shapeNode{{ID: "coder", Session: "agt_1", Start: true}, {ID: "reviewer", Session: "agt_2", End: []string{"approved"}}},
		Edges: []shapeEdge{{From: "coder", To: "reviewer", On: "done", Trigger: "tr_1"}, {From: "reviewer", To: "coder", On: "outcome", Outcome: "changes"}},
	}
	view := mainView(edge, []*Trigger{edge, fails, mine}, titles, shape, automation.Open{}, automation.RunsView{}, agentpick.Catalog{})
	require.NoError(t, isdui.Validate(view))
	header := view.Children[0]
	assert.Equal(t, "created by graph Review loop", header.Props["meta"])
	assert.Equal(t, []string{"tr_1/run", "tr_1/pause", "tr_1/graph", "tr_1/delete"}, childIDs(header))
	assert.Equal(t, sdui.VariantSecondary, header.Children[0].Props["variant"])
	assert.Equal(t, true, header.Children[3].Props["overflow"])
	assert.Contains(t, header.Children[3].Props["confirm"], "without it the run stops at this step")
	got := texts(view)
	assert.Contains(t, got, "an agent turn finishes · status done · session Review loop · Coder")
	assert.Contains(t, got, "graph Review loop")
	assert.Contains(t, got, "Send a prompt to Review loop · Reviewer")

	flow := find(view, "flow")
	cards, ok := flow.Props["cards"].([]sdui.FlowCard)
	require.True(t, ok)
	assert.Equal(t, []string{"agt_1", "agt_2"}, []string{cards[0].ID, cards[1].ID})
	assert.Equal(t, []string{"Coder", "Reviewer"}, []string{cards[0].Label, cards[1].Label})
	edges, ok := flow.Props["edges"].([]sdui.FlowEdge)
	require.True(t, ok)
	assert.Equal(t, []sdui.FlowEdge{
		{From: "agt_1", Out: "done", To: "agt_2", State: sdui.EdgeSelected, Tooltip: "this trigger", Label: "this trigger"},
		{From: "agt_1", Out: "error", To: "agt_2", State: sdui.EdgeDim, Ref: "tr_3", Tooltip: "Coder fails → Reviewer"},
		{From: "agt_2", Out: "changes", To: "agt_1", State: sdui.EdgeNever, Tooltip: "changes → Coder · the graph passes it on itself"},
		{From: "start:coder", To: "agt_1", State: sdui.EdgeDim},
		{From: "agt_2", Out: "approved", To: "end", State: sdui.EdgeNever, Tooltip: "approved ends the run"},
	}, edges)
	assert.Equal(t, []sdui.FlowMarker{{ID: "start:coder", Kind: sdui.MarkerStart}, {ID: "end", Kind: sdui.MarkerEnd}}, flow.Props["markers"])

	own := mainView(mine, []*Trigger{mine}, nil, nil, automation.Open{}, automation.RunsView{}, agentpick.Catalog{}).Children[0]
	assert.Equal(t, "tr_2/delete", childIDs(own)[2])
	assert.Equal(t, sdui.VariantPrimary, own.Children[0].Props["variant"])
	shortcuttest.RequireDeclared(t, view)
}

func find(n sdui.Node, kind string) sdui.Node {
	if n.Type == kind {
		return n
	}
	for _, c := range n.Children {
		if f := find(c, kind); f.Type != "" {
			return f
		}
	}
	return sdui.Node{}
}

func texts(n sdui.Node) []string {
	var out []string
	if s, ok := n.Props["text"].(string); ok && n.Type == "text" {
		out = append(out, s)
	}
	for _, c := range n.Children {
		out = append(out, texts(c)...)
	}
	return out
}

func childIDs(n sdui.Node) []string {
	ids := make([]string, 0, len(n.Children))
	for _, c := range n.Children {
		ids = append(ids, c.ID)
	}
	return ids
}
