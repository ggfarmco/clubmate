package main_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/bus"
	"clubmate/internal/testutil"
	"clubmate/plugins/internal/toolgate"
)

const discussRow = "Refused · discussion only"

func discussScript(steps ...[]map[string]any) map[string]any {
	script := callScript(steps...)
	script["resume"] = true
	script["modes"] = map[string]any{"currentModeId": "auto", "availableModes": []map[string]any{{"id": "auto", "name": "Auto"}, {"id": "default", "name": "Manual"}, {"id": "read-only", "name": "Read only"}}}
	return script
}

func editSteps(match, id string) []map[string]any {
	return callSteps(match, "", id, "Edit", map[string]any{"file_path": "note.txt", "old_string": "a", "new_string": "b"}, false)
}

func (f *fixture) backlogRun(t *testing.T, workspace, command string, args, out any) error {
	t.Helper()
	return f.h.PluginCallResult(t, "backlog", "command.run", map[string]any{"id": command, "workspaceId": workspace, "args": args}, out)
}

func (f *fixture) discuss(t *testing.T, workspace string, more map[string]any) string {
	t.Helper()
	args := map[string]any{"title": "Search in the notes", "discuss": map[string]any{"task": 7, "title": "Search in the notes"}}
	for k, v := range more {
		args[k] = v
	}
	var out child
	require.NoError(t, f.backlogRun(t, workspace, "agents.new", args, &out))
	return out.Session
}

type discussionRow struct {
	ID         string `json:"id"`
	Mode       string `json:"mode"`
	ModeLabel  string `json:"modeLabel"`
	Status     string `json:"status"`
	Discussion *struct {
		Task    int              `json:"task"`
		Updated time.Time        `json:"updated"`
		Ways    []map[string]any `json:"ways"`
	} `json:"discussion"`
}

func (f *fixture) discussion(t *testing.T, workspace, session string) discussionRow {
	t.Helper()
	var rows []discussionRow
	require.NoError(t, f.run(t, workspace, "agents.sessions", map[string]any{"session": session}, &rows))
	require.Len(t, rows, 1)
	return rows[0]
}

func (f *fixture) discussRules(t *testing.T, session string) func(tool string) bool {
	t.Helper()
	sent := f.waitCall(t, "session/new", func(c fakeCall) bool { return strings.Contains(string(c.Params), "discuss-"+session) })
	var params struct {
		Meta struct {
			ClaudeCode struct {
				Options struct {
					Plugins []struct {
						Path string `json:"path"`
					} `json:"plugins"`
				} `json:"options"`
			} `json:"claudeCode"`
		} `json:"_meta"`
	}
	require.NoError(t, json.Unmarshal(sent.Params, &params))
	plugins := params.Meta.ClaudeCode.Options.Plugins
	i := slices.IndexFunc(plugins, func(p struct {
		Path string `json:"path"`
	}) bool {
		return filepath.Base(p.Path) == "discuss-"+session
	})
	require.GreaterOrEqual(t, i, 0)
	path := filepath.Join(plugins[i].Path, toolgate.RulesFile)
	return func(tool string) bool {
		raw, err := os.ReadFile(path)
		require.NoError(t, err)
		var rules []toolgate.Rule
		require.NoError(t, json.Unmarshal(raw, &rules))
		return len(toolgate.All(rules, tool, json.RawMessage(`{"command":"git push"}`))) > 0
	}
}

func (f *fixture) modesSet(t *testing.T) []string {
	t.Helper()
	var out []string
	for _, c := range f.calls(t, "session/set_mode") {
		var p struct {
			Mode string `json:"modeId"`
		}
		require.NoError(t, json.Unmarshal(c.Params, &p))
		out = append(out, p.Mode)
	}
	return out
}

func (f *fixture) refusedAs(t *testing.T, workspace, session, call string) {
	t.Helper()
	testutil.Eventually(t, func() bool {
		tr := f.transcript(t, workspace, session)
		if !slices.ContainsFunc(tr.Entries, func(e entry) bool { return e.Kind == "tool" && e.ID == call }) {
			return false
		}
		return string(gateMarkOf(t, tr, call)["word"]) == `"`+discussRow+`"`
	}, wait)
}

func TestOnlyTheBacklogRunsDiscussions(t *testing.T) {
	t.Parallel()
	f := start(t, discussScript())
	workspace := f.workspace(t, newRepo(t))
	session := f.discuss(t, workspace, nil)
	fresh := map[string]any{"discuss": map[string]any{"task": 7}}
	for command, args := range map[string]map[string]any{
		"agents.new":            fresh,
		"agents.discussion-set": {"session": session},
		"agents.discussion-end": {"session": session},
	} {
		call := map[string]any{"id": command, "workspaceId": workspace, "args": args}
		assert.ErrorContains(t, f.run(t, workspace, command, args, nil), "only the backlog plugin", command)
		assert.ErrorContains(t, f.h.PluginCall(t, "remote", "command.run", call), "only the backlog plugin", command)
	}
	other := f.newSession(t, workspace)
	relayed := map[string]any{"id": "agents.new", "workspaceId": workspace, "args": fresh, "caller": other}
	assert.ErrorContains(t, f.h.PluginCall(t, "backlog", "command.run", relayed), "only the backlog plugin")
	assert.ErrorContains(t, f.backlogRun(t, workspace, "agents.new", map[string]any{"discuss": map[string]any{}}, nil), "discuss needs task")
}

func TestDiscussionLetsNoFileChange(t *testing.T) {
	t.Parallel()
	task := func(id int) map[string]any { return map[string]any{"id": id, "note": "n"} }
	f := start(t, discussScript(
		editSteps("edit", "edit1"),
		callSteps("own", "", "own1", "mcp__clubmate__backlog_update", task(7), false),
		callSteps("gated", "", "gated1", "mcp__clubmate__backlog_add", map[string]any{"title": "ship it"}, false),
		callSteps("other", "", "other1", "mcp__clubmate__backlog_update", task(8), false),
	))
	repo := newRepo(t)
	workspace := f.workspace(t, repo)
	f.addContainsGate(t, workspace, repo, "Edit", "note")
	f.addContainsGate(t, workspace, repo, "mcp__clubmate__backlog_add", "ship")
	session := f.discuss(t, workspace, map[string]any{"prompt": "edit"})

	f.refusedAs(t, workspace, session, "edit1")
	got := f.waitStatus(t, workspace, session, "done")
	assert.Empty(t, got.Calls)
	assert.Contains(t, string(f.calls(t, "permission_response")[0].Params), `"deny"`)
	assert.Equal(t, []string{"default"}, f.modesSet(t))
	assert.Equal(t, "Discussion only", f.discussion(t, workspace, session).ModeLabel)
	first := string(f.calls(t, "session/prompt")[0].Params)
	assert.Contains(t, first, "only discusses backlog task #7")
	assert.NotContains(t, first, "[Clubmate finish mode")

	assert.ErrorContains(t, f.run(t, workspace, "agents.mode", map[string]any{"session": session, "mode": "auto"}, nil), "only discusses task #7")
	assert.ErrorContains(t, f.run(t, workspace, "agents.handoff", map[string]any{"session": session}, nil), "can't be handed off")
	assert.ErrorContains(t, f.runAs(t, workspace, session, "agents.new", map[string]any{"kind": "feature", "size": "S"}, nil), "only discusses task #7")
	var landed struct {
		State string `json:"state"`
		Text  string `json:"text"`
	}
	land := map[string]any{"id": "agents.land-gate", "workspaceId": workspace, "args": map[string]any{"session": session, "target": repo, "into": "main", "old": "a", "tree": "b"}}
	require.NoError(t, f.h.PluginCallResult(t, "git", "command.run", land, &landed))
	assert.Equal(t, "refused", landed.State)
	assert.Contains(t, landed.Text, "only discusses task #7")

	f.prompt(t, workspace, session, "own")
	testutil.Eventually(t, func() bool { return len(f.calls(t, "permission_response")) == 2 }, wait)
	assert.Contains(t, string(f.calls(t, "permission_response")[1].Params), `"allow"`)
	f.waitStatus(t, workspace, session, "done")
	assert.Empty(t, ofKind(f.transcript(t, workspace, session).Entries, "permission"))

	f.prompt(t, workspace, session, "other")
	assert.Len(t, f.waitStatus(t, workspace, session, "waiting").Pending, 1)
	require.NoError(t, f.run(t, workspace, "agents.cancel", map[string]any{"session": session}, nil))
	f.waitRecord(t, workspace, session, "the stopped turn", func(r record) bool { return r.Status != "waiting" && r.Status != "running" })

	f.prompt(t, workspace, session, "gated")
	assert.Equal(t, "running", f.waitHeldCall(t, workspace, session, 1).Status)
}

func TestDiscussionBlockSurvivesRestartAndEndsWithTheWork(t *testing.T) {
	t.Parallel()
	f := startEnv(t, []string{"CLUBMATE_AGENTS_SAVE_HOLD=2s"}, discussScript(editSteps("edit", "edit1"), editSteps("again", "edit2"), editSteps("[Clubmate] Work", "edit3")))
	repo := newRepo(t)
	workspace := f.workspace(t, repo)
	session := f.discuss(t, workspace, map[string]any{"prompt": "edit"})
	f.waitStatus(t, workspace, session, "done")
	asks := f.discussRules(t, session)
	assert.True(t, asks("Edit"))
	at := time.Now().UTC().Truncate(time.Second)
	ways := []map[string]any{{"id": "work-here", "label": "Start work here"}}
	f.waitSaved(t, workspace)
	require.NoError(t, f.backlogRun(t, workspace, "agents.discussion-set", map[string]any{"session": session, "updated": at, "ways": ways}, nil))

	f.restartPlugin(t, workspace)
	got := f.discussion(t, workspace, session)
	require.NotNil(t, got.Discussion)
	assert.Equal(t, []any{7, true, ways}, []any{got.Discussion.Task, got.Discussion.Updated.Equal(at), got.Discussion.Ways})
	f.prompt(t, workspace, session, "again")
	f.refusedAs(t, workspace, session, "edit2")
	assert.True(t, asks("Edit"))
	f.waitStatus(t, workspace, session, "done")

	end := map[string]any{"session": session, "start": true, "prompt": "[Clubmate] Work on it"}
	var rules struct {
		Rules string `json:"rules"`
	}
	require.NoError(t, f.backlogRun(t, workspace, "agents.discussion-end", end, &rules))
	require.NoError(t, f.backlogRun(t, workspace, "agents.discussion-end", end, nil))
	assert.Contains(t, rules.Rules, "[Clubmate finish mode")
	assert.False(t, asks("Edit"))
	assert.Len(t, f.waitStatus(t, workspace, session, "waiting").Pending, 1)
	assert.Nil(t, f.discussion(t, workspace, session).Discussion)
	assert.Equal(t, "auto", f.discussion(t, workspace, session).Mode)
	assert.Len(t, f.calls(t, "session/resume"), 1)
	f.answerPermission(t, workspace, session, f.session(t, workspace, session).Pending[0])
	f.waitStatus(t, workspace, session, "done")
	works := slices.DeleteFunc(f.calls(t, "session/prompt"), func(c fakeCall) bool { return !strings.Contains(string(c.Params), "Work on it") })
	assert.Len(t, works, 1)

	f.addPushGate(t, workspace, repo)
	testutil.Eventually(t, func() bool { return asks("Bash") }, wait)
	assert.False(t, asks("Edit"))
	modes := len(f.modesSet(t))
	f.restartPlugin(t, workspace)
	f.prompt(t, workspace, session, "hi")
	f.waitCall(t, "session/prompt", func(c fakeCall) bool { return strings.Contains(string(c.Params), `"hi"`) })
	assert.False(t, asks("Edit"))
	assert.Empty(t, f.modesSet(t)[modes:])
}

func TestDiscussionStaysOpenUntilItEnds(t *testing.T) {
	t.Parallel()
	const after = 300 * time.Millisecond
	f := startEnv(t, []string{"CLUBMATE_AGENTS_CLOSE_AFTER=" + after.String()}, discussScript(editSteps("edit", "edit1")))
	workspace := f.workspace(t, newRepo(t))
	session := f.discuss(t, workspace, map[string]any{"prompt": "hi"})
	f.waitStatus(t, workspace, session, "done")
	testutil.Never(t, func() bool { return f.session(t, workspace, session).Status != "done" }, 3*after)

	require.NoError(t, f.backlogRun(t, workspace, "agents.discussion-end", map[string]any{"session": session}, nil))
	f.waitStatus(t, workspace, session, "closed")
	assert.ErrorContains(t, f.backlogRun(t, workspace, "agents.discussion-end", map[string]any{"session": session, "start": true}, nil), "closed")
	require.NoError(t, f.run(t, workspace, "agents.resume", map[string]any{"session": session}, nil))
	f.prompt(t, workspace, session, "edit")
	assert.Len(t, f.waitStatus(t, workspace, session, "waiting").Pending, 1)
}

func TestCodexGoesOnOnceAfterARefusedEdit(t *testing.T) {
	t.Parallel()
	edit := []map[string]any{{"match": "", "permission": map[string]any{
		"toolCall": map[string]any{"toolCallId": "patch1", "kind": "edit", "title": "Edit note.txt"},
		"options":  []map[string]string{{"optionId": "yes", "name": "Yes", "kind": "allow_once"}, {"optionId": "abort", "name": "No", "kind": "reject_once"}},
	}}}
	script := discussScript(edit)
	script["stopOnReject"] = true
	f := startCodex(t, script)
	workspace := f.workspace(t, newRepo(t))
	session := f.discuss(t, workspace, map[string]any{"agent": "codex", "prompt": "change it"})

	testutil.Eventually(t, func() bool { return len(f.calls(t, "permission_response")) == 2 }, wait)
	f.waitRecord(t, workspace, session, "the end of the second turn", func(r record) bool { return r.Status != "running" })
	prompts := f.calls(t, "session/prompt")
	require.Len(t, prompts, 2)
	assert.Contains(t, string(prompts[1].Params), "Clubmate refused this call, not the user")
	assert.Equal(t, []string{"read-only"}, f.modesSet(t))
	got := f.discussion(t, workspace, session)
	require.NotNil(t, got.Discussion)
	assert.False(t, f.session(t, workspace, session).NeedsYou)
	assert.Empty(t, testutil.WaitEvents(t, f.h.Bus, "notify.posted", func([]bus.Event) bool { return true }))
}
