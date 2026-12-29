package main_test

import (
	"encoding/json"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"regexp"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/testutil"
	"clubmate/pkg/sdui"
)

const fixtureShots = "/Users/me/shots/"

var (
	shotDirRe = regexp.MustCompile(`/[^"]*/shots/`)
	revRe     = regexp.MustCompile(`"cursor":"\d+:`)
)

func (f *fixture) editedSession(t *testing.T, workspace string) string {
	t.Helper()
	session := f.newSession(t, workspace)
	f.prompt(t, workspace, session, "edit")
	f.waitStatus(t, workspace, session, "done")
	testutil.Eventually(t, func() bool {
		var got struct{ Result *struct{ Turn int } }
		require.NoError(t, f.h.PluginCallResult(t, "factory", "command.run", map[string]any{
			"id": "agents.result-get", "workspaceId": workspace, "args": map[string]any{"session": session},
		}, &got))
		return got.Result != nil
	}, 10*time.Second)
	return session
}

func shotOf(t *testing.T, name string, width int) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), name)
	f, err := os.Create(path)
	require.NoError(t, err)
	require.NoError(t, png.Encode(f, image.NewRGBA(image.Rect(0, 0, width, 20))))
	require.NoError(t, f.Close())
	return path
}

func TestTheResultPageStandsReadyWhenTheUserComesBack(t *testing.T) {
	t.Parallel()
	f := start(t, map[string]any{"resume": true, "prompt": []map[string]any{
		{"match": "edit", "run": writesNote},
		{"match": "edit", "update": map[string]any{"sessionUpdate": "tool_call", "toolCallId": "e1", "title": "Edit note.md", "kind": "edit", "status": "completed", "locations": []map[string]any{{"path": "note.md"}}}},
		{"echo": true},
	}})
	repo := newRepo(t)
	workspace := f.workspace(t, repo)
	session := f.editedSession(t, workspace)
	chat := f.openChat(t, workspace, session)
	page := "page:" + session + "/result"
	chat.Wait(t, showsID(page))

	f.restartPlugin(t, workspace)
	require.NoError(t, f.runAs(t, workspace, session, "agents.result", map[string]any{"changed": "The note is there.", "shots": []map[string]any{{"after": shotOf(t, "new.png", 30)}}}, nil))
	chat.Wait(t, showsID(session+"/result/1/shots"))

	var phone struct {
		Result struct {
			Current, Foldable, Shown bool
			Node, Shots              *sdui.Node
			Lines                    []struct{ Caption, Subject string }
		} `json:"result"`
	}
	read := func() json.RawMessage {
		phone.Result.Current, phone.Result.Foldable, phone.Result.Shown, phone.Result.Lines = false, false, false, nil
		var raw json.RawMessage
		require.NoError(t, f.run(t, workspace, "agents.transcript", map[string]any{"session": session}, &raw))
		require.NoError(t, json.Unmarshal(raw, &phone))
		return raw
	}
	read()
	assert.True(t, phone.Result.Current && phone.Result.Foldable && !phone.Result.Shown)
	assert.Equal(t, "The note is there.", cardsOf(*phone.Result.Node, "text")[0].Props["text"])
	assert.Equal(t, "shots", phone.Result.Shots.Type)
	var agent map[string]any
	require.NoError(t, f.runAs(t, workspace, session, "agents.transcript", map[string]any{"session": session}, &agent))
	assert.NotContains(t, agent, "result")

	f.prompt(t, workspace, session, "again")
	f.waitStatus(t, workspace, session, "done")
	chat.Wait(t, func(w *testutil.ScreenWindow) bool { return !showsID(page)(w) && showsID(session+"/result/1/open")(w) })
	read()
	assert.False(t, phone.Result.Current || phone.Result.Foldable)
	require.Len(t, phone.Result.Lines, 1)
	assert.Equal(t, "The note is there.", phone.Result.Lines[0].Subject)
}
