package main_test

import (
	"encoding/json"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/testutil"
	"clubmate/pkg/contract"
	"clubmate/pkg/sdui"
)

// The button on each screen opens the form and closes nothing. Two presses on the form give one new session.
func TestAHandoffFromAScreenGoesThroughTheFormOnce(t *testing.T) {
	t.Parallel()
	f := startEnv(t, []string{fakeCodex(t)}, map[string]any{"resume": true, "prompt": []any{}})
	ws := f.workspace(t, newRepo(t))
	id := f.newSession(t, ws)
	f.prompt(t, ws, id, "the task")
	f.waitStatus(t, ws, id, "done")
	c := testutil.NewScreenClient(f.h.Client(t))

	list, err := c.Open(t.Context(), ws, "agents.list", nil)
	require.NoError(t, err)
	page, err := c.Open(t.Context(), ws, "agents.session", sdui.Params{"session": id})
	require.NoError(t, err)
	var form *testutil.OpenScreen
	for _, from := range []struct {
		screen       *testutil.OpenScreen
		node, action string
		value        any
	}{{list, "sessions", "handoff", id}, {page, id + "/handoff", "continue", nil}} {
		got := act(t, from.screen, from.node, from.action, from.value)
		require.True(t, got.OK, got.Message)
		require.Equal(t, "agents.handoff-form", got.Nav.Push.Route)
		form, err = c.Open(t.Context(), ws, got.Nav.Push.Route, got.Nav.Push.Params)
		require.NoError(t, err)
		require.Equal(t, "done", f.session(t, ws, id).Status, "the form changes nothing")
	}

	send := submitOf(t, form.Tree())
	send["agent"] = "claude"
	require.False(t, act(t, form, "handoff-form", "submit", map[string]any{"agent": "claude", "model.claude": "other", "seen": send["seen"]}).OK, "the person did not see this choice")
	got := make([]contract.ScreenActed, 2)
	var presses sync.WaitGroup
	for i := range got {
		presses.Go(func() { got[i] = act(t, form, "handoff-form", "submit", send) })
	}
	presses.Wait()
	for _, reply := range got {
		require.True(t, reply.OK, reply.Message)
		require.Equal(t, "agents.session", reply.Nav.Replace.Route)
		require.Equal(t, got[0].Nav.Replace.Params, reply.Nav.Replace.Params)
	}
	assert.Equal(t, id, f.waitStatus(t, ws, got[0].Nav.Replace.Params["session"], "done").HandoffFrom)
	assert.Equal(t, "closed", f.session(t, ws, id).Status)
}

// A sign-in by a token names no account. It still works, so the form lets the session go there and back.
func TestTheFormHandsOffToAnAccountWithNoName(t *testing.T) {
	t.Parallel()
	f := startEnv(t, []string{fakeCodex(t), "CLAUDE_CONFIG_DIR=" + t.TempDir()}, map[string]any{"resume": true, "prompt": []any{}})
	ws := f.workspace(t, newRepo(t))
	id := f.newSession(t, ws)
	f.prompt(t, ws, id, "the task")
	f.waitStatus(t, ws, id, "done")
	c := testutil.NewScreenClient(f.h.Client(t))
	for _, to := range []string{"codex", "claude"} {
		form, err := c.Open(t.Context(), ws, "agents.handoff-form", sdui.Params{"session": id, "id": "press-" + to})
		require.NoError(t, err)
		require.Contains(t, string(form.Tree()), "Account unavailable")
		send := submitOf(t, form.Tree())
		send["agent"] = to
		got := act(t, form, "handoff-form", "submit", send)
		require.True(t, got.OK, got.Message)
		id = got.Nav.Replace.Params["session"]
		require.Equal(t, to, f.waitStatus(t, ws, id, "done").Agent)
	}
}

func submitOf(t *testing.T, tree json.RawMessage) map[string]any {
	t.Helper()
	var form struct {
		On map[string]struct {
			Value map[string]any `json:"value"`
		} `json:"on"`
	}
	require.NoError(t, json.Unmarshal(tree, &form))
	return form.On["submit"].Value
}
