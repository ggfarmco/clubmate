package main_test

import (
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/bus"
	"clubmate/internal/testutil"
	"clubmate/plugins/internal/backlogapi"
)

const boardFactoryManifest = `{"id":"factory","name":"Factory","version":"0.1.0","protocol":1,"command":["echo"],"contributes":{"commands":[{"id":"factory.card-from-backlog","title":"Send","hidden":true},{"id":"factory.boards","title":"Boards","hidden":true}]},"echoResults":{"factory.boards":{"boards":[]},"factory.card-from-backlog":{"placed":{"task":1,"board":"fb_1","title":"Борда","card":"fc_1","number":3,"state":"Analyst · queued"}}}}`

var testEpoch = time.Now().UnixNano()

func newBoardEnv(t *testing.T) env {
	return newBoardEnvWith(t, agentsManifest)
}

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

func (e env) get(id int) task {
	return e.must(e.user("backlog.get", map[string]any{"id": id}))
}

func (e env) restartBacklog() {
	before := len(testutil.WaitEvents(e.t, e.h.Bus, "backlog.ready", func(events []bus.Event) bool { return len(events) > 0 }))
	require.NoError(e.t, e.h.Sup.Restart("backlog"))
	testutil.WaitEvents(e.t, e.h.Bus, "backlog.ready", func(events []bus.Event) bool { return len(events) > before })
}

func TestBoardTaskIsTaken(t *testing.T) {
	e := newBoardEnv(t)
	tk := e.add("work", nil)
	e.sync(1, time.Now(), boardCard(tk.ID))
	const held = "is on Борда as card #3: return it first"

	for _, tt := range []struct {
		name string
		run  func() (task, error)
	}{
		{"claim", func() (task, error) { return e.agent("agt_live", "backlog.claim", map[string]any{"id": tk.ID}) }},
		{"claim with the card's name", func() (task, error) {
			return e.agent("", "backlog.claim", map[string]any{"id": tk.ID, "owner": "Борда · card #3"})
		}},
		{"release with the card's name", func() (task, error) {
			return e.agent("", "backlog.release", map[string]any{"id": tk.ID, "owner": "Борда · card #3"})
		}},
		{"done with the card's name", func() (task, error) {
			return e.agent("", "backlog.done", map[string]any{"id": tk.ID, "owner": "Борда · card #3"})
		}},
		{"close with the card's name", func() (task, error) {
			return e.agent("", "backlog.close", map[string]any{"id": tk.ID, "owner": "Борда · card #3", "reason": "no"})
		}},
		{"status by an agent", func() (task, error) {
			return e.agent("agt_live", "backlog.update", map[string]any{"id": tk.ID, "status": "todo"})
		}},
		{"start by the user", func() (task, error) { return e.user("backlog.start", map[string]any{"id": tk.ID}) }},
		{"send by the user", func() (task, error) {
			return e.user("backlog.send", map[string]any{"id": tk.ID, "board": "fb_1"})
		}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			_, err := tt.run()
			assert.ErrorContains(t, err, held)
		})
	}

	var todo struct{ Tasks []task }
	require.NoError(t, e.h.Client(t).Call(t.Context(), "command.run", map[string]any{"id": "backlog.list", "workspaceId": e.p, "args": map[string]any{"status": "todo"}}, &todo))
	assert.Empty(t, todo.Tasks)
	got := e.get(tk.ID)
	assert.Equal(t, "in_progress", got.Status)
	assert.Equal(t, "Борда · card #3", got.ClaimedBy)
	assert.Equal(t, "Developer · working", got.Board.State)
}

func TestBoardSyncIgnoresAnOlderOne(t *testing.T) {
	e := newBoardEnv(t)
	tk := e.add("work", nil)
	newer := boardCard(tk.ID)
	newer.State = "QA · queued"
	e.sync(5, time.Now(), newer)

	e.sync(4, time.Now(), boardCard(tk.ID))
	assert.Equal(t, "QA · queued", e.get(tk.ID).Board.State)

	e.must(e.user("backlog.return", map[string]any{"id": tk.ID}))
	sent := e.must(e.user("backlog.send", map[string]any{"id": tk.ID, "board": "fb_1"}))
	assert.Equal(t, "fc_1", sent.Card)
	e.sync(6, time.Now().Add(-time.Minute))
	assert.NotNil(t, e.get(tk.ID).Board, "a list read before the send does not free the task")
}

func TestBoardSyncAdopts(t *testing.T) {
	e := newBoardEnv(t)
	free := e.add("free", map[string]any{"status": "not_now"})
	mine := e.add("mine", nil)
	e.must(e.agent("agt_live", "backlog.claim", map[string]any{"id": mine.ID}))
	e.must(e.user("backlog.takeback", map[string]any{"id": mine.ID}))
	ended := e.add("ended owner", nil)
	e.must(e.agent("agt_dead", "backlog.claim", map[string]any{"id": ended.ID}))
	live := e.add("live owner", nil)
	e.must(e.agent("agt_live", "backlog.claim", map[string]any{"id": live.ID}))
	done := e.add("done", nil)
	e.must(e.user("backlog.done", map[string]any{"id": done.ID}))
	var cards []backlogapi.Card
	for i, id := range []int{free.ID, mine.ID, ended.ID, live.ID, done.ID} {
		c := boardCard(id)
		c.Card, c.Number = fmt.Sprintf("fc_%d", i+1), i+1
		cards = append(cards, c)
	}

	e.sync(1, time.Now(), cards...)

	for id, want := range map[int]bool{free.ID: true, mine.ID: true, ended.ID: true, live.ID: false, done.ID: false} {
		assert.Equal(t, want, e.get(id).Board != nil, e.get(id).Title)
	}
	e.sync(2, time.Now().Add(time.Minute))
	assert.Equal(t, "not_now", e.get(free.ID).Status)
	assert.Equal(t, "todo", e.get(mine.ID).Status)
}

func TestBoardSyncSettles(t *testing.T) {
	e := newBoardEnv(t)
	for i, tt := range []struct {
		name   string
		card   backlogapi.Card
		status string
		note   string
	}{
		{"done", backlogapi.Card{Ended: backlogapi.WhyDone, Commit: "abc123def"}, "done", "mine\n\nDone on board Борда as #3, abc123def"},
		{"won't do", backlogapi.Card{Ended: backlogapi.WhyWontDo}, "wont_do", "mine\n\nWon't do: Won't do on board Борда as #3"},
		{"returned", backlogapi.Card{Ended: backlogapi.WhyReturned}, "idea", "mine"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			tk := e.add(tt.name, map[string]any{"status": "idea"})
			e.must(e.user("backlog.update", map[string]any{"id": tk.ID, "note": "mine"}))
			c := boardCard(tk.ID)
			e.sync(int64(10*i+1), time.Now(), c)
			c.Ended, c.Commit = tt.card.Ended, tt.card.Commit

			reply := e.sync(int64(10*i+2), time.Now(), c)

			assert.Equal(t, []string{"fc_1"}, reply.Settled)
			got := e.get(tk.ID)
			assert.Equal(t, tt.status, got.Status)
			assert.Equal(t, tt.note, got.Note)
			assert.Nil(t, got.Board)
		})
	}
}

func TestALateLandingIsWrittenOnTheReturnedTask(t *testing.T) {
	e := newBoardEnv(t)
	tk := e.add("work", nil)
	e.sync(1, time.Now(), boardCard(tk.ID))
	e.must(e.user("backlog.return", map[string]any{"id": tk.ID}))
	c := boardCard(tk.ID)
	c.Ended, c.Commit = backlogapi.WhyReturned, "abc123def"

	e.sync(2, time.Now(), c)
	e.sync(3, time.Now(), c)

	got := e.get(tk.ID)
	assert.Equal(t, "todo", got.Status)
	assert.Equal(t, "Card #3 on Борда landed as abc123def", got.Note)
}

func TestReturnRestoresStatus(t *testing.T) {
	e := newBoardEnv(t)
	for i, tt := range []struct {
		status string
		leave  func(id int) (task, error)
		want   string
	}{
		{"idea", func(id int) (task, error) { return e.user("backlog.return", map[string]any{"id": id}) }, "idea"},
		{"not_now", func(id int) (task, error) { return e.user("backlog.takeback", map[string]any{"id": id}) }, "not_now"},
		{"todo", func(id int) (task, error) { return e.user("backlog.release", map[string]any{"id": id}) }, "todo"},
		{"idea", func(id int) (task, error) {
			return e.user("backlog.update", map[string]any{"id": id, "status": "todo"})
		}, "todo"},
	} {
		tk := e.add("work", map[string]any{"status": tt.status})
		c := boardCard(tk.ID)
		c.Card = fmt.Sprintf("fc_%d", i+1)
		e.sync(int64(i+1), time.Now(), c)

		e.must(tt.leave(tk.ID))

		got := e.get(tk.ID)
		assert.Equal(t, tt.want, got.Status)
		assert.Nil(t, got.Board)
	}
}

func TestEndWaitsForTheFactory(t *testing.T) {
	e := newBoardEnv(t)
	tk := e.add("work", nil)
	e.sync(1, time.Now(), boardCard(tk.ID))
	e.must(e.user("backlog.close", map[string]any{"id": tk.ID, "reason": "too big"}))
	e.must(e.user("backlog.update", map[string]any{"id": tk.ID, "status": "todo"}))

	e.restartBacklog()
	reply := e.sync(2, time.Now(), boardCard(tk.ID))

	require.Len(t, reply.Ends, 1)
	assert.Equal(t, backlogapi.WhyWontDo, reply.Ends[0].Why)
	assert.Equal(t, "too big", reply.Ends[0].Reason)
	assert.Nil(t, e.get(tk.ID).Board, "a card that the user ended is not adopted again")

	back := boardCard(tk.ID)
	back.Opened = time.Now()
	assert.Empty(t, e.sync(3, time.Now(), back).Ends)
	assert.NotNil(t, e.get(tk.ID).Board, "a card that the user brought back takes its task")
}

func TestBoardSurvivesARestart(t *testing.T) {
	e := newBoardEnv(t)
	tk := e.add("work", nil)
	e.sync(1, time.Now(), boardCard(tk.ID))
	want := e.get(tk.ID).Board

	e.restartBacklog()

	assert.Equal(t, want, e.get(tk.ID).Board)
}

func TestOnlyTheUserSendsAndReturns(t *testing.T) {
	e := newBoardEnv(t)
	tk := e.add("work", nil)
	for id, args := range map[string]map[string]any{
		"backlog.send":       {"id": tk.ID, "board": "fb_1"},
		"backlog.return":     {"id": tk.ID},
		"backlog.board-sync": {"epoch": 1, "seq": 1, "asOf": time.Now(), "boards": []any{}, "cards": []any{}},
	} {
		_, err := e.agent("agt_live", id, args)
		assert.ErrorContains(t, err, "unknown command", id)
	}
	raw, _ := json.Marshal(e.get(tk.ID).Board)
	assert.Equal(t, "null", string(raw))
}

func TestATaskOnTheRealFactory(t *testing.T) {
	factory := testutil.BuildPluginDir(t, "clubmate/plugins/factory", "plugins/factory/plugin.json")
	e := newEnv(t, testutil.EchoPluginDirAs(t, agentsManifest), factory)
	call := func(id string, args map[string]any, out any) {
		t.Helper()
		testutil.Eventually(t, func() bool {
			return e.h.Client(t).Call(t.Context(), "command.run", map[string]any{"id": id, "workspaceId": e.p, "args": args}, out) == nil
		}, 10*time.Second)
	}
	var board struct {
		ID string `json:"id"`
	}
	call("factory.board-new", map[string]any{"template": "development", "title": "Борда"}, &board)
	type card struct {
		ID     string `json:"id"`
		Number int    `json:"number"`
		State  string `json:"state"`
		Text   string `json:"text"`
	}
	cardNow := func(id string) card {
		var out struct {
			Card card `json:"card"`
		}
		call("factory.card", map[string]any{"card": id}, &out)
		return out.Card
	}
	tk := e.add("Keep the talk", map[string]any{"status": "idea", "description": "Не терять слова."})
	sent := e.must(e.user("backlog.send", map[string]any{"id": tk.ID, "board": board.ID}))
	require.NotEmpty(t, sent.Card)
	assert.Contains(t, cardNow(sent.Card).Text, "Не терять слова.")
	assert.Equal(t, "Analyst · the board is off", e.get(tk.ID).Board.State)

	require.NoError(t, e.h.Sup.Restart("factory"))
	testutil.WaitEvents(t, e.h.Bus, "factory.ready", func(events []bus.Event) bool { return len(events) > 1 })
	assert.Equal(t, sent.Card, e.get(tk.ID).Board.Card)

	e.must(e.user("backlog.return", map[string]any{"id": tk.ID}))
	testutil.Eventually(t, func() bool { return cardNow(sent.Card).State == "wontDo" }, 10*time.Second)
	assert.Equal(t, "idea", e.get(tk.ID).Status)

	call("factory.card-set", map[string]any{"card": sent.Card, "wontDo": false}, nil)
	testutil.Eventually(t, func() bool { return e.get(tk.ID).Board != nil }, 10*time.Second)
	call("factory.card-set", map[string]any{"card": sent.Card, "wontDo": true}, nil)
	testutil.Eventually(t, func() bool { return e.get(tk.ID).Status == "wont_do" }, 10*time.Second)
}
