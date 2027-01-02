package main

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	internalsdui "clubmate/internal/sdui"
	"clubmate/internal/testutil"
	"clubmate/pkg/cmdid"
	"clubmate/pkg/contract"
	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/sdui"
	"clubmate/plugins/internal/agentsapi"
)

// drawn gives a page as this person gets it, in one text. A page that a client would refuse fails the test.
func (e *pullEnv) drawn(who *contract.Member, screen pluginsdk.ScreenFunc, route, card string) (string, sdui.Screen) {
	e.t.Helper()
	ctx, r := e.t.Context(), pluginsdk.ScreenRequest{WorkspaceID: testWS, Route: route, Params: sdui.Params{paramCard: card}}
	if who != nil {
		ctx, r.Person = e.as(*who), who.ID
	}
	s, err := screen(ctx, r)
	require.NoError(e.t, err)
	_, err = internalsdui.CompileScreen(s, nil, nil)
	require.NoError(e.t, err)
	raw, err := json.Marshal(s.Tree)
	require.NoError(e.t, err)
	return string(raw), s
}

func TestAReaderOfAnEpicSeesNoMoneyNoBranchAndNoOtherBoard(t *testing.T) {
	e := newPullEnv(t)
	b := e.board()
	epic := e.epic(b, landsBranch, line("a"), acceptLine)
	e.made(epic, 2)
	epic = e.get(epic.ID)
	from := time.Now()
	got := agentsapi.Spend{Sessions: []agentsapi.SpendSession{{Session: "agt_a", Card: epic.ID, Step: "analyst", Agent: "claude", Reports: true, CreatedAt: from, Closed: true, Rev: 1, Pieces: []agentsapi.SpendPiece{{From: from, At: from.Add(time.Minute), USD: 4}}}}}
	require.NoError(t, e.a.store.saveSpend(t.Context(), testWS, got, func(string) map[string]Address { return nil }))
	e.epic(e.titled("Hidden"), landsEach)

	secret := []string{"$", epic.Epic.Branch, "feat/x"}
	page, _ := e.drawn(nil, e.a.epicScreen, screenEpic, epic.ID)
	list, _ := e.drawn(nil, e.a.epicsScreen, screenEpics, "")
	for _, s := range secret {
		assert.Contains(t, page, s)
	}
	assert.Contains(t, list, "Hidden")

	people := fakePeople{}
	e.a.folks = people
	reader := people.add("prs_reader", contract.Boards{Of: map[string][]string{b.ID: {contract.RightBoardWatch}}})
	page, _ = e.drawn(&reader, e.a.epicScreen, screenEpic, epic.ID)
	list, _ = e.drawn(&reader, e.a.epicsScreen, screenEpics, "")
	for _, s := range append(secret, labelAddCard) {
		assert.NotContains(t, page, s)
	}
	assert.Contains(t, page, "0 of 2 cards done")
	assert.NotContains(t, list, "Hidden")

	// The lines that Factory writes name branches and commits. Only who may read the work gets them.
	one := e.a.store.membersOf(testWS, epic.ID)[0]
	late := e.card(b, "analyst", "Late", e.a.now())
	_, err := e.waitOn("", cardWaitArgs{Card: late.ID, On: []string{one.ID}})
	require.NoError(t, err)
	e.end(one, stateDone)
	e.a.poke(testWS)
	testutil.Eventually(t, func() bool { return e.get(late.ID).After[0].End != "" && e.a.tl.count(testWS, late.ID) > 1 }, waitFor)
	commit := e.get(one.ID).Landing.Commit
	require.NotEmpty(t, commit)
	lines := func(who *contract.Member, card string) string {
		page, _ := e.drawn(who, func(ctx context.Context, r pluginsdk.ScreenRequest) (sdui.Screen, error) {
			r.Params[paramView] = kindTimeline
			return e.a.cardScreen(ctx, r)
		}, screenCard, card)
		ctx, cmd := t.Context(), userCmd(cardArgs{Card: card})
		if who != nil {
			ctx = e.as(*who)
			cmd.By, _ = pluginsdk.SubjectFrom(ctx)
		}
		cmd.ID = cmdid.FactoryCard
		out, err := e.a.answer(ctx, nil, cmd)
		require.NoError(t, err)
		raw, err := json.Marshal(out)
		require.NoError(t, err)
		return page + string(raw)
	}
	assert.Contains(t, lines(nil, epic.ID), "made the branch "+epic.Epic.Branch)
	assert.Contains(t, lines(nil, late.ID), short(commit))
	assert.Contains(t, lines(&reader, epic.ID), "made the shared branch")
	assert.Contains(t, lines(&reader, late.ID), "in another branch than the one where this card merges")
	for _, s := range []string{epic.Epic.Branch, "feat/x", short(commit)} {
		assert.NotContains(t, lines(&reader, epic.ID), s)
		assert.NotContains(t, lines(&reader, late.ID), s)
	}
}
