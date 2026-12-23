package main_test

import (
	"encoding/json"
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/testutil"
)

const (
	echoed   = `{"id":%q,"name":"X","version":"0.1.0","protocol":1,"command":["echo"],"contributes":{"commands":[%s]},"echoResults":%s,"echoErrors":%s}`
	twoLive  = `{"factory.places":{"boards":[{"id":"fb_1","title":"One","before":"Analyst on","after":"· starts now"},{"id":"fb_2","title":"Two","before":"on","after":"· waits for you"}]}}`
	noneLive = `{"factory.places":{"boards":[]}}`
	atMain   = `{"agents.place":{"worktree":"/r","label":"main","agent":"claude","agentLabel":"Claude"}}`
	noFolder = `{"agents.place":{"worktree":"","label":"","blocked":"the workspace has no folders"}}`
)

type lookBoard struct{ ID, Title, Before, After string }

type lookRow struct {
	Kind, Label, Icon, Words, Worktree, Board string
	Blocked                                   bool
	Boards                                    []lookBoard
}

type lookReply struct {
	Rows   []lookRow
	Silent []string
}

func echo(id, results, errors string, commands ...string) string {
	defs := ""
	for i, c := range commands {
		if i > 0 {
			defs += ","
		}
		defs += fmt.Sprintf(`{"id":%q,"title":"X","hidden":true}`, c)
	}
	return fmt.Sprintf(echoed, id, defs, results, errors)
}

func factory(results, errors string) string {
	return echo("factory", results, errors, "factory.idea", "factory.places")
}

func agents(results, errors string) string {
	return echo("agents", results, errors, "agents.new", "agents.place")
}

func lookWith(t *testing.T, args map[string]any, plugins ...string) lookReply {
	t.Helper()
	ids := []string{"capture"}
	dirs := []string{testutil.BuildPluginDir(t, "clubmate/plugins/capture", "plugins/capture/plugin.json")}
	if len(plugins) > 0 {
		dirs = append(dirs, testutil.EchoPluginDirAs(t, plugins...))
	}
	for _, p := range plugins {
		var m struct{ ID string }
		require.NoError(t, json.Unmarshal([]byte(p), &m))
		ids = append(ids, m.ID)
	}
	h := testutil.NewPluginHarness(t, dirs...)
	ws, err := h.Svc.CreateWorkspace(t.Context(), "demo", []string{os.TempDir()})
	require.NoError(t, err)
	testutil.Eventually(t, func() bool {
		for _, id := range ids {
			if _, ok := h.Sup.Conn(id); !ok {
				return false
			}
		}
		return true
	}, 5*time.Second)
	var out lookReply
	require.NoError(t, h.Client(t).Call(t.Context(), "command.run", map[string]any{"id": "capture.look", "workspaceId": ws.ID, "args": args}, &out))
	return out
}

func TestLookRows(t *testing.T) {
	one := lookBoard{"fb_1", "One", "Analyst on", "· starts now"}
	two := lookBoard{"fb_2", "Two", "on", "· waits for you"}
	card := lookRow{Kind: "card", Label: "Send to board", Icon: "rectangle.split.3x1", Words: "Analyst on One · starts now", Board: "fb_1", Boards: []lookBoard{one, two}}
	second := card
	second.Board, second.Words = "fb_2", "on Two · waits for you"
	task := lookRow{Kind: "task", Label: "Add to backlog", Icon: "checklist", Words: "Waits in Todo"}
	session := lookRow{Kind: "session", Label: "Start agent", Icon: "play.fill", Words: "Claude in main · starts now", Worktree: "/r"}
	bare := lookRow{Kind: "session", Label: "Start agent", Icon: "play.fill"}
	blocked := bare
	blocked.Blocked, blocked.Words = true, "The workspace has no folders"
	backlog := echo("backlog", `{}`, `{}`, "backlog.add")

	for name, tc := range map[string]struct {
		args    map[string]any
		plugins []string
		want    lookReply
	}{
		"all three":              {nil, []string{factory(twoLive, `{}`), backlog, agents(atMain, `{}`)}, lookReply{[]lookRow{card, task, session}, []string{}}},
		"the board picked last":  {map[string]any{"board": "fb_2"}, []string{factory(twoLive, `{}`), backlog}, lookReply{[]lookRow{second, task}, []string{}}},
		"that board is off now":  {map[string]any{"board": "fb_9"}, []string{factory(twoLive, `{}`)}, lookReply{[]lookRow{card}, []string{}}},
		"no live board":          {nil, []string{factory(noneLive, `{}`), backlog}, lookReply{[]lookRow{task}, []string{}}},
		"only Agents runs":       {nil, []string{agents(noFolder, `{}`)}, lookReply{[]lookRow{blocked}, []string{}}},
		"two plugins are silent": {nil, []string{factory(`{}`, `{"factory.places":"boom"}`), backlog, agents(`{}`, `{"agents.place":"boom"}`)}, lookReply{[]lookRow{task, bare}, []string{"card", "session"}}},
	} {
		t.Run(name, func(t *testing.T) {
			assert.Equal(t, tc.want, lookWith(t, tc.args, tc.plugins...))
		})
	}
}
