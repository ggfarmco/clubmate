package main

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/testutil"
	"clubmate/pkg/cmdid"
	"clubmate/pkg/pluginsdk"
	"clubmate/plugins/internal/factoryapi"
)

func (e *pullEnv) places(board string) []factoryapi.Place {
	args := placesArgs{Board: board}
	out, err := placesCommand(e.a, e.t.Context(), userCmd(args), args)
	require.NoError(e.t, err)
	return out.(factoryapi.Places).Boards
}

func (e *pullEnv) analyst(name string) Agent {
	return e.agent(agentWriteArgs{Name: name, Roles: []string{"analyst"}})
}

func (e *pullEnv) thought(b Board) Card {
	args := ideaArgs{Text: "a thought", Board: b.ID}
	out, err := ideaCommand(e.a, e.t.Context(), userCmd(args), args)
	require.NoError(e.t, err)
	e.pull()
	return e.cardNow(out.(Card).ID)
}

func TestPlaceWordsComeTrueAtTheNextPass(t *testing.T) {
	back := time.Now().Add(time.Hour)
	limited := func(e *pullEnv) {
		e.fx.Set(func(f *fakeExecutor) { f.Caps[runtimeClaude] = CapacityState{LimitUntil: &back} })
	}
	state := func(name string) func(*pullEnv, Board) {
		return func(e *pullEnv, _ Board) {
			e.analyst("Ann")
			e.fx.Set(func(f *fakeExecutor) { f.Rts = []RuntimeInfo{{Name: runtimeClaude, State: name}} })
		}
	}
	for name, tc := range map[string]struct {
		set           func(e *pullEnv, b Board)
		before, after string
		state, waits  string
	}{
		"a free agent":      {func(e *pullEnv, _ Board) { e.analyst("Ann") }, "Analyst on", "· starts now", stateWorking, ""},
		"an agent installs": {state(runtimeInstall), "Analyst on", "· starts now", stateWorking, ""},
		"a fallback runs": {func(e *pullEnv, _ Board) {
			args := agentWriteArgs{Name: "Ann", Roles: []string{"analyst"}, Fallbacks: &[]string{"limit=model:codex/gpt-5.5"}}
			_, err := agentWriteCommand(e.a, e.t.Context(), userCmd(args), args)
			require.NoError(e.t, err)
			limited(e)
		}, "Analyst on", "· starts now", stateWorking, ""},
		"a card is ahead": {func(e *pullEnv, b Board) {
			e.analyst("Ann")
			e.card(b, "analyst", "ahead", time.Now().Add(-time.Hour))
		}, "Analyst on", "· starts when free", stateQueued, ""},
		"a limit": {func(e *pullEnv, _ Board) {
			e.analyst("Ann")
			limited(e)
		}, "Analyst on", "· waits: Claude is limited until " + back.Format(clockLayout), stateWaitsForLimit, ""},
		"a sign-in":        {state(runtimeSignIn), "Analyst on", "· waits for a sign-in to Claude", stateQueued, "waits for a sign-in to claude"},
		"no runtime":       {state(runtimeHard), "Analyst on", "· no agent can run it", stateBlocked, ""},
		"nobody":           {func(*pullEnv, Board) {}, "Analyst on", "· no agent can run it", stateQueued, ""},
		"the user does it": {func(e *pullEnv, b Board) { e.fill(b, "analyst", userLocal) }, "on", "· waits for you", stateAsksYou, ""},
	} {
		t.Run(name, func(t *testing.T) {
			e := newPullEnv(t)
			b := e.board()
			tc.set(e, b)

			assert.Equal(t, []factoryapi.Place{{ID: b.ID, Title: "Dev", Before: tc.before, After: tc.after}}, e.places(""))

			c := e.thought(b)
			assert.Equal(t, []string{tc.state, tc.waits}, []string{c.State, c.Waits})
		})
	}
}

func TestPlacesCountTheCardsOfEveryBoardThatSharesAnAgent(t *testing.T) {
	e := newPullEnv(t)
	first, second := e.board(), e.board()
	if e.a.store.boards(testWS)[0].ID != first.ID {
		first, second = second, first
	}
	e.agent(agentWriteArgs{Name: "Ann", Roles: []string{"analyst"}, CardsAtOnce: new(2)})
	e.card(first, "analyst", "on the first board", time.Now())
	e.card(second, "analyst", "on the second board", time.Now())

	places := e.places("")

	assert.Equal(t, []factoryapi.Place{
		{ID: first.ID, Title: "Dev", Before: "Analyst on", After: startsNow},
		{ID: second.ID, Title: "Dev", Before: "Analyst on", After: startsWhenFree},
	}, places)
	assert.Equal(t, places[1:], e.places(second.ID))
	assert.Empty(t, e.fx.Started())
	assert.Equal(t, stateQueued, e.thought(second).State)
	e.starts(2)
}

func TestPlacesListOnlyLiveBoardsAndDoNotWaitForTheRuntimes(t *testing.T) {
	e := newPullEnv(t)
	b := e.board()
	_, err := e.a.store.addBoard(t.Context(), testWS, developmentBoard())
	require.NoError(t, err)
	e.analyst("Ann")
	e.fx.Set(func(f *fakeExecutor) { f.RtsCold = true })

	assert.Equal(t, []factoryapi.Place{{ID: b.ID, Title: "Dev", Before: "Analyst on"}}, e.places(""))
}

func TestOnlyTheUserBringsAnIdeaAlsoFromThePhone(t *testing.T) {
	e := newPullEnv(t)
	b := e.board()
	args := ideaArgs{Text: "a thought", Board: b.ID}
	run := func(set func(*pluginsdk.CommandRun)) error {
		cmd := userCmd(args)
		set(&cmd)
		_, err := ideaCommand(e.a, t.Context(), cmd, args)
		return err
	}
	assert.NoError(t, run(func(c *pluginsdk.CommandRun) { c.Via = pluginsdk.ViaRemote }))
	assert.ErrorIs(t, run(func(c *pluginsdk.CommandRun) { c.Via, c.Agent = pluginsdk.ViaRemote, true }), errUserOnlyIdea)
	assert.ErrorIs(t, run(func(c *pluginsdk.CommandRun) { c.Caller = "agt_7" }), errUserOnlyIdea)
	assert.ErrorIs(t, run(func(c *pluginsdk.CommandRun) { c.Via = "voice" }), errUserOnlyIdea)
}

func TestRuntimesNowNeverWaitsForTheAgentsPlugin(t *testing.T) {
	h := newFakeAgentsHost()
	h.models = map[string]any{"agents": []map[string]any{{"agent": "claude", "state": "sign in"}}}
	e := newTestExecutor(t, h)

	infos, known := e.RuntimesNow(execWS, "")
	assert.False(t, known)
	assert.Empty(t, infos)

	testutil.Eventually(t, func() bool {
		infos, known = e.RuntimesNow(execWS, "")
		return known
	}, waitFor)
	assert.Equal(t, runtimeSignIn, runtimeInfo(infos, runtimeClaude).State)
	assert.Len(t, h.called(cmdid.AgentsModels), 1)
}
