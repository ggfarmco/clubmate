package graphs

import (
	"context"
	"encoding/json"
	"path/filepath"
	"sync"
	"testing"

	"github.com/stretchr/testify/require"

	"clubmate/pkg/pluginsdk"
	"clubmate/plugins/internal/agentcall"
	"clubmate/plugins/internal/agentsapi"
)

type fakeProc struct {
	mu      sync.Mutex
	specs   []stepSpec
	results []stepResult
	onRun   func(i int)
	block   bool
}

func (f *fakeProc) Run(ctx context.Context, s stepSpec, started func(int)) stepResult {
	f.mu.Lock()
	i := len(f.specs)
	f.specs = append(f.specs, s)
	var res stepResult
	if len(f.results) > 0 {
		res, f.results = f.results[0], f.results[1:]
	}
	hook, block := f.onRun, f.block
	f.mu.Unlock()
	started(1000 + i)
	if hook != nil {
		hook(i)
	}
	if block {
		<-ctx.Done()
		return stepResult{ExitCode: exitUnknown, Reason: reasonStopped}
	}
	return res
}

func (f *fakeProc) ran() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.specs)
}

func stepApp(t *testing.T, results ...stepResult) (*app, *fakeCore, *fakeProc, *Run) {
	t.Helper()
	core := &fakeCore{worktrees: gateWorktrees}
	a := testApp(t, core)
	a.sessions = gateSessions
	p := &fakeProc{results: results}
	a.proc = p
	a.spawn = func(f func()) { f() }
	r := runNamed(t, a, "gate")
	return a, core, p, r
}

func gateSessions(context.Context, string) ([]agentsapi.Session, error) {
	return []agentsapi.Session{{ID: "agt_boss", Worktree: "testdata", Mode: modeBypass}, {ID: "agt_1", Worktree: "/wt/coder", ParentSession: "agt_boss"}, {ID: "agt_2", Worktree: "testdata", ParentSession: "agt_boss"}, {ID: "agt_9", Worktree: "/wt/coder", ParentSession: "agt_boss", HandoffFrom: "agt_1"}}, nil
}

func turnDone(t *testing.T, a *app, session string, turn int) {
	t.Helper()
	a.countTurn(t.Context(), agentsapi.Turn{Workspace: "ws1", Session: session, Turn: turn, Status: "done", Reply: "did it"}, agentsSource)
}

func prompts(t *testing.T, core *fakeCore, session string) []string {
	t.Helper()
	var out []string
	for _, c := range core.snapshot() {
		if c.ID != "agents.prompt" {
			continue
		}
		var args promptArgs
		require.NoError(t, json.Unmarshal(c.Args, &args))
		if args.Session == session {
			out = append(out, args.Text)
		}
	}
	return out
}

const gateWorktrees = `[{"repo":"testdata","path":"/repo","branch":"main","main":true},{"repo":"testdata","path":"/wt/coder","branch":"feat/x"},{"repo":"testdata","path":"testdata","branch":"boss"}]`

func approvalApp(t *testing.T, mode string, allow ...string) (*app, *fakeCore, *fakeProc, *Run) {
	t.Helper()
	core := &fakeCore{worktrees: gateWorktrees}
	a := testApp(t, core)
	home := a.home
	if len(allow) > 0 {
		writeSettings(t, filepath.Join(home, ".claude", "settings.json"), map[string]any{"permissions": map[string]any{"allow": allow}})
	}
	a.sessions = func(context.Context, string) ([]agentsapi.Session, error) {
		return []agentsapi.Session{{ID: "agt_boss", Worktree: "testdata", Mode: mode}, {ID: "agt_1", Worktree: "/wt/coder", ParentSession: "agt_boss"}, {ID: "agt_2", Worktree: "testdata", ParentSession: "agt_boss"}}, nil
	}
	p := &fakeProc{}
	a.proc, a.spawn = p, func(f func()) { f() }
	return a, core, p, runNamed(t, a, "gate")
}

func TestUserCommandsRefuseASessionCaller(t *testing.T) {
	callers := map[string]pluginsdk.CommandRun{
		"session":          {Caller: "agt_1"},
		"agent no session": {Agent: true},
	}
	for _, id := range []string{"agents.graph-approve", "agents.graph-continue", "agents.graph-trust"} {
		for name, cmd := range callers {
			t.Run(id+"/"+name, func(t *testing.T) {
				a, _, _, r := approvalApp(t, "default")
				cmd.ID, cmd.WorkspaceID = id, "ws1"
				cmd.Args = json.RawMessage(`{"id":"` + r.ID + `","node":"tests","decision":"always","edge":0,"graph":"gate"}`)

				_, err := a.command(t.Context(), nil, cmd)

				require.ErrorIs(t, err, agentcall.ErrUnknownCommand)
			})
		}
	}
}

func TestAChangeWithNoSessionStopsNoRunOfTheUser(t *testing.T) {
	a, _, _, r := stepApp(t)
	a.runs[r.ID].Caller = ""
	raw, err := json.Marshal(agentsapi.Changed{Workspace: "ws1", Kind: agentsapi.ChangeAway})
	require.NoError(t, err)

	a.busEvent(t.Context(), nil, "", pluginsdk.Event{Source: "plugin:agents", Topic: agentsapi.TopicChanged, Payload: raw})

	require.Equal(t, statusRunning, a.runs[r.ID].Status, a.runs[r.ID].Reason)
}
