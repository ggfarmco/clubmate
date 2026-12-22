package main

import (
	"encoding/json"
	"os"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/pkg/contract"
	"clubmate/pkg/pluginsdk"
	"clubmate/plugins/internal/agentsapi"
)

func TestNamesSayWhatASessionIs(t *testing.T) {
	a := rosterApp(0)
	at := time.Date(2026, 12, 20, 9, 0, 0, 0, time.UTC)
	for _, rec := range []record{
		{ID: "open", Title: "Имена", Status: statusIdle},
		{ID: "closed", Title: "Fix login", Status: statusClosed},
		{ID: "untitled", Status: statusIdle},
		{ID: "gate", Title: "Land review", Status: statusClosed, GateFor: &gateFor{}},
		{ID: "step", Title: "Disk cleanup · Start", Status: statusDone, Run: &agentsapi.Run{}},
	} {
		rec.Workspace, rec.UpdatedAt, rec.CreatedAt = "names", at, at
		a.sessions[rec.ID] = newSession(rec, nil, true, nil)
	}

	got, err := a.namesCommand(t.Context(), pluginsdk.CommandRun{WorkspaceID: "names"})

	require.NoError(t, err)
	assert.ElementsMatch(t, []contract.Name{
		{Activity: "agents:session/open", Title: "Имена", At: at.Unix()},
		{Activity: "agents:session/closed", Title: "Fix login", At: at.Unix(), Ended: true},
		{Activity: "agents:session/untitled", Title: "New session", At: at.Unix()},
		{Activity: "agents:session/gate", Title: "Land review", At: at.Unix(), Ended: true, Service: true},
		{Activity: "agents:session/step", Title: "Disk cleanup · Start", At: at.Unix(), Service: true},
	}, got.Items)
}

func TestAgoIsTheTextTheMacAlsoShows(t *testing.T) {
	raw, err := os.ReadFile("testdata/ago.json")
	require.NoError(t, err)
	var cases []struct {
		Seconds int    `json:"seconds"`
		Text    string `json:"text"`
	}
	require.NoError(t, json.Unmarshal(raw, &cases))
	now := time.Date(2026, 3, 5, 12, 0, 0, 0, time.UTC)
	for _, c := range cases {
		assert.Equal(t, c.Text, ago(now.Add(-time.Duration(c.Seconds)*time.Second), now), "%d seconds", c.Seconds)
	}
}
