package main_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/testutil"
	"clubmate/pkg/sdui"
	"clubmate/plugins/internal/agentsapi"
)

type goneRow struct {
	ID         string           `json:"id"`
	AgentLabel string           `json:"agentLabel"`
	Can        agentsapi.Can    `json:"can"`
	Held       *json.RawMessage `json:"held"`
	Reopen     *json.RawMessage `json:"reopen"`
}

const goneRefusal = "gone is no longer in Clubmate. This session stays read-only."

func (f *fixture) editStoredRecords(t *testing.T, workspace string, edits map[string]func(map[string]any)) {
	t.Helper()
	f.waitSaved(t, workspace)
	require.NoError(t, f.h.Sup.SetEnabled(t.Context(), "agents", false))
	for session, edit := range edits {
		key := "session/" + workspace + "/" + session
		raw, found, err := f.h.KV.Get(t.Context(), "agents", key)
		require.NoError(t, err)
		require.True(t, found)
		var rec map[string]any
		require.NoError(t, json.Unmarshal(raw, &rec))
		edit(rec)
		seedRow(t, f.h, "agents", key, rec)
	}
	require.NoError(t, f.h.Sup.SetEnabled(t.Context(), "agents", true))
	testutil.Eventually(t, func() bool { return f.run(t, workspace, "agents.sessions", map[string]any{}, nil) == nil }, restartWait)
}

func (f *fixture) closeRecords(t *testing.T, session string) int {
	t.Helper()
	return strings.Count(f.logText(t, session), `"kind":"session/close"`)
}

func TestSessionOfAGoneAgentClosesAtStart(t *testing.T) {
	t.Parallel()
	f := start(t, map[string]any{"resume": true, "prompt": []map[string]any{{"match": "work", "run": writesNote}, {"echo": true}}})
	repo := newRepo(t)
	workspace := f.workspace(t, repo)
	f.doneGate(t, workspace, repo, map[string]any{"sessions": []string{"child"}})
	sender := f.newSession(t, workspace)
	f.prompt(t, workspace, sender, "hello")
	senderAgent := f.waitStatus(t, workspace, sender, "done").AgentSessionID
	old := f.newSession(t, workspace)
	f.prompt(t, workspace, old, "old text")
	f.waitStatus(t, workspace, old, "done")
	require.NoError(t, f.run(t, workspace, "agents.close", map[string]any{"session": old}, nil))
	idle := f.newSession(t, workspace)
	f.prompt(t, workspace, idle, "idle text")
	f.waitStatus(t, workspace, idle, "done")
	held := f.newChild(t, workspace, sender, map[string]any{"title": "Held", "prompt": "work"}).Session
	f.waitHeld(t, workspace, held)
	gone := []string{old, idle, held}
	agentIDs := []string{f.agentID(t, workspace, old), f.agentID(t, workspace, idle), f.agentID(t, workspace, held)}
	touched := func() int {
		n := 0
		for _, method := range []string{"session/new", "session/resume", "session/load", "session/prompt"} {
			for _, c := range f.calls(t, method) {
				var p struct {
					SessionID string `json:"sessionId"`
				}
				require.NoError(t, json.Unmarshal(c.Params, &p))
				if slices.Contains(agentIDs, p.SessionID) || method == "session/new" && slices.ContainsFunc(gone, func(id string) bool { return strings.Contains(string(c.Params), id) }) {
					n++
				}
			}
		}
		return n
	}
	before := touched()

	leave := func(rec map[string]any) { rec["agent"] = "gone" }
	f.editStoredRecords(t, workspace, map[string]func(map[string]any){
		old:  leave,
		held: leave,
		idle: func(rec map[string]any) {
			leave(rec)
			rec["queue"] = []map[string]any{{"id": "q1", "text": "please rebase", "from": sender}}
		},
	})

	for _, session := range gone {
		f.waitStatus(t, workspace, session, "closed")
	}
	f.waitCall(t, "session/prompt", func(c fakeCall) bool { return strings.Contains(promptText(t, c), "was not delivered") })
	assert.Len(t, f.promptsTo(t, senderAgent, idle+") was not delivered: the session closed"), 1)
	var list []goneRow
	require.NoError(t, f.run(t, workspace, "agents.sessions", map[string]any{}, &list))
	for _, s := range list {
		if slices.Contains(gone, s.ID) {
			assert.Equal(t, "gone", s.AgentLabel)
			assert.Equal(t, agentsapi.Can{Finish: true}, s.Can)
			assert.Nil(t, s.Held)
			assert.Nil(t, s.Reopen)
		}
	}
	assert.Equal(t, "clubmate", closeActor(t, f.logLines(t, idle)))
	assert.True(t, slices.ContainsFunc(f.transcript(t, workspace, old).Entries, func(e entry) bool { return e.Text == "old text" }))
	for _, session := range []string{old, idle} {
		assert.ErrorContains(t, f.run(t, workspace, "agents.restore", map[string]any{"session": session}, nil), goneRefusal)
	}
	assert.ErrorContains(t, f.run(t, workspace, "agents.prompt", map[string]any{"session": idle, "text": "go on"}, nil), "the session is closed")
	assert.ErrorContains(t, f.eventFrom(t, map[string]any{"slot": "agents.sidebar"}, workspace, "sessions", "handoff", old), goneRefusal)
	f.h.Event(t, workspace, "agents.sidebar", "sessions", "expand", "wt:closed:")
	testutil.Eventually(t, func() bool { return strings.Contains(f.slotTree(t, workspace, "agents.sidebar"), `"id":"`+old) }, restartWait)
	assert.False(t, slices.ContainsFunc(f.sidebarItem(t, workspace, old).Menu, func(m sdui.MenuEntry) bool { return m.Action == "handoff" }))
	assert.Equal(t, "closed", f.wait(t, workspace, sender, held)[0].Status)
	require.NoError(t, f.run(t, workspace, "agents.select", map[string]any{"session": old}, nil))
	page := f.h.WaitSlot(t, workspace, "agents.main", func(n sdui.Node) bool {
		return slices.ContainsFunc(cardsOf(n, "text"), func(x sdui.Node) bool { return x.Props["text"] == goneRefusal })
	})
	assert.Empty(t, buttonsWith(page, "retry"))

	require.NoError(t, f.run(t, workspace, "agents.delete", map[string]any{"session": old}, nil))
	f.restartPlugin(t, workspace)
	testutil.Never(t, func() bool { return f.closeRecords(t, idle) != 1 || f.closeRecords(t, held) != 1 }, quiet)
	assert.Equal(t, before, touched())
	list = nil
	require.NoError(t, f.run(t, workspace, "agents.sessions", map[string]any{}, &list))
	assert.False(t, slices.ContainsFunc(list, func(s goneRow) bool { return s.ID == old }))
}

func TestDeleteOfAQwenRecordRemovesOnlyItsHome(t *testing.T) {
	t.Parallel()
	f := start(t, map[string]any{"prompt": []map[string]any{{"echo": true}}})
	workspace := f.workspace(t, newRepo(t))
	old := f.newSession(t, workspace)
	require.NoError(t, f.run(t, workspace, "agents.close", map[string]any{"session": old}, nil))
	homes := filepath.Join(f.h.Dirs.PluginState("agents"), "qwen-code", "homes")
	other := "agt_0123456789abcdef"
	for _, dir := range []string{old, other} {
		require.NoError(t, os.MkdirAll(filepath.Join(homes, dir), 0o700))
		write(t, filepath.Join(homes, dir, "settings.json"), "{}")
	}
	write(t, filepath.Join(homes, "note"), "keep")
	f.editStoredRecords(t, workspace, map[string]func(map[string]any){old: func(rec map[string]any) { rec["agent"] = "qwen" }})

	require.NoError(t, f.run(t, workspace, "agents.delete", map[string]any{"session": old}, nil))

	left, err := os.ReadDir(homes)
	require.NoError(t, err)
	names := make([]string, 0, len(left))
	for _, e := range left {
		names = append(names, e.Name())
	}
	assert.Equal(t, []string{other, "note"}, names)
	assert.FileExists(t, filepath.Join(homes, other, "settings.json"))
}
