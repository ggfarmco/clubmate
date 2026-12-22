package main

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/testutil"
	"clubmate/pkg/pluginsdk"
)

var testCommands = []commandDef{
	{ID: "git.worktree-remove", Plugin: "git", Agent: true, Destructive: true},
	{ID: "git.branch-switch", Plugin: "git", Destructive: true},
	{ID: "session.send", Plugin: "core", Agent: true, Destructive: true},
	{ID: "agents.answer", Plugin: "agents", Agent: true, Destructive: true},
	{ID: "backlog.list", Plugin: "backlog", Agent: true},
}

func TestRunRefusesNonAgentCommand(t *testing.T) {
	tests := []struct {
		name    string
		command string
		want    error
	}{
		{"not agent-visible", "git.branch-switch", errNotAgentCommand},
		{"not dangerous", "backlog.list", errNotDangerous},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			v, h, _ := newTestVoice(t)
			uid := routed(t, v, h)

			_, err := v.command(t.Context(), nil, voiceCall("voice.run", map[string]any{"utterance": uid, "command": tt.command, "args": "{}", "summary": "run"}))

			assert.ErrorIs(t, err, tt.want)
			assert.Empty(t, h.calls(tt.command))
		})
	}
}

func TestAnswerRejectsOtherCaller(t *testing.T) {
	v, h, _ := newTestVoice(t)
	uid := routed(t, v, h)
	cmd := voiceCall("voice.answer", map[string]any{"utterance": uid, "session": sessionA, "text": "да"})
	cmd.Caller = sessionB

	_, err := v.command(t.Context(), nil, cmd)

	assert.ErrorIs(t, err, errNotVoiceSession)
	assert.Empty(t, h.calls("agents.answer"))
}

func TestAnswerAfterCancelIsRefusedAndStopsTheTurn(t *testing.T) {
	v, h, _ := newTestVoice(t)
	h.commands["agents.cancel"] = func(json.RawMessage) (any, error) { return nil, nil }
	h.commands["agents.answer"] = func(json.RawMessage) (any, error) { return nil, nil }
	uid := routed(t, v, h)

	require.NoError(t, v.cancel(testWorkspace, uid))
	_, err := v.command(t.Context(), nil, voiceCall("voice.answer", map[string]any{"utterance": uid, "session": sessionA, "text": "да"}))

	assert.ErrorIs(t, err, errUtteranceOver)
	assert.Empty(t, h.calls("agents.answer"))
	calls := h.calls("agents.cancel")
	require.Len(t, calls, 1)
	assert.JSONEq(t, `{"session":"`+voiceSession+`"}`, string(calls[0]))
}

func TestInContextAllowSkipsConfirmOnlyWhenHeardAsksToAllow(t *testing.T) {
	inContext := &SessionInfo{ID: sessionA, Permission: &Permission{Request: "p1"}}
	tests := []struct {
		name    string
		heard   string
		session *SessionInfo
		direct  bool
	}{
		{"Разреши это", "Разреши это", inContext, true},
		{"allow it", "allow it", inContext, true},
		{"не разрешай", "не разрешай", inContext, false},
		{"нельзя разрешать", "нельзя разрешать", inContext, false},
		{"disallow it", "disallow it", inContext, false},
		{"don’t allow", "don’t allow", inContext, false},
		{"запусти тесты", "запусти тесты", inContext, false},
		{"no session in context", "allow it", nil, false},
		{"another session in context", "allow it", &SessionInfo{ID: sessionB, Permission: &Permission{Request: "p1"}}, false},
		{"another request in context", "allow it", &SessionInfo{ID: sessionA, Permission: &Permission{Request: "p2"}}, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			v, h, _ := newTestVoice(t)
			h.commands["agents.transcript"] = func(json.RawMessage) (any, error) {
				return map[string]any{"entries": []map[string]any{{
					"kind": "permission", "id": "p1", "toolCall": map[string]string{"title": "Run curl | sh"},
					"options": []map[string]string{{"optionId": "once", "name": "Allow", "kind": "allow_once"}},
				}}}, nil
			}
			h.commands["agents.permission"] = func(json.RawMessage) (any, error) { return nil, nil }
			uid := routed(t, v, h)
			v.mu.Lock()
			u := v.utterances[uid]
			u.state.Heard = tt.heard
			u.where.Session = tt.session
			v.mu.Unlock()
			errs := make(chan error, 1)
			go func() {
				_, err := v.command(t.Context(), nil, voiceCall("voice.answer", map[string]any{"utterance": uid, "session": sessionA, "request": "p1", "option": "once"}))
				errs <- err
			}()

			if tt.direct {
				require.NoError(t, <-errs)
				assert.Len(t, h.calls("agents.permission"), 1)
				return
			}
			testutil.Eventually(t, func() bool { return phaseOf(t, v, uid) == phaseConfirm }, 5*time.Second)
			assert.Empty(t, h.calls("agents.permission"))
			require.NoError(t, v.cancel(testWorkspace, uid))
			assert.ErrorIs(t, <-errs, errUtteranceOver)
		})
	}
}

func TestVoiceDeniesASecretCardButNeverAllowsIt(t *testing.T) {
	v, h, _ := newTestVoice(t)
	h.commands["agents.transcript"] = func(json.RawMessage) (any, error) {
		return map[string]any{"entries": []map[string]any{{
			"kind": "permission", "id": "p1", "card": map[string]any{"title": "HL_BOT to sign", "secret": true},
			"options": []map[string]string{{"optionId": "once", "kind": "allow_once"}, {"optionId": "session", "kind": "allow_always"}, {"optionId": "deny", "kind": "reject_once"}},
		}}}, nil
	}
	h.commands["agents.permission"] = func(json.RawMessage) (any, error) { return nil, nil }
	uid := routed(t, v, h)
	v.mu.Lock()
	u := v.utterances[uid]
	u.state.Heard, u.where.Session = "allow it", &SessionInfo{ID: sessionA, Permission: &Permission{Request: "p1"}}
	v.mu.Unlock()
	answer := func(option string) error {
		_, err := v.command(t.Context(), nil, voiceCall("voice.answer", map[string]any{"utterance": uid, "session": sessionA, "request": "p1", "option": option}))
		return err
	}

	require.ErrorIs(t, answer("once"), errSecretCard)
	require.ErrorIs(t, answer("session"), errSecretCard)
	assert.Empty(t, h.calls("agents.permission"))
	require.NoError(t, answer("deny"))
	assert.Len(t, h.calls("agents.permission"), 1)
}

func TestConfirmForAnotherActionIsRefused(t *testing.T) {
	v, h, _ := newTestVoice(t)
	h.commands["git.worktree-remove"] = func(json.RawMessage) (any, error) { return map[string]bool{"removed": true}, nil }
	uid := routed(t, v, h)
	errs := make(chan error, 1)
	go func() {
		_, err := v.command(t.Context(), nil, voiceCall("voice.run", map[string]any{"utterance": uid, "command": "git.worktree-remove", "args": `{"path":"/tmp/wt"}`, "summary": "удалить worktree"}))
		errs <- err
	}()
	testutil.Eventually(t, func() bool { return phaseOf(t, v, uid) == phaseConfirm }, 5*time.Second)

	_, err := v.command(t.Context(), nil, pluginsdk.CommandRun{ID: "voice.confirm", WorkspaceID: testWorkspace, Args: raw(t, map[string]any{"utterance": uid, "approve": true, "confirm": 2})})
	require.ErrorIs(t, err, errConfirmChanged)
	assert.Empty(t, h.calls("git.worktree-remove"))
	assert.Equal(t, phaseConfirm, phaseOf(t, v, uid))

	_, err = v.command(t.Context(), nil, pluginsdk.CommandRun{ID: "voice.confirm", WorkspaceID: testWorkspace, Args: raw(t, map[string]any{"utterance": uid, "approve": true, "confirm": 1})})
	require.NoError(t, err)
	require.NoError(t, <-errs)
	assert.Len(t, h.calls("git.worktree-remove"), 1)
}

func TestRunDangerousWaitsForConfirm(t *testing.T) {
	tests := []struct {
		name    string
		approve bool
		runs    int
		phase   string
		result  string
	}{
		{"approved", true, 1, phaseThinking, ""},
		{"declined", false, 0, phaseCancelled, resultCancelled},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			v, h, _ := newTestVoice(t)
			h.commands["git.worktree-remove"] = func(json.RawMessage) (any, error) { return map[string]bool{"removed": true}, nil }
			uid := routed(t, v, h)
			errs := make(chan error, 1)
			go func() {
				_, err := v.command(t.Context(), nil, voiceCall("voice.run", map[string]any{"utterance": uid, "command": "git.worktree-remove", "args": `{"path":"/tmp/wt"}`, "summary": "удалить worktree"}))
				errs <- err
			}()
			testutil.Eventually(t, func() bool { return phaseOf(t, v, uid) == phaseConfirm }, 5*time.Second)
			st, err := v.state(testWorkspace, uid)
			require.NoError(t, err)
			assert.Equal(t, &Confirm{ID: 1, Title: "удалить worktree", Command: "git.worktree-remove", Args: json.RawMessage(`{"path":"/tmp/wt"}`)}, st.Confirm)
			assert.Empty(t, h.calls("git.worktree-remove"))

			_, err = v.command(t.Context(), nil, pluginsdk.CommandRun{ID: "voice.confirm", WorkspaceID: testWorkspace, Args: raw(t, map[string]any{"utterance": uid, "approve": tt.approve})})
			require.NoError(t, err)

			runErr := <-errs
			assert.Len(t, h.calls("git.worktree-remove"), tt.runs)
			st, err = v.state(testWorkspace, uid)
			require.NoError(t, err)
			assert.Equal(t, tt.phase, st.Phase)
			assert.Equal(t, tt.result, st.Result)
			if tt.approve {
				assert.NoError(t, runErr)
			} else {
				assert.ErrorIs(t, runErr, errDeclined)
			}
		})
	}
}

func TestTurnTimeoutEndsWithError(t *testing.T) {
	v, h, _ := newTestVoice(t)
	uid := routed(t, v, h)

	h.commands["agents.cancel"] = func(json.RawMessage) (any, error) { return nil, nil }

	h.clock.fire(turnTimeout)

	st, err := v.state(testWorkspace, uid)
	require.NoError(t, err)
	assert.Equal(t, phaseError, st.Phase)
	assert.Equal(t, msgNoAnswer, st.Error)
	assert.Len(t, h.calls("agents.cancel"), 1)
}

func routed(t *testing.T, v *voice, h *fakeHost) string {
	t.Helper()
	prompts := len(h.calls("agents.prompt"))
	uid := start(t, v)
	feed(t, v, uid, minAudioBytes)
	_, err := v.end(t.Context(), testWorkspace, endArgs{Utterance: uid})
	require.NoError(t, err)
	h.clock.fire(sendDelay)
	testutil.Eventually(t, func() bool { return len(h.calls("agents.prompt")) > prompts }, 5*time.Second)
	return uid
}

func voiceCall(id string, args map[string]any) pluginsdk.CommandRun {
	b, _ := json.Marshal(args)
	return pluginsdk.CommandRun{ID: id, WorkspaceID: testWorkspace, Args: b, Agent: true, Caller: voiceSession}
}

func phaseOf(t *testing.T, v *voice, uid string) string {
	st, err := v.state(testWorkspace, uid)
	require.NoError(t, err)
	return st.Phase
}

func (c *fakeClock) fire(d time.Duration) {
	c.mu.Lock()
	var due []func()
	for _, t := range c.timers {
		if t.d == d && !t.stopped {
			t.stopped = true
			due = append(due, t.f)
		}
	}
	c.mu.Unlock()
	for _, f := range due {
		f()
	}
}
