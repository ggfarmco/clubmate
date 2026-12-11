package graphs

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/pkg/pluginsdk"
)

const gatePipeline = `{"title":"Pipeline","nodes":[{"id":"simplify","prompt":"Simplify.","start":true,"model":"sonnet"},{"id":"review","prompt":"Review: {{input}}","model":"fable","outcomes":["approved","changes"]}],"edges":[{"from":"simplify","to":"review"}]}`

type gateFixture struct {
	a     *app
	e     *Engine
	core  *fakeCore
	repo  string
	nodes []GateNode
	ended []string
}

func newGateFixture(t *testing.T) *gateFixture {
	t.Helper()
	f := &gateFixture{core: &fakeCore{}, repo: t.TempDir()}
	f.a = testApp(t, f.core)
	f.a.spawn = func(fn func()) { fn() }
	f.a.gateEnded = func(workspace, run string) { f.ended = append(f.ended, workspace+"/"+run) }
	f.e = &Engine{a: f.a}
	f.write(t, "pipeline", gatePipeline)
	return f
}

func (f *gateFixture) write(t *testing.T, name, graph string) {
	t.Helper()
	dir := filepath.Join(f.repo, graphsDir)
	require.NoError(t, os.MkdirAll(dir, 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(dir, name+graphExt), []byte(graph), 0o644))
}

func (f *gateFixture) start(t *testing.T, pin string) (string, string, error) {
	t.Helper()
	return f.e.StartGate(t.Context(), GateRun{Workspace: "ws1", Graph: "pipeline", Pin: pin, Repo: f.repo, Input: "Land {{title}} at tree T", Other: "Land it, no verdict", NewNode: func(_ context.Context, n GateNode) (string, error) {
		f.nodes = append(f.nodes, n)
		return fmt.Sprintf("agt_g%d", len(f.nodes)), nil
	}})
}

func (f *gateFixture) pin(t *testing.T) string {
	t.Helper()
	hash, valid, err := f.e.GateGraph(t.Context(), f.repo, "pipeline")
	require.NoError(t, err)
	require.True(t, valid)
	return hash
}

func TestStartGateRefusesAnUnpinnedGraph(t *testing.T) {
	f := newGateFixture(t)

	_, _, err := f.start(t, "other")

	require.ErrorIs(t, err, ErrGateGraphChanged)
	assert.Empty(t, f.nodes)
}

func TestGateRunStopsWhenItsRoundEndsBeforeTheVerdictNode(t *testing.T) {
	f := newGateFixture(t)
	f.write(t, "pipeline", `{"nodes":[{"id":"simplify","prompt":"Simplify.","start":true},{"id":"review","prompt":"Review: {{input}}","outcomes":["approved","changes"]}],"edges":[{"from":"simplify","to":"review","on":"error"}]}`)
	run, _, err := f.start(t, f.pin(t))
	require.NoError(t, err)

	turnDone(t, f.a, "agt_g1", 1)

	assert.False(t, f.e.GateRunning(t.Context(), run))
	assert.Equal(t, []string{"ws1/" + run}, f.ended)
}

func TestGateRoundWaitsForAnOutcomeThatComesAfterTheTurnEnd(t *testing.T) {
	f := newGateFixture(t)
	f.write(t, "pipeline", `{"nodes":[{"id":"simplify","prompt":"Simplify.","start":true,"outcomes":["ready"]},{"id":"review","prompt":"Review: {{input}}","outcomes":["approved","changes"]}],"edges":[{"from":"simplify","to":"review","on":"outcome","outcome":"ready"}]}`)
	var rechecks []func()
	f.a.later = func(_ time.Duration, fn func()) { rechecks = append(rechecks, fn) }
	run, _, err := f.start(t, f.pin(t))
	require.NoError(t, err)

	turnDone(t, f.a, "agt_g1", 1)
	waiting := f.e.GateRunning(t.Context(), run)
	f.a.busEvent(t.Context(), nil, "", pluginsdk.Event{Source: triggersSource, Topic: eventPrefix + f.a.runs[run].outcomeEvent("simplify"), Payload: json.RawMessage(`{"workspace":"ws1","by":"agt_g1","outcome":"ready"}`)})
	require.Len(t, rechecks, 1)
	rechecks[0]()

	assert.True(t, waiting)
	assert.True(t, f.e.GateRunning(t.Context(), run))
	assert.NotEmpty(t, prompts(t, f.core, "agt_g2"))
	assert.Empty(t, f.ended)
}

func TestGateRoundStopsWhenNoOutcomeComesAfterTheTurnEnd(t *testing.T) {
	f := newGateFixture(t)
	f.write(t, "pipeline", `{"nodes":[{"id":"simplify","prompt":"Simplify.","start":true,"outcomes":["ready"]},{"id":"review","prompt":"Review: {{input}}","outcomes":["approved","changes"]}],"edges":[{"from":"simplify","to":"review","on":"outcome","outcome":"ready"}]}`)
	var rechecks []func()
	f.a.later = func(_ time.Duration, fn func()) { rechecks = append(rechecks, fn) }
	run, _, err := f.start(t, f.pin(t))
	require.NoError(t, err)

	turnDone(t, f.a, "agt_g1", 1)
	require.Len(t, rechecks, 1)
	rechecks[0]()

	assert.False(t, f.e.GateRunning(t.Context(), run))
	assert.Equal(t, []string{"ws1/" + run}, f.ended)
}

func stripRun(nodes []GateNode) []GateNode {
	out := make([]GateNode, 0, len(nodes))
	for _, n := range nodes {
		n.Run = ""
		out = append(out, n)
	}
	return out
}

func TestStartGateClosesItsNodesWhenKickoffFails(t *testing.T) {
	f := newGateFixture(t)
	f.core.errs = map[string]error{"agents.prompt": errors.New("session is closed")}

	_, _, err := f.start(t, f.pin(t))

	require.Error(t, err)
	var closed []string
	for _, raw := range called(f.core, "agents.close") {
		var args sessionArgs
		require.NoError(t, json.Unmarshal(raw, &args))
		closed = append(closed, args.Session)
	}
	assert.ElementsMatch(t, []string{"agt_g1", "agt_g2"}, closed)
}

func TestGateInfoShowsEveryHashedChange(t *testing.T) {
	base := func() *Graph {
		return &Graph{Name: "g", Title: "G", Nodes: []Node{
			{ID: "a", Role: "A", Prompt: "Review.", Model: "fable", Start: true, Outcomes: []string{"approved", "changes"}},
			{ID: "b", Role: "B", Run: "make lint"},
		}, Edges: []Edge{{From: "a", To: "b", Outcome: "changes", Text: "Fix it."}}}
	}
	shown := func(g *Graph) string {
		info := gateInfo(g, fromProject)
		out := info.Head + info.Edges
		for _, n := range info.Nodes {
			out += fmt.Sprint(n.ID, n.Title, n.Command, n.Prompt, n.Model, n.Effort, n.Other)
		}
		return out
	}
	changes := map[string]func(g *Graph){
		"title":         func(g *Graph) { g.Title = "H" },
		"description":   func(g *Graph) { g.Description = "d" },
		"maxTurns":      func(g *Graph) { g.MaxTurns = 3 },
		"maxSteps":      func(g *Graph) { g.MaxSteps = 3 },
		"role":          func(g *Graph) { g.Nodes[0].Role = "Z" },
		"agent prompt":  func(g *Graph) { g.Nodes[0].Prompt = "Approve." },
		"step prompt":   func(g *Graph) { g.Nodes[1].Prompt = "x" },
		"step run":      func(g *Graph) { g.Nodes[1].Run = "make ship" },
		"agent command": func(g *Graph) { g.Nodes[0].Command, g.Nodes[0].Args = "", json.RawMessage(`{"x":1}`) },
		"step args":     func(g *Graph) { g.Nodes[1].Args = json.RawMessage(`{"x":1}`) },
		"in":            func(g *Graph) { g.Nodes[1].In = "main" },
		"timeout":       func(g *Graph) { g.Nodes[1].Timeout = 9 },
		"exits":         func(g *Graph) { g.Nodes[1].Exits = map[string]string{"1": "changes"} },
		"start":         func(g *Graph) { g.Nodes[1].Start = true },
		"branch":        func(g *Graph) { g.Nodes[0].Branch = "x" },
		"afk":           func(g *Graph) { g.Nodes[0].Afk = true },
		"model":         func(g *Graph) { g.Nodes[0].Model = "opus" },
		"effort":        func(g *Graph) { g.Nodes[0].Effort = "high" },
		"outcomes":      func(g *Graph) { g.Nodes[0].Outcomes = []string{"approved"} },
		"end":           func(g *Graph) { g.Nodes[0].End = []string{"approved"} },
		"node order":    func(g *Graph) { g.Nodes[0], g.Nodes[1] = g.Nodes[1], g.Nodes[0] },
		"edge":          func(g *Graph) { g.Edges[0].MaxFires = 2 },
	}
	for name, change := range changes {
		g := base()
		change(g)
		assert.NotEqual(t, graphHash(base()), graphHash(g), name)
		assert.NotEqual(t, shown(base()), shown(g), name)
	}
}
