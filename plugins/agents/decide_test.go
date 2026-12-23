package main_test

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/pkg/sdui"
)

const (
	decideView = "agents.view/page/decide"
	commandAsk = "Run a command?"
)

func waitingScript() map[string]any {
	return map[string]any{"resume": true, "prompt": []map[string]any{
		{"match": "run tests", "permission": permissionScript()},
		{"match": "run twice", "permission": permissionScript()},
		{"match": "run twice", "permission": permissionScript()},
	}}
}

func (f *fixture) openFlow(t *testing.T, workspace string) {
	t.Helper()
	require.NoError(t, f.run(t, workspace, "agents.decide", map[string]any{"from": "Agents"}, nil))
	require.NoError(t, f.h.Client(t).Call(t.Context(), "ui.screen.set", map[string]any{"workspaceId": workspace, "views": []string{"agents:page/decide"}, "viewsKeys": "agents:page/decide"}, nil))
}

func (f *fixture) asks(t *testing.T, workspace, text, status string) string {
	t.Helper()
	session := f.newSession(t, workspace)
	f.prompt(t, workspace, session, text)
	f.waitRecord(t, workspace, session, "to need the user", func(r record) bool { return r.NeedsYou && r.Status == status })
	return session
}

func nodesOf(n sdui.Node, match func(sdui.Node) bool) []sdui.Node {
	var out []sdui.Node
	if match(n) {
		out = append(out, n)
	}
	for _, c := range n.Children {
		out = append(out, nodesOf(c, match)...)
	}
	return out
}

func partOf(n sdui.Node, part string) (sdui.Node, bool) {
	found := nodesOf(n, func(n sdui.Node) bool {
		bits := strings.SplitN(n.ID, "/", 3)
		return len(bits) == 3 && bits[0] == "decide" && strings.HasPrefix(bits[2], part)
	})
	if len(found) == 0 {
		return sdui.Node{}, false
	}
	return found[0], true
}

func (f *fixture) waitStep(t *testing.T, workspace, heading, seen string) sdui.Node {
	t.Helper()
	return f.h.WaitSlot(t, workspace, decideView, func(n sdui.Node) bool {
		return n.ID != seen && len(nodesOf(n, func(n sdui.Node) bool { return n.Type == "decision" && n.Props["heading"] == heading })) == 1
	})
}

func TestDecisionFlowALateAnswerDoesNotDecideTheNextRequest(t *testing.T) {
	t.Parallel()
	f := start(t, waitingScript())
	ws := f.workspace(t, newRepo(t))
	session := f.asks(t, ws, "run twice", "waiting")
	first := f.session(t, ws, session).Pending[0]
	f.openFlow(t, ws)
	page := f.waitStep(t, ws, commandAsk, "")
	allow, ok := partOf(page, "option/allow")
	require.True(t, ok)
	answer := func() error {
		return f.h.Client(t).Call(t.Context(), "ui.event", map[string]any{"workspaceId": ws, "slot": decideView, "nodeId": allow.ID, "action": allow.Props["action"]}, nil)
	}
	require.NoError(t, answer())
	f.waitRecord(t, ws, session, "the second request", func(r record) bool { return len(r.Pending) == 1 && r.Pending[0] != first })
	f.waitStep(t, ws, commandAsk, page.ID)

	require.ErrorContains(t, answer(), "not on the screen any more")

	assert.Len(t, f.calls(t, "permission_response"), 1)
	assert.Len(t, f.session(t, ws, session).Pending, 1)
}

func TestDecisionFlowIsForTheUserOnly(t *testing.T) {
	t.Parallel()
	f := start(t, waitingScript())
	ws := f.workspace(t, newRepo(t))
	session := f.asks(t, ws, "run tests", "waiting")

	require.Error(t, f.runAs(t, ws, session, "agents.decide", map[string]any{}, nil))
	for _, plugin := range []string{"voice", "cron", "triggers", "remote"} {
		require.ErrorContains(t, f.h.PluginCall(t, plugin, "command.run", map[string]any{"id": "agents.decide", "workspaceId": ws, "args": map[string]any{}}), "only the user")
	}

	f.openFlow(t, ws)
	page := f.waitStep(t, ws, commandAsk, "")
	allow, _ := partOf(page, "option/allow")
	event := map[string]any{"workspaceId": ws, "slot": decideView, "nodeId": allow.ID, "action": allow.Props["action"]}
	for _, plugin := range []string{"voice", "backlog"} {
		require.ErrorContains(t, f.h.PluginCall(t, plugin, "ui.event", event), "only the user")
	}
	for _, more := range []map[string]any{{"caller": "agt_unknown"}, {"caller": session, "agent": true}, {"agent": true}} {
		as := map[string]any{}
		for _, m := range []map[string]any{event, more} {
			for k, v := range m {
				as[k] = v
			}
		}
		require.ErrorContains(t, f.h.Client(t).Call(t.Context(), "ui.event", as, nil), "only the user", "%v", more)
	}
	assert.Len(t, f.session(t, ws, session).Pending, 1)
	assert.Empty(t, f.calls(t, "permission_response"))
}
