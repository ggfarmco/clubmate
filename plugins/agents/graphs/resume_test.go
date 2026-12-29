package graphs

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/testutil"
	"clubmate/pkg/pluginsdk"
	"clubmate/plugins/internal/agentsapi"
)

func runCommandOn(t *testing.T, a *app, command, id string) error {
	t.Helper()
	_, err := a.command(t.Context(), nil, pluginsdk.CommandRun{By: testutil.Owner, ID: command, WorkspaceID: "ws1", Args: json.RawMessage(`{"id":"` + id + `"}`)})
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
