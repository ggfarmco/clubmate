package main_test

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/testutil"
	"clubmate/pkg/sdui"
)

func (f *fixture) views(t *testing.T, workspace, keys string, locals ...string) {
	t.Helper()
	ids := make([]string, len(locals))
	for i, local := range locals {
		ids[i] = "agents:" + local
	}
	params := map[string]any{"workspaceId": workspace, "views": ids}
	if keys != "" {
		params["viewsKeys"] = "agents:" + keys
	}
	require.NoError(t, f.h.Client(t).Call(t.Context(), "ui.screen.set", params, nil))
}

func (f *fixture) waitSlotGone(t *testing.T, workspace, slot string) {
	t.Helper()
	testutil.Eventually(t, func() bool {
		_, ok := f.h.SlotNode(t, workspace, slot, func(sdui.Node) bool { return true })
		return !ok
	}, wait)
}

func showsSession(id string) func(sdui.Node) bool {
	var has func(sdui.Node) bool
	has = func(n sdui.Node) bool {
		return strings.HasPrefix(n.ID, id+"/") || slices.ContainsFunc(n.Children, has)
	}
	return has
}

func TestSessionViewsRenderPerActivity(t *testing.T) {
	t.Parallel()
	f := start(t, nil)
	workspace := f.workspace(t, newRepo(t))
	one, two, stored := f.newSession(t, workspace), f.newSession(t, workspace), f.newSession(t, workspace)
	require.NoError(t, f.run(t, workspace, "agents.select", map[string]any{"session": stored}, nil))

	f.views(t, workspace, "", "session/"+one, "session/"+two)

	f.h.WaitSlot(t, workspace, "agents.view/session/"+one, showsSession(one))
	f.h.WaitSlot(t, workspace, "agents.view/session/"+two, showsSession(two))
	f.h.WaitSlot(t, workspace, "agents.main", showsSession(stored))

	f.views(t, workspace, "", "session/"+one)

	f.waitSlotGone(t, workspace, "agents.view/session/"+two)
	f.h.WaitSlot(t, workspace, "agents.view/session/"+one, showsSession(one))
}

func TestPageViewRenders(t *testing.T) {
	t.Parallel()
	f := start(t, nil)
	workspace := f.workspace(t, newRepo(t))

	f.views(t, workspace, "", "page/graph-help")

	page := f.h.WaitSlot(t, workspace, "agents.view/page/graph-help", func(n sdui.Node) bool { return n.Type != "empty" })
	assert.NotEmpty(t, page.Children)
}

func TestAsideFollowsViewsKeys(t *testing.T) {
	t.Parallel()
	f := start(t, askingScript)
	workspace := f.workspace(t, newRepo(t))
	parent, _, aside := f.askBeside(t, workspace)
	other := f.newSession(t, workspace)

	f.views(t, workspace, "session/"+parent.ID, "session/"+parent.ID, "session/"+other)
	f.h.WaitSlot(t, workspace, "agents.aside", shows(aside+"/asideFull"))

	f.views(t, workspace, "session/"+other, "session/"+parent.ID, "session/"+other)
	f.h.WaitSlot(t, workspace, "agents.aside", func(n sdui.Node) bool { return n.Type == "empty" })
}

func TestClosedSessionInViewSaysClosed(t *testing.T) {
	t.Parallel()
	f := start(t, nil)
	workspace := f.workspace(t, newRepo(t))
	shown := f.newSession(t, workspace)
	f.views(t, workspace, "", "session/"+shown)
	f.h.WaitSlot(t, workspace, "agents.view/session/"+shown, showsSession(shown))

	f.close(t, workspace, shown)

	f.h.WaitSlot(t, workspace, "agents.view/session/"+shown, func(n sdui.Node) bool {
		return showsSession(shown)(n) && strings.Contains(sheetText(n), "The session is closed")
	})
}

func (f *fixture) sidebarOrder(t *testing.T, workspace string, n int) []string {
	t.Helper()
	var order []string
	f.h.WaitSlot(t, workspace, "agents.sidebar", func(node sdui.Node) bool {
		raw, err := json.Marshal(cardsOf(node, "tree")[0].Props["items"])
		require.NoError(t, err)
		var items []sdui.TreeItem
		require.NoError(t, json.Unmarshal(raw, &items))
		order = order[:0]
		for _, item := range items {
			order = append(order, item.ID)
		}
		return len(order) == n
	})
	return order
}

func openCursorOwner(n sdui.Node) string {
	var owner string
	var walk func(sdui.Node)
	walk = func(n sdui.Node) {
		if n.Type == "choice" && n.Props["open"] == true {
			owner, _, _ = strings.Cut(n.ID, "/")
		}
		for _, c := range n.Children {
			walk(c)
		}
	}
	walk(n)
	return owner
}

func TestOpenQueueViewMovesItsOwnCursor(t *testing.T) {
	t.Parallel()
	f := start(t, echoScript)
	workspace := f.workspace(t, newRepo(t))
	older := f.doneSession(t, workspace)
	newer := f.doneSession(t, workspace)
	f.doneSession(t, workspace)
	f.postItems(t, workspace, older, offer("first"))
	f.postItems(t, workspace, newer, offer("second"))
	f.views(t, workspace, "page/open", "page/open")
	f.h.WaitSlot(t, workspace, "agents.view/page/open", func(n sdui.Node) bool { return openCursorOwner(n) == older })

	f.h.Event(t, workspace, "agents.view/page/open", "openQueue", "openKey", "j")

	f.h.WaitSlot(t, workspace, "agents.view/page/open", func(n sdui.Node) bool { return openCursorOwner(n) == newer })
}

func TestNewSessionTakesTheIDTheMacChose(t *testing.T) {
	t.Parallel()
	f := start(t, nil)
	workspace := f.workspace(t, newRepo(t))
	caller := f.newSession(t, workspace)
	const chosen = "agt_00112233445566aa"
	var out struct {
		Session string `json:"session"`
	}

	require.NoError(t, f.run(t, workspace, "agents.new", map[string]any{"session": chosen}, &out))

	assert.Equal(t, chosen, out.Session)
	require.ErrorContains(t, f.run(t, workspace, "agents.new", map[string]any{"session": chosen}, nil), "session must be a new session id")
	require.ErrorContains(t, f.run(t, workspace, "agents.new", map[string]any{"session": "agt_1"}, nil), "session must be a new session id")
	require.ErrorContains(t, f.runAs(t, workspace, caller, "agents.new", map[string]any{"session": "agt_00112233445566bb", "kind": "fix", "size": "S"}, nil), "only the user may set session")

	f.fire(t, workspace, "agents.sidebar", "new", "new", map[string]any{"session": "agt_00112233445566cc"})

	f.h.WaitSlot(t, workspace, "agents.sidebar", func(n sdui.Node) bool { return cardsOf(n, "tree")[0].Props["selected"] == "agt_00112233445566cc" })
}

func TestNewButtonWithABadValueStartsNoSession(t *testing.T) {
	t.Parallel()
	f := start(t, nil)
	workspace := f.workspace(t, newRepo(t))

	err := f.h.Client(t).Call(t.Context(), "ui.event", map[string]any{"workspaceId": workspace, "slot": "agents.sidebar", "nodeId": "new", "action": "new", "value": "agt_00112233445566dd"}, nil)

	require.ErrorContains(t, err, "new session value")
	var sessions []any
	require.NoError(t, f.run(t, workspace, "agents.sessions", map[string]any{}, &sessions))
	assert.Empty(t, sessions)
}

func TestSelectedAndPreviousSessionSurviveARestartAfterFastSwitches(t *testing.T) {
	t.Parallel()
	f := start(t, nil)
	workspace := f.workspace(t, newRepo(t))
	one, two, three := f.newSession(t, workspace), f.newSession(t, workspace), f.newSession(t, workspace)
	for _, id := range []string{one, two, three, one, two, three} {
		f.pick(t, workspace, id)
	}
	pids := f.h.Sup.PIDs()

	require.NoError(t, f.h.Sup.Restart("agents"))
	testutil.Eventually(t, func() bool {
		now := f.h.Sup.PIDs()
		return len(now) == 1 && now[0] != pids[0] && f.run(t, workspace, "agents.sessions", map[string]any{}, nil) == nil
	}, restartWait)

	f.h.WaitSlot(t, workspace, "agents.sidebar", func(n sdui.Node) bool { return cardsOf(n, "tree")[0].Props["selected"] == three })
	var got struct {
		Session string `json:"session"`
	}
	require.NoError(t, f.run(t, workspace, "agents.last", map[string]any{}, &got))
	assert.Equal(t, two, got.Session)
}
