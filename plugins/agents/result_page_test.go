package main_test

import (
	"encoding/json"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/testutil"
	"clubmate/internal/testutil/storecontract"
	"clubmate/pkg/sdui"
)

const fixtureShots = "/Users/me/shots/"

var (
	shotDirRe = regexp.MustCompile(`/[^"]*/shots/`)
	revRe     = regexp.MustCompile(`"cursor":"\d+:`)
)

func (f *fixture) onScreen(t *testing.T, workspace, view string) {
	t.Helper()
	require.NoError(t, f.h.Client(t).Call(t.Context(), "ui.screen.set", map[string]any{"workspaceId": workspace, "views": []string{view}, "launch": "1"}, nil))
}

func (f *fixture) editedSession(t *testing.T, workspace string) string {
	t.Helper()
	session := f.newSession(t, workspace)
	f.onScreen(t, workspace, "agents:session/"+session)
	f.prompt(t, workspace, session, "edit")
	f.waitStatus(t, workspace, session, "done")
	testutil.Eventually(t, func() bool {
		var got struct{ Result *struct{ Turn int } }
		require.NoError(t, f.run(t, workspace, "agents.result-get", map[string]any{"session": session}, &got))
		return got.Result != nil
	}, 10*time.Second)
	return session
}

func (f *fixture) waitStored(t *testing.T, key, part string) {
	t.Helper()
	testutil.Eventually(t, func() bool {
		raw, _, err := f.h.KV.Get(t.Context(), "agents", key)
		return err == nil && strings.Contains(string(raw), part)
	}, wait)
}

func (f *fixture) fire(t *testing.T, workspace, slot, node, action string, value any) {
	t.Helper()
	require.NoError(t, f.h.Client(t).Call(t.Context(), "ui.event", map[string]any{"workspaceId": workspace, "slot": slot, "nodeId": node, "action": action, "value": value}, nil))
}

func shows(id string) func(sdui.Node) bool {
	return func(n sdui.Node) bool { return len(nodesWithID(n, id)) > 0 }
}

func nodesWithID(n sdui.Node, id string) []sdui.Node {
	var out []sdui.Node
	if n.ID == id {
		out = append(out, n)
	}
	for _, c := range n.Children {
		out = append(out, nodesWithID(c, id)...)
	}
	return out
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
	slot := "agents.view/session/" + session
	page, transcript := session+"/result", session+"/transcript"
	hide, show := session+"/result/1/hide", session+"/result/1/show"
	open := f.h.WaitSlot(t, workspace, slot, shows(hide))
	list := nodesWithID(open, transcript)[0]
	assert.Equal(t, "resultFold", list.Props["foldAction"])
	assert.Equal(t, true, list.Props["anchorPinned"])
	for _, text := range cardsOf(open, "text") {
		assert.NotContains(t, text.Props["text"], "Turn 1 · ")
	}

	f.waitStored(t, "shownSessions/"+workspace, session)
	f.restartPlugin(t, workspace)
	f.h.WaitSlot(t, workspace, slot, shows(hide))
	f.onScreen(t, workspace, "agents:main")
	testutil.Eventually(t, func() bool {
		_, drawn := f.h.SlotNode(t, workspace, slot, func(sdui.Node) bool { return true })
		return !drawn
	}, wait)
	f.onScreen(t, workspace, "agents:session/"+session)
	assert.Empty(t, nodesWithID(f.h.WaitSlot(t, workspace, slot, shows(hide)), page))

	require.NoError(t, f.runAs(t, workspace, session, "agents.result", map[string]any{"changed": "The note is there.", "shots": []map[string]any{{"after": shotOf(t, "new.png", 30)}}}, nil))
	f.h.WaitSlot(t, workspace, slot, shows(session+"/result/1/shots"))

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
	raw := read()
	storecontract.Check(t, "./plugins/agents -run TheResultPageStandsReady", "agents-transcript-result.json", normalize(t, strings.NewReplacer(repo, fixtureWorktree, workspace, fixtureWorkspace, shotDirRe.FindString(string(raw)), fixtureShots, revRe.FindString(string(raw)), `"cursor":"7:`, `"review":true,`, ""), raw))
	assert.True(t, phone.Result.Current && phone.Result.Foldable && !phone.Result.Shown)
	assert.Equal(t, "The note is there.", cardsOf(*phone.Result.Node, "text")[0].Props["text"])
	assert.Equal(t, "shots", phone.Result.Shots.Type)
	var agent map[string]any
	require.NoError(t, f.runAs(t, workspace, session, "agents.transcript", map[string]any{"session": session}, &agent))
	assert.NotContains(t, agent, "result")

	f.onScreen(t, workspace, "backlog:page/list")

	folded := f.h.WaitSlot(t, workspace, slot, shows(page))
	assert.NotEmpty(t, nodesWithID(folded, show))
	assert.Empty(t, nodesWithID(folded, transcript))

	f.onScreen(t, workspace, "agents:session/"+session)
	f.fire(t, workspace, slot, page, "resultFold", nil)
	f.h.WaitSlot(t, workspace, slot, shows(transcript))
	f.waitStored(t, "session/"+workspace+"/"+session, `"resultFold":{"opened":1,"shown":1}`)
	f.waitStored(t, "shownSessions/"+workspace, session)
	f.restartPlugin(t, workspace)
	assert.Empty(t, nodesWithID(f.h.WaitSlot(t, workspace, slot, shows(hide)), page))

	f.fire(t, workspace, slot, hide, "resultHide", nil)
	f.h.WaitSlot(t, workspace, slot, shows(page))
	f.waitStored(t, "session/"+workspace+"/"+session, `"resultFold":{"opened":1}`)
	f.restartPlugin(t, workspace)
	f.h.WaitSlot(t, workspace, slot, shows(page))

	f.prompt(t, workspace, session, "again")
	f.waitStatus(t, workspace, session, "done")
	line := session + "/result/1"
	f.h.WaitSlot(t, workspace, slot, shows(transcript))
	read()
	assert.False(t, phone.Result.Current || phone.Result.Foldable)
	require.Len(t, phone.Result.Lines, 1)
	assert.Equal(t, "The note is there.", phone.Result.Lines[0].Subject)
	f.fire(t, workspace, slot, line, "resultLine", nil)
	f.h.WaitSlot(t, workspace, slot, func(n sdui.Node) bool {
		rows := nodesWithID(n, line)
		return len(rows) == 1 && len(cardsOf(rows[0], "icon")) == 1 && cardsOf(rows[0], "icon")[0].Props["name"] == "chevron.down"
	})
}
