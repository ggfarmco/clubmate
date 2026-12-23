package main_test

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/bus"
	"clubmate/internal/testutil"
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

	texts := []string{"first", "second"}
	for i := range 40 {
		text := fmt.Sprintf("%02d", i) + strings.Repeat("ж", 3998)
		texts = append(texts, text)
		require.NoError(t, e.call("", e.ws, "factory.thread-post", "", false, map[string]any{"card": c.ID, "text": text}, nil))
	}
	require.NoError(t, e.agent("agt_7", "factory.card", map[string]any{"card": c.ID}, &before))

	require.NoError(t, e.h.Sup.Restart("factory"))
	testutil.WaitEvents(t, e.h.Bus, "factory.ready", func(events []bus.Event) bool { return len(events) > 1 })

	var after cardReply
	require.NoError(t, e.agent("agt_7", "factory.card", map[string]any{"card": c.ID}, &after))
	assert.Equal(t, before, after)
	var got []string
	for _, entry := range after.Timeline {
		got = append(got, entry.Text)
	}
	assert.Equal(t, texts, got)

	var fetched boardView
	require.NoError(t, e.agent("agt_7", "factory.board", map[string]any{"board": b.ID}, &fetched))
	assert.Equal(t, b, fetched)
}
