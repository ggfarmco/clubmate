package main_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/testutil"
	"clubmate/pkg/contract"
	"clubmate/pkg/sdui"
)

// Two clients look at two boards with two periods and two unfinished ideas. Nothing that one does moves the other, and a repeated idea is one card.
func TestTwoClientsKeepTheirOwnFactoryPages(t *testing.T) {
	f := newFlow(t)
	board := func(title string) string {
		var b boardView
		require.NoError(t, f.user("factory.board-new", map[string]any{"template": "development", "title": title, "repo": f.repo}, &b))
		require.NoError(t, f.user("factory.card-add", map[string]any{"board": b.ID, "title": "Card of " + title, "text": "Do it."}, nil))
		return b.ID
	}
	one, two := board("Alpha"), board("Beta")
	mac, phone := f.h.ScreenClient(t), f.h.ScreenClient(t)
	mac.Env = sdui.Env{Idiom: "desktop", Width: "regular", Input: "pointer"}
	open := func(c *testutil.ScreenClient, route string, params sdui.Params) *testutil.OpenScreen {
		s, err := c.Open(t.Context(), f.ws, route, params)
		require.NoError(t, err)
		return s
	}
	act := func(c *testutil.ScreenClient, s *testutil.OpenScreen, node, action, request string, value any) contract.ScreenActed {
		raw, err := json.Marshal(value)
		require.NoError(t, err)
		var got contract.ScreenActed
		require.NoError(t, c.Call(t.Context(), "ui.act", contract.ScreenAct{Workspace: f.ws, Route: s.Asked.Route, Params: s.Asked.Params, Node: node, Action: action, Value: raw, RequestID: request}, &got))
		require.True(t, got.OK, "%+v", got)
		return got
	}

	left, right := open(mac, "factory.board", sdui.Params{"board": one}), open(phone, "factory.board", sdui.Params{"board": two})
	assert.Contains(t, string(left.Tree()), "Card of Alpha")
	assert.NotContains(t, string(left.Tree()), "Card of Beta")
	assert.Contains(t, string(right.Tree()), "Card of Beta")

	history := open(mac, "factory.history", sdui.Params{"board": one})
	other := open(phone, "factory.history", sdui.Params{"board": two})
	was := string(other.Tree())
	period := act(mac, history, "journal:"+one+"/keys", "key", "rq_period", "p")
	require.Equal(t, sdui.Params{"board": one, "period": "all"}, period.Nav.Replace.Params)
	assert.Contains(t, string(open(mac, "factory.history", period.Nav.Replace.Params).Tree()), "all time")
	assert.Equal(t, was, string(open(phone, "factory.history", sdui.Params{"board": two}).Tree()))

	first, second := open(mac, "factory.idea", sdui.Params{"board": one}), open(phone, "factory.idea", sdui.Params{"board": two})
	made := act(mac, first, "idea/add", "add", "rq_idea", map[string]string{"text": "Fix the lamp", "board": one})
	again := act(mac, first, "idea/add", "add", "rq_idea", map[string]string{"text": "Fix the lamp", "board": one})
	require.Equal(t, "factory.card", made.Nav.Replace.Route)
	assert.Equal(t, made.Nav, again.Nav)
	act(phone, second, "idea/add", "add", "rq_idea2", map[string]string{"text": "Paint the wall", "board": two})
	testutil.Eventually(t, func() bool { return countOf(left, "Fix the lamp") == 1 && countOf(right, "Paint the wall") == 1 }, flowWait)
	assert.Zero(t, countOf(left, "Paint the wall"))
	left.SameAsNew(t)
}

// countOf counts the tiles of the board that have this title.
func countOf(s *testutil.OpenScreen, title string) int {
	n := 0
	var walk func(v any)
	walk = func(v any) {
		switch v := v.(type) {
		case map[string]any:
			if v["title"] == title {
				n++
			}
			for _, child := range v {
				walk(child)
			}
		case []any:
			for _, child := range v {
				walk(child)
			}
		}
	}
	var tree any
	_ = json.Unmarshal(s.Tree(), &tree)
	walk(tree)
	return n
}

func TestTwoCardClientsPostToTheirOwnRoute(t *testing.T) {
	f := newFlow(t)
	var board boardView
	require.NoError(t, f.user("factory.board-new", map[string]any{"template": "development", "title": "Cards", "repo": f.repo}, &board))
	open := func(client *testutil.ScreenClient, title string) *testutil.OpenScreen {
		var c cardView
		require.NoError(t, f.user("factory.card-add", map[string]any{"board": board.ID, "title": title}, &c))
		sc, err := client.Open(t.Context(), f.ws, "factory.card", sdui.Params{"card": c.ID, "view": "details"})
		require.NoError(t, err)
		require.Contains(t, string(sc.Tree()), c.ID)
		return sc
	}
	mac, phone := f.h.ScreenClient(t), f.h.ScreenClient(t)
	mac.Env = sdui.Env{Idiom: "desktop", Width: "regular", Input: "pointer"}
	a, b := open(mac, "First card"), open(phone, "Second card")
	post := func(client *testutil.ScreenClient, page *testutil.OpenScreen, prefix, request, word string) {
		id := prefix + "details:" + page.Asked.Params["card"] + "/post"
		raw, err := json.Marshal(map[string]string{id + "/text": word})
		require.NoError(t, err)
		act := contract.ScreenAct{Workspace: f.ws, Route: "factory.card", Params: page.Asked.Params, Node: id + "/send", Action: "post", RequestID: request, Value: raw}
		for range 2 {
			var reply contract.ScreenActed
			require.NoError(t, client.Call(t.Context(), "ui.act", act, &reply))
			require.True(t, reply.OK, "%+v", reply)
		}
		entries := f.cardReply(page.Asked.Params["card"]).Timeline
		count := 0
		for _, entry := range entries {
			if entry.Text == word {
				count++
			}
		}
		require.Equal(t, 1, count)
	}
	post(mac, a, "", "rq_first_card", "A blue bicycle")
	post(phone, b, "touch/", "rq_second_card", "A red chair")
	testutil.Eventually(t, func() bool {
		return strings.Contains(string(a.Tree()), "A blue bicycle") && strings.Contains(string(b.Tree()), "A red chair")
	}, flowWait)
	assert.NotContains(t, string(a.Tree()), "A red chair")
	assert.NotContains(t, string(b.Tree()), "A blue bicycle")
}
