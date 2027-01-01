package main_test

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/testutil"
	"clubmate/pkg/contract"
	"clubmate/pkg/sdui"
)

const longTurns = 500

// longLog writes turns of ten rows: a prompt, seven tool calls, a plan of words and an answer.
func longLog(workspace, repo, session string) []byte {
	var b strings.Builder
	seq, at := 0, time.Date(2026, 1, 1, 9, 0, 0, 0, time.UTC)
	add := func(turn int, actor, kind string, payload map[string]any) {
		seq++
		at = at.Add(time.Second)
		line, _ := json.Marshal(map[string]any{"workspace": workspace, "worktree": repo, "session": session, "turn": turn, "seq": seq, "actor": actor, "ts": at, "kind": kind, "payload": payload})
		b.Write(append(line, '\n'))
	}
	add(1, "agent:claude", "session/new", map[string]any{"sessionId": "fake-1-1"})
	for turn := 1; turn <= longTurns; turn++ {
		add(turn, "user", "session/prompt", map[string]any{"sessionId": "fake-1-1", "prompt": []map[string]any{{"type": "text", "text": fmt.Sprintf("Question %d", turn)}}})
		add(turn, "agent:claude", "session/update", map[string]any{"sessionUpdate": "agent_message_chunk", "content": map[string]any{"type": "text", "text": fmt.Sprintf("Look at %d", turn)}})
		for i := range 7 {
			if turn == 2 {
				add(turn, "agent:claude", "session/update", map[string]any{"sessionUpdate": "tool_call", "toolCallId": fmt.Sprintf("t%d-%d", turn, i), "title": "Large output", "kind": "execute", "status": "completed", "content": []map[string]any{{"type": "content", "content": map[string]string{"type": "text", "text": strings.Repeat("x", 50000)}}}})
				continue
			}
			add(turn, "agent:claude", "session/update", map[string]any{"sessionUpdate": "tool_call", "toolCallId": fmt.Sprintf("t%d-%d", turn, i), "title": fmt.Sprintf("Read f%d.go", i), "kind": "read", "status": "completed"})
		}
		add(turn, "agent:claude", "session/update", map[string]any{"sessionUpdate": "agent_message_chunk", "content": map[string]any{"type": "text", "text": fmt.Sprintf("Answer %d", turn)}})
		add(turn, "agent:claude", "turn_end", map[string]any{"stopReason": "end_turn"})
	}
	return []byte(b.String())
}

func (f *fixture) longChat(t *testing.T) (workspace, session string) {
	t.Helper()
	repo := newRepo(t)
	workspace = f.workspace(t, repo)
	session = f.newSession(t, workspace)
	f.waitStarted(t, workspace, session)
	f.waitSaved(t, workspace)
	require.NoError(t, f.h.Sup.SetEnabled(t.Context(), "agents", false))
	require.NoError(t, os.WriteFile(filepath.Join(f.h.Dirs.PluginState("agents"), "sessions", session+".jsonl"), longLog(workspace, repo, session), 0o600))
	require.NoError(t, f.h.Sup.SetEnabled(t.Context(), "agents", true))
	testutil.Eventually(t, func() bool { return f.run(t, workspace, "agents.sessions", map[string]any{}, nil) == nil }, restartWait)
	return workspace, session
}

func TestALongChatReadsUpAndDownOverACut(t *testing.T) {
	t.Parallel()
	f := start(t, map[string]any{"resume": true, "prompt": []map[string]any{{"echo": true}}})
	workspace, session := f.longChat(t)
	params, list := sdui.Params{"session": session}, session+"/transcript"
	chat, err := f.h.ScreenClient(t).Open(t.Context(), workspace, "agents.session", params)
	require.NoError(t, err)
	var ids []string
	held := func() (n int) {
		chat.Look(func(w *testutil.ScreenWindow) { ids = w.RowIDs(list) })
		return len(ids)
	}
	assert.LessOrEqual(t, held(), 200)
	// Both the plugin and the live tail serve ui.rows.
	for _, turn := range []int{2, longTurns} {
		prefix := fmt.Sprintf("%s/tool/t%d-", session, turn)
		first := slices.Index(ids, prefix+"0")
		before := fmt.Sprintf("%s/msg/agent/agent-%d", session, turn*2)
		after := fmt.Sprintf("%s/msg/agent/agent-%d", session, turn*2-1)
		if turn == longTurns {
			require.Positive(t, first)
			before, after = ids[first+7], ids[first-1]
		}
		for _, ask := range []contract.RowsParams{{Before: before}, {After: after}} {
			ask.List, ask.Count = list, 3
			page, err := chat.Rows(t.Context(), ask)
			require.NoError(t, err)
			require.Len(t, page.IDs, 7)
			for i, id := range page.IDs {
				require.Equal(t, fmt.Sprint(prefix, i), id)
			}
			if turn == 2 {
				require.Contains(t, string(page.Rows[0]), "blob:t2-0")
			}
		}
	}
	full, err := chat.Blob(t.Context(), "blob:t2-0")
	require.NoError(t, err)
	require.Equal(t, strings.Repeat("x", 50000), string(full))
	for held() < 400 {
		require.NoError(t, chat.Older(t.Context(), list))
	}
	require.NoError(t, chat.Close(t.Context()))
	f.prompt(t, workspace, session, "while the line was cut")
	f.waitStatus(t, workspace, session, "done")
	require.NoError(t, chat.Reopen(t.Context()))
	require.NoError(t, chat.Refresh(t.Context(), list, true))
	chat.SameAsNew(t)
	for n := 0; n != held(); {
		n = held()
		require.NoError(t, chat.Older(t.Context(), list))
	}
	up := slices.Clone(ids)
	assert.Greater(t, len(up), 5000)
	slices.Sort(ids)
	assert.Len(t, slices.Compact(ids), len(up), "a row came twice")

	down := []string{up[0]}
	for {
		page, err := chat.Rows(t.Context(), contract.RowsParams{List: list, After: down[len(down)-1], Count: 50})
		require.NoError(t, err)
		if len(page.IDs) == 0 {
			break
		}
		down = append(down, page.IDs...)
	}
	assert.Equal(t, up, down)
}

func (f *fixture) openChat(t *testing.T, workspace, session string) *testutil.OpenScreen {
	t.Helper()
	chat, err := f.h.ScreenClient(t).Open(t.Context(), workspace, "agents.session", sdui.Params{"session": session})
	require.NoError(t, err)
	return chat
}

func showsID(id string) func(*testutil.ScreenWindow) bool {
	return shows(fmt.Sprintf(`"id":%q`, id))
}

func shows(text string) func(*testutil.ScreenWindow) bool {
	return func(w *testutil.ScreenWindow) bool { return strings.Contains(string(w.Tree()), text) }
}

func act(t *testing.T, s *testutil.OpenScreen, node, action string, value any) contract.ScreenActed {
	t.Helper()
	got, err := s.Act(t.Context(), node, action, value)
	require.NoError(t, err)
	return got
}

func TestTheWordsOfARewoundMessageWaitForAClient(t *testing.T) {
	t.Parallel()
	f := start(t, map[string]any{"resume": true, "fork": true, "prompt": []map[string]any{
		{"match": "REWIND", "update": map[string]any{"sessionUpdate": "cursor_update", "cursorId": "before:c1", "capabilities": map[string]any{"fork": map[string]any{}}}},
		{"echo": true},
	}})
	ws := f.workspace(t, newRepo(t))
	session := f.newSession(t, ws)
	f.waitStarted(t, ws, session)
	chat, composer := f.openChat(t, ws, session), session+"/composer"
	var submit sdui.Action
	chat.Wait(t, func(w *testutil.ScreenWindow) bool {
		n, ok := w.Node(composer)
		submit = n.On[sdui.OnSubmit]
		return ok
	})
	wire, err := json.Marshal(submit)
	require.NoError(t, err)
	expected, err := os.ReadFile("testdata/chat-submit.json")
	require.NoError(t, err)
	require.JSONEq(t, string(expected), string(wire))
	send := func(text string) {
		act(t, chat, composer, "send", map[string]any{"text": text})
		f.waitStatus(t, ws, session, "done")
	}
	send("first")
	send("REWIND these words")
	chat.Wait(t, shows(`"rewind"`))
	require.NoError(t, chat.Close(t.Context()))
	require.NoError(t, f.run(t, ws, "agents.rewind", map[string]any{"session": session, "turn": 2}, nil))
	f.restartPlugin(t, ws)

	require.NoError(t, chat.Reopen(t.Context()))
	var back struct {
		Returned []sdui.Returned `json:"returned"`
	}
	chat.Wait(t, shows(`"returned"`))
	chat.Look(func(w *testutil.ScreenWindow) {
		n, _ := w.Node(composer)
		raw, _ := json.Marshal(n.Props)
		require.NoError(t, json.Unmarshal(raw, &back))
	})
	require.Len(t, back.Returned, 1)
	assert.Equal(t, "REWIND these words", back.Returned[0].Text)
	var agent struct {
		Session struct{ Returned []sdui.Returned }
	}
	require.NoError(t, f.runAs(t, ws, session, "agents.transcript", map[string]any{"session": session}, &agent))
	require.Empty(t, agent.Session.Returned)
	var sessions []struct{ ComposerDraft json.RawMessage }
	require.NoError(t, f.runAs(t, ws, session, "agents.sessions", map[string]any{"session": session}, &sessions))
	require.Len(t, sessions, 1)
	require.Empty(t, sessions[0].ComposerDraft)
	value := map[string]any{"id": back.Returned[0].ID}
	f.refuseAgentPress(t, ws, session, composer, "took", value)
	require.True(t, act(t, chat, composer, "took", value).OK)
	chat.Wait(t, func(w *testutil.ScreenWindow) bool { return !shows(`"returned"`)(w) })
}

func (f *fixture) refuseAgentPress(t *testing.T, ws, sid, node, action string, value any) {
	t.Helper()
	var result contract.ScreenActed
	require.NoError(t, f.h.Client(t).Call(t.Context(), "ui.act", map[string]any{"workspaceId": ws, "route": "agents.session", "params": map[string]string{"session": sid}, "nodeId": node, "action": action, "caller": sid, "agent": true, "requestId": "rq_" + action, "value": value}, &result))
	require.False(t, result.OK)
	require.Equal(t, "refused", string(result.Code))
}
