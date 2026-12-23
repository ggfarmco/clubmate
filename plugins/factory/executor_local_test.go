package main

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/testutil"
	"clubmate/pkg/cmdid"
	"clubmate/pkg/contract"
	"clubmate/plugins/internal/agentsapi"
)

const execWS = "ws_1"

type recordedCall struct {
	ID   string
	Args map[string]any
}

type fakeAgentsHost struct {
	*memKV
	mu         sync.Mutex
	calls      []recordedCall
	rows       map[string]map[string]any
	worktrees  []map[string]any
	models     map[string]any
	transcript map[string]any
	fails      map[string]error
}

func newFakeAgentsHost() *fakeAgentsHost {
	return &fakeAgentsHost{
		memKV:     newMemKV(),
		rows:      map[string]map[string]any{},
		worktrees: []map[string]any{{"repo": "/r", "path": "/r", "branch": "main"}},
	}
}

func (f *fakeAgentsHost) RunCommand(_ context.Context, id, _ string, args any, out any) error {
	raw, err := json.Marshal(args)
	if err != nil {
		return err
	}
	var decoded map[string]any
	_ = json.Unmarshal(raw, &decoded)
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, recordedCall{ID: id, Args: decoded})
	if err := f.fails[id]; err != nil {
		return err
	}
	var result any
	switch id {
	case cmdid.AgentsSessions:
		result = []map[string]any{}
		if row, ok := f.rows[decoded["session"].(string)]; ok {
			result = []map[string]any{row}
		}
	case cmdid.GitWorktrees:
		result = f.worktrees
	case cmdid.GitWorktreeNew:
		path := "/r/.worktrees/" + decoded["branch"].(string)
		f.worktrees = append(f.worktrees, map[string]any{"repo": "/r", "path": path, "branch": decoded["branch"]})
		result = map[string]any{"id": "op1"}
	case cmdid.GitWorktreeOpStatus:
		result = map[string]any{"done": true, "path": f.worktrees[len(f.worktrees)-1]["path"]}
	case cmdid.AgentsModels:
		result = f.models
	case cmdid.AgentsTranscript:
		result = f.transcript
	}
	if out == nil || result == nil {
		return nil
	}
	raw, err = json.Marshal(result)
	if err != nil {
		return err
	}
	return json.Unmarshal(raw, out)
}

func (f *fakeAgentsHost) called(id string) []recordedCall {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []recordedCall
	for _, c := range f.calls {
		if c.ID == id {
			out = append(out, c)
		}
	}
	return out
}

func (f *fakeAgentsHost) setRow(session string, row map[string]any) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if row == nil {
		delete(f.rows, session)
		return
	}
	row["id"] = session
	f.rows[session] = row
}

func newTestExecutor(t *testing.T, h *fakeAgentsHost) *localExecutor {
	t.Helper()
	e := newLocalExecutor(h, time.Now)
	e.refuseGrace = 0
	t.Cleanup(e.close)
	require.NoError(t, e.load(t.Context()))
	return e
}

func step(run, card string) StepStart {
	return StepStart{
		Workspace: execWS, Card: card, Run: run, Prompt: "do it", Kind: "feature", Size: "M",
		Ref:  CardRef{Board: "fb_1", BoardTitle: "Dev", Number: 7, Title: "Login", Role: "Developer", StepTitle: "Develop"},
		Step: "dev", Repo: "/r", Base: "main",
	}
}

func codeStep(run, card string) StepStart {
	s := step(run, card)
	s.Branch = "factory/7-login"
	return s
}

func changed(session string) contract.Event {
	payload, _ := json.Marshal(agentsapi.Changed{Workspace: execWS, Session: session, Kind: agentsapi.ChangeStatus})
	return contract.Event{Topic: agentsapi.TopicChanged, Payload: payload}
}

func nextEvent(t *testing.T, e *localExecutor) ExecEvent {
	t.Helper()
	select {
	case ev := <-e.Events():
		return ev
	case <-time.After(testutil.Timeout(5 * time.Second)):
		require.FailNow(t, "no executor event")
		return ExecEvent{}
	}
}

func TestFirstCodeStepMakesOneWorktreeForTheCard(t *testing.T) {
	h := newFakeAgentsHost()
	e := newTestExecutor(t, h)

	analyst := step("fs_a", "fc_1")
	analyst.Step = "analyst"
	_, err := e.StartStep(t.Context(), analyst)
	require.NoError(t, err)
	_, err = e.StartStep(t.Context(), codeStep("fs_dev", "fc_1"))
	require.NoError(t, err)
	qa := codeStep("fs_qa", "fc_1")
	qa.Step = "qa"
	_, err = e.StartStep(t.Context(), qa)
	require.NoError(t, err)

	news := h.called(cmdid.AgentsNew)
	require.Len(t, news, 3)
	assert.NotContains(t, news[0].Args, "worktree")
	assert.Equal(t, "/r/.worktrees/factory/7-login", news[1].Args["worktree"])
	assert.Equal(t, news[1].Args["worktree"], news[2].Args["worktree"])
	assert.Equal(t, "#7 Developer", news[1].Args["title"])
	assert.Equal(t, true, news[1].Args["background"])
	require.Len(t, h.called(cmdid.GitWorktreeNew), 1)
	assert.Equal(t, "/r", h.called(cmdid.GitWorktreeNew)[0].Args["from"])

	again := newTestExecutor(t, h)
	path, ok := again.Worktree("fc_1")
	require.True(t, ok)
	assert.Equal(t, news[1].Args["worktree"], path)
	_, err = again.StartStep(t.Context(), codeStep("fs_dev2", "fc_1"))
	require.NoError(t, err)
	assert.Len(t, h.called(cmdid.GitWorktreeNew), 1)
}

func TestOnlyKnownRunsAreRead(t *testing.T) {
	h := newFakeAgentsHost()
	e := newTestExecutor(t, h)
	_, err := e.StartStep(t.Context(), step("fs_a", "fc_1"))
	require.NoError(t, err)
	require.Equal(t, agentsapi.Valid(sessionOf("fs_a")), true)

	e.busEvent(t.Context(), changed("agt_0000000000000000"))
	assert.Empty(t, h.called(cmdid.AgentsSessions))

	h.setRow(sessionOf("fs_a"), map[string]any{"status": "running"})
	e.busEvent(t.Context(), changed(sessionOf("fs_a")))
	assert.Len(t, h.called(cmdid.AgentsSessions), 1)
}

func TestSessionQuestionBecomesAnAsksEvent(t *testing.T) {
	h := newFakeAgentsHost()
	e := newTestExecutor(t, h)
	_, err := e.StartStep(t.Context(), step("fs_a", "fc_1"))
	require.NoError(t, err)
	assert.Equal(t, execStarted, nextEvent(t, e).Kind)
	session := sessionOf("fs_a")

	h.setRow(session, map[string]any{
		"status": "running", "pending": []string{"req_1"},
		"pendingSummary": map[string]string{"kind": "question", "text": "Which database?"},
	})
	e.busEvent(t.Context(), changed(session))
	ev := nextEvent(t, e)
	assert.Equal(t, ExecEvent{Kind: execAsks, Workspace: execWS, Card: "fc_1", Run: "fs_a", Request: "req_1", Text: "Which database?", At: ev.At}, ev)

	e.busEvent(t.Context(), changed(session))
	h.setRow(session, map[string]any{"status": "running"})
	e.busEvent(t.Context(), changed(session))
	assert.Equal(t, execAnswered, nextEvent(t, e).Kind)
}

func TestDoneSessionThatAsksNothingIsToldOnceAfterARestart(t *testing.T) {
	h := newFakeAgentsHost()
	_, err := newTestExecutor(t, h).StartStep(t.Context(), step("fs_a", "fc_1"))
	require.NoError(t, err)
	session := sessionOf("fs_a")
	e := newTestExecutor(t, h)

	for _, row := range []map[string]any{{"status": "idle"}, {"status": "done"}, {"status": "done"}, {"status": "done", "asks": true, "question": "Ship it?"}} {
		h.setRow(session, row)
		e.busEvent(t.Context(), changed(session))
	}

	quiet, asks := nextEvent(t, e), nextEvent(t, e)
	assert.Equal(t, ExecEvent{Kind: execQuiet, Workspace: execWS, Card: "fc_1", Run: "fs_a", At: quiet.At}, quiet)
	assert.Equal(t, execAsks, asks.Kind)
	assert.Equal(t, "Ship it?", asks.Text)
}

func TestNeedsNameTheAskingSessionAndItsQuestion(t *testing.T) {
	h := newFakeAgentsHost()
	e := newTestExecutor(t, h)
	_, err := e.StartStep(t.Context(), step("fs_a", "fc_1"))
	require.NoError(t, err)

	require.NoError(t, e.SetNeeds(t.Context(), execWS, []Need{{ID: "fc_1", Run: "fs_a", Request: "req_1"}}))

	raw, err := json.Marshal(h.called(cmdid.AgentsNeedsSet))
	require.NoError(t, err)
	assert.Contains(t, string(raw), `"request":"req_1","session":"`+sessionOf("fs_a")+`"`)
}

func TestLimitWaitBecomesALimitEvent(t *testing.T) {
	h := newFakeAgentsHost()
	e := newTestExecutor(t, h)
	codex := step("fs_a", "fc_1")
	codex.Runtime = runtimeCodex
	_, err := e.StartStep(t.Context(), codex)
	require.NoError(t, err)
	assert.Equal(t, execStarted, nextEvent(t, e).Kind)
	session := sessionOf("fs_a")

	until := time.Now().Add(time.Hour).UTC().Truncate(time.Second)
	h.setRow(session, map[string]any{"status": "running", "limitWait": map[string]any{"at": until}})
	e.busEvent(t.Context(), changed(session))
	ev := nextEvent(t, e)
	require.Equal(t, execLimit, ev.Kind)
	require.NotNil(t, ev.Until)
	assert.True(t, until.Equal(*ev.Until))
	assert.False(t, e.Capacity(runtimeCodex).Free)
	assert.True(t, e.Capacity(runtimeClaude).Free)

	h.setRow(session, map[string]any{"status": "running"})
	e.busEvent(t.Context(), changed(session))
	assert.Equal(t, execLimitOver, nextEvent(t, e).Kind)
	assert.True(t, e.Capacity(runtimeCodex).Free)
}

func TestStopClosesTheRunsSessionAndAGoneSessionCountsAsClosed(t *testing.T) {
	h := newFakeAgentsHost()
	e := newTestExecutor(t, h)
	_, err := e.StartStep(t.Context(), step("fs_a", "fc_1"))
	require.NoError(t, err)

	require.NoError(t, e.Stop(t.Context(), "fs_a"))
	closes := h.called(cmdid.AgentsClose)
	require.Len(t, closes, 1)
	assert.Equal(t, sessionOf("fs_a"), closes[0].Args["session"])

	h.mu.Lock()
	h.fails = map[string]error{cmdid.AgentsClose: errors.New("unknown agent session: " + sessionOf("fs_a"))}
	h.mu.Unlock()
	require.NoError(t, e.Stop(t.Context(), "fs_a"))
	require.NoError(t, e.Stop(t.Context(), "fs_never"))

	h.mu.Lock()
	h.fails = map[string]error{cmdid.AgentsClose: context.DeadlineExceeded}
	h.mu.Unlock()
	assert.ErrorIs(t, e.Stop(t.Context(), "fs_a"), context.DeadlineExceeded)
}

func TestReopenedSessionTellsItsNextClose(t *testing.T) {
	h := newFakeAgentsHost()
	e := newTestExecutor(t, h)
	_, err := e.StartStep(t.Context(), step("fs_1", "fc_1"))
	require.NoError(t, err)
	session := sessionOf("fs_1")
	require.Equal(t, execStarted, nextEvent(t, e).Kind)
	h.setRow(session, map[string]any{"status": agentsapi.StatusClosed})
	e.busEvent(t.Context(), changed(session))
	require.Equal(t, execEnded, nextEvent(t, e).Kind)

	require.NoError(t, e.Reopen(t.Context(), "fs_1"))
	require.Len(t, h.called(cmdid.AgentsResume), 1)
	assert.Equal(t, session, h.called(cmdid.AgentsResume)[0].Args["session"])

	h.setRow(session, map[string]any{"status": "idle"})
	require.NoError(t, e.Reopen(t.Context(), "fs_1"))
	assert.Len(t, h.called(cmdid.AgentsResume), 1)

	again := newTestExecutor(t, h)
	h.setRow(session, map[string]any{"status": agentsapi.StatusClosed})
	again.busEvent(t.Context(), changed(session))
	assert.Equal(t, execEnded, nextEvent(t, again).Kind)
}

func TestDeliverWithoutWakeSendsNothing(t *testing.T) {
	h := newFakeAgentsHost()
	e := newTestExecutor(t, h)
	_, err := e.StartStep(t.Context(), step("fs_a", "fc_1"))
	require.NoError(t, err)

	require.NoError(t, e.Deliver(t.Context(), Delivery{Card: "fc_1", Run: "fs_a", Text: "a note"}))
	assert.Empty(t, h.called(cmdid.AgentsPrompt))

	require.NoError(t, e.Deliver(t.Context(), Delivery{Card: "fc_1", Run: "fs_a", Text: "@dev look", Wake: true}))
	prompts := h.called(cmdid.AgentsPrompt)
	require.Len(t, prompts, 1)
	assert.Equal(t, sessionOf("fs_a"), prompts[0].Args["session"])
	assert.True(t, strings.HasPrefix(prompts[0].Args["text"].(string), "[Clubmate factory thread]\n@dev look"))
}

func TestDiffIsReadOffTheCallPath(t *testing.T) {
	h := newFakeAgentsHost()
	e := newTestExecutor(t, h)
	var gitCalls []string
	var mu sync.Mutex
	release := make(chan struct{})
	e.git = func(ctx context.Context, dir string, args ...string) ([]byte, error) {
		select {
		case <-release:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
		mu.Lock()
		defer mu.Unlock()
		gitCalls = append(gitCalls, dir+" "+strings.Join(args, " "))
		switch args[0] {
		case "rev-parse":
			return []byte("abc123\n"), nil
		case "diff":
			if args[1] == "--numstat" {
				return []byte("3\t1\ta.go\n-\t-\tb.png\n"), nil
			}
			return []byte("diff --git a/a.go b/a.go\n+x\n"), nil
		}
		return nil, nil
	}
	_, err := e.StartStep(t.Context(), codeStep("fs_dev", "fc_1"))
	require.NoError(t, err)

	_, err = e.Diff(t.Context(), "fc_1")
	require.ErrorIs(t, err, ErrNotReady)
	close(release)

	e.busEvent(t.Context(), changed(sessionOf("fs_dev")))
	testutil.Eventually(t, func() bool {
		e.mu.Lock()
		defer e.mu.Unlock()
		return e.diffs["fc_1"].Tip != ""
	}, 5*time.Second)
	stat, err := e.Diff(t.Context(), "fc_1")
	require.NoError(t, err)
	assert.Equal(t, DiffStat{Tip: "abc123", Files: 2, Added: 3, Removed: 1, Patch: "diff --git a/a.go b/a.go\n+x\n"}, stat)

	for range 3 {
		_, err = e.Diff(t.Context(), "fc_1")
		require.NoError(t, err)
	}
	mu.Lock()
	diffs := slices.DeleteFunc(slices.Clone(gitCalls), func(call string) bool { return strings.Contains(call, "rev-parse") })
	require.Len(t, diffs, 2)
	assert.Contains(t, diffs[0], "diff --numstat main...HEAD")
	mu.Unlock()
}

func TestDiffOfACardWithNoBaseIsReadAgainstMain(t *testing.T) {
	h := newFakeAgentsHost()
	e := newTestExecutor(t, h)
	var mu sync.Mutex
	var numstat string
	e.git = func(_ context.Context, _ string, args ...string) ([]byte, error) {
		mu.Lock()
		defer mu.Unlock()
		switch {
		case args[0] == "rev-parse":
			return []byte("abc123\n"), nil
		case args[1] == "--numstat":
			numstat = strings.Join(args, " ")
			return []byte("31\t4\ta.go\n"), nil
		}
		return []byte("diff\n"), nil
	}
	s := codeStep("fs_dev", "fc_1")
	s.Base = ""
	_, err := e.StartStep(t.Context(), s)
	require.NoError(t, err)

	e.busEvent(t.Context(), changed(sessionOf("fs_dev")))

	var stat DiffStat
	testutil.Eventually(t, func() bool {
		var err error
		stat, err = e.Diff(t.Context(), "fc_1")
		return err == nil
	}, 5*time.Second)
	assert.Equal(t, 1, stat.Files)
	assert.Equal(t, 31, stat.Added)
	mu.Lock()
	assert.Equal(t, "diff --numstat main...HEAD", numstat)
	mu.Unlock()
}

func TestCodexStepReachesTheFactoryTools(t *testing.T) {
	h := newFakeAgentsHost()
	e := newTestExecutor(t, h)
	s := step("fs_codex", "fc_1")
	s.Runtime = runtimeCodex
	run, err := e.StartStep(t.Context(), s)
	require.NoError(t, err)
	assert.Equal(t, Run{ID: "fs_codex", Where: whereLocal}, run)

	news := h.called(cmdid.AgentsNew)
	require.Len(t, news, 1)
	assert.Equal(t, "codex", news[0].Args["agent"])
	session := news[0].Args["session"].(string)
	got, ok := e.RunOf(session)
	assert.True(t, ok)
	assert.Equal(t, "fs_codex", got)

	again := newTestExecutor(t, h)
	got, ok = again.RunOf(session)
	assert.True(t, ok)
	assert.Equal(t, "fs_codex", got)
}

func TestRuntimesListClaudeAndCodex(t *testing.T) {
	h := newFakeAgentsHost()
	h.models = map[string]any{"agents": []map[string]any{
		{"agent": "claude", "state": "ready", "default": "opus", "models": []map[string]string{{"value": "opus"}, {"value": "sonnet"}}, "efforts": []map[string]string{{"value": "low"}, {"value": "high"}}},
		{"agent": "codex", "state": "ready", "default": "gpt-5.5", "models": []map[string]string{{"value": "gpt-5.5"}}},
	}}
	e := newTestExecutor(t, h)
	byName := func(infos []RuntimeInfo) map[string]RuntimeInfo {
		m := map[string]RuntimeInfo{}
		for _, i := range infos {
			m[i.Name] = i
		}
		return m
	}

	infos := byName(e.Runtimes(t.Context(), execWS, ""))
	assert.Equal(t, RuntimeInfo{Name: "claude", Models: []string{"opus", "sonnet"}, Efforts: []string{"low", "high"}, Default: "opus", Usable: true, State: runtimeReady}, infos["claude"])
	assert.True(t, infos["codex"].Usable)
	assert.Len(t, h.called(cmdid.AgentsModels), 1)
	e.Runtimes(t.Context(), execWS, "")
	assert.Len(t, h.called(cmdid.AgentsModels), 1)

	h.models["agents"] = []map[string]any{{"agent": "codex", "state": "ready", "blocked": "Codex can't run here: this repo has Tool call gates"}}
	gated := byName(e.Runtimes(t.Context(), execWS, "/gated"))
	assert.Equal(t, RuntimeInfo{Name: "codex", State: runtimeHard, Why: "Codex can't run here: this repo has Tool call gates"}, gated["codex"])
	assert.Equal(t, "/gated", h.called(cmdid.AgentsModels)[1].Args["root"])
}

func TestRuntimeStateSaysWhatAPassMayDoWithIt(t *testing.T) {
	for agentState, want := range map[string]string{
		"sign in":       runtimeSignIn,
		"failed":        runtimeSignIn,
		"not installed": runtimeInstall,
		"installing":    runtimeReady,
		"signing in":    runtimeReady,
		"a new state":   runtimeReady,
	} {
		infos := runtimesOf(modelsReply{Agents: []modelsAgent{{Agent: "codex", State: agentState}}})
		assert.Equal(t, want, runtimeInfo(infos, "codex").State, agentState)
	}
	assert.Equal(t, runtimeReady, runtimeInfo(runtimesOf(modelsReply{}), "codex").State)
}

func TestNoOtherFileCallsAgentsOrGit(t *testing.T) {
	files, err := filepath.Glob("*.go")
	require.NoError(t, err)
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") || f == "executor_local.go" {
			continue
		}
		src, err := os.ReadFile(f)
		require.NoError(t, err)
		for _, banned := range []string{"cmdid.Agents", "cmdid.Git", "agentsapi.Topic", "plugins/agents"} {
			assert.False(t, strings.Contains(string(src), banned), "%s holds %s", f, banned)
		}
	}
	assert.True(t, slices.Contains(files, "executor_local.go"))
}

func askedForm(id string, fields ...map[string]any) map[string]any {
	return map[string]any{"kind": "elicitation", "id": id, "elicitation": map[string]any{"mode": "form", "message": "Land it apart?\n\nThe week resets on 28 December.", "fields": fields}}
}

func askedChoice(key string) []map[string]any {
	return []map[string]any{
		{"key": key, "type": "choice", "title": "Before the 28th", "options": []map[string]any{
			{"value": "Yes, apart", "label": "Yes, apart", "description": "It lands first."},
			{"value": "No, with the card", "label": "No, with the card"},
		}},
		{"key": key + "_custom", "type": "text", "title": "Other"},
	}
}

func TestTextAnswerGoesToTheOptionItNamesElseToTheOtherField(t *testing.T) {
	h := newFakeAgentsHost()
	h.transcript = map[string]any{"entries": []map[string]any{
		{"kind": "agent", "id": "a1"},
		askedForm("req_1", askedChoice("question_0")...),
		askedForm("req_2", map[string]any{"key": "sure", "type": "boolean"}),
	}}
	e := newTestExecutor(t, h)
	_, err := e.StartStep(t.Context(), step("fs_a", "fc_1"))
	require.NoError(t, err)

	require.NoError(t, e.Answer(t.Context(), "fs_a", "req_1", Reply{Text: "yes, you may"}))
	require.NoError(t, e.Answer(t.Context(), "fs_a", "req_1", Reply{Text: "Yes, apart"}))
	answers := h.called(cmdid.AgentsElicitation)
	require.Len(t, answers, 2)
	assert.Equal(t, "accept", answers[0].Args["action"])
	assert.Equal(t, "req_1", answers[0].Args["request"])
	assert.Equal(t, []any{map[string]any{"key": "question_0_custom", "value": "yes, you may"}}, answers[0].Args["answers"])
	assert.Equal(t, []any{map[string]any{"key": "question_0", "value": "Yes, apart"}}, answers[1].Args["answers"])

	require.ErrorIs(t, e.Answer(t.Context(), "fs_a", "req_2", Reply{Text: "x"}), errNeedsForm)
	require.ErrorIs(t, e.Answer(t.Context(), "fs_a", "req_9", Reply{Text: "x"}), errNoQuestion)
	assert.Len(t, h.called(cmdid.AgentsElicitation), 2)

	require.NoError(t, e.Answer(t.Context(), "fs_a", "", Reply{Text: "plain reply"}))
	assert.Len(t, h.called(cmdid.AgentsAnswer), 1)
}

func TestAsksEventCarriesTheWholeQuestionAndAFailedReadIsTriedAgain(t *testing.T) {
	h := newFakeAgentsHost()
	h.transcript = map[string]any{"entries": []map[string]any{askedForm("req_1", askedChoice("question_0")...)}}
	h.fails = map[string]error{cmdid.AgentsTranscript: errors.New("timeout")}
	e := newTestExecutor(t, h)
	_, err := e.StartStep(t.Context(), step("fs_a", "fc_1"))
	require.NoError(t, err)
	assert.Equal(t, execStarted, nextEvent(t, e).Kind)
	session := sessionOf("fs_a")
	h.setRow(session, map[string]any{
		"status": "running", "pending": []string{"req_1"},
		"pendingSummary": map[string]string{"kind": "question", "text": "Land it apart?"},
	})

	e.busEvent(t.Context(), changed(session))
	assert.Nil(t, nextEvent(t, e).Form)
	h.mu.Lock()
	h.fails = nil
	h.mu.Unlock()
	e.busEvent(t.Context(), changed(session))

	ev := nextEvent(t, e)
	assert.Equal(t, "Land it apart?", ev.Text)
	assert.Equal(t, &Question{
		Text: "Land it apart?\n\nThe week resets on 28 December.",
		Fields: []QuestionField{{
			Key: "question_0", Kind: "choice", Title: "Before the 28th", Other: "question_0_custom",
			Options: []QuestionOption{{Value: "Yes, apart", Label: "Yes, apart", Description: "It lands first."}, {Value: "No, with the card", Label: "No, with the card"}},
		}},
	}, ev.Form)
	e.busEvent(t.Context(), changed(session))
	assert.Len(t, h.called(cmdid.AgentsTranscript), 2)
}

func TestLimitOfTheRuntimeOutlivesItsRunAndARestart(t *testing.T) {
	h := newFakeAgentsHost()
	e := newTestExecutor(t, h)
	_, err := e.StartStep(t.Context(), step("fs_a", "fc_1"))
	require.NoError(t, err)
	until := time.Now().Add(time.Hour).UTC().Truncate(time.Second)
	h.setRow(sessionOf("fs_a"), map[string]any{"status": "running", "limitWait": map[string]any{"at": until}})
	e.busEvent(t.Context(), changed(sessionOf("fs_a")))
	require.False(t, e.Capacity(runtimeClaude).Free)

	h.setRow(sessionOf("fs_a"), map[string]any{"status": agentsapi.StatusClosed})
	e.busEvent(t.Context(), changed(sessionOf("fs_a")))
	rec, _ := e.recordOf("fs_a")
	require.True(t, rec.Ended)
	assert.False(t, e.Capacity(runtimeClaude).Free)

	c := newTestExecutor(t, h).Capacity(runtimeClaude)
	assert.False(t, c.Free)
	require.NotNil(t, c.LimitUntil)
	assert.True(t, until.Equal(*c.LimitUntil))
	assert.True(t, newTestExecutor(t, h).Capacity(runtimeCodex).Free)
}

func TestTellSaysAgainWhereARunStands(t *testing.T) {
	h := newFakeAgentsHost()
	e := newTestExecutor(t, h)
	_, err := e.StartStep(t.Context(), step("fs_a", "fc_1"))
	require.NoError(t, err)
	require.Equal(t, execStarted, nextEvent(t, e).Kind)
	says := func(row map[string]any, kinds ...string) {
		h.setRow(sessionOf("fs_a"), row)
		e.busEvent(t.Context(), changed(sessionOf("fs_a")))
		nextEvent(t, e)
		e.Tell(t.Context(), "fs_a")
		var got []string
		for range kinds {
			got = append(got, nextEvent(t, e).Kind)
		}
		assert.Equal(t, kinds, got)
	}

	says(map[string]any{"status": "done", "asks": true, "question": "Which colour?"}, execAsks, execLimitOver)
	says(map[string]any{"status": "running"}, execAnswered, execLimitOver)
	says(map[string]any{"status": "error", "limitWait": map[string]any{"at": time.Now().Add(time.Hour)}}, execLimit, execAnswered)
	h.setRow(sessionOf("fs_a"), map[string]any{"status": "running"})
	e.busEvent(t.Context(), changed(sessionOf("fs_a")))
	nextEvent(t, e)
	says(map[string]any{"status": agentsapi.StatusClosed}, execEnded)
}

func TestOnlyAnErrorTurnThatDoesNotContinueBecomesAFailedEvent(t *testing.T) {
	h := newFakeAgentsHost()
	e := newTestExecutor(t, h)
	_, err := e.StartStep(t.Context(), step("fs_a", "fc_1"))
	require.NoError(t, err)
	assert.Equal(t, execStarted, nextEvent(t, e).Kind)
	session := sessionOf("fs_a")
	h.setRow(session, map[string]any{"status": "error", "failure": map[string]string{"line": "Claude exited with status 1."}})
	turn := func(continues bool) contract.Event {
		payload, _ := json.Marshal(agentsapi.Turn{Workspace: execWS, Session: session, Status: "error", Continues: continues})
		return contract.Event{Topic: agentsapi.TopicTurn, Payload: payload}
	}

	e.busEvent(t.Context(), turn(true))
	testutil.Never(t, func() bool { return len(e.Events()) > 0 }, 200*time.Millisecond)

	e.busEvent(t.Context(), turn(false))
	ev := nextEvent(t, e)
	assert.Equal(t, ExecEvent{Kind: execFailed, Workspace: execWS, Card: "fc_1", Run: "fs_a", Text: "Claude exited with status 1.", At: ev.At}, ev)
}

func TestDiffThatWasNeverReadIsReadByTheFirstCallAndTellsThePages(t *testing.T) {
	h := newFakeAgentsHost()
	e := newTestExecutor(t, h)
	e.git = func(_ context.Context, _ string, args ...string) ([]byte, error) {
		switch {
		case args[0] == "rev-parse":
			return []byte("abc123\n"), nil
		case args[1] == "--numstat":
			return []byte("3\t1\ta.go\n"), nil
		}
		return []byte("diff\n"), nil
	}
	_, err := e.StartStep(t.Context(), codeStep("fs_dev", "fc_1"))
	require.NoError(t, err)

	_, err = e.Diff(t.Context(), "fc_1")
	require.ErrorIs(t, err, ErrNotReady)

	for ev := nextEvent(t, e); ev.Kind != execDiff; ev = nextEvent(t, e) {
	}
	stat, err := e.Diff(t.Context(), "fc_1")
	require.NoError(t, err)
	assert.Equal(t, 1, stat.Files)
}
