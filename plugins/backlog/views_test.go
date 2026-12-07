package main_test

import (
	"encoding/json"
	"strconv"
	"strings"
	"testing"
	"time"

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
