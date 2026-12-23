package main

import (
	"strconv"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/sdui"
)

func (e *screenEnv) last() string {
	e.ui.mu.Lock()
	defer e.ui.mu.Unlock()
	if len(e.ui.focused) == 0 {
		return ""
	}
	return e.ui.focused[len(e.ui.focused)-1]
}

func (e *screenEnv) hist() []string {
	e.a.ui.mu.Lock()
	defer e.a.ui.mu.Unlock()
	return append([]string(nil), e.a.ui.pages(testWS).hist.pages...)
}

func (e *screenEnv) openFrom(from, target string) {
	e.t.Helper()
	_, err := e.event(from, actionOpen, target)
	require.NoError(e.t, err)
}

func backLabel(t *testing.T, e *screenEnv, id string) string {
	t.Helper()
	tree, ok := e.ui.tree(viewSlot(id))
	require.True(t, ok)
	back, ok := findNodes(tree, func(n sdui.Node) bool { return n.Type == "header" })[0].Props["back"].(sdui.HeaderBack)
	require.True(t, ok)
	assert.Equal(t, id+backSuffix, back.ID)
	return back.Label
}

func TestBackFollowsTheHistory(t *testing.T) {
	e := newScreenEnv(t)
	b := e.board()
	c, _ := e.a.waitAtGate(t, b)
	gate, card := gatePage(b.ID, "architect", c.ID), cardPage(c.ID)
	e.show(pageNeeds)

	e.openFrom(pageNeeds, gate)
	e.openFrom(gate, card)
	assert.Equal(t, "Architect gate", backLabel(t, e, card))
	_, err := e.event(card, actionBack, nil)
	require.NoError(t, err)
	assert.Equal(t, viewSlot(gate), e.last())
	assert.Equal(t, "Needs you", backLabel(t, e, gate))
	_, err = e.event(gate, actionKey, "esc")
	require.NoError(t, err)

	assert.Equal(t, viewSlot(pageNeeds), e.last())
	assert.Equal(t, []string{pageNeeds}, e.hist())
}

func TestBackSkipsADeletedCard(t *testing.T) {
	e := newScreenEnv(t)
	b := e.board()
	c := e.card(b, "dev", "Real", time.Now())
	e.show(boardPage(b.ID))
	e.a.ui.mu.Lock()
	e.a.ui.pages(testWS).hist.pages = []string{boardPage(b.ID), cardPage("fc_0000000000000000"), cardPage(c.ID)}
	e.a.ui.mu.Unlock()

	target, name := e.a.back(testWS, cardPage(c.ID))

	assert.Equal(t, boardPage(b.ID), target)
	assert.Equal(t, b.Title, name)
}

func TestBoardViewsReplaceThePage(t *testing.T) {
	e := newScreenEnv(t)
	b := e.board()
	e.show(boardPage(b.ID))

	_, err := e.event(boardPage(b.ID), actionView, kindTeam+":"+b.ID)
	require.NoError(t, err)
	_, err = e.event(kindTeam+":"+b.ID, actionKey, "shift+j")
	require.NoError(t, err)

	assert.Equal(t, []string{kindJournal + ":" + b.ID}, e.hist())
	assert.Equal(t, viewSlot(kindJournal+":"+b.ID), e.last())
	_, err = e.event(kindJournal+":"+b.ID, actionKey, "esc")
	require.NoError(t, err)
	assert.Equal(t, viewSlot(boardPage(b.ID)), e.last())
	views := findNodes(e.a.pageTree(t.Context(), testWS, kindTeam+":"+b.ID), func(n sdui.Node) bool { return n.ID == boardPage(b.ID)+"/views" })
	require.Len(t, views, 1)
	assert.Equal(t, kindTeam+":"+b.ID, views[0].Props["selected"])
}

func TestRevealedCardGoesBackToItsBoardOrNeedsYou(t *testing.T) {
	e := newScreenEnv(t)
	b := e.board()
	waiting, _ := e.a.waitAtGate(t, b)
	working := e.card(b, "dev", "Busy", time.Now())
	reveal := func(card string) {
		args := revealArgs{Card: card}
		_, err := revealCommand(e.a, t.Context(), userCmd(args), args)
		require.NoError(t, err)
	}

	reveal(working.ID)
	_, name := e.a.back(testWS, cardPage(working.ID))
	assert.Equal(t, b.Title, name)
	reveal(waiting.ID)
	_, name = e.a.back(testWS, cardPage(waiting.ID))
	assert.Equal(t, "Needs you", name)
}

func TestSidebarMarksTheBoardOnItsViewsAndCards(t *testing.T) {
	e := newScreenEnv(t)
	b := e.board()
	c := e.card(b, "dev", "Busy", time.Now())
	e.show(journalPage(b.ID, journalFilter{Kind: filterAll}))
	assert.Equal(t, boardPage(b.ID), e.a.sidebarMark(testWS))

	e.show(boardPage(b.ID))
	e.openFrom(boardPage(b.ID), cardPage(c.ID))
	assert.Equal(t, boardPage(b.ID), e.a.sidebarMark(testWS))

	e.show(pageNeeds)
	e.openFrom(pageNeeds, cardPage(c.ID))
	assert.Equal(t, pageNeeds, e.a.sidebarMark(testWS))
	assert.Equal(t, pageNeeds, e.a.homeTree(testWS).Props["marked"])
}

func TestPhonePageLeavesTheMacHistoryAlone(t *testing.T) {
	e := newScreenEnv(t)
	b := e.board()
	c := e.card(b, "dev", "Busy", time.Now())
	e.show(pageNeeds)

	res, err := e.phoneEvent(boardPage(b.ID), actionOpen, cardPage(c.ID))
	require.NoError(t, err)
	_, err = e.phoneEvent(kindTeam+":"+b.ID, actionView, boardPage(b.ID))
	require.NoError(t, err)

	assert.Equal(t, openPage(cardPage(c.ID)), res)
	assert.Equal(t, []string{pageNeeds}, e.hist())
	assert.Equal(t, pageNeeds, e.a.sidebarMark(testWS))
	assert.Empty(t, e.ui.focused)
	phone, err := e.a.pageScreen(t.Context(), pluginsdkScreen(cardPage(c.ID)))
	require.NoError(t, err)
	assert.Empty(t, findNodes(phone.Tree, func(n sdui.Node) bool { return n.Props["back"] != nil }))
}

func TestGateActionRefusesACardThatLeft(t *testing.T) {
	e := newScreenEnv(t)
	b := e.board()
	e.a.waitAtGate(t, b)
	e.a.waitAtGate(t, b)
	queue := e.a.gateCards(testWS, b, "architect")
	left, stays := queue[0], queue[1]
	named := gatePage(b.ID, "architect", left.ID)
	bare := gatePage(b.ID, "architect", "")
	e.a.pageTree(t.Context(), testWS, named)
	e.a.pageTree(t.Context(), testWS, bare)
	_, err := e.a.answer(t, left.ID, verdictApprove, "", "")
	require.NoError(t, err)

	_, err = e.event(named, actionApprove, nil)
	assert.EqualError(t, err, "this card left the gate")
	_, err = e.event(named, actionKey, "a")
	assert.EqualError(t, err, "this card left the gate")
	_, err = e.event(bare, actionKey, "a")
	assert.EqualError(t, err, "this card left the gate")
	assert.Contains(t, treeJSON(t, e.a.pageTree(t.Context(), testWS, bare)), "left this gate")
	_, err = e.event(bare, actionApprove, nil)
	assert.EqualError(t, err, "this card left the gate")

	assert.Equal(t, stateWaitsForApproval, e.cardNow(stays.ID).State)

	e.a.openAnew(testWS, bare)
	assert.Contains(t, treeJSON(t, e.a.pageTree(t.Context(), testWS, bare)), "Approve #"+strconv.Itoa(stays.Number))
}

func TestGatePageOfACardThatLeftOffersOnlyTheQueue(t *testing.T) {
	e := newScreenEnv(t)
	b := e.board()
	left, _ := e.a.waitAtGate(t, b)
	e.a.waitAtGate(t, b)
	stays := e.a.gateCards(testWS, b, "architect")[1]
	_, err := e.a.answer(t, left.ID, verdictApprove, "", "")
	require.NoError(t, err)

	page := e.a.pageTree(t.Context(), testWS, gatePage(b.ID, "architect", left.ID))

	assert.Contains(t, treeJSON(t, page), "left this gate · now at Developer")
	_, ref := pageOf(gatePage(b.ID, "architect", left.ID))
	assert.Equal(t, "↩ open a card of the queue · Esc back", e.a.gateLine(testWS, ref))
	assert.Empty(t, findNodes(page, func(n sdui.Node) bool { return n.Type == "button" }))
	assert.Contains(t, treeJSON(t, page), cardTitle(stays))
}

func TestLateScreenEventOfAnEarlierPageKeepsTheHistory(t *testing.T) {
	e := newScreenEnv(t)
	b := e.board()
	first := e.card(b, "dev", "First", time.Now())
	second := e.card(b, "dev", "Second", time.Now())
	e.show(boardPage(b.ID))
	e.openFrom(boardPage(b.ID), cardPage(first.ID))
	e.openFrom(cardPage(first.ID), cardPage(second.ID))

	e.show(cardPage(first.ID))
	e.show(cardPage(second.ID))

	target, _ := e.a.back(testWS, cardPage(second.ID))
	assert.Equal(t, cardPage(first.ID), target)
}

func pluginsdkScreen(id string) pluginsdk.ScreenRequest {
	return pluginsdk.ScreenRequest{WorkspaceID: testWS, Route: routePage, Params: sdui.Params{pageParam: id}}
}

func TestPhoneViewSwitchReplacesThePage(t *testing.T) {
	e := newScreenEnv(t)
	b := e.board()
	res, err := e.phoneEvent(boardPage(b.ID), actionView, kindTeam+":"+b.ID)
	require.NoError(t, err)
	assert.Equal(t, replacePage(kindTeam+":"+b.ID), res)
}
