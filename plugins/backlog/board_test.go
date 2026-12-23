package main_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"clubmate/internal/testutil"
	"clubmate/plugins/internal/backlogapi"
)

const boardFactoryManifest = `{"id":"factory","name":"Factory","version":"0.1.0","protocol":1,"command":["echo"],"contributes":{"commands":[{"id":"factory.card-from-backlog","title":"Send","hidden":true},{"id":"factory.boards","title":"Boards","hidden":true}]},"echoResults":{"factory.boards":{"boards":[]},"factory.card-from-backlog":{"placed":{"task":1,"board":"fb_1","title":"Борда","card":"fc_1","number":3,"state":"Analyst · queued"}}}}`

var testEpoch = time.Now().UnixNano()

func newBoardEnvWith(t *testing.T, agents string) env {
	return newFactoryEnv(t, testutil.EchoPluginDirAs(t, agents), testutil.EchoPluginDirAs(t, boardFactoryManifest))
}

func newFactoryEnv(t *testing.T, dirs ...string) env {
	e := newEnv(t, dirs...)
	testutil.Eventually(t, func() bool {
		return e.h.PluginCall(t, "factory", "command.run", map[string]any{"id": "backlog.list", "workspaceId": e.p, "args": map[string]any{}}) == nil
	}, 10*time.Second)
	return e
}

func boardCard(task int) backlogapi.Card {
	return backlogapi.Card{Task: task, Board: "fb_1", Title: "Борда", Card: "fc_1", Number: 3, State: "Developer · working", Working: true}
}

func (e env) sync(seq int64, asOf time.Time, cards ...backlogapi.Card) backlogapi.SyncReply {
	e.t.Helper()
	var out backlogapi.SyncReply
	args := backlogapi.SyncArgs{Epoch: testEpoch, Seq: seq, AsOf: asOf, Boards: []backlogapi.Board{{ID: "fb_1", Title: "Борда", FirstStep: "Analyst"}}, Cards: append([]backlogapi.Card{}, cards...)}
	require.NoError(e.t, e.h.PluginCallResult(e.t, "factory", "command.run", map[string]any{"id": "backlog.board-sync", "workspaceId": e.p, "args": args}, &out))
	return out
}
