package rpc_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/bus"
	"clubmate/internal/rpc"
	"clubmate/internal/sdui"
	"clubmate/internal/testutil"
	"clubmate/pkg/contract"
	pubsdui "clubmate/pkg/sdui"
)

// The manifests of the product with a plugin behind them that answers nothing useful: what the core itself refuses.
func TestTheCoreHoldsAPhoneToTheManifests(t *testing.T) {
	paths, err := filepath.Glob("../../plugins/*/plugin.json")
	require.NoError(t, err)
	var manifests []string
	for _, path := range paths {
		raw, err := os.ReadFile(path)
		require.NoError(t, err)
		var m map[string]any
		require.NoError(t, json.Unmarshal(raw, &m))
		m["command"], m["echoAll"] = []string{"echo"}, true
		raw, err = json.Marshal(m)
		require.NoError(t, err)
		manifests = append(manifests, string(raw))
	}
	h := testutil.NewHarness(t)
	ws, err := h.Svc.CreateWorkspace(t.Context(), "demo", nil)
	require.NoError(t, err)
	h.Start(t, testutil.EchoPluginDirAs(t, manifests...))
	testutil.Eventually(t, func() bool {
		for _, s := range h.Sup.Statuses() {
			if s.State != "running" {
				return false
			}
		}
		return true
	}, 20*time.Second)
	var child atomic.Bool
	h.Child = func(int) bool { return child.Load() }
	mac := h.Client(t)
	host := testutil.AdmitHost(t, h)
	remote := host.Pipe
	binding := host.Bind(t, "phone", nil)
	var grant contract.GrantResult
	require.NoError(t, remote.Call(t.Context(), contract.MethodGrant, testutil.Grant(contract.GrantParams{Admission: binding, Device: "phone", Line: "line_1"}), &grant))
	child.Store(true)
	phone, err := rpc.Dial(t.Context(), h.Dirs.CoreSocket())
	require.NoError(t, err)
	t.Cleanup(func() { phone.Close() })
	var signed contract.SignInResult
	require.NoError(t, phone.Call(t.Context(), contract.MethodSignIn, map[string]any{"app": contract.ClientApp{Build: "1", Protocol: contract.ClientProtocol}, "ticket": grant.Ticket}, &signed))

	for _, id := range []string{"hooks.save", "remote.pair", "cron.add", "agents.prompt", "agents.permission", "factory.idea", "backlog.update"} {
		assert.ErrorContains(t, phone.Call(t.Context(), "command.run", map[string]any{"id": id, "workspaceId": ws.ID}, nil), "works only on ", id)
	}
	assert.ErrorContains(t, phone.Call(t.Context(), "command.run", map[string]any{"id": "git.clone", "workspaceId": ws.ID}, nil), "only the plugins [agents]")
	assert.NoError(t, phone.Call(t.Context(), "command.run", map[string]any{"id": "agents.sessions", "workspaceId": ws.ID}, nil))
	assert.NoError(t, phone.Call(t.Context(), "command.run", map[string]any{"id": "awake.state", "workspaceId": ws.ID}, nil))

	assert.NoError(t, phone.Call(t.Context(), "bus.subscribe", contract.SubscribeParams{Pattern: "notify.posted"}, nil))
	for _, topic := range []string{"agents.changed", "notify.*", "notify.posted,agents.changed", contract.TopicClientState} {
		assert.ErrorContains(t, phone.Call(t.Context(), "bus.subscribe", contract.SubscribeParams{Pattern: topic}, nil), "not open to another device")
	}
	for _, front := range []bool{true, true, false} {
		require.NoError(t, phone.Call(t.Context(), contract.MethodState, contract.ClientStateParams{Front: front}, nil))
	}
	states := testutil.WaitEvents(t, h.Bus, contract.TopicClientState, func(got []bus.Event) bool { return len(got) == 2 })
	var state contract.ClientState
	require.NoError(t, json.Unmarshal(states[1].Payload, &state))
	assert.Equal(t, contract.ClientState{Device: "phone", Line: "line_1", Admission: binding}, state)

	var routes []sdui.ScreenRoute
	require.NoError(t, mac.Call(t.Context(), "ui.screens", struct{}{}, &routes))
	live := 0
	for _, r := range routes {
		live++
		open := func(c *rpc.Client, workspace string) string {
			err := c.Call(t.Context(), "ui.open", contract.ScreenOpen{Workspace: workspace, Route: r.ID, Env: testutil.PhoneEnv}, nil)
			require.Error(t, err, "the plugin draws nothing")
			return err.Error()
		}
		right, wrong, says := ws.ID, "", "invalid prj id"
		if r.Scope == sdui.ScopeApp {
			right, wrong, says = "", ws.ID, "app-scope"
		}
		reached := open(mac, right)
		assert.NotContains(t, reached, says, r.ID)
		assert.Contains(t, open(mac, wrong), says, r.ID)
		if slices.Contains(r.Needs, contract.NeedsLocal) {
			assert.Contains(t, open(phone, right), "works only on ", r.ID)
		} else {
			assert.Equal(t, reached, open(phone, right), r.ID)
		}
	}
	assert.Greater(t, live, 70)

	read := contract.ReadParams{Workspace: ws.ID, Env: pubsdui.Env{Idiom: "phone", Width: "compact", Input: "touch"}, Screens: []contract.ReadScreen{{Route: "wiki.list"}}, By: &signed.Subject}
	refusal := func(plugin string) string {
		return connectAs(t, h.Srv, rpc.Caller{PluginID: plugin, PID: os.Getppid()}).Call(t.Context(), "ui.read", read, nil).Error()
	}
	assert.Contains(t, refusal("agents"), "own line")
	assert.NotContains(t, refusal("voice"), "own line")
	read.Screens[0].Route = "voice.settings"
	read.Workspace = ""
	assert.Contains(t, refusal("voice"), "works only on ", "voice reads with the rights of the person who speaks")
}
