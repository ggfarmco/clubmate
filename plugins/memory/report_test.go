package main

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/pkg/cmdid"
)

func TestReportSplitsBeforeAndAfterAtEngineSince(t *testing.T) {
	a := newTestApp(t)
	a.workspaceWith("/r1", "/r2")
	switched := time.Date(2027, 1, 10, 12, 0, 0, 0, time.UTC)
	a.at(switched)
	a.enginePlugin()
	a.waitBaseline("/r1", "/r2")
	require.NoError(t, a.h.StorageSet(t.Context(), baselineKey, baseline{Repos: map[string]usage{"/r1": {Sessions: 4, MemoryBytes: 1500}, "/r2": {Sessions: 5, MemoryBytes: 500}, "/other": {Sessions: 7, MemoryBytes: 9}}}))
	day := 24 * time.Hour
	a.h.setHandle(func(id, ws string, args any) (any, error) {
		require.Equal(t, cmdid.AgentsOutcomes, id)
		require.Equal(t, testWS, args.(map[string]string)["onlyWorkspace"])
		landed := func(created time.Time, cost float64, repairs ...string) map[string]any {
			return map[string]any{"createdAt": created, "costToLanding": cost, "landing": map[string]any{"at": created.Add(time.Hour), "repairs": repairs}}
		}
		return map[string]any{"outcomes": []map[string]any{
			landed(switched.Add(-8*day), 4, "fix1"),
			landed(switched.Add(-6*day), 2),
			{"createdAt": switched.Add(-5 * day)},
			landed(switched.Add(2*day), 1),
		}}, nil
	})
	for _, e := range []Entry{
		{At: switched.Add(time.Hour), Session: "agt_1", Kind: "push", Channel: "block", Tokens: 100},
		{At: switched.Add(2 * time.Hour), Session: "agt_1", Kind: "search", IDs: []string{"mf_a"}},
		{At: switched.Add(2*time.Hour + time.Minute), Session: "agt_1", Kind: "read", IDs: []string{"mf_a"}},
		{At: switched.Add(3 * time.Hour), Session: "agt_2", Kind: "search", IDs: []string{"mf_b"}},
		{At: switched.Add(4 * time.Hour), Session: "agt_2", Kind: "read", IDs: []string{"mf_b"}},
		{At: switched.Add(5 * time.Hour), Session: "agt_2", Kind: "push", Channel: "block", Tokens: 300},
	} {
		e.Workspace = testWS
		require.NoError(t, a.store.Journal(t.Context(), e))
	}
	require.NoError(t, a.store.Journal(t.Context(), Entry{At: switched.Add(6 * time.Hour), Workspace: "ws_other", Session: "agt_3", Kind: "read", IDs: []string{"mf_c"}}))
	a.at(switched.Add(10 * day))

	var out reportOut
	require.NoError(t, a.run(cmdid.MemoryReport, "", map[string]any{"in": "demo"}, &out))

	assert.Equal(t, switched.Add(-10*day), out.Before.Period.From.UTC())
	assert.Equal(t, outcomeStats{Landings: 2, CostToLandingMedian: 3, RepairedShare: 0.5, Matured: 2}, out.Before.Outcomes)
	assert.Equal(t, outcomeStats{Landings: 1, CostToLandingMedian: 1, Matured: 1}, out.After.Outcomes)
	assert.EqualValues(t, 9, out.Before.Memory.(map[string]any)["sessions"])
	assert.EqualValues(t, 2000, out.Before.ContextBytes)
	assert.EqualValues(t, 800, out.After.ContextBytes)
	after := out.After.Memory.(map[string]any)
	assert.EqualValues(t, 2, after["sessions"])
	assert.EqualValues(t, 0.5, after["searchHitReadShare"])
	assert.EqualValues(t, 2, after["reads"])
	assert.EqualValues(t, 2, after["readSessions"])
	assert.ErrorIs(t, a.run(cmdid.MemoryReport, "agt_1", map[string]any{}, nil), errUserOnly)
}
