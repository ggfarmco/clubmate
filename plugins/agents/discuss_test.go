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

	"clubmate/internal/testutil"
	"clubmate/pkg/contract"
	"clubmate/pkg/sdui"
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

func TestAGuestSeesNoClosedBoardInADiscussion(t *testing.T) {
	t.Parallel()
	p := startPeopleOn(t, discussScript())
	session := p.discuss(t, p.ws, map[string]any{"prompt": "go"})
	p.waitStatus(t, p.ws, session, "done")
	ways := []map[string]any{{"id": "send", "label": "Send to board…", "send": map[string]any{"text": "x", "includes": "The title", "boards": []map[string]any{
		{"id": "fb_open", "title": "Open board", "firstStep": "Build"}, {"id": "fb_closed", "title": "Closed board", "firstStep": "Build"},
	}}}}
	require.NoError(t, p.backlogRun(t, p.ws, "agents.discussion-set", map[string]any{"session": session, "updated": time.Now().UTC(), "ways": ways}, nil))
	all := contract.Presets()[2]
	p.change(t, contract.MethodPeopleGrant, contract.GrantSet{PeopleAct: p.act(), Grant: contract.Grant{Person: "prs_v", Workspace: p.ws, Rev: 1, Preset: all.Name, Rights: all.Rights, Boards: contract.Boards{Of: map[string][]string{"fb_open": all.Board}}}})

	owner, err := p.h.ScreenClient(t).Open(t.Context(), p.ws, "agents.session", sdui.Params{"session": session})
	require.NoError(t, err)
	require.Contains(t, string(owner.Tree()), "Closed board")

	guest := p.guest(t, "prs_v")
	for route, params := range map[string]sdui.Params{"agents.session": {"session": session}, "agents.discuss": {"session": session, "item": "7"}} {
		screen, err := guest.Open(t.Context(), p.ws, route, params)
		require.NoError(t, err)
		require.Contains(t, string(screen.Tree()), "Send to board…")
		require.NotContains(t, string(screen.Tree()), "Closed board", route)
		send := session + "/discuss/send/way/send"
		sheet := act(t, screen, send, "discussWay", nil)
		require.True(t, sheet.OK, sheet.Message)
		require.Equal(t, "backlog.ask", sheet.Nav.Push.Route)
		require.False(t, act(t, screen, send+".fb-closed", "discussWay", nil).OK)
	}
	var rows json.RawMessage
	require.NoError(t, guest.Call(t.Context(), "command.run", map[string]any{"id": "agents.sessions", "workspaceId": p.ws, "args": map[string]any{"session": session}}, &rows))
	require.Contains(t, string(rows), "Open board")
	require.NotContains(t, string(rows), "Closed board")
}
