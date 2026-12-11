package graphs

import (
	"encoding/json"
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/pkg/pluginsdk"
)

func TestDefinitionWaitsTrustAfterARefusedRun(t *testing.T) {
	a := testApp(t, &fakeCore{})
	waits := func() bool {
		defs := (&Engine{a: a}).Definitions(t.Context(), "ws1")
		i := slices.IndexFunc(defs, func(d Definition) bool { return d.Name == "gate" })
		require.GreaterOrEqual(t, i, 0)
		assert.True(t, defs[i].Untrusted || !defs[i].WaitsTrust)
		return defs[i].WaitsTrust
	}
	assert.False(t, waits())
	assert.ErrorContains(t, agentRun(t, a, "gate"), "untrusted")
	assert.True(t, waits())
	require.NoError(t, trustGraph(t, a, "gate"))
	assert.False(t, waits())
}

func TestGraphRerunIsTheUsersOnly(t *testing.T) {
	a := testApp(t, &fakeCore{})
	r := runWith(t, a, "review-loop", "x")
	_, err := a.command(t.Context(), nil, pluginsdk.CommandRun{ID: "agents.graph-stop", WorkspaceID: "ws1", Args: json.RawMessage(`{"id":"` + r.ID + `"}`)})
	require.NoError(t, err)
	_, err = a.command(t.Context(), nil, pluginsdk.CommandRun{ID: "agents.graph-rerun", WorkspaceID: "ws1", Caller: "agt_boss", Args: json.RawMessage(`{"id":"` + r.ID + `"}`)})
	assert.Error(t, err)
}
