package rpc_test

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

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
