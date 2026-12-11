package graphs

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/testutil"
	"clubmate/pkg/pluginsdk"
	"clubmate/plugins/internal/agentsapi"
	"clubmate/plugins/internal/automation"
	"clubmate/plugins/internal/claudecli"
)

type memStore struct{}

func (memStore) Save(context.Context, *Run) error { return nil }

func (memStore) Remove(context.Context, *Run) error { return nil }

type fakeCore struct {
	mu        sync.Mutex
	calls     []automation.CommandRequest
	next      int
	worktrees string
	errs      map[string]error
	block     map[string]bool
	on        map[string]func()
}

func (f *fakeCore) run(ctx context.Context, req automation.CommandRequest) (json.RawMessage, error) {
	f.mu.Lock()
	f.calls = append(f.calls, req)
	block, err := f.block[req.ID], f.errs[req.ID]
	if !block && err == nil && req.ID != "git.worktrees" {
		f.next++
	}
	next, on := f.next, f.on[req.ID]
	f.mu.Unlock()
	if on != nil {
		on()
	}
	if block {
		<-ctx.Done()
		return nil, ctx.Err()
	}
	if err != nil {
		return nil, err
	}
	switch req.ID {
	case "agents.new":
		return json.RawMessage(fmt.Sprintf(`{"session":"agt_%d"}`, next)), nil
	case "triggers.add":
		return json.RawMessage(fmt.Sprintf(`{"id":"tr_%d"}`, next)), nil
	case "git.worktrees":
		return json.RawMessage(cmp.Or(f.worktrees, `[]`)), nil
	case "agents.transcript":
		return json.RawMessage(`{"entries":[{"kind":"message","text":"edited x.go"}]}`), nil
	}
	return json.RawMessage(`{}`), nil
}

func (f *fakeCore) ids() []string {
	ids := make([]string, 0, len(f.calls))
	for _, c := range f.calls {
		ids = append(ids, c.ID)
	}
	return ids
}

func testApp(t *testing.T, core *fakeCore) *app {
	t.Helper()
	a := newApp()
	a.store = memStore{}
	a.now = func() time.Time { return time.Date(2026, 10, 31, 3, 0, 0, 0, time.UTC) }
	a.runCommand = core.run
	a.callStep = core.run
	a.needs = func(ctx context.Context, workspace string, needs []runNeed) {
		args, err := json.Marshal(runNeedsArgs{Runs: needs})
		require.NoError(t, err)
		_, _ = core.run(ctx, automation.CommandRequest{ID: "fake.needs", WorkspaceID: workspace, Args: args})
	}
	a.summarize = func(context.Context, string, string) (string, error) { return "", claudecli.ErrMissing }
	kv := map[string]json.RawMessage{}
	a.kvGet = func(_ context.Context, key string, out any) (bool, error) {
		raw, ok := kv[key]
		if !ok {
			return false, nil
		}
		return true, json.Unmarshal(raw, out)
	}
	a.kvSet = func(_ context.Context, key string, v any) error {
		raw, err := json.Marshal(v)
		kv[key] = raw
		return err
	}
	a.home = t.TempDir()
	a.managedPath = filepath.Join(a.home, "managed.json")
	a.render = func(context.Context, string) error { return nil }
	a.background = func(f func()) { f() }
	a.procStart = func(int) (time.Time, error) { return time.Time{}, os.ErrNotExist }
	a.sessions = func(context.Context, string) ([]agentsapi.Session, error) {
		return []agentsapi.Session{{ID: "agt_boss", Worktree: "testdata"}}, nil
	}
	a.workspace = func(context.Context, string) (pluginsdk.Workspace, error) {
		return pluginsdk.Workspace{ID: "ws1", Folders: []pluginsdk.Folder{{Path: "testdata"}}}, nil
	}
	close(a.ready)
	return a
}

func runGraph(t *testing.T, a *app) *Run {
	t.Helper()
	return runNamed(t, a, "review-loop")
}

func runNamed(t *testing.T, a *app, graph string) *Run {
	t.Helper()
	return runWith(t, a, graph, "add a flag")
}

func trustGraph(t *testing.T, a *app, graph string) error {
	t.Helper()
	_, err := a.command(t.Context(), nil, pluginsdk.CommandRun{ID: "agents.graph-trust", WorkspaceID: "ws1", Args: json.RawMessage(`{"graph":"` + graph + `"}`)})
	return err
}

func runWith(t *testing.T, a *app, graph, input string) *Run {
	t.Helper()
	require.NoError(t, trustGraph(t, a, graph))
	args, err := json.Marshal(runArgs{Graph: graph, Input: input})
	require.NoError(t, err)
	out, err := a.command(t.Context(), nil, pluginsdk.CommandRun{
		ID:          "agents.graph-run",
		WorkspaceID: "ws1",
		Args:        args,
		Agent:       true,
		Caller:      "agt_boss",
	})
	require.NoError(t, err)
	r, ok := out.(*Run)
	require.True(t, ok)
	return r
}

func TestRunInstantiatesGraph(t *testing.T) {
	core := &fakeCore{}
	r := runGraph(t, testApp(t, core))

	assert.Equal(t, []string{"agents.new", "agents.new", "triggers.add", "triggers.add", "triggers.add", "agents.prompt"}, core.ids())
	for _, c := range core.calls {
		assert.True(t, c.Agent)
		assert.Equal(t, "agt_boss", c.Caller)
	}
	assert.Equal(t, []RunNode{{ID: "coder", Role: "Coder", Start: true, Session: "agt_1"}, {ID: "reviewer", Role: "Reviewer", Session: "agt_2"}}, r.Nodes)
	assert.Equal(t, "tr_4", r.Edges[1].Trigger)

	var node newArgs
	require.NoError(t, json.Unmarshal(core.calls[1].Args, &node))
	assert.Equal(t, []string{r.ID, r.Title}, []string{node.Run, node.RunTitle})
	assert.Equal(t, []agentsapi.RunAfter{{Role: "Coder", On: onDone}, {Role: "Coder", On: onError}}, node.RunAfter)
	assert.Equal(t, []string{"Coder"}, node.RunNext)

	var done, outcome triggerArgs
	require.NoError(t, json.Unmarshal(core.calls[2].Args, &done))
	require.NoError(t, json.Unmarshal(core.calls[3].Args, &outcome))
	assert.Equal(t, agentsapi.TopicTurn, done.On)
	assert.JSONEq(t, `{"session":"agt_1","status":"done"}`, done.Match)
	assert.Equal(t, "event.graph."+r.ID+".reviewer", outcome.On)
	assert.JSONEq(t, `{"by":"agt_2","outcome":"changes"}`, outcome.Match)

	var toReviewer, kickoff promptArgs
	require.NoError(t, json.Unmarshal([]byte(done.Args), &toReviewer))
	require.NoError(t, json.Unmarshal(core.calls[5].Args, &kickoff))
	assert.Equal(t, "agt_2", toReviewer.Session)
	assert.Contains(t, toReviewer.Text, "Review the latest commits of session agt_1")
	assert.Contains(t, toReviewer.Text, `name "graph.`+r.ID+`.reviewer"`)
	assert.Contains(t, toReviewer.Text, "Its last reply (possibly cut; the whole transcript is in the clubmate tool agents_transcript {\"session\":\"agt_1\"}):\n\n{{payload.reply}}")
	assert.Equal(t, "agt_1", kickoff.Session)
	assert.Contains(t, kickoff.Text, "Task: add a flag")
}

func TestRunIsListedWhileItsNodesStart(t *testing.T) {
	core := &fakeCore{}
	a := testApp(t, core)
	var listed []runRow
	core.on = map[string]func(){"agents.new": func() {
		out, err := a.command(t.Context(), nil, pluginsdk.CommandRun{ID: "agents.graph-list", WorkspaceID: "ws1"})
		require.NoError(t, err)
		listed = out.(listResult).Runs
	}}

	r := runGraph(t, a)

	require.Len(t, listed, 1)
	assert.Equal(t, [2]string{r.ID, statusRunning}, [2]string{listed[0].ID, listed[0].Status})
}

func TestStopWhileNodesStartAbandonsTheRun(t *testing.T) {
	core := &fakeCore{}
	a := testApp(t, core)
	require.NoError(t, trustGraph(t, a, "review-loop"))
	var shown shownRun
	var stopped any
	var once sync.Once
	var news int
	core.on = map[string]func(){"agents.new": func() {
		if news++; news < 2 {
			return
		}
		once.Do(func() {
			out, err := a.command(t.Context(), nil, pluginsdk.CommandRun{ID: "agents.graph-list", WorkspaceID: "ws1"})
			require.NoError(t, err)
			id := json.RawMessage(`{"id":"` + out.(listResult).Runs[0].ID + `"}`)
			out, err = a.command(t.Context(), nil, pluginsdk.CommandRun{ID: "agents.graph-show", WorkspaceID: "ws1", Args: id})
			require.NoError(t, err)
			shown = out.(shownRun)
			stopped, err = a.command(t.Context(), nil, pluginsdk.CommandRun{ID: "agents.graph-stop", WorkspaceID: "ws1", Args: id})
			require.NoError(t, err)
		})
	}}

	_, err := a.command(t.Context(), nil, pluginsdk.CommandRun{ID: "agents.graph-run", WorkspaceID: "ws1", Args: json.RawMessage(`{"graph":"review-loop","input":"x"}`)})

	require.ErrorContains(t, err, "was stopped while its nodes started")
	assert.Equal(t, 1, shown.Number)
	assert.Equal(t, [2]string{"agt_1", ""}, [2]string{shown.Nodes[0].Session, shown.Nodes[1].Session})
	assert.Equal(t, "starting", shown.Nodes[1].Status)
	assert.Equal(t, statusStopped, stopped.(*Run).Status)
	assert.NotContains(t, core.ids(), "agents.prompt")
	assert.Contains(t, core.ids(), "agents.close")
	out, err := a.command(t.Context(), nil, pluginsdk.CommandRun{ID: "agents.graph-list", WorkspaceID: "ws1"})
	require.NoError(t, err)
	assert.Empty(t, out.(listResult).Runs)
}

func TestStopWhileNodesStartCreatesNoFurtherSessionOrTrigger(t *testing.T) {
	core := &fakeCore{}
	a := testApp(t, core)
	dir := filepath.Join(a.home, graphsDir)
	require.NoError(t, os.MkdirAll(dir, 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "trio.json"), []byte(`{"nodes":[{"id":"a","role":"A","start":true,"prompt":"a"},{"id":"b","role":"B","prompt":"b"},{"id":"c","role":"C","prompt":"c"}],"edges":[{"from":"a","to":"b","on":"done"},{"from":"b","to":"c","on":"done"}]}`), 0o644))
	require.NoError(t, trustGraph(t, a, "trio"))
	var once sync.Once
	core.on = map[string]func(){"agents.new": func() {
		once.Do(func() {
			out, err := a.command(t.Context(), nil, pluginsdk.CommandRun{ID: "agents.graph-list", WorkspaceID: "ws1"})
			require.NoError(t, err)
			_, err = a.command(t.Context(), nil, pluginsdk.CommandRun{ID: "agents.graph-stop", WorkspaceID: "ws1", Args: json.RawMessage(`{"id":"` + out.(listResult).Runs[0].ID + `"}`)})
			require.NoError(t, err)
		})
	}}

	_, err := a.command(t.Context(), nil, pluginsdk.CommandRun{ID: "agents.graph-run", WorkspaceID: "ws1", Args: json.RawMessage(`{"graph":"trio"}`)})

	require.ErrorContains(t, err, "was stopped while its nodes started")
	assert.Len(t, slices.DeleteFunc(core.ids(), func(id string) bool { return id != "agents.new" }), 1)
	assert.NotContains(t, core.ids(), "triggers.add")
	assert.Contains(t, core.ids(), "agents.close")
}

func TestStopDuringKickoffPromptsNoFurtherStartNode(t *testing.T) {
	core := &fakeCore{}
	a := testApp(t, core)
	dir := filepath.Join(a.home, graphsDir)
	require.NoError(t, os.MkdirAll(dir, 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "pair.json"), []byte(`{"nodes":[{"id":"a","role":"A","start":true,"prompt":"a"},{"id":"b","role":"B","start":true,"prompt":"b"}],"edges":[]}`), 0o644))
	var once sync.Once
	core.on = map[string]func(){"agents.prompt": func() {
		once.Do(func() {
			out, err := a.command(t.Context(), nil, pluginsdk.CommandRun{ID: "agents.graph-list", WorkspaceID: "ws1"})
			require.NoError(t, err)
			_, err = a.command(t.Context(), nil, pluginsdk.CommandRun{ID: "agents.graph-stop", WorkspaceID: "ws1", Args: json.RawMessage(`{"id":"` + out.(listResult).Runs[0].ID + `"}`)})
			require.NoError(t, err)
		})
	}}

	_, err := a.command(t.Context(), nil, pluginsdk.CommandRun{ID: "agents.graph-run", WorkspaceID: "ws1", Args: json.RawMessage(`{"graph":"pair"}`)})

	require.ErrorContains(t, err, "was stopped while its nodes started")
	assert.Len(t, slices.DeleteFunc(core.ids(), func(id string) bool { return id != "agents.prompt" }), 1)
	out, err := a.command(t.Context(), nil, pluginsdk.CommandRun{ID: "agents.graph-list", WorkspaceID: "ws1"})
	require.NoError(t, err)
	require.Len(t, out.(listResult).Runs, 1)
	assert.Equal(t, statusStopped, out.(listResult).Runs[0].Status)
}

func TestRunStartsNodeWithModel(t *testing.T) {
	core := &fakeCore{}
	a := testApp(t, core)
	dir := filepath.Join(a.home, graphsDir)
	require.NoError(t, os.MkdirAll(dir, 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "solo.json"), []byte(`{"nodes":[{"id":"r","prompt":"p","start":true,"model":"fable","effort":"high"}]}`), 0o644))
	runNamed(t, a, "solo")
	node := called(core, "agents.new")[0]
	assert.JSONEq(t, `"fable"`, string(mustField(t, node, "model")))
	assert.JSONEq(t, `"high"`, string(mustField(t, node, "effort")))
}

func TestRunCreatesNoSessionOrTriggerForSteps(t *testing.T) {
	core := &fakeCore{}
	a := testApp(t, core)
	r := runNamed(t, a, "gate")
	assert.Equal(t, []string{"agents.new", "agents.new", "triggers.add", "agents.prompt"}, slices.DeleteFunc(core.ids(), func(id string) bool { return id == "git.worktrees" }))
	assert.JSONEq(t, `true`, string(mustField(t, called(core, "agents.new")[0], "afk")))
	assert.Empty(t, r.node("tests").Session)
	assert.True(t, r.node("tests").Step)
	assert.True(t, r.Edges[0].Owned)
	assert.Empty(t, r.Edges[0].Trigger)
	assert.False(t, r.Edges[5].Owned)
	assert.NotEmpty(t, r.Edges[5].Trigger)
	assert.Equal(t, 50, r.MaxSteps)
}

func mustField(t *testing.T, raw json.RawMessage, key string) json.RawMessage {
	t.Helper()
	var m map[string]json.RawMessage
	require.NoError(t, json.Unmarshal(raw, &m))
	require.Contains(t, m, key)
	return m[key]
}

func TestDoneEdgeLeavesQuestionsToAsksEdge(t *testing.T) {
	g := &Graph{Name: "g", Nodes: []Node{{ID: "a", Prompt: "p", Start: true}, {ID: "b", Prompt: "p"}}, Edges: []Edge{{From: "a", To: "b", On: onDone}, {From: "a", To: "b", On: onAsks}}}
	r, err := newRun(g, "ws1", "", false, "", time.Now())
	require.NoError(t, err)
	r.Nodes[0].Session, r.Nodes[1].Session = "agt_a", "agt_b"
	x := &runner{run: r}

	done, err := x.edgeTrigger(g, g.Edges[0])

	require.NoError(t, err)
	assert.JSONEq(t, `{"session":"agt_a","status":"done","asks":false}`, done.Match)
}

func TestHandoffRepointsEdges(t *testing.T) {
	core := &fakeCore{}
	a := testApp(t, core)
	r := runGraph(t, a)
	core.calls = nil
	a.sessions = func(context.Context, string) ([]agentsapi.Session, error) {
		return []agentsapi.Session{{ID: "agt_boss"}, {ID: "agt_1", Status: agentsapi.StatusClosed}, {ID: "agt_9", HandoffFrom: "agt_1"}}, nil
	}

	a.sessionChanged(t.Context(), agentsapi.Changed{Workspace: "ws1", Session: "agt_9", Kind: "created"})

	assert.Equal(t, []string{"triggers.update", "triggers.update", "triggers.update"}, core.ids())
	assert.Equal(t, RunNode{ID: "coder", Role: "Coder", Start: true, Session: "agt_9", HandedOff: true}, a.runs[r.ID].Nodes[0])
	var done, back updateArgs
	require.NoError(t, json.Unmarshal(core.calls[0].Args, &done))
	require.NoError(t, json.Unmarshal(core.calls[1].Args, &back))
	assert.Equal(t, r.Edges[0].Trigger, done.ID)
	assert.JSONEq(t, `{"session":"agt_9","status":"done"}`, done.Match)
	var toCoder promptArgs
	require.NoError(t, json.Unmarshal([]byte(back.Args), &toCoder))
	assert.Equal(t, "agt_9", toCoder.Session)
	assert.Contains(t, toCoder.Text, "Implement the task in this worktree")
}

func TestRunStopsAtTurnBudget(t *testing.T) {
	core := &fakeCore{}
	a := testApp(t, core)
	a.spawn = func(f func()) { f() }
	r := runGraph(t, a)
	core.calls = nil

	changes := pluginsdk.Event{Source: triggersSource, Topic: eventPrefix + r.outcomeEvent("reviewer"), Payload: json.RawMessage(`{"workspace":"ws1","by":"agt_2","outcome":"changes"}`)}
	for range r.MaxTurns / 2 {
		a.countTurn(t.Context(), agentsapi.Turn{Workspace: "ws1", Session: "agt_1", Status: "done"}, agentsSource)
		a.busEvent(t.Context(), nil, "", changes)
		a.countTurn(t.Context(), agentsapi.Turn{Workspace: "ws1", Session: "agt_2", Status: "done"}, agentsSource)
	}

	assert.Equal(t, statusStopped, a.runs[r.ID].Status)
	assert.Equal(t, "turn budget of 12 reached", a.runs[r.ID].Reason)
	assert.Equal(t, []string{"triggers.delete", "triggers.delete", "triggers.delete"}, slices.DeleteFunc(core.ids(), func(id string) bool { return id == "agents.transcript" }))
}

func TestUserTurnSkipsTurnBudget(t *testing.T) {
	a := testApp(t, &fakeCore{})
	r := runGraph(t, a)
	a.countTurn(t.Context(), agentsapi.Turn{Workspace: "ws1", Session: "agt_1", Turn: 1, Status: "done"}, agentsSource)
	a.countTurn(t.Context(), agentsapi.Turn{Workspace: "ws1", Session: "agt_2", Turn: 1, Status: "done"}, agentsSource)

	a.countTurn(t.Context(), agentsapi.Turn{Workspace: "ws1", Session: "agt_2", Turn: 2, Status: "done"}, agentsSource)

	run := a.runs[r.ID]
	assert.Equal(t, 2, run.Turns)
	assert.True(t, run.Moves[len(run.Moves)-1].User)
}

func TestHandoffTurnSpendsTurnBudget(t *testing.T) {
	a := testApp(t, &fakeCore{})
	r := runGraph(t, a)
	a.countTurn(t.Context(), agentsapi.Turn{Workspace: "ws1", Session: "agt_1", Turn: 1, Status: "closed"}, agentsSource)
	a.sessions = func(context.Context, string) ([]agentsapi.Session, error) {
		return []agentsapi.Session{{ID: "agt_boss"}, {ID: "agt_1", Status: agentsapi.StatusClosed}, {ID: "agt_9", HandoffFrom: "agt_1"}}, nil
	}
	a.sessionChanged(t.Context(), agentsapi.Changed{Workspace: "ws1", Session: "agt_9", Kind: "created"})

	a.countTurn(t.Context(), agentsapi.Turn{Workspace: "ws1", Session: "agt_9", Turn: 1, Status: "done"}, agentsSource)

	assert.Equal(t, 2, a.runs[r.ID].Turns)
}

func TestOutcomeInNewUserTurnIsNotLate(t *testing.T) {
	a := testApp(t, &fakeCore{})
	at := time.Date(2026, 11, 26, 10, 0, 0, 0, time.UTC)
	a.now = func() time.Time { return at }
	r := runGraph(t, a)
	a.countTurn(t.Context(), agentsapi.Turn{Workspace: "ws1", Session: "agt_1", Turn: 1, Status: "done"}, agentsSource)
	a.countTurn(t.Context(), agentsapi.Turn{Workspace: "ws1", Session: "agt_2", Turn: 1, Status: "done"}, agentsSource)
	at = at.Add(5 * time.Second)
	a.sessionChanged(t.Context(), agentsapi.Changed{Workspace: "ws1", Session: "agt_2", Kind: agentsapi.ChangeStatus, Status: "running"})
	at = at.Add(5 * time.Second)

	a.busEvent(t.Context(), nil, "", pluginsdk.Event{Source: triggersSource, Topic: eventPrefix + r.outcomeEvent("reviewer"), Payload: json.RawMessage(`{"workspace":"ws1","by":"agt_2","outcome":"changes"}`)})

	moves := a.runs[r.ID].Moves
	assert.Nil(t, moves[1].Fired)
	assert.True(t, moves[2].User)
	assert.Equal(t, []int{1}, moves[2].Fired)
}

func TestRunningAgainInOneTurnKeepsBegan(t *testing.T) {
	a := testApp(t, &fakeCore{})
	at := time.Date(2026, 11, 26, 10, 0, 0, 0, time.UTC)
	a.now = func() time.Time { return at }
	r := runGraph(t, a)
	a.countTurn(t.Context(), agentsapi.Turn{Workspace: "ws1", Session: "agt_1", Turn: 1, Status: "done"}, agentsSource)
	running := agentsapi.Changed{Workspace: "ws1", Session: "agt_1", Kind: agentsapi.ChangeStatus, Status: "running"}
	at = at.Add(time.Second)
	a.sessionChanged(t.Context(), running)
	began := at

	at = at.Add(time.Second)
	a.sessionChanged(t.Context(), running)

	assert.Equal(t, began, a.runs[r.ID].node("coder").Began)
}

func TestRunClockIsUTC(t *testing.T) {
	assert.Equal(t, time.UTC, newApp().now().Location())
}

func TestWaitingTurnSkipsTurnBudget(t *testing.T) {
	a := testApp(t, &fakeCore{})
	r := runGraph(t, a)
	a.countTurn(t.Context(), agentsapi.Turn{Workspace: "ws1", Session: "agt_2", Status: "waiting"}, agentsSource)
	assert.Zero(t, a.runs[r.ID].Turns)
}

func soloRun(t *testing.T, a *app) *Run {
	t.Helper()
	return graphRun(t, a, `{"nodes":[{"id":"tidy","prompt":"Tidy.","start":true,"outcomes":["changed"]},{"id":"tests","prompt":"Test."}],"edges":[{"from":"tidy","to":"tests","on":"outcome","outcome":"changed"}]}`)
}

func graphRun(t *testing.T, a *app, graph string) *Run {
	t.Helper()
	dir := t.TempDir()
	graphs := filepath.Join(dir, graphsDir)
	require.NoError(t, os.MkdirAll(graphs, 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(graphs, "solo"+graphExt), []byte(graph), 0o644))
	a.sessions = func(context.Context, string) ([]agentsapi.Session, error) {
		return []agentsapi.Session{{ID: "agt_boss", Worktree: dir}}, nil
	}
	a.workspace = func(context.Context, string) (pluginsdk.Workspace, error) {
		return pluginsdk.Workspace{ID: "ws1", Folders: []pluginsdk.Folder{{Path: dir}}}, nil
	}
	return runWith(t, a, "solo", "")
}

func TestFailedNodeWithoutErrorEdgeEndsTheRun(t *testing.T) {
	a := testApp(t, &fakeCore{})
	a.spawn = func(f func()) { f() }
	var rechecks []func()
	a.later = func(_ time.Duration, f func()) { rechecks = append(rechecks, f) }
	r := soloRun(t, a)

	a.countTurn(t.Context(), agentsapi.Turn{Workspace: "ws1", Session: "agt_1", Turn: 1, Status: "error", Reply: "You've hit your weekly limit"}, agentsSource)
	assert.Equal(t, statusRunning, a.runs[r.ID].Status)
	require.Len(t, rechecks, 1)

	now := a.now()
	a.now = func() time.Time { return now.Add(a.outcomeWait) }
	rechecks[0]()

	assert.Equal(t, statusStopped, a.runs[r.ID].Status)
	assert.Equal(t, "tidy failed: You've hit your weekly limit", a.runs[r.ID].Reason)
}

func TestOutcomeReportedAfterTheFailedTurnKeepsTheRun(t *testing.T) {
	a := testApp(t, &fakeCore{})
	a.spawn = func(f func()) { f() }
	var rechecks []func()
	a.later = func(_ time.Duration, f func()) { rechecks = append(rechecks, f) }
	r := soloRun(t, a)

	a.countTurn(t.Context(), agentsapi.Turn{Workspace: "ws1", Session: "agt_1", Turn: 1, Status: "error"}, agentsSource)
	a.busEvent(t.Context(), nil, "", pluginsdk.Event{Source: triggersSource, Topic: eventPrefix + r.outcomeEvent("tidy"), Payload: json.RawMessage(`{"workspace":"ws1","by":"agt_1","outcome":"changed"}`)})
	now := a.now()
	a.now = func() time.Time { return now.Add(a.outcomeWait) }
	for _, f := range rechecks {
		f()
	}

	assert.Equal(t, statusRunning, a.runs[r.ID].Status)
}

func TestFailedNodeThatTheAgentsPluginContinuesKeepsTheRun(t *testing.T) {
	a := testApp(t, &fakeCore{})
	var rechecks []func()
	a.later = func(_ time.Duration, f func()) { rechecks = append(rechecks, f) }
	r := soloRun(t, a)

	a.countTurn(t.Context(), agentsapi.Turn{Workspace: "ws1", Session: "agt_1", Turn: 1, Status: "error", Continues: true}, agentsSource)

	assert.Equal(t, statusRunning, a.runs[r.ID].Status)
	assert.Empty(t, rechecks)
}

func TestFailedNodeEndsTheRunAfterAnOutcomeWaitThatStartedLater(t *testing.T) {
	a := testApp(t, &fakeCore{})
	a.spawn = func(f func()) { f() }
	clock := a.now()
	a.now = func() time.Time { return clock }
	type timer struct {
		at time.Time
		f  func()
	}
	var timers []timer
	a.later = func(d time.Duration, f func()) { timers = append(timers, timer{clock.Add(d), f}) }
	r := graphRun(t, a, `{"nodes":[{"id":"lint","prompt":"Lint.","start":true},{"id":"tidy","prompt":"Tidy.","start":true,"outcomes":["changed"]},{"id":"tests","prompt":"Test.","outcomes":["red"]}],"edges":[{"from":"tidy","to":"tests","on":"outcome","outcome":"changed"},{"from":"tests","to":"tidy","on":"outcome","outcome":"red"}]}`)
	turn := func(session, status string) {
		a.countTurn(t.Context(), agentsapi.Turn{Workspace: "ws1", Session: session, Turn: 1, Status: status, Reply: "boom"}, agentsSource)
	}

	turn("agt_2", "done")
	clock = clock.Add(10 * time.Second)
	turn("agt_1", "error")
	clock = clock.Add(2 * time.Second)
	a.busEvent(t.Context(), nil, "", pluginsdk.Event{Source: triggersSource, Topic: eventPrefix + r.outcomeEvent("tidy"), Payload: json.RawMessage(`{"workspace":"ws1","by":"agt_2","outcome":"changed"}`)})
	clock = clock.Add(8 * time.Second)
	turn("agt_3", "done")
	for len(timers) > 0 {
		next := timers[0]
		timers = timers[1:]
		clock = next.at
		next.f()
	}

	assert.Equal(t, statusStopped, a.runs[r.ID].Status)
	assert.Equal(t, "lint failed: boom", a.runs[r.ID].Reason)
}

func TestRestartedPluginEndsTheRunOfAFailedNode(t *testing.T) {
	tests := []struct {
		name      string
		continues bool
		unmarked  bool
		want      string
	}{
		{"failed turn", false, false, statusStopped},
		{"failed turn the agents plugin continues", true, false, statusRunning},
		{"run saved before its failed move was marked for a check", false, true, statusRunning},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			a := testApp(t, &fakeCore{})
			a.later = func(time.Duration, func()) {}
			r := soloRun(t, a)
			a.countTurn(t.Context(), agentsapi.Turn{Workspace: "ws1", Session: "agt_1", Turn: 1, Status: "error", Continues: tt.continues}, agentsSource)
			saved, err := json.Marshal(a.runs[r.ID])
			require.NoError(t, err)

			b := testApp(t, &fakeCore{})
			var loaded Run
			require.NoError(t, json.Unmarshal(saved, &loaded))
			if tt.unmarked {
				for i := range loaded.Moves {
					loaded.Moves[i].Recheck = false
				}
			}
			b.runs[r.ID] = &loaded
			now := a.now()
			b.now = func() time.Time { return now.Add(b.outcomeWait) }
			b.recoverSteps(t.Context())(t.Context())

			assert.Equal(t, tt.want, b.runs[r.ID].Status)
		})
	}
}

func TestFailedNodeWithErrorEdgeKeepsTheRun(t *testing.T) {
	a := testApp(t, &fakeCore{})
	r := runGraph(t, a)

	a.countTurn(t.Context(), agentsapi.Turn{Workspace: "ws1", Session: "agt_1", Turn: 1, Status: "error"}, agentsSource)

	assert.Equal(t, statusRunning, a.runs[r.ID].Status)
}

func TestEndOutcomeFinishesRun(t *testing.T) {
	core := &fakeCore{}
	a := testApp(t, core)
	r := runGraph(t, a)
	core.calls = nil
	topic := eventPrefix + r.outcomeEvent("reviewer")

	a.busEvent(t.Context(), nil, "", pluginsdk.Event{Source: triggersSource, Topic: topic, Payload: json.RawMessage(`{"workspace":"ws1","by":"agt_1","outcome":"approved"}`)})
	assert.Equal(t, statusRunning, a.runs[r.ID].Status)

	a.busEvent(t.Context(), nil, "", pluginsdk.Event{Source: triggersSource, Topic: topic, Payload: json.RawMessage(`{"workspace":"ws1","by":"agt_2","outcome":"approved"}`)})
	assert.Equal(t, statusStopped, a.runs[r.ID].Status)
	assert.Equal(t, "reviewer reported approved", a.runs[r.ID].Reason)
	assert.Equal(t, []string{"triggers.delete", "triggers.delete", "triggers.delete"}, core.ids())
}

func TestOwnerlessAgentRunMayDeleteItsTriggers(t *testing.T) {
	core := &fakeCore{}
	a := testApp(t, core)
	require.NoError(t, trustGraph(t, a, "review-loop"))
	out, err := a.command(t.Context(), nil, pluginsdk.CommandRun{ID: "agents.graph-run", WorkspaceID: "ws1", Agent: true, Args: json.RawMessage(`{"graph":"review-loop"}`)})
	require.NoError(t, err)
	r, ok := out.(*Run)
	require.True(t, ok)
	core.calls = nil

	_, err = a.command(t.Context(), nil, pluginsdk.CommandRun{ID: "agents.graph-stop", WorkspaceID: "ws1", Args: json.RawMessage(`{"id":"` + r.ID + `"}`)})
	require.NoError(t, err)

	deletes := slices.DeleteFunc(slices.Clone(core.calls), func(req automation.CommandRequest) bool { return req.ID != "triggers.delete" })
	require.Len(t, deletes, 3)
	for _, req := range deletes {
		assert.True(t, automation.Allowed(pluginsdk.CommandRun{Agent: req.Agent, Caller: req.Caller}, automation.Action{Workspace: "ws1"}, nil))
	}
}

func TestRunUnwindsWhenATriggerFails(t *testing.T) {
	core := &fakeCore{}
	a := testApp(t, core)
	a.runCommand = func(ctx context.Context, req automation.CommandRequest) (json.RawMessage, error) {
		if req.ID == "triggers.add" && len(core.calls) == 3 {
			core.calls = append(core.calls, req)
			return nil, fmt.Errorf("boom")
		}
		return core.run(ctx, req)
	}

	_, err := a.command(t.Context(), nil, pluginsdk.CommandRun{ID: "agents.graph-run", WorkspaceID: "ws1", Args: json.RawMessage(`{"graph":"review-loop"}`)})

	assert.ErrorContains(t, err, "connect reviewer → coder: boom")
	assert.Equal(t, []string{"agents.new", "agents.new", "triggers.add", "triggers.add", "triggers.delete", "agents.close", "agents.close"}, core.ids())
	assert.Empty(t, a.runs)
}

func TestFailedStartLogsCleanupErrors(t *testing.T) {
	core := &fakeCore{}
	a := testApp(t, core)
	a.runCommand = func(ctx context.Context, req automation.CommandRequest) (json.RawMessage, error) {
		switch {
		case req.ID == "triggers.add" && len(core.calls) == 3:
			return nil, fmt.Errorf("boom")
		case req.ID == "triggers.delete" || req.ID == "agents.close":
			return nil, fmt.Errorf("%s stuck", req.ID)
		}
		return core.run(ctx, req)
	}
	r, w, err := os.Pipe()
	require.NoError(t, err)
	stderr := os.Stderr
	os.Stderr = w
	t.Cleanup(func() { os.Stderr = stderr })

	_, err = a.command(t.Context(), nil, pluginsdk.CommandRun{ID: "agents.graph-run", WorkspaceID: "ws1", Args: json.RawMessage(`{"graph":"review-loop"}`)})

	require.Error(t, err)
	require.NoError(t, w.Close())
	logged, err := io.ReadAll(r)
	require.NoError(t, err)
	assert.Contains(t, string(logged), "triggers.delete stuck")
	assert.Contains(t, string(logged), "close session agt_1: agents.close stuck")
	assert.Contains(t, string(logged), "close session agt_2: agents.close stuck")
}

func TestListWithoutProjectGraphsOrRuns(t *testing.T) {
	a := testApp(t, &fakeCore{})
	a.workspace = func(context.Context, string) (pluginsdk.Workspace, error) {
		return pluginsdk.Workspace{ID: "ws1", Folders: []pluginsdk.Folder{{Path: t.TempDir()}}}, nil
	}
	out, err := a.command(t.Context(), nil, pluginsdk.CommandRun{ID: "agents.graph-list", WorkspaceID: "ws1"})
	require.NoError(t, err)
	raw, err := json.Marshal(out)
	require.NoError(t, err)
	var res struct {
		Graphs []graphFile     `json:"graphs"`
		Runs   json.RawMessage `json:"runs"`
	}
	require.NoError(t, json.Unmarshal(raw, &res))
	require.Len(t, res.Graphs, 6)
	assert.Equal(t, []any{"pr-walkthrough", true}, []any{res.Graphs[4].Name, res.Graphs[4].Builtin})
	assert.JSONEq(t, `[]`, string(res.Runs))
}

func TestCommandAnswersBeforeRender(t *testing.T) {
	a := testApp(t, &fakeCore{})
	a.background = func(f func()) { go f() }
	release, rendered := make(chan struct{}), make(chan string, 8)
	a.render = func(_ context.Context, ws string) error {
		<-release
		rendered <- ws
		return nil
	}
	a.mu.Lock()
	a.touch("ws1")
	a.mu.Unlock()
	done := make(chan error, 1)
	go func() {
		_, err := a.command(t.Context(), nil, pluginsdk.CommandRun{ID: "agents.graph-list", WorkspaceID: "ws1"})
		done <- err
	}()
	select {
	case err := <-done:
		require.NoError(t, err)
	case <-time.After(testutil.Timeout(time.Second)):
		t.Fatal("agents.graph-list waited for the render")
	}
	close(release)
	select {
	case ws := <-rendered:
		assert.Equal(t, "ws1", ws)
	case <-time.After(testutil.Timeout(time.Second)):
		t.Fatal("ws1 was never rendered")
	}
}

func TestListCallsNoOtherPlugin(t *testing.T) {
	core := &fakeCore{}
	a := testApp(t, core)
	out, err := a.command(t.Context(), nil, pluginsdk.CommandRun{ID: "agents.graph-list", WorkspaceID: "ws1"})
	require.NoError(t, err)
	require.Greater(t, len(out.(listResult).Graphs), 2)
	assert.Empty(t, core.ids())
}

func TestRunFromSectionSelectsNewRun(t *testing.T) {
	core := &fakeCore{}
	a := testApp(t, core)
	var chosen string
	a.choose = func(_ context.Context, _, id string) error {
		chosen = id
		return nil
	}

	require.NoError(t, a.startGraph(t.Context(), "ws1", "review-loop", "{{x}}"))
	assert.Equal(t, draft{graph: "review-loop", input: "{{x}}", err: "Input: must not contain {{."}, a.drafts["ws1"])
	assert.Empty(t, chosen)

	require.NoError(t, a.startGraph(t.Context(), "ws1", "review-loop", "add a flag"))
	require.Len(t, a.runs, 1)
	for id, r := range a.runs {
		assert.Equal(t, id, chosen)
		assert.False(t, r.Agent)
	}
	assert.Empty(t, a.drafts)
	assert.False(t, core.calls[0].Agent)
}

func TestOnlyAPageRunShowsInAgents(t *testing.T) {
	a := testApp(t, &fakeCore{})
	a.choose = func(context.Context, string, string) error { return nil }
	var shown []string
	a.showRun = func(_ context.Context, _, run string) error {
		shown = append(shown, run)
		return nil
	}
	require.NoError(t, trustGraph(t, a, "review-loop"))
	require.NoError(t, a.startGraph(t.Context(), "ws1", "review-loop", "from the phone"))
	assert.Empty(t, shown)
	require.NoError(t, a.startGraph(fromPage(t.Context()), "ws1", "review-loop", "from Agents"))
	assert.Len(t, shown, 1)
}
