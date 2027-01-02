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
)

// docThread is one conversation as the page of a document gets it.
type docThread struct {
	State    string `json:"state"`
	Messages []struct {
		By   string `json:"by"`
		Text string `json:"text"`
	} `json:"messages"`
	Answer struct {
		State string `json:"state"`
		Why   string `json:"why"`
		Retry bool   `json:"retry"`
	} `json:"answer"`
}

type docPage struct {
	*testutil.OpenScreen
	t *testing.T
}

func (p docPage) thread(id string) docThread {
	var out docThread
	p.Look(func(w *testutil.ScreenWindow) {
		if n, ok := w.Node("t-" + id); ok {
			data, _ := n.Props["data"].(string)
			_ = json.Unmarshal([]byte(data), &out)
		}
	})
	return out
}

func (p docPage) ask(thread, message, text string) {
	p.t.Helper()
	sum := strings.Repeat("a", 64)
	_, err := p.Act(p.t.Context(), "author", "ask", map[string]any{
		"thread": thread, "message": message, "text": text, "shown": sum, "digest": sum, "place": map[string]any{"kind": "text", "quote": "the passage"},
	})
	require.NoError(p.t, err)
}

func (p docPage) wait(thread, state string) docThread {
	p.t.Helper()
	require.True(p.t, testutil.Poll(func() bool { return p.thread(thread).Answer.State == state }, wait), "%s is %+v and not %s", thread, p.thread(thread), state)
	return p.thread(thread)
}

func TestTheQuestionsAboutADocumentSurviveARestart(t *testing.T) {
	t.Parallel()
	say := func(match, text string) map[string]any {
		return map[string]any{"match": match, "update": map[string]any{"sessionUpdate": "agent_message_chunk", "content": map[string]any{"type": "text", "text": text}}}
	}
	f := startEnv(t, nil, map[string]any{"fork": true, "resume": true, "prompt": []map[string]any{
		{"match": "needs leave", "permission": map[string]any{"toolCall": map[string]any{"toolCallId": "c1", "title": "Write plan.md"}, "options": []map[string]any{{"optionId": "yes", "name": "Yes", "kind": "allow_once"}, {"optionId": "no", "name": "No", "kind": "reject_once"}}}},
		{"match": "needs leave", "elicitation": map[string]any{"mode": "form", "message": "Which?", "requestedSchema": map[string]any{"type": "object", "properties": map[string]any{"a": map[string]any{"type": "string"}}}}},
		say("needs leave", "went on"),
		say("will crash", "half of it"), {"match": "will crash", "sleep": 200}, {"match": "will crash", "exit": 1},
		say("takes long", "the first words"), {"match": "takes long", "wait": filepath.Join(t.TempDir(), "never")},
		say("go on", "again"),
	}}, testutil.BuildPluginDir(t, "clubmate/plugins/docs", "plugins/docs/plugin.json"))
	repo := newRepo(t)
	path := filepath.Join(repo, "plan.md")
	require.NoError(t, os.WriteFile(path, []byte("# Plan\n\nthe passage\n"), 0o600))
	path, err := filepath.EvalSymlinks(path)
	require.NoError(t, err)
	workspace := f.workspace(t, repo)
	author := f.newSession(t, workspace)
	f.prompt(t, workspace, author, "hi")
	f.waitStatus(t, workspace, author, "done")
	require.NoError(t, f.runAs(t, workspace, author, "docs.present", map[string]any{"path": path}, nil))
	require.NoError(t, f.run(t, workspace, "agents.close", map[string]any{"session": author}, nil))
	open := func() docPage {
		page, err := f.h.ScreenClient(t).Open(t.Context(), workspace, "agents.doc-threads", sdui.Params{"path": path})
		require.NoError(t, err)
		p := docPage{OpenScreen: page, t: t}
		require.True(t, testutil.Poll(func() bool { return strings.Contains(string(p.Tree()), author) }, wait), "no author: %s", p.Tree())
		return p
	}
	page := open()

	page.ask("th_calm", "m1", "needs leave")
	calm := page.wait("th_calm", "done")
	require.Len(t, calm.Messages, 2)
	assert.Equal(t, "went on", calm.Messages[1].Text)
	require.Len(t, f.calls(t, "permission_response"), 1)
	assert.Contains(t, string(f.calls(t, "permission_response")[0].Params), `"no"`)
	assert.Contains(t, string(f.calls(t, "elicitation_response")[0].Params), "cancel")
	kept := func() string {
		raw, _, err := f.h.KV.Get(t.Context(), "agents", "docthreads/"+workspace+"/th_calm")
		require.NoError(t, err)
		return string(raw)
	}
	before := kept()
	for _, action := range []string{"accept", "undo", "reviewed", "resolve"} {
		var got contract.ScreenActed
		require.NoError(t, f.h.Client(t).Call(t.Context(), "ui.act", map[string]any{
			"workspaceId": workspace, "route": "agents.doc-threads", "params": map[string]string{"path": path}, "nodeId": "author", "action": action,
			"caller": author, "agent": true, "requestId": "rq_" + action, "value": map[string]any{"thread": "th_calm", "edit": "e_1"},
		}, &got))
		assert.Contains(t, got.Message, "only a person", action)
	}
	assert.Equal(t, before, kept())
	page.ask("th_crash", "m1", "will crash")
	assert.Equal(t, "half of it", page.wait("th_crash", "interrupted").Messages[1].Text)
	page.ask("th_long", "m1", "takes long")
	page.wait("th_long", "answering")

	f.restartPlugin(t, workspace)

	page = open()
	long := page.wait("th_long", "interrupted")
	require.Len(t, long.Messages, 2)
	assert.Equal(t, "the first words", long.Messages[1].Text)
	assert.True(t, long.Answer.Retry)
	page.ask("th_calm", "m2", "go on")
	require.True(t, testutil.Poll(func() bool { return len(page.thread("th_calm").Messages) == 4 }, wait))
	assert.NotContains(t, string(f.calls(t, "session/prompt")[len(f.calls(t, "session/prompt"))-1].Params), "needs leave", "the same copy goes on")
	assert.Equal(t, "closed", f.session(t, workspace, author).Status)

	var stored struct {
		Copy struct {
			Thread string `json:"thread"`
		} `json:"copy"`
	}
	key := "docthreads/" + workspace + "/th_calm"
	raw, _, err := f.h.KV.Get(t.Context(), "agents", key)
	require.NoError(t, err)
	require.NoError(t, json.Unmarshal(raw, &stored))
	_, err = page.Act(t.Context(), "author", "delete", map[string]any{"thread": "th_calm"})
	require.NoError(t, err)
	testutil.Eventually(t, func() bool {
		keys, err := f.h.KV.List(t.Context(), "agents", key)
		return err == nil && len(keys) == 0
	}, wait)
	assert.NoDirExists(t, filepath.Join(f.h.Dirs.PluginState("agents"), "docthreads", workspace, "th_calm"))
	deleted := f.calls(t, "session/delete")
	require.Len(t, deleted, 1)
	assert.Contains(t, string(deleted[0].Params), stored.Copy.Thread)
}
