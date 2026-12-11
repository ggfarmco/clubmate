package graphs

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/plugins/internal/agentsapi"
)

func movesRun(t *testing.T, g *Graph) *Run {
	t.Helper()
	r, err := newRun(g, "ws1", "", false, "", time.Now())
	require.NoError(t, err)
	for i := range r.Nodes {
		r.Nodes[i].Session = "agt_" + r.Nodes[i].ID
	}
	return r
}

func reviewLoop() *Graph {
	return &Graph{
		Name:  "g",
		Nodes: []Node{{ID: "coder", Prompt: "p", Start: true}, {ID: "reviewer", Prompt: "p", Outcomes: []string{"approved", "changes"}, End: []string{"approved"}}},
		Edges: []Edge{{From: "coder", To: "reviewer", On: onDone}, {From: "reviewer", To: "coder", On: onOutcome, Outcome: "changes"}},
	}
}

func TestLateOutcomeJoinsEndedMove(t *testing.T) {
	r := movesRun(t, reviewLoop())
	now := time.Now()
	r.endTurn(agentsapi.Turn{Session: "agt_coder", Turn: 1, Status: "done"}, now)
	r.endTurn(agentsapi.Turn{Session: "agt_reviewer", Turn: 1, Status: "done"}, now)

	r.outcome("reviewer", "changes", now.Add(time.Second), 30*time.Second)

	require.Len(t, r.Moves, 3)
	assert.Equal(t, []int{1}, r.Moves[1].Fired)
	assert.Equal(t, Move{Node: "coder", Cause: 1, Edge: 1, At: now.Add(time.Second), Open: true}, r.Moves[2])
}
