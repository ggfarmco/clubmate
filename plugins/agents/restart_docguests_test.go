package main_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/testutil"
	"clubmate/pkg/contract"
	"clubmate/pkg/sdui"
	"clubmate/plugins/internal/agentsapi"
)

// threadQuestions are the questions to people that a thread put, by person.
func (p *askPeople) threadQuestions(t *testing.T) map[string]agentsapi.Question {
	t.Helper()
	keys, err := p.h.KV.List(t.Context(), "agents", "question/")
	require.NoError(t, err)
	out := map[string]agentsapi.Question{}
	for _, key := range keys {
		q := p.stored(t, strings.TrimPrefix(key, "question/"))
		out[q.To] = q
	}
	return out
}

func TestAQuestionInADocumentReachesEachPersonOnceAlsoAfterARestart(t *testing.T) {
	t.Parallel()
	p := &askPeople{}
	p.fixture = startSeeded(t, nil, waitingScript(), func(h *testutil.PluginHarness) { h.Child = func(int) bool { return p.guests.Load() } }, testutil.BuildPluginDir(t, "clubmate/plugins/docs", "plugins/docs/plugin.json"))
	p.host, p.ws = testutil.AdmitHost(t, p.h), p.workspace(t, newRepo(t))
	people := map[string]*testutil.ScreenClient{}
	for _, id := range []string{"prs_v", "prs_k"} {
		p.letIn(t, p.host, id, p.ws)
	}
	session := p.doneSession(t, p.ws)
	path := filepath.Join(p.session(t, p.ws, session).Worktree, "plan.md")
	require.NoError(t, os.WriteFile(path, []byte("# Plan\n\nthe neighbour\n\nthe passage\n"), 0o600))
	path, err := filepath.EvalSymlinks(path)
	require.NoError(t, err)
	require.NoError(t, p.runAs(t, p.ws, session, "docs.present", map[string]any{"path": path}, nil))
	prompts := len(p.calls(t, "session/prompt"))

	reviewer, sum := p.h.ScreenClient(t), strings.Repeat("a", 64)
	threads := func() *testutil.OpenScreen {
		page, err := reviewer.Open(t.Context(), p.ws, "agents.doc-threads", sdui.Params{"path": path})
		require.NoError(t, err)
		return page
	}
	press := func(s *testutil.OpenScreen, action string, value any) {
		t.Helper()
		got, err := s.Act(t.Context(), "author", action, value)
		require.NoError(t, err)
		require.Empty(t, got.Message, action)
	}
	invite := map[string]any{
		"thread": "th_1", "message": "m1", "text": "@prs_v @prs_k is this right?", "shown": sum, "digest": sum, "place": map[string]any{"kind": "text", "quote": "the passage"},
		"to": []map[string]any{{"person": "prs_v", "start": 0, "end": 6}, {"person": "prs_k", "start": 7, "end": 13}},
	}
	page := threads()
	page.Wait(t, shows("prs_v"))
	press(page, "invite", invite)
	p.notes(t, 2)
	both := p.threadQuestions(t)
	require.Len(t, both, 2)
	assert.NotContains(t, p.notes(t, 2)[0].Title+p.notes(t, 2)[0].Message, "right")

	open := func(person, route string, params sdui.Params) (*testutil.OpenScreen, error) {
		if people[person] == nil {
			people[person] = p.guest(t, person)
			people[person].Env.Input = "pointer"
		}
		return people[person].Open(t.Context(), p.ws, route, params)
	}
	thread := sdui.Params{"thread": "th_1"}
	passage, err := open("prs_v", "agents.passage", thread)
	require.NoError(t, err)
	assert.Contains(t, string(passage.Tree()), "the passage")
	assert.NotContains(t, string(passage.Tree()), "neighbour")
	words, err := open("prs_v", "agents.passage-thread", thread)
	require.NoError(t, err)
	assert.Contains(t, string(words.Tree()), "is this right?")
	inbox, err := people["prs_v"].Open(t.Context(), "", "agents.inbox", nil)
	require.NoError(t, err)
	assert.Contains(t, string(inbox.Tree()), `"passage":"th_1"`)
	asked, err := open("prs_v", "agents.question", sdui.Params{"question": both["prs_v"].ID})
	require.NoError(t, err)
	assert.Contains(t, string(asked.Tree()), "is this right?")
	_, err = open("prs_v", "agents.doc-threads", sdui.Params{"path": path})
	require.Error(t, err)

	// The thread is stored, and the question of one person is not yet.
	require.NoError(t, p.h.KV.Delete(t.Context(), "agents", "question/"+both["prs_k"].ID))
	p.restartPlugin(t, p.ws)
	testutil.Eventually(t, func() bool { return p.threadQuestions(t)["prs_k"].Notified }, wait)
	assert.Equal(t, both["prs_k"].ID, p.threadQuestions(t)["prs_k"].ID)
	press(threads(), "invite", invite)

	words, err = open("prs_v", "agents.passage-thread", thread)
	require.NoError(t, err)
	reply := map[string]any{"message": "m_" + strings.Repeat("1", 24), "text": "It is right.", "digest": sum}
	press(words, "reply", reply)
	testutil.Eventually(t, func() bool { return !p.threadQuestions(t)["prs_v"].Open() }, wait)
	// The reply is stored, and the end of its question is not yet.
	raw, err := json.Marshal(both["prs_v"])
	require.NoError(t, err)
	require.NoError(t, p.h.KV.Set(t.Context(), "agents", "question/"+both["prs_v"].ID, raw))
	p.restartPlugin(t, p.ws)
	testutil.Eventually(t, func() bool { return !p.threadQuestions(t)["prs_v"].Open() }, wait)
	assert.True(t, p.threadQuestions(t)["prs_k"].Open())
	words, err = open("prs_v", "agents.passage-thread", thread)
	require.NoError(t, err)
	press(words, "reply", reply)
	assert.Equal(t, 1, strings.Count(string(words.Tree()), "It is right."), "%s", words.Tree())
	assert.Len(t, p.calls(t, "session/prompt"), prompts, "nobody started an agent")

	// An agent acts only on a screen that is open, and the reviewer is no guest of their own thread.
	own, err := reviewer.Open(t.Context(), p.ws, "agents.passage-thread", thread)
	require.NoError(t, err)
	assert.Contains(t, string(own.Tree()), "no longer shared")
	page = threads()
	for route, acts := range map[string][]string{"agents.passage-thread": {"reply", "seen", "later"}, "agents.doc-threads": {"invite", "takeBack"}} {
		params := map[string]string{"thread": "th_1"}
		if route == "agents.doc-threads" {
			params = map[string]string{"path": path}
		}
		for _, action := range acts {
			var got contract.ScreenActed
			require.NoError(t, p.h.Client(t).Call(t.Context(), "ui.act", map[string]any{
				"workspaceId": p.ws, "route": route, "params": params, "nodeId": "author", "action": action,
				"caller": session, "agent": true, "requestId": "rq_" + action, "value": invite,
			}, &got))
			assert.Contains(t, got.Message, "only a person", action)
		}
	}
	press(page, "takeBack", map[string]any{"thread": "th_1", "person": "prs_v"})
	words.Wait(t, shows("no longer shared"))
	assert.NotContains(t, string(words.Tree()), "right")
	testutil.Eventually(t, func() bool { return p.threadQuestions(t)["prs_v"].State == agentsapi.QuestionWithdrawn }, wait)
	got, err := words.Act(t.Context(), "author", "reply", map[string]any{"message": "m_" + strings.Repeat("2", 24), "text": "more", "digest": sum})
	require.NoError(t, err)
	assert.Contains(t, got.Message, "no longer shared")
}
