package main_test

import (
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

func TestNewSessionDrawsItsViewForTheComposerFocus(t *testing.T) {
	t.Parallel()
	f := start(t, nil)
	workspace := f.workspace(t, newRepo(t))
	c := f.h.Client(t)
	require.NoError(t, c.Call(t.Context(), "ui.subscribe", map[string]string{"workspaceId": workspace}, nil))
	first := f.newSession(t, workspace)
	f.views(t, workspace, "session/"+first, "session/"+first)

	second := f.newSession(t, workspace)

	f.h.WaitSlot(t, workspace, "agents.view/session/"+second, func(n sdui.Node) bool { return n.Type != "" })
	waitFocus(t, c, "agents", "agents.view/session/"+second, second+"/composer")
}
