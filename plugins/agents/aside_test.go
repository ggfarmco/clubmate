package main_test

import (
	"encoding/json"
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
	"clubmate/pkg/sdui"
)

type asideView struct {
	State  string         `json:"state"`
	Label  string         `json:"label"`
	Detail string         `json:"detail"`
	Anchor map[string]any `json:"anchor"`
}

type phonePrefill struct{ Elicitation, Field, Open, Value, Note string }

type phoneMark struct{ Elicitation, Field, Open, Option, ID, State string }

type phonePanel struct {
	Question, Option                 int
	Header, Text, Label, Description string
	Answer, Multi                    bool
	Targets                          []phoneTarget
	SendLine                         string
}

type phoneTarget struct {
	Value, Label string
}

type asideTranscript struct {
	Prefills     []phonePrefill
	OptionAsides []phoneMark
	Pinned       *sdui.Node
	AsidePanel   *phonePanel
}

func (f *fixture) asideTranscript(t *testing.T, workspace, session string) asideTranscript {
	t.Helper()
	var out asideTranscript
	require.NoError(t, f.run(t, workspace, "agents.transcript", map[string]any{"session": session}, &out))
	return out
}

type asideResult struct {
	Session  string `json:"session"`
	Reopened bool   `json:"reopened"`
}

func asideScript(steps ...map[string]any) map[string]any {
	modes := map[string]any{"currentModeId": "default", "availableModes": []map[string]any{{"id": "default", "name": "Default"}, {"id": "plan", "name": "Plan"}}}
	return map[string]any{"fork": true, "resume": true, "modes": modes, "prompt": append(steps, map[string]any{"echo": true})}
}

func pairs(kv ...string) []map[string]string {
	out := make([]map[string]string, 0, len(kv)/2)
	for i := 0; i+1 < len(kv); i += 2 {
		out = append(out, map[string]string{"key": kv[i], "value": kv[i+1]})
	}
	return out
}

func (f *fixture) promptedParent(t *testing.T, workspace string) record {
	t.Helper()
	parent := f.newSession(t, workspace)
	f.prompt(t, workspace, parent, "hi")
	f.waitStatus(t, workspace, parent, "done")
	return f.waitRecord(t, workspace, parent, "canAside", func(r record) bool { return r.CanAside })
}

func (f *fixture) aside(t *testing.T, workspace, parent string, anchor ...string) asideResult {
	t.Helper()
	var out asideResult
	require.NoError(t, f.run(t, workspace, "agents.aside", map[string]any{"session": parent, "anchor": pairs(anchor...)}, &out))
	require.NotEmpty(t, out.Session)
	return out
}

func (f *fixture) forkOf(t *testing.T, workspace, aside string) string {
	t.Helper()
	return f.waitRecord(t, workspace, aside, "a fork", func(r record) bool { return r.AgentSessionID != "" }).AgentSessionID
}

func setModes(f *fixture, t *testing.T, agentID, mode string) int {
	n := 0
	for _, c := range f.calls(t, "session/set_mode") {
		var p struct {
			SessionID string `json:"sessionId"`
			ModeID    string `json:"modeId"`
		}
		require.NoError(t, json.Unmarshal(c.Params, &p))
		if p.SessionID == agentID && p.ModeID == mode {
			n++
		}
	}
	return n
}

func sessionOf(c fakeCall) string {
	var p struct {
		SessionID string `json:"sessionId"`
	}
	_ = json.Unmarshal(c.Params, &p)
	return p.SessionID
}

func TestAsideForksParent(t *testing.T) {
	t.Parallel()
	f := start(t, asideScript())
	repo := newRepo(t)
	workspace := f.workspace(t, repo)
	parent := f.promptedParent(t, workspace)

	aside := f.aside(t, workspace, parent.ID, "elicitation", "e1", "option", "Postgres", "question", "Which database?")
	fork := f.forkOf(t, workspace, aside.Session)
	call := f.waitCall(t, "session/fork", func(fakeCall) bool { return true })
	var req struct {
		SessionID string `json:"sessionId"`
		Cwd       string `json:"cwd"`
		Meta      struct {
			ClaudeCode struct {
				Options struct {
					Env             map[string]string `json:"env"`
					DisallowedTools []string          `json:"disallowedTools"`
					StrictMcpConfig bool              `json:"strictMcpConfig"`
				} `json:"options"`
			} `json:"claudeCode"`
		} `json:"_meta"`
	}
	require.NoError(t, json.Unmarshal(call.Params, &req))
	assert.Equal(t, parent.AgentSessionID, req.SessionID)
	assert.Equal(t, parent.Worktree, req.Cwd)
	assert.Equal(t, []string{"ExitPlanMode", "mcp__clubmate", "mcp__clubmate-dev"}, req.Meta.ClaudeCode.Options.DisallowedTools)
	assert.False(t, req.Meta.ClaudeCode.Options.StrictMcpConfig)
	assert.Equal(t, aside.Session, req.Meta.ClaudeCode.Options.Env["CLUBMATE_AGENT_SESSION"])
	f.waitCall(t, "session/set_mode", func(c fakeCall) bool { return setModes(f, t, fork, "plan") == 1 })
	assert.Len(t, f.calls(t, "session/new"), 1)

	got := f.session(t, workspace, aside.Session)
	assert.Equal(t, parent.ID, got.ParentSession)
	assert.False(t, got.Service)
	assert.False(t, got.CanAside)
	require.NotNil(t, got.Aside)
	assert.Equal(t, "open", got.Aside.State)
	assert.Equal(t, "Aside · Postgres", got.Aside.Label)
}

func TestAsideRestartResumesInPlan(t *testing.T) {
	t.Parallel()
	f := start(t, asideScript())
	workspace := f.workspace(t, newRepo(t))
	parent := f.promptedParent(t, workspace)
	aside := f.aside(t, workspace, parent.ID, "message", "m1", "quote", "gives way to the title")
	fork := f.forkOf(t, workspace, aside.Session)
	f.waitCall(t, "session/set_mode", func(fakeCall) bool { return setModes(f, t, fork, "plan") == 1 })

	f.restartPlugin(t, workspace)
	f.prompt(t, workspace, aside.Session, "why?")
	f.waitCall(t, "session/resume", func(c fakeCall) bool { return sessionOf(c) == fork })
	f.waitCall(t, "session/set_mode", func(fakeCall) bool { return setModes(f, t, fork, "plan") == 2 })
	f.waitStatus(t, workspace, aside.Session, "done")
	assert.Len(t, f.calls(t, "session/fork"), 1)
	resume := f.waitCall(t, "session/resume", func(c fakeCall) bool { return sessionOf(c) == fork })
	assert.Contains(t, string(resume.Params), `"disallowedTools":["ExitPlanMode","mcp__clubmate","mcp__clubmate-dev"]`)
}

func TestAsideLeavesParentAlone(t *testing.T) {
	t.Parallel()
	f := startEnv(t, []string{"CLUBMATE_AGENTS_WAKE_DELAY=10ms"}, asideScript())
	workspace := f.workspace(t, newRepo(t))
	parent := f.promptedParent(t, workspace)
	aside := f.aside(t, workspace, parent.ID, "quote", "the title")
	fork := f.forkOf(t, workspace, aside.Session)
	f.prompt(t, workspace, aside.Session, "why?")
	f.waitStatus(t, workspace, aside.Session, "done")

	parentPrompts := func() int {
		n := 0
		for _, c := range f.calls(t, "session/prompt") {
			if sessionOf(c) == parent.AgentSessionID {
				n++
			}
		}
		return n
	}
	testutil.Never(t, func() bool { return parentPrompts() != 1 }, time.Second)
	for _, c := range f.calls(t, "session/prompt") {
		if sessionOf(c) == fork {
			assert.NotContains(t, string(c.Params), "Clubmate finish mode")
		}
	}
	var listed []record
	require.NoError(t, f.runAs(t, workspace, parent.ID, "agents.sessions", map[string]any{}, &listed))
	assert.False(t, slices.ContainsFunc(listed, func(r record) bool { return r.ID == aside.Session }))
	require.Error(t, f.runAs(t, workspace, parent.ID, "agents.transcript", map[string]any{"session": aside.Session}, nil))
}

func TestAsideNeedsPlanMode(t *testing.T) {
	t.Parallel()
	f := start(t, map[string]any{"fork": true, "resume": true, "prompt": []map[string]any{{"echo": true}}})
	workspace := f.workspace(t, newRepo(t))
	parent := f.promptedParent(t, workspace)
	aside := f.aside(t, workspace, parent.ID, "quote", "the title")

	got := f.waitStatus(t, workspace, aside.Session, "error")
	assert.Contains(t, got.Error, "plan mode")
	f.waitCall(t, "session/fork", func(fakeCall) bool { return true })
	f.waitCall(t, "session/close", func(c fakeCall) bool { return strings.HasPrefix(sessionOf(c), "fork-") })
}

func TestAsideOnePerAnchor(t *testing.T) {
	t.Parallel()
	f := start(t, asideScript())
	workspace := f.workspace(t, newRepo(t))
	parent := f.promptedParent(t, workspace)
	client := f.h.Client(t)
	anchor := pairs("elicitation", "e1", "option", "Postgres")
	results := make([]asideResult, 2)
	errs := make([]error, 2)
	var wg sync.WaitGroup
	for i := range results {
		wg.Go(func() {
			errs[i] = client.Call(t.Context(), "command.run", map[string]any{"id": "agents.aside", "workspaceId": workspace, "args": map[string]any{"session": parent.ID, "anchor": anchor}}, &results[i])
		})
	}
	wg.Wait()
	require.NoError(t, errs[0])
	require.NoError(t, errs[1])
	assert.Equal(t, results[0].Session, results[1].Session)
	assert.True(t, results[0].Reopened != results[1].Reopened)
	reworded := f.aside(t, workspace, parent.ID, "elicitation", "e1", "option", "Postgres", "question", "Which store?")
	assert.Equal(t, results[0].Session, reworded.Session)
	assert.True(t, reworded.Reopened)
	other := f.aside(t, workspace, parent.ID, "elicitation", "e1", "option", "SQLite")
	assert.NotEqual(t, results[0].Session, other.Session)
	assert.False(t, other.Reopened)
}

func TestAsideCloseDeletes(t *testing.T) {
	t.Parallel()
	f := start(t, asideScript())
	workspace := f.workspace(t, newRepo(t))
	parent := f.promptedParent(t, workspace)
	aside := f.aside(t, workspace, parent.ID, "quote", "the title")
	fork := f.forkOf(t, workspace, aside.Session)

	require.NoError(t, f.run(t, workspace, "agents.close", map[string]any{"session": aside.Session}, nil))
	assert.Empty(t, f.session(t, workspace, aside.Session).ID)
	f.waitCall(t, "session/close", func(c fakeCall) bool { return sessionOf(c) == fork })
	f.waitCall(t, "session/delete", func(c fakeCall) bool { return sessionOf(c) == fork })
	assert.Equal(t, "done", f.session(t, workspace, parent.ID).Status)
}

func (f *fixture) askingParent(t *testing.T, workspace string) (record, string) {
	t.Helper()
	parent := f.newSession(t, workspace)
	f.prompt(t, workspace, parent, "pick")
	f.waitStatus(t, workspace, parent, "waiting")
	asks := ofKind(f.transcript(t, workspace, parent).Entries, "elicitation")
	require.Len(t, asks, 1)
	return f.waitRecord(t, workspace, parent, "canAside", func(r record) bool { return r.CanAside }), asks[0].ID
}

func optionOn(n sdui.Node, value string) bool {
	options, _ := n.Props["options"].([]any)
	for _, o := range options {
		if m, _ := o.(map[string]any); m["value"] == value {
			return m["on"] == true
		}
	}
	return false
}

func otherText(n sdui.Node) string {
	other, _ := n.Props["other"].(map[string]any)
	if other["on"] != true {
		return ""
	}
	text, _ := other["value"].(string)
	return text
}

func elicitChoice(n sdui.Node) (sdui.Node, bool) {
	for _, form := range cardsOf(n, "form") {
		if form.Props["action"] == "elicitation" {
			if choices := cardsOf(form, "choice"); len(choices) > 0 {
				return choices[0], true
			}
		}
	}
	return sdui.Node{}, false
}

var askingScript = asideScript(map[string]any{"match": "pick", "elicitation": askScript(false)})

func optionAside(n sdui.Node, value string) map[string]any {
	options, _ := n.Props["options"].([]any)
	for _, o := range options {
		if m, _ := o.(map[string]any); m["value"] == value {
			mark, _ := m["aside"].(map[string]any)
			return mark
		}
	}
	return nil
}

func (f *fixture) allCalls(t *testing.T) []fakeCall {
	t.Helper()
	data, err := os.ReadFile(f.fakeLog)
	require.NoError(t, err)
	var out []fakeCall
	for line := range strings.Lines(string(data)) {
		var c fakeCall
		if json.Unmarshal([]byte(line), &c) == nil {
			out = append(out, c)
		}
	}
	return out
}

func TestAsideStaysInPlanMode(t *testing.T) {
	t.Parallel()
	f := start(t, asideScript())
	workspace := f.workspace(t, newRepo(t))
	parent := f.promptedParent(t, workspace)
	aside := f.aside(t, workspace, parent.ID, "quote", "the title")
	fork := f.forkOf(t, workspace, aside.Session)
	f.waitCall(t, "session/set_mode", func(fakeCall) bool { return setModes(f, t, fork, "plan") == 1 })

	err := f.run(t, workspace, "agents.mode", map[string]any{"session": aside.Session, "mode": "default"}, nil)
	require.ErrorContains(t, err, "an aside stays in plan mode")
	assert.Zero(t, setModes(f, t, fork, "default"))
	require.ErrorContains(t, f.run(t, workspace, "agents.handoff", map[string]any{"session": aside.Session}, nil), "can't be handed off")
	require.NoError(t, f.run(t, workspace, "agents.reveal", map[string]any{"session": aside.Session}, nil))
	f.h.WaitSlot(t, workspace, "agents.main", func(n sdui.Node) bool {
		c := cardsOf(n, "composer")
		return len(nodesWithID(n, aside.Session+"/transcript")) > 0 && len(c) == 1 && c[0].Props["modes"] == nil
	})
}

func TestParentHandoffDeletesAsides(t *testing.T) {
	t.Parallel()
	f := start(t, asideScript())
	workspace := f.workspace(t, newRepo(t))
	parent := f.promptedParent(t, workspace)
	aside := f.aside(t, workspace, parent.ID, "quote", "the title")
	f.forkOf(t, workspace, aside.Session)

	require.NoError(t, f.run(t, workspace, "agents.handoff", map[string]any{"session": parent.ID}, nil))
	f.waitStatus(t, workspace, parent.ID, "closed")
	testutil.Eventually(t, func() bool { return f.session(t, workspace, aside.Session).ID == "" }, wait)
	err := f.run(t, workspace, "agents.aside-send", map[string]any{"session": aside.Session, "to": "draft", "text": "x"}, nil)
	require.Error(t, err)
}

func TestAutoCloseWaitsForAsides(t *testing.T) {
	t.Parallel()
	gate := filepath.Join(t.TempDir(), "go")
	hold := filepath.Join(t.TempDir(), "close")
	f := startEnv(t, []string{"CLUBMATE_AGENTS_CLOSE_AFTER=300ms", "CLUBMATE_AGENTS_CLOSE_GATE=" + hold}, asideScript(map[string]any{"match": "aside forked", "wait": gate}),
		testutil.BuildPluginDir(t, "clubmate/plugins/cron", "plugins/cron/plugin.json"),
		testutil.BuildPluginDir(t, "clubmate/plugins/triggers", "plugins/triggers/plugin.json"))
	workspace := f.workspace(t, newRepo(t))
	parent := f.promptedParent(t, workspace)
	aside := f.aside(t, workspace, parent.ID, "quote", "the title")
	f.forkOf(t, workspace, aside.Session)
	testutil.Eventually(t, func() bool {
		_, err := os.Stat(hold + ".held")
		return err == nil
	}, wait)
	f.prompt(t, workspace, aside.Session, "why?")
	f.waitStatus(t, workspace, aside.Session, "running")
	write(t, hold, "")

	testutil.Never(t, func() bool { return f.session(t, workspace, parent.ID).Status == "closed" }, 2*time.Second)
	write(t, gate, "")
	f.waitStatus(t, workspace, parent.ID, "closed")
	testutil.Eventually(t, func() bool { return f.session(t, workspace, aside.Session).ID == "" }, wait)
}

func TestRefusedPromptKeepsTheDraft(t *testing.T) {
	t.Parallel()
	f := start(t, asideScript())
	workspace := f.workspace(t, newRepo(t))
	parent := f.promptedParent(t, workspace)
	aside := f.aside(t, workspace, parent.ID, "quote", "the title")
	require.NoError(t, f.run(t, workspace, "agents.aside-send", map[string]any{"session": aside.Session, "to": "draft", "text": "why"}, nil))
	require.NoError(t, f.run(t, workspace, "agents.close", map[string]any{"session": parent.ID}, nil))

	require.Error(t, f.run(t, workspace, "agents.prompt", map[string]any{"session": parent.ID, "text": "next"}, nil))
	draft := f.session(t, workspace, parent.ID).ComposerDraft
	require.NotNil(t, draft)
	assert.Equal(t, "> the title\n\nwhy", draft.Text)
}

func TestAsidePhoneFields(t *testing.T) {
	t.Parallel()
	f := start(t, askingScript)
	workspace := f.workspace(t, newRepo(t))
	parent, ask := f.askingParent(t, workspace)
	aside := f.aside(t, workspace, parent.ID, "elicitation", ask, "field", "0", "option", "Postgres")
	f.forkOf(t, workspace, aside.Session)
	rec := f.session(t, workspace, aside.Session)
	assert.Equal(t, "Store", rec.Aside.Anchor["question"])
	assert.Equal(t, "open", rec.Aside.Detail)

	own := f.asideTranscript(t, workspace, aside.Session)
	assert.Equal(t, &phonePanel{Question: 1, Option: 1, Text: "Store", Label: "Postgres", Description: "Relational", Answer: true}, own.AsidePanel)
	require.NotNil(t, own.Pinned)
	assert.Equal(t, true, own.Pinned.Props["pinned"])

	require.NoError(t, f.run(t, workspace, "agents.aside-send", map[string]any{"session": aside.Session, "to": "answer", "text": "too heavy", "close": false}, nil))
	got := f.asideTranscript(t, workspace, parent.ID)
	assert.Equal(t, []phonePrefill{{Elicitation: ask, Field: "question_0", Value: "Postgres", Note: "too heavy"}}, got.Prefills)
	assert.Equal(t, []phoneMark{{Elicitation: ask, Field: "question_0", Option: "Postgres", ID: aside.Session, State: "sent"}}, got.OptionAsides)
	assert.Equal(t, "sent", f.session(t, workspace, aside.Session).Aside.Detail)

	var agent asideTranscript
	require.NoError(t, f.runAs(t, workspace, parent.ID, "agents.transcript", map[string]any{"session": parent.ID}, &agent))
	assert.Equal(t, asideTranscript{}, agent)
}

func TestAsidePhoneOpenItems(t *testing.T) {
	t.Parallel()
	f := start(t, asideScript())
	workspace := f.workspace(t, newRepo(t))
	parent := f.promptedParent(t, workspace)
	f.postItems(t, workspace, parent.ID, decision("Lists"))
	aside := f.aside(t, workspace, parent.ID, "open", "oi-1", "option", "Two")
	f.forkOf(t, workspace, aside.Session)
	assert.Equal(t, "Which Lists?", f.session(t, workspace, aside.Session).Aside.Anchor["question"])
	assert.Equal(t, &phonePanel{Question: 1, Option: 2, Header: "Lists", Text: "Which Lists?", Label: "Two", Description: "Second", Answer: true}, f.asideTranscript(t, workspace, aside.Session).AsidePanel)

	require.NoError(t, f.run(t, workspace, "agents.aside-send", map[string]any{"session": aside.Session, "to": "answer", "text": "but simpler", "close": false}, nil))
	got := f.asideTranscript(t, workspace, parent.ID)
	assert.Equal(t, []phonePrefill{{Open: "oi-1", Value: "Two", Note: "but simpler"}}, got.Prefills)
	assert.Equal(t, []phoneMark{{Open: "oi-1", Option: "Two", ID: aside.Session, State: "sent"}}, got.OptionAsides)
}
