package main_test

import (
	"encoding/json"
	"os"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/bus"
	"clubmate/internal/testutil"
	"clubmate/plugins/internal/backlogapi"
)

type boardView struct {
	ID       string `json:"id"`
	Title    string `json:"title"`
	Template string `json:"template"`
	Live     bool   `json:"live"`
	Version  int    `json:"version"`
	Columns  []struct {
		ID    string `json:"id"`
		Title string `json:"title"`
		Kind  string `json:"kind"`
	} `json:"columns"`
	Steps []struct {
		ID     string `json:"id"`
		Role   string `json:"role"`
		Column string `json:"column"`
		Kind   string `json:"kind"`
		Code   bool   `json:"code"`
		Gate   *struct {
			Decider  string   `json:"decider"`
			When     []string `json:"when"`
			Final    bool     `json:"final"`
			Fallback *struct {
				After string `json:"after"`
				To    string `json:"to"`
			} `json:"fallback"`
		} `json:"gate"`
	} `json:"steps"`
	Moves []struct {
		From string `json:"from"`
		To   string `json:"to"`
		Back bool   `json:"back"`
		Cap  int    `json:"cap"`
	} `json:"moves"`
	Automation struct {
		On     bool `json:"on"`
		PerDay int  `json:"perDay"`
	} `json:"automation"`
	OutsideWakeCap int `json:"outsideWakeCap"`
}

type cardView struct {
	ID        string `json:"id"`
	Number    int    `json:"number"`
	Board     string `json:"board"`
	Title     string `json:"title"`
	Text      string `json:"text"`
	Step      string `json:"step"`
	State     string `json:"state"`
	Requester string `json:"requester"`
	BroughtBy string `json:"broughtBy"`
	From      string `json:"from"`
}

type cardReply struct {
	Card     cardView `json:"card"`
	Timeline []struct {
		ID   string `json:"id"`
		By   string `json:"by"`
		Kind string `json:"kind"`
		Text string `json:"text"`
	} `json:"timeline"`
}

const agentsManifest = `{"id":"agents","name":"Agents","version":"0.1.0","protocol":1,"command":["echo"],"contributes":{"commands":[{"id":"agents.sessions","title":"Sessions","hidden":true}]},"echoResults":{"agents.sessions":[{"id":"agt_7","title":"Orchestrator: nightly ideas","status":"running"}]}}`

type env struct {
	h  *testutil.PluginHarness
	ws string
	t  *testing.T
}

func newEnv(t *testing.T, manifests ...string) env {
	return newEnvWith(t, append([]string{agentsManifest}, manifests...)...)
}

func newEnvWith(t *testing.T, manifests ...string) env {
	dir := testutil.BuildPluginDir(t, "clubmate/plugins/factory", "plugins/factory/plugin.json")
	h := testutil.NewPluginHarness(t, dir, testutil.EchoPluginDirAs(t, manifests...))
	testutil.WaitEvents(t, h.Bus, "factory.ready", func(events []bus.Event) bool { return len(events) > 0 })
	return env{h: h, ws: h.CreateWorkspace(t, "demo").ID, t: t}
}

func (e env) call(plugin, ws, id, caller string, agent bool, args map[string]any, out any) error {
	params := map[string]any{"id": id, "workspaceId": ws, "args": args, "agent": agent, "caller": caller}
	if plugin != "" {
		return e.h.PluginCallResult(e.t, plugin, "command.run", params, out)
	}
	return e.h.Client(e.t).Call(e.t.Context(), "command.run", params, out)
}

func (e env) user(id string, args map[string]any, out any) error {
	return e.call("", e.ws, id, "", false, args, out)
}

func (e env) agent(session, id string, args map[string]any, out any) error {
	return e.call("", e.ws, id, session, true, args, out)
}

func (e env) newBoard(ws, template string) boardView {
	var b boardView
	require.NoError(e.t, e.call("", ws, "factory.board-new", "", false, map[string]any{"template": template, "title": "Dev"}, &b))
	return b
}

func (e env) addCard(ws, board, title string) cardView {
	var c cardView
	require.NoError(e.t, e.call("", ws, "factory.card-add", "", false, map[string]any{"board": board, "title": title}, &c))
	return c
}

func TestNewBoardFromTemplate(t *testing.T) {
	e := newEnv(t)
	b := e.newBoard(e.ws, "development")

	var columns []string
	for _, c := range b.Columns {
		columns = append(columns, c.Title)
	}
	assert.Equal(t, []string{"Needs you", "Backlog", "In progress", "Blocked", "Waiting for merge", "Done", "Archive"}, columns)
	var steps []string
	for _, s := range b.Steps {
		steps = append(steps, s.ID)
	}
	assert.Equal(t, []string{"analyst", "architect", "dev", "qa", "security", "merge", "done"}, steps)
	assert.False(t, b.Live)

	back := false
	for _, m := range b.Moves {
		if m.From == "qa" && m.To == "dev" {
			assert.True(t, m.Back)
			assert.Equal(t, 3, m.Cap)
			back = true
		}
	}
	assert.True(t, back)

	gate := b.Steps[1].Gate
	require.NotNil(t, gate)
	assert.Equal(t, "user:local", gate.Decider)
	assert.Equal(t, []string{"architecture"}, gate.When)
	require.NotNil(t, gate.Fallback)
	after, err := time.ParseDuration(gate.Fallback.After)
	require.NoError(t, err)
	assert.Equal(t, 60*time.Minute, after)
	assert.Equal(t, "model:fable", gate.Fallback.To)

	assert.True(t, b.Automation.On)
	assert.Equal(t, 20, b.Automation.PerDay)
	assert.Equal(t, 3, b.OutsideWakeCap)

	var fetched boardView
	require.NoError(t, e.agent("agt_7", "factory.board", map[string]any{"board": b.ID}, &fetched))
	assert.Equal(t, b, fetched)
}

func TestCardsGetNumbersPerWorkspace(t *testing.T) {
	e := newEnv(t)
	other := e.h.CreateWorkspace(t, "other").ID
	a := e.newBoard(e.ws, "development")
	b := e.newBoard(other, "development")

	assert.Equal(t, 1, e.addCard(e.ws, a.ID, "one").Number)
	assert.Equal(t, 2, e.addCard(e.ws, a.ID, "two").Number)
	assert.Equal(t, 1, e.addCard(other, b.ID, "three").Number)

	var slim []map[string]any
	require.NoError(t, e.agent("agt_7", "factory.cards", map[string]any{"slim": true}, &slim))
	require.Len(t, slim, 2)
	assert.Equal(t, []any{2.0, "two"}, []any{slim[1]["number"], slim[1]["title"]})
	assert.Len(t, slim[1], 3)
}

func TestBoardsCardsAndTimelineSurviveAPluginRestart(t *testing.T) {
	e := newEnv(t)
	b := e.newBoard(e.ws, "development")
	c := e.addCard(e.ws, b.ID, "keep me")

	entries := []map[string]any{
		{"id": "fe_0000000000000001", "at": time.Now().UTC(), "by": "user:local", "kind": "post", "text": "first"},
		{"id": "fe_0000000000000002", "at": time.Now().UTC(), "by": "agent:fa_1", "kind": "post", "text": "second"},
	}
	raw, err := json.Marshal(entries)
	require.NoError(t, err)
	require.NoError(t, e.h.KV.Set(t.Context(), "factory", "tl/"+e.ws+"/"+c.ID+"/000000", raw))

	var before cardReply
	require.NoError(t, e.agent("agt_7", "factory.card", map[string]any{"card": c.ID}, &before))
	require.Len(t, before.Timeline, 2)

	require.NoError(t, e.h.Sup.Restart("factory"))
	testutil.WaitEvents(t, e.h.Bus, "factory.ready", func(events []bus.Event) bool { return len(events) > 1 })

	var after cardReply
	require.NoError(t, e.agent("agt_7", "factory.card", map[string]any{"card": c.ID}, &after))
	assert.Equal(t, before, after)
	assert.Equal(t, []string{"first", "second"}, []string{after.Timeline[0].Text, after.Timeline[1].Text})

	var fetched boardView
	require.NoError(t, e.agent("agt_7", "factory.board", map[string]any{"board": b.ID}, &fetched))
	assert.Equal(t, b, fetched)
}

func TestMovesAndBoardChangesAreOnTheBus(t *testing.T) {
	e := newEnv(t)
	b := e.newBoard(e.ws, "development")
	c := e.addCard(e.ws, b.ID, "route me")

	require.NoError(t, e.user("factory.board-on", map[string]any{"board": b.ID}, nil))
	require.NoError(t, e.user("factory.move", map[string]any{"card": c.ID, "step": "qa"}, nil))
	require.NoError(t, e.user("factory.move", map[string]any{"card": c.ID, "step": "dev", "why": "tests fail"}, nil))

	moved := testutil.WaitEvents(t, e.h.Bus, "factory.card.moved", func(events []bus.Event) bool { return len(events) == 2 })
	var payloads []map[string]any
	for _, ev := range moved {
		var p map[string]any
		require.NoError(t, json.Unmarshal(ev.Payload, &p))
		payloads = append(payloads, p)
	}
	base := map[string]any{"workspace": e.ws, "card": c.ID, "number": float64(1), "board": b.ID, "by": "user:local"}
	want := []map[string]any{{"from": "analyst", "to": "qa", "back": false}, {"from": "qa", "to": "dev", "back": true}}
	for i := range want {
		for k, v := range base {
			want[i][k] = v
		}
	}
	assert.Equal(t, want, payloads)

	changed := testutil.WaitEvents(t, e.h.Bus, "factory.board.changed", func(events []bus.Event) bool { return len(events) == 1 })
	var p map[string]any
	require.NoError(t, json.Unmarshal(changed[0].Payload, &p))
	assert.Equal(t, map[string]any{"workspace": e.ws, "board": b.ID, "version": float64(1), "live": true}, p)
}

func TestPendingBoardSurvivesARestart(t *testing.T) {
	e := newEnv(t)
	b := e.newBoard(e.ws, "development")
	require.NoError(t, e.user("factory.board-on", map[string]any{"board": b.ID}, nil))
	require.NoError(t, e.agent("agt_7", "factory.board-write", map[string]any{"board": b.ID, "outsideWakeCap": 5}, nil))

	require.NoError(t, e.h.Sup.Restart("factory"))
	testutil.WaitEvents(t, e.h.Bus, "factory.ready", func(events []bus.Event) bool { return len(events) > 1 })

	var pending struct {
		boardView
		Pending *boardView `json:"pending"`
	}
	require.NoError(t, e.agent("agt_7", "factory.board", map[string]any{"board": b.ID}, &pending))
	require.NotNil(t, pending.Pending)
	assert.Equal(t, 5, pending.Pending.OutsideWakeCap)
	assert.Equal(t, 3, pending.OutsideWakeCap)

	var on struct {
		Board boardView `json:"board"`
	}
	require.NoError(t, e.user("factory.board-on", map[string]any{"board": b.ID}, &on))
	assert.Equal(t, 2, on.Board.Version)
	assert.Equal(t, 5, on.Board.OutsideWakeCap)
}

const backlogManifest = `{"id":"backlog","name":"Backlog","version":"0.1.0","protocol":1,"command":["echo"],"contributes":{"commands":[{"id":"backlog.get","title":"Get","hidden":true},{"id":"backlog.update","title":"Update","hidden":true}]},"echoResults":{"backlog.get":{"id":12,"title":"Fix the login page","description":"It fails on Safari.","note":"seen twice","attachments":[{"kind":"file","ref":"docs/login.md","path":"/repo/docs/login.md"}]},"backlog.update":{}}}`

func TestThreadSurvivesARestart(t *testing.T) {
	e := newEnv(t)
	b := e.newBoard(e.ws, "development")
	c := e.addCard(e.ws, b.ID, "keep the talk")
	require.NoError(t, e.user("factory.thread-post", map[string]any{"card": c.ID, "text": "Start with the tests."}, nil))

	require.NoError(t, e.h.Sup.Restart("factory"))
	testutil.WaitEvents(t, e.h.Bus, "factory.ready", func(events []bus.Event) bool { return len(events) > 1 })

	var thread struct {
		Entries []struct {
			By   string `json:"by"`
			Kind string `json:"kind"`
			Text string `json:"text"`
		} `json:"entries"`
	}
	require.NoError(t, e.agent("agt_7", "factory.thread", map[string]any{"card": c.ID}, &thread))
	require.Len(t, thread.Entries, 1)
	assert.Equal(t, "user:local", thread.Entries[0].By)
	assert.Equal(t, "Start with the tests.", thread.Entries[0].Text)
}

func TestBacklogTaskBecomesACardThatKeepsItsNumber(t *testing.T) {
	e := newEnv(t, backlogManifest)
	b := e.newBoard(e.ws, "development")

	var c struct {
		cardView
		Backlog     int             `json:"backlog"`
		Attachments []any           `json:"attachments"`
		Placed      backlogapi.Card `json:"placed"`
	}
	require.NoError(t, e.call("backlog", e.ws, "factory.card-from-backlog", "", false, map[string]any{"task": 12, "board": b.ID}, &c))

	assert.Equal(t, "Fix the login page", c.Title)
	assert.Equal(t, "It fails on Safari.\n\nNote on the task:\nseen twice\n\nFull task: #12 (`backlog_get 12`)", c.Text)
	assert.Equal(t, []any{map[string]any{"kind": "doc", "path": "/repo/docs/login.md", "title": "login.md"}}, c.Attachments)
	assert.Equal(t, "Analyst · the board is off", c.Placed.State)
	assert.Equal(t, "analyst", c.Step)
	assert.Equal(t, 12, c.Backlog)
	err := e.call("backlog", e.ws, "factory.card-from-backlog", "", false, map[string]any{"task": 12, "board": b.ID}, nil)
	assert.ErrorContains(t, err, "backlog task #12 is already card #1")
	assert.Error(t, e.agent("agt_7", "factory.card-from-backlog", map[string]any{"task": 12, "board": b.ID}, nil))
}

func echoingAgents(t *testing.T) string {
	raw, err := os.ReadFile("../agents/plugin.json")
	require.NoError(t, err)
	var agentsFile struct {
		Contributes struct {
			Commands []json.RawMessage `json:"commands"`
		} `json:"contributes"`
	}
	require.NoError(t, json.Unmarshal(raw, &agentsFile))
	manifest, err := json.Marshal(map[string]any{"id": "agents", "name": "Agents", "version": "0.1.0", "protocol": 1, "command": []string{"echo"}, "echoAll": true, "contributes": map[string]any{"commands": agentsFile.Contributes.Commands}})
	require.NoError(t, err)
	return string(manifest)
}

func (e env) kvRaw(key string) (json.RawMessage, bool) {
	raw, ok, err := e.h.KV.Get(e.t.Context(), "factory", key)
	require.NoError(e.t, err)
	return raw, ok
}

func TestRunningStepAndItsClaimSurviveAPluginRestart(t *testing.T) {
	e := newEnvWith(t, echoingAgents(t))
	b := e.newBoard(e.ws, "development")
	require.NoError(t, e.user("factory.agent-write", map[string]any{"name": "Ana", "roles": []string{"Analyst"}}, nil))
	c := e.addCard(e.ws, b.ID, "Keep running")
	require.NoError(t, e.user("factory.board-on", map[string]any{"board": b.ID}, nil))

	claimKey := "claim/" + e.ws + "/" + c.ID
	var before struct {
		Run     string `json:"run"`
		Started bool   `json:"started"`
	}
	testutil.Eventually(t, func() bool {
		raw, ok := e.kvRaw(claimKey)
		return ok && json.Unmarshal(raw, &before) == nil && before.Started
	}, 10*time.Second)

	require.NoError(t, e.h.Sup.Restart("factory"))
	testutil.WaitEvents(t, e.h.Bus, "factory.ready", func(events []bus.Event) bool { return len(events) > 1 })

	var after struct {
		Run   string `json:"run"`
		Tries int    `json:"tries"`
	}
	testutil.Never(t, func() bool {
		raw, ok := e.kvRaw(claimKey)
		return !ok || json.Unmarshal(raw, &after) != nil || after.Run != before.Run || after.Tries != 1
	}, time.Second)
	runRaw, ok := e.kvRaw("exec/local/" + e.ws + "/run/" + before.Run)
	require.True(t, ok)
	var run struct {
		Started bool `json:"started"`
		Ended   bool `json:"ended"`
	}
	require.NoError(t, json.Unmarshal(runRaw, &run))
	assert.True(t, run.Started)
	assert.False(t, run.Ended)
	var got cardReply
	require.NoError(t, e.agent("agt_7", "factory.card", map[string]any{"card": c.ID}, &got))
	assert.Equal(t, "working", got.Card.State)
}
