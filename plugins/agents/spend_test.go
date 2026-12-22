package main_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/bus"
	"clubmate/internal/testutil"
	"clubmate/plugins/internal/agentsapi"
)

func TestACostThatComesAfterTheTurnIsKeptAtOnceAndAgentsSpendGivesIt(t *testing.T) {
	t.Parallel()
	cost := func(amount float64) map[string]any {
		return map[string]any{"update": map[string]any{"sessionUpdate": "usage_update", "used": 10, "size": 100, "cost": map[string]any{"amount": amount, "currency": "USD"}}}
	}
	late := holdFile(t)
	f := start(t, map[string]any{"prompt": []map[string]any{cost(1)}, "after": []map[string]any{{"wait": late}, cost(3)}})
	workspace := f.workspace(t, newRepo(t))
	session := f.newSession(t, workspace)
	f.editStoredRecord(t, workspace, session, func(rec map[string]any) {
		rec["card"] = map[string]any{"board": "fb_1", "id": "fc_1", "step": "dev"}
	})
	f.prompt(t, workspace, session, "hi")
	f.waitStatus(t, workspace, session, "done")
	write(t, late, "")
	testutil.WaitEvents(t, f.h.Bus, agentsapi.TopicChanged, func(events []bus.Event) bool {
		return slices.ContainsFunc(events, func(e bus.Event) bool {
			return strings.Contains(string(e.Payload), session) && strings.Contains(string(e.Payload), `"kind":"usage"`)
		})
	})

	f.restartPlugin(t, workspace)

	var got agentsapi.Spend
	require.NoError(t, f.run(t, workspace, "agents.spend", nil, &got))
	require.Len(t, got.Sessions, 1)
	row := got.Sessions[0]
	assert.Equal(t, []string{session, "fc_1", "dev"}, []string{row.Session, row.Card, row.Step})
	assert.True(t, row.Open.IsZero())
	require.Len(t, row.Pieces, 2)
	assert.InDelta(t, 1, row.Pieces[0].USD, 1e-9)
	assert.InDelta(t, 2, row.Pieces[1].USD, 1e-9)
	assert.False(t, row.Pieces[1].At.Before(row.Pieces[0].At))

	got = agentsapi.Spend{}
	require.NoError(t, f.run(t, workspace, "agents.spend", agentsapi.SpendArgs{Have: []agentsapi.SpendHave{{Session: session, Rev: row.Rev}}}, &got))
	assert.True(t, got.Sessions[0].Same)
	assert.Empty(t, got.Sessions[0].Pieces)
}
