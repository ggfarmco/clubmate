package main_test

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/bus"
	"clubmate/internal/testutil"
	"clubmate/pkg/sdui"
)

func (f *fixture) splitScreen(t *testing.T, workspace, main, split string) {
	t.Helper()
	item := "session:" + main
	require.NoError(t, f.h.Client(t).Call(t.Context(), "ui.screen.set", map[string]any{"workspaceId": workspace, "onScreen": []string{item, split}, "keys": item, "split": split}, nil))
}

func showsSession(id string) func(sdui.Node) bool {
	var has func(sdui.Node) bool
	has = func(n sdui.Node) bool {
		return strings.HasPrefix(n.ID, id+"/") || slices.ContainsFunc(n.Children, has)
	}
	return has
}

func TestSplitSlotShowsSplitSessionAndItsSuccessor(t *testing.T) {
	t.Parallel()
	f := start(t, nil)
	workspace := f.workspace(t, newRepo(t))
	split := f.newSession(t, workspace)
	main := f.newSession(t, workspace)

	f.splitScreen(t, workspace, main, "session:"+split)
	view := f.h.WaitSlot(t, workspace, "agents.split", showsSession(split))
	assert.Equal(t, "hideSplit", nodesWithID(view, split+"/splitHide")[0].Props["clientAction"])

	var next struct {
		Session string `json:"session"`
	}
	require.NoError(t, f.run(t, workspace, "agents.handoff", map[string]any{"session": split}, &next))
	f.h.WaitSlot(t, workspace, "agents.split", showsSession(next.Session))
	testutil.WaitEvents(t, f.h.Bus, "agents.successor", func(events []bus.Event) bool {
		return slices.ContainsFunc(events, func(e bus.Event) bool {
			var p struct{ Workspace, Old, New string }
			return json.Unmarshal(e.Payload, &p) == nil && p == struct{ Workspace, Old, New string }{workspace, split, next.Session}
		})
	})
}

func TestAsideHideKeepsTheAside(t *testing.T) {
	t.Parallel()
	f := start(t, askingScript)
	workspace := f.workspace(t, newRepo(t))
	parent, _, aside := f.askBeside(t, workspace)
	f.splitScreen(t, workspace, parent.ID, "aside:"+parent.ID)
	f.h.WaitSlot(t, workspace, "agents.aside", shows(aside+"/asideFull"))

	f.h.Event(t, workspace, "agents.aside", aside+"/asideHide", "asideHide", nil)

	f.h.WaitSlot(t, workspace, "agents.aside", func(n sdui.Node) bool { return n.Type == "empty" })
	assert.Equal(t, aside, f.session(t, workspace, aside).ID)
	f.h.WaitSlot(t, workspace, "agents.main", shows(parent.ID+"/asideNext"))
}

func TestClosedSessionInSplitSaysClosed(t *testing.T) {
	t.Parallel()
	f := start(t, nil)
	workspace := f.workspace(t, newRepo(t))
	split := f.newSession(t, workspace)
	main := f.newSession(t, workspace)
	f.splitScreen(t, workspace, main, "session:"+split)
	f.h.WaitSlot(t, workspace, "agents.split", showsSession(split))

	f.close(t, workspace, split)

	f.h.WaitSlot(t, workspace, "agents.split", func(n sdui.Node) bool {
		return showsSession(split)(n) && strings.Contains(sheetText(n), "The session is closed")
	})
}

func TestSessionKeysOnTheSplitSessionKeepItInTheSplit(t *testing.T) {
	t.Parallel()
	f := start(t, nil)
	workspace := f.workspace(t, newRepo(t))
	main := f.newSession(t, workspace)
	split := f.newSession(t, workspace)
	third := f.newSession(t, workspace)
	require.NoError(t, f.run(t, workspace, "agents.select", map[string]any{"session": main}, nil))
	c := f.h.Client(t)
	require.NoError(t, c.Call(t.Context(), "ui.subscribe", map[string]any{"workspaceId": workspace}, nil))
	f.splitScreen(t, workspace, main, "session:"+split)
	f.h.WaitSlot(t, workspace, "agents.split", showsSession(split))
	number := f.sidebarItem(t, workspace, split).Number
	keepsSplit := func() {
		waitFocus(t, c, "agents", "agents.split", split+"/composer")
		assert.Contains(t, f.slotTree(t, workspace, "agents.sidebar"), `"selected":"`+main+`"`)
	}

	require.NoError(t, f.run(t, workspace, "agents.step", map[string]any{"by": 1}, nil))
	keepsSplit()
	require.NoError(t, f.run(t, workspace, "agents.jump", map[string]any{"n": number}, nil))
	keepsSplit()
	f.h.Event(t, workspace, "agents.sidebar", "sessions", "select", split)
	keepsSplit()

	require.NoError(t, c.Call(t.Context(), "ui.screen.set", map[string]any{"workspaceId": workspace, "onScreen": []string{"session:" + main, "session:" + split}, "keys": "session:" + split, "split": "session:" + split}, nil))
	testutil.Repeat(t, func() { require.NoError(t, f.run(t, workspace, "agents.step", map[string]any{"by": 1}, nil)) }, func() bool {
		return strings.Contains(f.slotTree(t, workspace, "agents.sidebar"), `"selected":"`+third+`"`)
	}, wait)
	waitFocus(t, c, "agents", "agents.main", third+"/composer")
}
