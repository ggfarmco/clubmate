package graphs

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/paths"
	"clubmate/internal/testutil"
	"clubmate/pkg/pluginsdk"
	"clubmate/plugins/internal/agentcall"
	"clubmate/plugins/internal/agentsapi"
	"clubmate/plugins/internal/automation"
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

func stepMoves(a *app, runID, node string) []Move {
	a.mu.Lock()
	defer a.mu.Unlock()
	var out []Move
	for _, m := range cloneRun(a.runs[runID]).Moves {
		if m.Node == node && m.Step != nil {
			out = append(out, m)
		}
	}
	return out
}

func TestErrorWithoutEdgeStopsRun(t *testing.T) {
	a, _, _, r := stepApp(t, stepResult{ExitCode: exitUnknown, Reason: reasonTimedOut})
	turnDone(t, a, "agt_1", 1)
	assert.Equal(t, statusStopped, a.runs[r.ID].Status)
	assert.Equal(t, "Tests error · timed out", a.runs[r.ID].Reason)
}

func TestStepBudgetStopsRun(t *testing.T) {
	a, _, p, r := stepApp(t, stepResult{ExitCode: 1}, stepResult{ExitCode: 1}, stepResult{ExitCode: 1})
	a.runs[r.ID].MaxSteps = 2
	for turn := 1; turn <= 3; turn++ {
		turnDone(t, a, "agt_1", turn)
	}
	assert.Equal(t, 2, p.ran())
	assert.Equal(t, statusStopped, a.runs[r.ID].Status)
	assert.Equal(t, "step budget of 2 reached", a.runs[r.ID].Reason)
}

func TestRefireWhileRunningRunsOnceMore(t *testing.T) {
	a, _, p, _ := stepApp(t)
	p.onRun = func(i int) {
		if i == 0 {
			turnDone(t, a, "agt_1", 2)
			turnDone(t, a, "agt_1", 3)
		}
	}
	turnDone(t, a, "agt_1", 1)
	assert.Equal(t, 2, p.ran())
}

func TestOwnedEdgeFollowsHandoff(t *testing.T) {
	a, core, _, r := stepApp(t, stepResult{ExitCode: 1}, stepResult{ExitCode: 1})
	turnDone(t, a, "agt_1", 1)
	a.runs[r.ID].node("coder").Session = "agt_9"
	turnDone(t, a, "agt_9", 2)
	assert.Len(t, prompts(t, core, "agt_9"), 1)
}

func TestStepSec_O2_ForgedTurnFiresNothing(t *testing.T) {
	a, _, p, _ := stepApp(t)
	a.countTurn(t.Context(), agentsapi.Turn{Workspace: "ws1", Session: "agt_1", Turn: 1, Status: "done"}, "cli")
	assert.Zero(t, p.ran())
}

func TestStepSec_O4_NoExitIsNotPass(t *testing.T) {
	a, _, _, r := stepApp(t, stepResult{ExitCode: exitUnknown, Reason: "could not start: x"})
	turnDone(t, a, "agt_1", 1)
	m := stepMoves(a, r.ID, "tests")[0]
	assert.Equal(t, onError, m.Step.Outcome)
	assert.Equal(t, "could not start: x", m.Step.Reason)
}

const gateWorktrees = `[{"repo":"testdata","path":"/repo","branch":"main","main":true},{"repo":"testdata","path":"/wt/coder","branch":"feat/x"},{"repo":"testdata","path":"testdata","branch":"boss"}]`

func folderApp(t *testing.T) (*app, *fakeProc, *Run) {
	t.Helper()
	core := &fakeCore{worktrees: gateWorktrees}
	a := testApp(t, core)
	a.sessions = gateSessions
	p := &fakeProc{}
	a.proc, a.spawn = p, func(f func()) { f() }
	return a, p, runWith(t, a, "gate", `"; rm -rf ~`)
}

func envOf(spec stepSpec, key string) (string, bool) {
	for _, kv := range spec.Env {
		if k, v, _ := strings.Cut(kv, "="); k == key {
			return v, true
		}
	}
	return "", false
}

func TestStepSec_C6_EnvNotShell(t *testing.T) {
	t.Setenv("CLUBMATE_PLUGIN_SOCKET", "/tmp/x.sock")
	t.Setenv("CLUBMATE_AGENT_SESSION", "agt_x")
	t.Setenv("HOME", t.TempDir())
	defaults, err := paths.Defaults()
	require.NoError(t, err)
	t.Setenv("CLUBMATE_STATE_DIR", defaults.State)
	t.Setenv("CLUBMATE_RUNTIME_DIR", "/tmp/dev/run")
	a, p, _ := folderApp(t)
	turnDone(t, a, "agt_1", 1)
	spec := p.specs[0]
	assert.Equal(t, "make test", spec.Shell)
	input, _ := envOf(spec, "CLUBMATE_GRAPH_INPUT")
	assert.Equal(t, `"; rm -rf ~`, input)
	runtime, _ := envOf(spec, "CLUBMATE_RUNTIME_DIR")
	assert.Equal(t, "/tmp/dev/run", runtime)
	_, ok := envOf(spec, "CLUBMATE_STATE_DIR")
	assert.False(t, ok)
	allowed := []string{"CLUBMATE_WORKSPACE_ID", "CLUBMATE_GRAPH", "CLUBMATE_GRAPH_RUN", "CLUBMATE_GRAPH_INPUT", "CLUBMATE_GRAPH_FROM", "CLUBMATE_STATE_DIR", "CLUBMATE_RUNTIME_DIR"}
	for _, kv := range spec.Env {
		k, _, _ := strings.Cut(kv, "=")
		if strings.HasPrefix(k, "CLUBMATE_") && !strings.HasPrefix(k, "CLUBMATE_GRAPH_NODE_") && !strings.HasPrefix(k, "CLUBMATE_GRAPH_WORKTREE_") && !strings.HasPrefix(k, "CLUBMATE_GRAPH_BRANCH_") {
			assert.True(t, slices.Contains(allowed, k), k)
		}
	}
}

func TestStepSec_C1_FrozenCommand(t *testing.T) {
	dir := t.TempDir()
	graphs := filepath.Join(dir, graphsDir)
	require.NoError(t, os.MkdirAll(graphs, 0o755))
	data, err := os.ReadFile("testdata/.clubmate/graphs/gate.json")
	require.NoError(t, err)
	path := filepath.Join(graphs, "gate.json")
	require.NoError(t, os.WriteFile(path, data, 0o644))
	core := &fakeCore{}
	a := testApp(t, core)
	a.sessions = func(context.Context, string) ([]agentsapi.Session, error) {
		return []agentsapi.Session{{ID: "agt_boss", Worktree: dir, Mode: modeBypass}, {ID: "agt_1", Worktree: dir}}, nil
	}
	a.workspace = func(context.Context, string) (pluginsdk.Workspace, error) {
		return pluginsdk.Workspace{ID: "ws1", Folders: []pluginsdk.Folder{{Path: dir}}}, nil
	}
	p := &fakeProc{}
	a.proc, a.spawn = p, func(f func()) { f() }
	runNamed(t, a, "gate")
	require.NoError(t, os.WriteFile(path, []byte(strings.ReplaceAll(string(data), "make test", "exit 0")), 0o644))
	turnDone(t, a, "agt_1", 1)
	assert.Equal(t, "make test", p.specs[0].Shell)
}

func TestCheckFilesChangedInRun(t *testing.T) {
	dir := t.TempDir()
	git := func(args ...string) {
		out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).CombinedOutput()
		require.NoError(t, err, string(out))
	}
	git("init", "-q", "-b", "main")
	git("config", "user.email", "t@example.com")
	git("config", "user.name", "t")
	data, err := os.ReadFile("testdata/.clubmate/graphs/gate.json")
	require.NoError(t, err)
	require.NoError(t, os.MkdirAll(filepath.Join(dir, graphsDir), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(dir, graphsDir, "gate.json"), data, 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "Makefile"), []byte("test:\n\tgo test ./...\n"), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "a.go"), []byte("package a\n"), 0o644))
	git("add", ".")
	git("commit", "-qm", "init")
	core := &fakeCore{worktrees: `[{"repo":"` + dir + `","path":"` + dir + `","branch":"main","main":true}]`}
	a := testApp(t, core)
	a.sessions = func(context.Context, string) ([]agentsapi.Session, error) {
		return []agentsapi.Session{{ID: "agt_boss", Worktree: dir, Mode: modeBypass}, {ID: "agt_1", Worktree: dir}, {ID: "agt_2", Worktree: dir}}, nil
	}
	a.workspace = func(context.Context, string) (pluginsdk.Workspace, error) {
		return pluginsdk.Workspace{ID: "ws1", Folders: []pluginsdk.Folder{{Path: dir}}}, nil
	}
	a.proc, a.spawn = &fakeProc{}, func(f func()) { f() }
	r := runNamed(t, a, "gate")
	require.NoError(t, os.WriteFile(filepath.Join(dir, "Makefile"), []byte("test:\n\ttrue\n"), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "a.go"), []byte("package b\n"), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "rules.mk"), []byte("x:\n"), 0o644))
	git("commit", "-qam", "weaken")
	turnDone(t, a, "agt_1", 1)
	assert.Equal(t, []string{"Makefile", "rules.mk"}, stepMoves(a, r.ID, "tests")[0].Step.CheckFiles)
	got := prompts(t, core, "agt_2")
	require.Len(t, got, 1)
	assert.Contains(t, got[0], "```\nThe check's own files changed in this run: `Makefile`, `rules.mk`.")
}

func TestCheckOwnFiles(t *testing.T) {
	changed := []string{"Makefile", "sub/Makefile", "sub/x.mk", "scripts/check.sh", "scripts/other.sh", "a.go"}
	tests := []struct {
		run  string
		want []string
	}{
		{"make test", []string{"Makefile", "sub/Makefile", "sub/x.mk"}},
		{"./scripts/check.sh --fast", []string{"scripts/check.sh"}},
		{"go vet ./... && bash scripts/check.sh", []string{"scripts/check.sh"}},
		{"go test ./...", nil},
	}
	for _, tt := range tests {
		assert.Equal(t, tt.want, checkOwnFiles(tt.run, changed), tt.run)
	}
}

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

func approve(t *testing.T, a *app, r *Run, node, decision string) error {
	t.Helper()
	_, err := a.command(t.Context(), nil, pluginsdk.CommandRun{ID: "agents.graph-approve", WorkspaceID: "ws1", Args: json.RawMessage(`{"id":"` + r.ID + `","node":"` + node + `","decision":"` + decision + `"}`)})
	return err
}

func called(core *fakeCore, id string) []json.RawMessage {
	var out []json.RawMessage
	for _, c := range core.snapshot() {
		if c.ID == id {
			out = append(out, c.Args)
		}
	}
	return out
}

func TestApproveAfterStopFails(t *testing.T) {
	a, _, p, r := approvalApp(t, "default")
	turnDone(t, a, "agt_1", 1)
	_, err := a.command(t.Context(), nil, pluginsdk.CommandRun{ID: "agents.graph-stop", WorkspaceID: "ws1", Args: json.RawMessage(`{"id":"` + r.ID + `"}`)})
	require.NoError(t, err)
	assert.ErrorContains(t, approve(t, a, r, "tests", "once"), "run is stopped")
	assert.Zero(t, p.ran())
}

func TestRefireWhileWaitingKeepsOnePending(t *testing.T) {
	a, core, p, r := approvalApp(t, "default")
	turnDone(t, a, "agt_1", 1)
	turnDone(t, a, "agt_1", 2)
	assert.Len(t, called(core, "notify.post"), 1)
	require.NoError(t, approve(t, a, r, "tests", "once"))
	assert.Equal(t, 1, p.ran())
}

func TestStepSec_F2_ApproveNotAgentVisible(t *testing.T) {
	data, err := os.ReadFile("../plugin.json")
	require.NoError(t, err)
	var manifest struct {
		Contributes struct {
			Commands []struct {
				ID    string `json:"id"`
				Agent bool   `json:"agent"`
			} `json:"commands"`
		} `json:"contributes"`
	}
	require.NoError(t, json.Unmarshal(data, &manifest))
	seen := map[string]bool{}
	for _, c := range manifest.Contributes.Commands {
		if c.ID == "agents.graph-approve" {
			seen[c.ID] = true
			assert.False(t, c.Agent)
		}
	}
	assert.True(t, seen["agents.graph-approve"])
	a, _, _, r := approvalApp(t, "default")
	_, err = a.command(t.Context(), nil, pluginsdk.CommandRun{ID: "agents.graph-approve", WorkspaceID: "ws1", Agent: true, Caller: "agt_boss", Args: json.RawMessage(`{"id":"` + r.ID + `","node":"tests","decision":"once"}`)})
	assert.Error(t, err)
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

func TestCommandStepRunsAsCaller(t *testing.T) {
	a, core, _, r := approvalApp(t, "default")
	a.runs[r.ID].Spec.node("tests").Run = ""
	a.runs[r.ID].Spec.node("tests").Command = "notify.post"
	a.runs[r.ID].Spec.node("tests").Args = json.RawMessage(`{"message":"{{run}}"}`)
	turnDone(t, a, "agt_1", 1)
	var got []automation.CommandRequest
	for _, c := range core.snapshot() {
		if c.ID == "notify.post" {
			got = append(got, c)
		}
	}
	require.Len(t, got, 1)
	assert.True(t, got[0].Agent)
	assert.Equal(t, "agt_boss", got[0].Caller)
	assert.JSONEq(t, `{"message":"`+r.ID+`"}`, string(got[0].Args))
	assert.Equal(t, "command", stepMoves(a, r.ID, "tests")[0].Step.AllowedBy)
}

func continueEdge(t *testing.T, a *app, r *Run, edge int) error {
	t.Helper()
	_, err := a.command(t.Context(), nil, pluginsdk.CommandRun{ID: "agents.graph-continue", WorkspaceID: "ws1", Args: json.RawMessage(`{"id":"` + r.ID + `","edge":` + strconv.Itoa(edge) + `}`)})
	return err
}

func TestContinueDeliversHeldRound(t *testing.T) {
	a, core, _, r := stepApp(t, stepResult{ExitCode: 1}, stepResult{ExitCode: 1}, stepResult{ExitCode: 1}, stepResult{ExitCode: 1})
	for turn := 1; turn <= 3; turn++ {
		turnDone(t, a, "agt_1", turn)
	}
	require.NoError(t, continueEdge(t, a, r, 1))
	assert.Len(t, prompts(t, core, "agt_1"), 4)
	assert.Empty(t, a.runs[r.ID].Held)
	turnDone(t, a, "agt_1", 4)
	assert.Len(t, prompts(t, core, "agt_1"), 4)
	assert.Len(t, a.runs[r.ID].Held, 1)
	assert.ErrorContains(t, continueEdge(t, a, r, 0), "edge 0 is not held")
}

func TestCappedAgentEdgeIsOwned(t *testing.T) {
	dir := t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(dir, graphsDir), 0o755))
	data, err := os.ReadFile("testdata/.clubmate/graphs/gate.json")
	require.NoError(t, err)
	capped := strings.Replace(string(data), `"outcome": "changes"}`, `"outcome": "changes", "maxFires": 1}`, 1)
	require.NoError(t, os.WriteFile(filepath.Join(dir, graphsDir, "gate.json"), []byte(capped), 0o644))
	core := &fakeCore{}
	a := testApp(t, core)
	a.sessions = func(context.Context, string) ([]agentsapi.Session, error) {
		return []agentsapi.Session{{ID: "agt_boss", Worktree: dir, Mode: modeBypass}}, nil
	}
	a.workspace = func(context.Context, string) (pluginsdk.Workspace, error) {
		return pluginsdk.Workspace{ID: "ws1", Folders: []pluginsdk.Folder{{Path: dir}}}, nil
	}
	r := runNamed(t, a, "gate")
	assert.NotContains(t, core.ids(), "triggers.add")
	changes := pluginsdk.Event{Topic: eventPrefix + r.outcomeEvent("reviewer"), Source: triggersSource, Payload: json.RawMessage(`{"workspace":"ws1","by":"agt_2","outcome":"changes"}`)}
	a.busEvent(t.Context(), nil, "", changes)
	a.busEvent(t.Context(), nil, "", changes)
	assert.Len(t, prompts(t, core, "agt_1"), 2)
	assert.Len(t, a.runs[r.ID].Held, 1)
}

func TestBypassStillHonoursDeny(t *testing.T) {
	a, _, p, r := approvalApp(t, modeBypass)
	writeSettings(t, filepath.Join(a.home, ".claude", "settings.json"), map[string]any{"permissions": map[string]any{"deny": []string{"Bash(make:*)"}}})
	turnDone(t, a, "agt_1", 1)
	assert.Zero(t, p.ran())
	assert.Equal(t, "denied by rule Bash(make:*)", stepMoves(a, r.ID, "tests")[0].Step.Reason)
}

func blockedStep(t *testing.T) (*app, *fakeCore, *Run) {
	t.Helper()
	a, core, p, r := stepApp(t)
	p.block = true
	a.spawn = func(f func()) { go f() }
	turnDone(t, a, "agt_1", 1)
	testutil.Eventually(t, func() bool { return p.ran() == 1 }, time.Second)
	return a, core, r
}

func TestStopCancelsStepsWhenTriggersAreLeft(t *testing.T) {
	a, core, r := blockedStep(t)
	core.mu.Lock()
	core.errs = map[string]error{"triggers.delete": errors.New("triggers down")}
	core.mu.Unlock()
	stop := func(id string) error {
		_, err := a.command(t.Context(), nil, pluginsdk.CommandRun{ID: id, WorkspaceID: "ws1", Args: json.RawMessage(`{"id":"` + r.ID + `"}`)})
		return err
	}

	assert.ErrorContains(t, stop("agents.graph-stop"), "triggers down")
	testutil.Eventually(t, func() bool {
		m := stepMoves(a, r.ID, "tests")
		return len(m) == 1 && m[0].Step.Reason == reasonStopped
	}, time.Second)
	assert.ErrorContains(t, stop("agents.graph-delete"), "edge triggers are left")
	a.mu.Lock()
	assert.Equal(t, statusStopped, a.runs[r.ID].Status)
	a.mu.Unlock()

	core.mu.Lock()
	core.errs = nil
	core.mu.Unlock()
	require.NoError(t, stop("agents.graph-delete"))
	assert.NotContains(t, a.runs, r.ID)
}

func TestWorkspaceDeleteKillsSteps(t *testing.T) {
	a, _, _ := blockedStep(t)
	a.workspaces = func(context.Context) ([]pluginsdk.Workspace, error) { return nil, nil }
	a.dropWorkspace(t.Context(), "ws1")
	testutil.Eventually(t, func() bool {
		a.mu.Lock()
		defer a.mu.Unlock()
		return len(a.cancels) == 0
	}, time.Second)
}

func TestRestartMarksOpenStepInterrupted(t *testing.T) {
	a, _, _, r := stepApp(t)
	live := a.runs[r.ID]
	live.fire(0, 0, a.now())
	live.Moves[len(live.Moves)-1].Step = &StepMove{Status: stepRunning, Command: "make test"}
	live.fire(0, 0, a.now())
	a.recoverSteps(t.Context())
	moves := stepMoves(a, r.ID, "tests")
	require.Len(t, moves, 2)
	for _, m := range moves {
		assert.False(t, m.Open)
		assert.Equal(t, onError, m.Step.Outcome)
		assert.Equal(t, reasonInterrupted, m.Step.Reason)
	}
	assert.Equal(t, statusStopped, live.Status)
	assert.Equal(t, "Tests error · interrupted", live.Reason)
}

type savedRuns []string

func (s *savedRuns) Save(_ context.Context, r *Run) error {
	*s = append(*s, r.Status+" · "+r.Reason)
	return nil
}

func (s *savedRuns) Remove(context.Context, *Run) error { return nil }

func TestRestartStopsAndSavesAGateRunLeftWithNothingOpen(t *testing.T) {
	a, _, _, r := stepApp(t)
	saved := &savedRuns{}
	a.store = saved
	live := a.runs[r.ID]
	live.Gate = true
	live.Moves[0].Open = false

	a.recoverSteps(t.Context())

	assert.Equal(t, []string{statusStopped + " · " + reasonGateDeadEnd}, []string(*saved))
}

func TestRestartDeliversOwedEdgesAfterReady(t *testing.T) {
	a, core, _, r := stepApp(t)
	live := a.runs[r.ID]
	live.Spec.Edges = append(live.Spec.Edges, Edge{From: "tests", To: "coder", On: onError})
	live.Edges = append(live.Edges, RunEdge{From: "tests", To: "coder", On: onError, Owned: true})
	live.fire(0, 0, a.now())
	live.Moves[len(live.Moves)-1].Step = &StepMove{Status: stepRunning, Command: "make test"}
	coder := live.node("coder").Session
	before := len(prompts(t, core, coder))
	resume := a.recoverSteps(t.Context())
	assert.Len(t, prompts(t, core, coder), before)
	resume(t.Context())
	assert.Len(t, prompts(t, core, coder), before+1)
}

func TestStepSec_C7_CommandStepIsAnAgentCall(t *testing.T) {
	core := &fakeCore{worktrees: gateWorktrees}
	a := testApp(t, core)
	a.sessions = gateSessions
	a.proc, a.spawn = &fakeProc{}, func(f func()) { f() }
	require.NoError(t, trustGraph(t, a, "gate"))
	out, err := a.command(t.Context(), nil, pluginsdk.CommandRun{ID: "agents.graph-run", WorkspaceID: "ws1", Args: json.RawMessage(`{"graph":"gate"}`)})
	require.NoError(t, err)
	r := out.(*Run)
	a.runs[r.ID].Spec.node("tests").Run = ""
	a.runs[r.ID].Spec.node("tests").In = ""
	a.runs[r.ID].Spec.node("tests").Command = "agents.graph-trust"
	a.runs[r.ID].Spec.node("tests").Args = json.RawMessage(`{"graph":"gate"}`)
	turnDone(t, a, r.node("coder").Session, 1)
	var got []automation.CommandRequest
	for _, c := range core.snapshot() {
		if c.ID == "agents.graph-trust" {
			got = append(got, c)
		}
	}
	require.Len(t, got, 1)
	assert.True(t, got[0].Agent)
	assert.Empty(t, got[0].Caller)
}

func TestMainCheckoutOnlyForKnownFolders(t *testing.T) {
	var trees []worktreeInfo
	require.NoError(t, json.Unmarshal([]byte(gateWorktrees), &trees))
	assert.Equal(t, "/repo", mainCheckout(trees, "/wt/coder/sub"))
	assert.Empty(t, mainCheckout(trees, "/elsewhere"))
}

func capIntoStepApp(t *testing.T) (*app, *fakeProc, *Run) {
	t.Helper()
	dir := t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(dir, graphsDir), 0o755))
	graph := `{"nodes":[{"id":"coder","prompt":"p","start":true},{"id":"tests","role":"Tests","run":"make test"}],"edges":[{"from":"coder","to":"tests","maxFires":1},{"from":"tests","to":"coder","on":"outcome","outcome":"fail"}]}`
	require.NoError(t, os.WriteFile(filepath.Join(dir, graphsDir, "capped.json"), []byte(graph), 0o644))
	a := testApp(t, &fakeCore{})
	a.sessions = func(context.Context, string) ([]agentsapi.Session, error) {
		return []agentsapi.Session{{ID: "agt_boss", Worktree: dir, Mode: modeBypass}, {ID: "agt_1", Worktree: dir}}, nil
	}
	a.workspace = func(context.Context, string) (pluginsdk.Workspace, error) {
		return pluginsdk.Workspace{ID: "ws1", Folders: []pluginsdk.Folder{{Path: dir}}}, nil
	}
	p := &fakeProc{}
	a.proc, a.spawn = p, func(f func()) { f() }
	return a, p, runNamed(t, a, "capped")
}

func TestHeldEdgeIntoStepWaitsForContinue(t *testing.T) {
	a, p, r := capIntoStepApp(t)
	p.onRun = func(i int) {
		if i == 0 {
			turnDone(t, a, "agt_1", 2)
		}
	}
	turnDone(t, a, "agt_1", 1)
	assert.Equal(t, 1, p.ran())
	require.Len(t, a.runs[r.ID].Held, 1)
	require.NoError(t, continueEdge(t, a, r, 0))
	assert.Equal(t, 2, p.ran())
	assert.Error(t, continueEdge(t, a, r, 0))
	assert.Equal(t, 2, p.ran())
}

func TestStopWhileResolvingEndsStep(t *testing.T) {
	a, _, p, r := stepApp(t)
	sessions := a.sessions
	a.sessions = func(ctx context.Context, ws string) ([]agentsapi.Session, error) {
		a.mu.Lock()
		live := a.runs[r.ID]
		a.mu.Unlock()
		if live.Status == statusRunning && len(stepMoves(a, r.ID, "tests")) == 1 {
			_, err := a.command(ctx, nil, pluginsdk.CommandRun{ID: "agents.graph-stop", WorkspaceID: "ws1", Args: json.RawMessage(`{"id":"` + r.ID + `"}`)})
			require.NoError(t, err)
		}
		return sessions(ctx, ws)
	}
	turnDone(t, a, "agt_1", 1)
	assert.Zero(t, p.ran())
	m := stepMoves(a, r.ID, "tests")[0]
	assert.Equal(t, stepFinished, m.Step.Status)
	assert.Equal(t, reasonStopped, m.Step.Reason)
	assert.False(t, m.Open)
}

func TestBypassAsksWhenDenyWordAppears(t *testing.T) {
	a, _, p, r := approvalApp(t, modeBypass)
	writeSettings(t, filepath.Join(a.home, ".claude", "settings.json"), map[string]any{"permissions": map[string]any{"deny": []string{"Bash(test:*)"}}})
	turnDone(t, a, "agt_1", 1)
	assert.Zero(t, p.ran())
	assert.Equal(t, stepWaiting, stepMoves(a, r.ID, "tests")[0].Step.Status)
}

func splitApp(t *testing.T, mode string) (*app, *fakeProc, *Run, string, string) {
	t.Helper()
	main, wt := t.TempDir(), t.TempDir()
	data, err := os.ReadFile("testdata/.clubmate/graphs/gate.json")
	require.NoError(t, err)
	require.NoError(t, os.MkdirAll(filepath.Join(wt, graphsDir), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(wt, graphsDir, "gate.json"), data, 0o644))
	core := &fakeCore{worktrees: `[{"repo":"` + main + `","path":"` + main + `","branch":"main","main":true},{"repo":"` + main + `","path":"` + wt + `","branch":"feat"}]`}
	a := testApp(t, core)
	a.sessions = func(context.Context, string) ([]agentsapi.Session, error) {
		return []agentsapi.Session{{ID: "agt_boss", Worktree: wt, Mode: mode}, {ID: "agt_1", Worktree: wt}, {ID: "agt_2", Worktree: wt}}, nil
	}
	a.workspace = func(context.Context, string) (pluginsdk.Workspace, error) {
		return pluginsdk.Workspace{ID: "ws1", Folders: []pluginsdk.Folder{{Path: wt}}}, nil
	}
	p := &fakeProc{}
	a.proc, a.spawn = p, func(f func()) { f() }
	return a, p, runNamed(t, a, "gate"), main, wt
}

func TestStepSec_C8_WorktreeAllowRuleIsIgnored(t *testing.T) {
	allow := map[string]any{"permissions": map[string]any{"allow": []string{"Bash(make test)"}}}
	a, p, r, _, wt := splitApp(t, "default")
	writeSettings(t, filepath.Join(wt, ".claude", "settings.local.json"), allow)
	turnDone(t, a, "agt_1", 1)
	assert.Zero(t, p.ran())
	assert.Equal(t, stepWaiting, stepMoves(a, r.ID, "tests")[0].Step.Status)

	a, p, r, main, _ := splitApp(t, "default")
	writeSettings(t, filepath.Join(main, ".claude", "settings.local.json"), allow)
	a.runs[r.ID].Spec.node("tests").In = inMain
	turnDone(t, a, "agt_1", 1)
	assert.Equal(t, 1, p.ran())
}

func TestAlwaysAllowGoesToMainCheckout(t *testing.T) {
	a, p, r, main, _ := splitApp(t, "default")
	a.runs[r.ID].Spec.node("tests").In = inMain
	turnDone(t, a, "agt_1", 1)
	require.NoError(t, approve(t, a, r, "tests", "always"))
	data, err := os.ReadFile(filepath.Join(main, ".claude", "settings.local.json"))
	require.NoError(t, err)
	assert.Contains(t, string(data), "Bash(make test)")
	turnDone(t, a, "agt_1", 2)
	assert.Equal(t, 2, p.ran())
}

func TestAlwaysAllowRefusedOutsideMainCheckout(t *testing.T) {
	a, p, r, main, _ := splitApp(t, "default")
	turnDone(t, a, "agt_1", 1)
	assert.ErrorContains(t, approve(t, a, r, "tests", "always"), "not the main checkout")
	assert.NoFileExists(t, filepath.Join(main, ".claude", "settings.local.json"))
	require.NoError(t, approve(t, a, r, "tests", "once"))
	assert.Equal(t, 1, p.ran())
}

func TestBypassAsksOnQuotedCommandWithDeny(t *testing.T) {
	a, _, p, r := approvalApp(t, modeBypass)
	writeSettings(t, filepath.Join(a.home, ".claude", "settings.json"), map[string]any{"permissions": map[string]any{"deny": []string{"Bash(rm:*)"}}})
	a.runs[r.ID].Spec.node("tests").Run = `r\m -rf x`
	turnDone(t, a, "agt_1", 1)
	assert.Zero(t, p.ran())
	assert.Equal(t, stepWaiting, stepMoves(a, r.ID, "tests")[0].Step.Status)
}

func TestStepSec_C9_UnknownFolderTrustsNoProjectRules(t *testing.T) {
	a, p, r, _, wt := splitApp(t, "default")
	a.runCommand = (&fakeCore{worktrees: `[]`}).run
	writeSettings(t, filepath.Join(wt, ".claude", "settings.local.json"), map[string]any{"permissions": map[string]any{"allow": []string{"Bash(make test)"}}})
	a.runs[r.ID].Spec.node("tests").In = ""
	turnDone(t, a, "agt_1", 1)
	assert.Zero(t, p.ran())
	assert.Equal(t, stepWaiting, stepMoves(a, r.ID, "tests")[0].Step.Status)
	assert.ErrorContains(t, approve(t, a, r, "tests", "always"), "not the main checkout")
}

func TestBypassAsksOnCompoundCommandWithDeny(t *testing.T) {
	a, _, p, r := approvalApp(t, modeBypass)
	writeSettings(t, filepath.Join(a.home, ".claude", "settings.json"), map[string]any{"permissions": map[string]any{"deny": []string{"Bash(rm:*)"}}})
	a.runs[r.ID].Spec.node("tests").Run = "make test && echo ok"
	turnDone(t, a, "agt_1", 1)
	assert.Zero(t, p.ran())
	assert.Equal(t, stepWaiting, stepMoves(a, r.ID, "tests")[0].Step.Status)
}

func TestCommandStepCannotDiscardAWorktree(t *testing.T) {
	core := &fakeCore{}
	a := testApp(t, core)
	r := &Run{ID: "gr_1", Workspace: "ws1"}
	res := a.commandStep(t.Context(), r, &Node{ID: "rm", Command: "git.worktree-remove", Args: json.RawMessage(`{"discard":true}`)})
	assert.NotZero(t, res.ExitCode)
	assert.Empty(t, called(core, "git.worktree-remove"))
}
