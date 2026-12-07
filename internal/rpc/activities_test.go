package rpc_test

import (
	"encoding/json"
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/plugin"
	"clubmate/internal/rpc"
	"clubmate/internal/testutil"
	"clubmate/internal/workspace"
	"clubmate/pkg/contract"
)

func activities(workspace, plugin string, ids ...string) contract.Activities {
	a := contract.Activities{Workspace: workspace, Plugin: plugin, List: []contract.Activity{}}
	for _, id := range ids {
		a.List = append(a.List, contract.Activity{ID: plugin + ":" + id, Kind: contract.ActivityPage, Title: id, State: contract.StateRunning, Word: "page"})
	}
	return a
}

func TestActivitiesListKeepsLastPerPlugin(t *testing.T) {
	svc, b := testutil.NewServiceWithBus(t)
	srv := rpc.NewServer(svc, b)
	client := connectAs(t, srv, rpc.Caller{})
	x, y := connectAs(t, srv, rpc.Caller{PluginID: "x"}), connectAs(t, srv, rpc.Caller{PluginID: "y"})
	var p, other workspace.Workspace
	require.NoError(t, client.Call(t.Context(), "workspace.create", map[string]any{"name": "demo"}, &p))
	require.NoError(t, client.Call(t.Context(), "workspace.create", map[string]any{"name": "other"}, &other))
	raw, err := json.Marshal(activities(p.ID, "x", "old"))
	require.NoError(t, err)
	_, err = b.Publish(t.Context(), contract.TopicActivities, "plugin:x", raw)
	require.NoError(t, err)
	list := func(workspace string) []contract.Activities {
		var got []contract.Activities
		require.NoError(t, client.Call(t.Context(), "activities.list", map[string]any{"workspace": workspace}, &got))
		return got
	}
	assert.Equal(t, []contract.Activities{activities(p.ID, "x", "old")}, list(p.ID))

	require.NoError(t, x.Call(t.Context(), "bus.publish", map[string]any{"topic": contract.TopicActivities, "payload": activities(p.ID, "x", "new")}, nil))
	require.NoError(t, y.Call(t.Context(), "bus.publish", map[string]any{"topic": contract.TopicActivities, "payload": activities(p.ID, "y", "a")}, nil))
	require.NoError(t, y.Call(t.Context(), "bus.publish", map[string]any{"topic": contract.TopicActivities, "payload": activities(p.ID, "x", "forged")}, nil))
	require.NoError(t, y.Call(t.Context(), "bus.publish", map[string]any{"topic": contract.TopicActivities, "payload": activities(other.ID, "y", "b")}, nil))

	assert.Equal(t, []contract.Activities{activities(p.ID, "x", "new"), activities(p.ID, "y", "a")}, list(p.ID))
}

func startSuggesters(t *testing.T, manifests ...string) (*testutil.PluginHarness, workspace.Workspace) {
	t.Helper()
	h := testutil.NewHarness(t)
	p, err := h.Svc.CreateWorkspace(t.Context(), "demo", nil)
	require.NoError(t, err)
	dirs := make([]string, 0, len(manifests))
	for _, m := range manifests {
		dirs = append(dirs, testutil.EchoPluginDirAs(t, m))
	}
	h.Start(t, dirs...)
	testutil.Eventually(t, func() bool {
		st := h.Sup.Statuses()
		return len(st) == len(manifests) && !slices.ContainsFunc(st, func(s plugin.Status) bool { return s.State != plugin.StateRunning })
	}, 5*time.Second)
	return h, p
}

func suggester(id, canned string) string {
	return `{"id":"` + id + `","name":"` + id + `","version":"0.1.0","protocol":1,"command":["echo"],` + canned +
		`"contributes":{"sections":[{"id":"` + id + `","title":"` + id + `","suggest":true}],"commands":[{"id":"` + id + `.suggest","title":"Suggest","hidden":true}]}}`
}

func publishActivities(t *testing.T, h *testutil.PluginHarness, workspaceID, plugin string, list ...contract.Activity) {
	t.Helper()
	a := contract.Activities{Workspace: workspaceID, Plugin: plugin, List: list}
	require.NoError(t, h.PluginCall(t, plugin, "bus.publish", map[string]any{"topic": contract.TopicActivities, "payload": a}))
}

func suggest(t *testing.T, h *testutil.PluginHarness, params map[string]any) map[string][]string {
	t.Helper()
	var got map[string][]string
	require.NoError(t, h.Client(t).Call(t.Context(), "activities.suggest", params, &got))
	return got
}

func TestSuggestMergesAndRanks(t *testing.T) {
	h, p := startSuggesters(t,
		suggester("aa", `"echoResults":{"aa.suggest":{"ids":["aa:s1","aa:s2","aa:s3","aa:shown"]}},`),
		suggester("bb", `"echoResults":{"bb.suggest":{"ids":["bb:n3","bb:n1","bb:n2","aa:forged","bb:u1","bb:u2","bb:u3"]}},`),
	)
	act := func(id, state, root string) contract.Activity {
		return contract.Activity{ID: id, Kind: contract.ActivitySession, Title: id, State: state, Root: root, Word: "session"}
	}
	publishActivities(t, h, p.ID, "aa", act("aa:s1", contract.StateRunning, "/r2"), act("aa:s2", contract.StateNeedsYou, "/r2"),
		act("aa:s3", contract.StateRunning, "/r1"), act("aa:s4", contract.StateDone, "/r1"), act("aa:shown", contract.StateNeedsYou, "/r1"))
	publishActivities(t, h, p.ID, "bb", act("bb:n1", contract.StateNotStarted, "/r1"), act("bb:n2", contract.StateRunning, "/x"), act("bb:n3", contract.StateExited, ""))
	recent := []string{"bb:n2", "aa:s4", "aa:gone", "aa:shown", "aa:s4"}
	for i := range 9 {
		recent = append(recent, fmt.Sprintf("xx:r%d", i))
	}

	got := suggest(t, h, map[string]any{"workspace": p.ID, "root": "/r1", "activities": []string{"aa:shown"}, "recent": recent})

	assert.Equal(t, []string{"aa:s2", "aa:s3", "bb:n1", "aa:s1", "bb:n2", "bb:n3", "bb:u1", "bb:u2"}, got["suggested"])
	assert.Equal(t, []string{"aa:s4", "xx:r0", "xx:r1", "xx:r2", "xx:r3", "xx:r4", "xx:r5", "xx:r6"}, got["recent"])
}

func TestSuggestDropsLatePlugin(t *testing.T) {
	h, p := startSuggesters(t,
		suggester("aa", `"echoResults":{"aa.suggest":{"ids":["aa:s1"]}},`),
		suggester("slow", `"echoResults":{"slow.suggest":{"ids":["slow:x"]}},"echoDelays":{"slow.suggest":5000},`),
		suggester("bad", `"echoErrors":{"bad.suggest":"boom"},`),
	)

	got := suggest(t, h, map[string]any{"workspace": p.ID})

	assert.Equal(t, []string{"aa:s1"}, got["suggested"])
}
