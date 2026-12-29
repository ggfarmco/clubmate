package graphs

import (
	"testing"

	"clubmate/internal/testutil"
	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/sdui"

	"github.com/stretchr/testify/require"
)

func TestGraphRoutesNameTheirOwnRun(t *testing.T) {
	a := testApp(t, &fakeCore{})
	p := routes{a: a, list: "agents.graphs.list", page: "agents.graphs.page"}
	ctx := t.Context()
	var ids []string
	for _, graph := range []string{"review-loop", "red-team"} {
		require.NoError(t, trustGraph(t, a, graph))
		params := sdui.Params{"graph": graph}
		page, err := p.screen(ctx, pluginsdk.ScreenRequest{WorkspaceID: "ws1", Params: params})
		require.NoError(t, err)
		require.NotEmpty(t, page.Meta.Title)
		result, err := p.press(ctx, pluginsdk.UIEvent{By: testutil.Owner, WorkspaceID: "ws1", Params: params, Action: actRun, Value: []byte(`{"graph":"` + graph + `","input":"for ` + graph + `"}`)})
		require.NoError(t, err)
		target := result.Nav.Push
		r, err := a.lookup("ws1", target.Params["run"])
		require.NoError(t, err)
		require.Equal(t, graph, r.Graph)
		detail, err := p.screen(ctx, pluginsdk.ScreenRequest{WorkspaceID: "ws1", Params: sdui.Params{"graph": graph, "node": r.Spec.Nodes[0].ID}})
		require.NoError(t, err)
		require.Equal(t, page.Meta.Title, detail.Meta.Title)
		require.Equal(t, "for "+graph, r.Input)
		ids = append(ids, r.ID)
	}
	require.NotEqual(t, ids[0], ids[1])
	_, err := p.press(ctx, pluginsdk.UIEvent{By: testutil.Owner, WorkspaceID: "ws1", Params: sdui.Params{"graph": "review-loop", "run": ids[1]}, Action: actStop})
	require.ErrorIs(t, err, pluginsdk.ErrGone)
	require.Len(t, a.workspaceRuns("ws1", false), 2)
}

func TestOldDeviceCannotAnswerNextMove(t *testing.T) {
	for _, action := range []string{actApprove, actContinue} {
		t.Run(action, func(t *testing.T) {
			a := testApp(t, &fakeCore{})
			r := &Run{ID: "run1", Workspace: "ws1", Status: statusRunning, Gate: true, Spec: &Graph{Nodes: []Node{{ID: "tests", Role: "Tests", Run: "make test"}, {ID: "fix", Role: "Fix"}}, Edges: []Edge{{From: "tests", To: "fix", MaxFires: 1}}}}
			a.runs[r.ID] = r
			engine := Engine{a: a}
			wait := func(i int) string {
				r.Moves = make([]Move, i+1)
				if action == actApprove {
					r.Moves[i] = Move{Node: "tests", Step: &StepMove{Status: stepWaiting, Command: "make test"}}
					a.pending["run1/tests"] = pendingStep{move: i}
				} else {
					r.Held = []HeldEdge{{Move: i, Edge: 0}}
				}
				card, ok := engine.NeedCard(r.ID)
				require.True(t, ok)
				if action == actApprove {
					return card.Children[0].ID
				}
				return card.Children[1].Children[1].ID
			}
			first := wait(1)
			next := wait(3)
			require.NotEqual(t, first, next)
			ev := pluginsdk.UIEvent{By: testutil.Owner, WorkspaceID: "ws1", NodeID: first, Action: action, RequestID: "rq_second", Params: sdui.Params{"run": r.ID}, Value: []byte(`{"request":"tests","option":"once"}`)}
			_, err := (routes{a: a}).press(t.Context(), ev)
			require.ErrorIs(t, err, ErrStepAnswered)
			ev.NodeID = r.ID + "/" + action
			require.ErrorIs(t, a.answerNeed(t.Context(), ev, r.ID), ErrStepAnswered)
			require.Equal(t, 3, r.need().Move)
			if action == actApprove {
				require.Equal(t, 3, a.pending["run1/tests"].move)
				ev.NodeID = next
				ev.Value = []byte(`{"request":"tests","option":"reject"}`)
				require.NoError(t, a.answerNeed(t.Context(), ev, r.ID))
				require.NotContains(t, a.pending, "run1/tests")
			} else {
				require.Equal(t, 3, r.Held[0].Move)
			}
		})
	}
}

func TestTrustSheetIsAValidScreen(t *testing.T) {
	p := routes{a: testApp(t, &fakeCore{}), page: "agents.graphs.page"}
	screen, err := p.screen(t.Context(), pluginsdk.ScreenRequest{WorkspaceID: "ws1", Route: p.page, Params: sdui.Params{"graph": "graph:review-gate"}})
	require.NoError(t, err)
	body, err := sdui.CompileScreen(screen, nil, nil)
	require.NoError(t, err)
	require.Contains(t, string(body), actTrustCancel)
	require.NoError(t, p.a.trustGraph(t.Context(), pluginsdk.CommandRun{By: testutil.Owner, ID: "agents.graph-trust", WorkspaceID: "ws1", Args: []byte(`{"graph":"review-gate"}`)}))
	require.True(t, p.a.dirty["ws1"])
	screen, err = p.screen(t.Context(), pluginsdk.ScreenRequest{WorkspaceID: "ws1", Route: p.page, Params: sdui.Params{"graph": "graph:review-gate"}})
	require.NoError(t, err)
	body, err = sdui.CompileScreen(screen, nil, nil)
	require.NoError(t, err)
	require.NotContains(t, string(body), actTrustCancel)
	require.Contains(t, string(body), "review-gate/submit")
}
