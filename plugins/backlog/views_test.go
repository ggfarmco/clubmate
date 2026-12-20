package main_test

import (
	"encoding/json"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/testutil"
	"clubmate/pkg/sdui"
)

func TestBacklogTaskViewsRender(t *testing.T) {
	e := newEnv(t)
	require.NoError(t, e.h.Client(t).Call(t.Context(), "ui.subscribe", map[string]string{"workspaceId": e.p}, nil))
	alpha := e.add("alpha task", map[string]any{"status": "todo"})
	beta := e.add("beta task", map[string]any{"status": "idea"})
	slot := func(local string) string { return "backlog.view/" + local }
	task := func(id int) string { return "task/" + strconv.Itoa(id) }
	has := func(text string) func(sdui.Node) bool {
		return func(n sdui.Node) bool {
			raw, err := json.Marshal(n)
			return err == nil && strings.Contains(string(raw), text)
		}
	}
	lacks := func(text string) func(sdui.Node) bool {
		return func(n sdui.Node) bool { return !has(text)(n) }
	}
	screen := func(ids ...string) {
		require.NoError(t, e.h.Client(t).Call(t.Context(), "ui.screen.set", map[string]any{"workspaceId": e.p, "views": ids}, nil))
	}

	screen("backlog:"+task(alpha.ID), "backlog:"+task(beta.ID), "backlog:list/idea")

	e.h.WaitSlot(t, e.p, slot(task(alpha.ID)), has("alpha task"))
	e.h.WaitSlot(t, e.p, slot(task(beta.ID)), has("beta task"))
	idea := e.h.WaitSlot(t, e.p, slot("list/idea"), has("beta task"))
	require.True(t, lacks("alpha task")(idea))

	screen("backlog:" + task(alpha.ID))

	testutil.Eventually(t, func() bool {
		_, ok := e.h.SlotNode(t, e.p, slot(task(beta.ID)), func(sdui.Node) bool { return true })
		return !ok
	}, 10*time.Second)
}

const factoryManifest = `{"id":"factory","name":"Factory","version":"0.1.0","protocol":1,"command":["echo"],"contributes":{"commands":[{"id":"factory.boards","title":"Boards","hidden":true},{"id":"factory.card-from-backlog","title":"From backlog","hidden":true}]},"echoResults":{"factory.boards":[{"id":"fb_1","title":"Dev board","live":true,"needsYou":0}],"factory.card-from-backlog":{}}}`

func TestBacklogTaskEntersTheBoardAtItsFirstStep(t *testing.T) {
	e := newEnv(t, testutil.EchoPluginDirAs(t, agentsManifest, factoryManifest))
	require.NoError(t, e.h.Client(t).Call(t.Context(), "ui.subscribe", map[string]string{"workspaceId": e.p}, nil))
	tk := e.add("Fix the login page", nil)
	e.h.Event(t, e.p, "backlog.sidebar", "tasks", "select", strconv.Itoa(tk.ID))

	picker := e.h.WaitSlot(t, e.p, "backlog.main", func(n sdui.Node) bool {
		raw, err := json.Marshal(n)
		return err == nil && strings.Contains(string(raw), `"id":"sendBoard"`) && strings.Contains(string(raw), "Dev board")
	})
	raw, err := json.Marshal(picker)
	require.NoError(t, err)
	require.Contains(t, string(raw), `"shortcut":"f"`)

	e.h.Event(t, e.p, "backlog.main", "sendBoard", "select", "fb_1")

	e.waitEchoed("factory.card-from-backlog", `"board":"fb_1"`, `"task":`+strconv.Itoa(tk.ID))
	params := map[string]any{"workspaceId": e.p, "slot": "backlog.main", "nodeId": "sendBoard", "action": "select", "value": "fb_1", "agent": true}
	assert.Error(t, e.h.Client(t).Call(t.Context(), "ui.event", params, nil))
}
