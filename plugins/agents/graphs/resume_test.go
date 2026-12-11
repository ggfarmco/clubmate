package graphs

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/pkg/pluginsdk"
	"clubmate/plugins/internal/agentsapi"
)

func runCommandOn(t *testing.T, a *app, command, id string) error {
	t.Helper()
	_, err := a.command(t.Context(), nil, pluginsdk.CommandRun{ID: command, WorkspaceID: "ws1", Args: json.RawMessage(`{"id":"` + id + `"}`)})
	return err
}

func nodeSessions(worktree, status string) func(context.Context, string) ([]agentsapi.Session, error) {
	return func(context.Context, string) ([]agentsapi.Session, error) {
		return []agentsapi.Session{
			{ID: "agt_boss", Worktree: "testdata", Mode: modeBypass},
			{ID: "agt_1", Worktree: worktree, Status: status},
			{ID: "agt_2", Worktree: worktree, Status: status},
		}, nil
	}
}

func restarted(t *testing.T, old *app, core *fakeCore, id string) *app {
	t.Helper()
	raw, err := json.Marshal(old.runs[id])
	require.NoError(t, err)
	var r Run
	require.NoError(t, json.Unmarshal(raw, &r))
	a := testApp(t, core)
	a.kvGet, a.kvSet, a.sessions = old.kvGet, old.kvSet, old.sessions
	a.spawn = func(f func()) { f() }
	a.runs[id] = &r
	a.recoverSteps(t.Context())(t.Context())
	return a
}

func TestResumeAfterARestartRunsOnlyTheFailedStep(t *testing.T) {
	a, core, _, r := stepApp(t, stepResult{ExitCode: exitUnknown, Reason: reasonTimedOut})
	a.sessions = nodeSessions(t.TempDir(), "done")
	turnDone(t, a, "agt_1", 1)
	require.Equal(t, statusStopped, a.runs[r.ID].Status)
	a = restarted(t, a, core, r.ID)
	p := &fakeProc{}
	a.proc = p
	toCoder := len(prompts(t, core, "agt_1"))

	require.NoError(t, runCommandOn(t, a, "agents.graph-resume", r.ID))

	live := a.runs[r.ID]
	assert.Equal(t, []any{statusRunning, "", 1, 1}, []any{live.Status, live.Reason, live.Turns, live.edgeCounts()[0]})
	assert.Equal(t, 1, p.ran())
	assert.Len(t, prompts(t, core, "agt_1"), toCoder)
	assert.Len(t, prompts(t, core, "agt_2"), 1)
	assert.NotEmpty(t, live.Edges[5].Trigger)
}

func TestResumeReopensClosedSessionsAndSendsTheCutPromptAgain(t *testing.T) {
	core := &fakeCore{}
	a := testApp(t, core)
	r := runGraph(t, a)
	turnDone(t, a, "agt_1", 1)
	require.NoError(t, runCommandOn(t, a, "agents.graph-stop", r.ID))
	a.sessions = nodeSessions("testdata", agentsapi.StatusClosed)

	require.NoError(t, runCommandOn(t, a, "agents.graph-resume", r.ID))

	assert.Len(t, called(core, "agents.resume"), 2)
	assert.Len(t, prompts(t, core, "agt_1"), 1)
	again := prompts(t, core, "agt_2")
	require.Len(t, again, 1)
	assert.Contains(t, again[0], "did it")
	assert.Equal(t, 1, a.runs[r.ID].edgeCounts()[0])
}

func TestResumePassesOnATurnThatEndedAfterTheStop(t *testing.T) {
	core := &fakeCore{}
	a := testApp(t, core)
	a.sessions = nodeSessions("testdata", "done")
	r := runGraph(t, a)
	require.NoError(t, runCommandOn(t, a, "agents.graph-stop", r.ID))
	turnDone(t, a, "agt_1", 1)

	require.NoError(t, runCommandOn(t, a, "agents.graph-resume", r.ID))

	assert.Len(t, prompts(t, core, "agt_1"), 1)
	assert.Len(t, prompts(t, core, "agt_2"), 1)
	assert.Equal(t, 1, a.runs[r.ID].Turns)
}

func TestResumeHoldsAnEdgePastItsRoundCapAgain(t *testing.T) {
	fail := stepResult{ExitCode: 1}
	a, core, p, r := stepApp(t, fail, fail, fail)
	a.sessions = nodeSessions(t.TempDir(), "done")
	for turn := 1; turn <= 3; turn++ {
		turnDone(t, a, "agt_1", turn)
	}
	require.Len(t, a.runs[r.ID].Held, 1)
	require.NoError(t, runCommandOn(t, a, "agents.graph-stop", r.ID))
	toCoder := len(prompts(t, core, "agt_1"))

	require.NoError(t, runCommandOn(t, a, "agents.graph-resume", r.ID))

	assert.Len(t, a.runs[r.ID].Held, 1)
	assert.Len(t, prompts(t, core, "agt_1"), toCoder)
	assert.Equal(t, 3, p.ran())
}

func TestResumeRefusals(t *testing.T) {
	a := testApp(t, &fakeCore{})
	a.sessions = nodeSessions("testdata", "done")
	resume := func(id string) error { return runCommandOn(t, a, "agents.graph-resume", id) }
	r := runGraph(t, a)
	assert.ErrorIs(t, resume(r.ID), errResumeRunning)
	_, err := a.command(t.Context(), nil, pluginsdk.CommandRun{ID: "agents.graph-resume", WorkspaceID: "ws1", Caller: "agt_boss", Args: json.RawMessage(`{"id":"` + r.ID + `"}`)})
	assert.ErrorContains(t, err, "unknown")

	require.NoError(t, runCommandOn(t, a, "agents.graph-stop", r.ID))
	a.sessions = nodeSessions("/gone/worktree", "done")
	assert.ErrorContains(t, resume(r.ID), "the worktree /gone/worktree is gone")
	a.sessions = nodeSessions("testdata", "done")
	a.runs[r.ID].Gate = true
	assert.ErrorIs(t, resume(r.ID), errResumeGate)

	done := runGraph(t, a)
	live := a.runs[done.ID]
	live.outcome("reviewer", "approved", a.now(), 0)
	live.stop("reviewer reported approved", a.now())
	assert.ErrorContains(t, resume(done.ID), "the run finished: reviewer reported approved")

	stepped := runNamed(t, a, "gate")
	require.NoError(t, runCommandOn(t, a, "agents.graph-stop", stepped.ID))
	a.runs[stepped.ID].Spec.Nodes[1].Run = "make other"
	a.runs[stepped.ID].Nodes[0].Session, a.runs[stepped.ID].Nodes[2].Session = "agt_1", "agt_2"
	assert.ErrorIs(t, resume(stepped.ID), errResumeChanged)
}
