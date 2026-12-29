package main

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"clubmate/internal/testutil"
	"clubmate/pkg/pluginsdk"
)

const testWS = "w"

func newTestApp(t *testing.T) *app {
	return newTestAppOn(t, newMemKV(), time.Now)
}

func newTestAppOn(t *testing.T, kv storage, now func() time.Time) *app {
	a := &app{appState: &appState{pub: &fakePublisher{}, now: now}}
	a.store = newStore(kv, a.now)
	a.tl = newTimeline(kv, a.now, a.boardOf)
	a.useStorage(kv)
	require.NoError(t, a.store.ensure(t.Context(), testWS))
	return a
}

func userCmd(args any) pluginsdk.CommandRun {
	raw, _ := json.Marshal(args)
	return pluginsdk.CommandRun{By: testutil.Owner, WorkspaceID: testWS, Args: raw}
}

func agentCmd(args any) pluginsdk.CommandRun {
	cmd := userCmd(args)
	cmd.Caller = "agt_7"
	cmd.Agent = true
	return cmd
}

func (a *app) testBoard(t *testing.T) Board {
	b, err := a.store.addBoard(t.Context(), testWS, developmentBoard(), Editor{By: userLocal})
	require.NoError(t, err)
	return b
}

func (a *app) testCard(t *testing.T, b Board, step, state string) Card {
	c, err := a.store.addCard(t.Context(), testWS, Card{Board: b.ID, Title: "card", Step: step, State: state, Requester: userLocal, BroughtBy: userLocal})
	require.NoError(t, err)
	return c
}
