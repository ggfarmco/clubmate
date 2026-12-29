package main_test

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"clubmate/internal/testutil"
	"clubmate/pkg/contract"
	"clubmate/pkg/sdui"
	"clubmate/plugins/internal/backlogapi"
)

const boardFactoryManifest = `{"id":"factory","name":"Factory","version":"0.1.0","protocol":1,"command":["echo"],"contributes":{"commands":[{"id":"factory.card-from-backlog","title":"Send","hidden":true},{"id":"factory.boards","title":"Boards","hidden":true}]},"echoResults":{"factory.boards":{"boards":[]},"factory.card-from-backlog":{"placed":{"task":1,"board":"fb_1","title":"Борда","card":"fc_1","number":3,"state":"Analyst · queued"}}}}`

var testEpoch = time.Now().UnixNano()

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

func TestGuestSeesNothingOfABoardThatIsClosedToThem(t *testing.T) {
	e := newFactoryEnv(t, testutil.EchoPluginDirAs(t, talkManifest), testutil.EchoPluginDirAs(t, boardFactoryManifest))
	for _, title := range []string{"held", "free", "landed"} {
		_, err := e.user("backlog.add", map[string]any{"title": title})
		require.NoError(t, err)
	}
	guestBoard := backlogapi.Board{ID: "fb_2", Title: "Open", FirstStep: "Developer"}
	closedCard := func(task int, id string) backlogapi.Card {
		c := boardCard(task)
		c.Card, c.Branch = id, "factory/secret"
		return c
	}
	sync := func(seq int64, cards ...backlogapi.Card) {
		args := backlogapi.SyncArgs{Epoch: testEpoch, Seq: seq, AsOf: time.Now(), Boards: []backlogapi.Board{{ID: "fb_1", Title: "Борда", FirstStep: "Analyst"}, guestBoard}, Cards: cards}
		require.NoError(t, e.h.PluginCall(t, "factory", "command.run", map[string]any{"id": "backlog.board-sync", "workspaceId": e.p, "args": args}))
	}
	sync(1, closedCard(1, "fc_1"), closedCard(3, "fc_3"))
	landed := closedCard(3, "fc_3")
	landed.Ended, landed.Commit = backlogapi.WhyDone, "abc123"
	sync(2, closedCard(1, "fc_1"), landed)

	conn, ok := e.h.Sup.Conn("backlog")
	require.True(t, ok)
	ask := func(by contract.Subject, id string, agent bool, args map[string]any) (string, error) {
		var out json.RawMessage
		err := conn.Call(t.Context(), "command.run", map[string]any{"id": id, "workspaceId": e.p, "args": args, "agent": agent, "by": by}, &out)
		return string(out), err
	}
	guest := contract.Subject{Person: "psn_guest", Kind: contract.KindApp, Rights: []string{contract.RightWorkSee, contract.RightAgentPrompt}, Boards: contract.Boards{Of: map[string][]string{guestBoard.ID: {contract.RightBoardWatch}}}}
	hidden := func(text string) {
		for _, word := range []string{"Борда", "fb_1", "fc_1", "fc_3", "card #3", "as #3", "Developer · working", "factory/secret"} {
			require.NotContains(t, text, word)
		}
	}
	for _, args := range []map[string]any{{"status": ""}, {"since": ""}, {"status": "", "query": "held"}} {
		text, err := ask(guest, "backlog.list", false, args)
		require.NoError(t, err)
		require.Contains(t, text, `"claimedBy":"a board"`)
		hidden(text)
	}
	for id := 1; id <= 3; id++ {
		text, err := ask(guest, "backlog.get", false, map[string]any{"id": id})
		require.NoError(t, err)
		hidden(text)
		require.NotContains(t, text, `"send"`, "the guest may send nowhere")
	}
	draw := func(by contract.Subject, route string, params sdui.Params) string {
		var out json.RawMessage
		open := struct {
			sdui.ViewOpen
			By contract.Subject `json:"by"`
		}{sdui.ViewOpen{ScreenAt: sdui.ScreenAt{Workspace: e.p, Route: route, Params: params, Person: by.Person}, View: by.Person + route + params["id"], For: sdui.View{Env: testutil.PhoneEnv, Rights: by.Rights}}, by}
		require.NoError(t, conn.Call(t.Context(), sdui.MethodViewOpen, open, &out))
		return string(out)
	}
	for _, route := range []string{"backlog.list", "backlog.task", "backlog.offline"} {
		params := sdui.Params{}
		if route == "backlog.task" {
			params["id"] = "1"
		}
		text := draw(guest, route, params)
		require.Contains(t, text, "held")
		hidden(text)
	}
	_, err := ask(guest, "backlog.claim", true, map[string]any{"id": 1, "owner": "bot"})
	require.ErrorContains(t, err, "on a board that is closed to you")
	hidden(err.Error())

	guest.Boards.Of[guestBoard.ID] = []string{contract.RightBoardWatch, contract.RightBoardAct}
	text, err := ask(guest, "backlog.get", false, map[string]any{"id": 2})
	require.NoError(t, err)
	require.Contains(t, text, `"boards":[{"id":"fb_2"`)
	hidden(text)

	_, err = ask(guest, "backlog.update", false, map[string]any{"id": 3, "note": "Done on a board\nchecked"})
	require.NoError(t, err)
	text, err = ask(contract.Subject{Person: contract.PersonOwner, Kind: contract.KindApp}, "backlog.get", false, map[string]any{"id": 3})
	require.NoError(t, err)
	require.Contains(t, text, `Done on board Борда as #3, abc123\nchecked`)
}
