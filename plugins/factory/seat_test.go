package main

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/sdui"
)

func TestFormOfOneViewerStaysThere(t *testing.T) {
	e := newScreenEnv(t)
	b := e.board()
	_, err := e.a.store.mutateBoard(t.Context(), testWS, b.ID, Editor{By: userLocal}, func(b *Board) error { b.Ends = endsPR; return nil })
	require.NoError(t, err)
	c, r := e.a.waitAtGate(t, b)
	e.followWithFinalGate(b)
	page := func(viewer, id string, gen int64) string {
		screen, err := e.a.pageScreen(t.Context(), pluginsdk.ScreenRequest{WorkspaceID: testWS, Route: routePage, Params: sdui.Params{pageParam: id}, Viewer: viewer, Gen: gen})
		require.NoError(t, err)
		raw, err := json.Marshal(screen.Tree)
		require.NoError(t, err)
		return string(raw)
	}
	press := func(viewer, id, node, action string) error {
		_, err := e.a.uiEvent(t.Context(), nil, pluginsdk.UIEvent{WorkspaceID: testWS, Route: routePage, Params: sdui.Params{pageParam: id}, NodeID: node, Action: action, Viewer: viewer})
		return err
	}
	card := cardPage(c.ID)
	form := card + "/form"

	page("iphone", card, 1)
	page("ipad", card, 1)
	require.NoError(t, press("ipad", card, card+"/move", actionMoveOpen))
	assert.Contains(t, page("ipad", card, 1), form)
	assert.NotContains(t, page("iphone", card, 1), form)
	assert.NotContains(t, page("", card, 1), form)

	page("ipad", card, 2)
	e.a.pageClosed(t.Context(), pluginsdk.ScreenRequest{WorkspaceID: testWS, Route: routePage, Params: sdui.Params{pageParam: card}, Viewer: "ipad", Gen: 1})
	assert.Equal(t, []string{card}, e.a.ui.pages(testWS).phonePages())
	assert.Contains(t, page("ipad", card, 2), form)

	require.NoError(t, press("iphone", card, gatePage(b.ID, "architect", c.ID)+"/approve/"+r.ID, actionApprove))
	moved, _ := e.a.store.card(testWS, c.ID)
	require.Equal(t, "merge", moved.Step)
	last, ok := e.a.waitingGate(testWS, moved)
	require.True(t, ok)

	gate := gatePage(b.ID, "merge", c.ID)
	page("ipad", gate, 1)
	_, err = e.a.store.mutateBoard(t.Context(), testWS, b.ID, Editor{By: userLocal}, func(b *Board) error { b.Ends = endsLand; return nil })
	require.NoError(t, err)
	page("iphone", gate, 1)
	require.ErrorIs(t, press("ipad", gate, gate+"/approve/"+last.ID, actionApprove), errEndsChanged)
}

func TestChoicesOfOneDeviceStayThere(t *testing.T) {
	e := newScreenEnv(t)
	a, b := e.board(), e.board()
	require.NoError(t, e.a.store.noteBoard(t.Context(), testWS, a.ID, func() bool { return true }))
	gen := int64(0)
	open := func(viewer, id string) sdui.Node {
		gen++
		screen, err := e.a.pageScreen(t.Context(), pluginsdk.ScreenRequest{WorkspaceID: testWS, Route: routePage, Params: sdui.Params{pageParam: id}, Viewer: viewer, Gen: gen})
		require.NoError(t, err)
		return screen.Tree
	}
	leave := func(viewer, id string) {
		e.a.pageClosed(t.Context(), pluginsdk.ScreenRequest{WorkspaceID: testWS, Route: routePage, Params: sdui.Params{pageParam: id}, Viewer: viewer, Gen: gen})
	}
	press := func(viewer, id, node, action string, value any) {
		raw, err := json.Marshal(value)
		require.NoError(t, err)
		_, err = e.a.uiEvent(t.Context(), nil, pluginsdk.UIEvent{WorkspaceID: testWS, Route: routePage, Params: sdui.Params{pageParam: id}, NodeID: node, Action: action, Value: raw, Viewer: viewer})
		require.NoError(t, err)
	}
	picked := func(tree sdui.Node, id string) any {
		found := findNodes(tree, func(n sdui.Node) bool { return n.ID == id })
		require.Len(t, found, 1)
		return found[0].Props["value"]
	}
	board := pageIdea + "/form/board"

	open("iphone", boardPage(a.ID))
	press("iphone", boardPage(a.ID), boardPage(a.ID)+"/new", actionNewCard, nil)
	open("iphone", pageIdea)
	leave("iphone", boardPage(a.ID))
	_, err := e.a.show(t.Context(), testWS, pageIdea, true)
	require.NoError(t, err)
	mac := func() sdui.Node { return e.a.readPage(t.Context(), testWS, pageIdea) }
	mac()
	open("ipad", pageIdea)
	press("ipad", pageIdea, board, actionIdeaBoard, b.ID)
	assert.Equal(t, b.ID, picked(open("ipad", pageIdea), board))
	assert.Equal(t, a.ID, picked(mac(), board))
	leave("iphone", pageIdea)
	assert.Equal(t, a.ID, picked(open("iphone", pageIdea), board))
	press("iphone", pageIdea, pageIdea+"/form/add", actionAdd, map[string]string{pageIdea + "/form/text": "Fix the lamp"})
	assert.Len(t, e.a.store.cards(testWS, a.ID), 1)
	leave("iphone", pageIdea)
	open("iphone", pageNeeds)
	assert.Equal(t, b.ID, picked(open("iphone", pageIdea), board))

	journal, spend := kindJournal+":"+a.ID+"?view="+viewHistory, spendPage(a.ID, "")
	press("ipad", journal, journal+"/period", actionJournalPeriod, periodAll)
	open("iphone", spend)
	require.NoError(t, e.a.setPeriod(t.Context(), testWS, periodWeek))
	press("iphone", spend, spend, actionKey, "p")
	assert.Equal(t, []string{periodAll, periodAll, periodWeek}, []string{e.a.at("ipad").period(testWS).id, e.a.at("iphone").period(testWS).id, e.a.period(testWS).id})
}

func TestDraftOfAPhoneSurvivesALostConnection(t *testing.T) {
	e := newScreenEnv(t)
	b := e.board()
	pass := func(d time.Duration) {
		e.a.ui.mu.Lock()
		defer e.a.ui.mu.Unlock()
		s := e.a.at("iphone").here(testWS)
		s.left = s.left.Add(-d)
	}
	gen := int64(0)
	open := func(id string) string {
		gen++
		screen, err := e.a.pageScreen(t.Context(), pluginsdk.ScreenRequest{WorkspaceID: testWS, Route: routePage, Params: sdui.Params{pageParam: id}, Viewer: "iphone", Gen: gen})
		require.NoError(t, err)
		raw, err := json.Marshal(screen.Tree)
		require.NoError(t, err)
		return string(raw)
	}
	leave := func(id string) {
		e.a.pageClosed(t.Context(), pluginsdk.ScreenRequest{WorkspaceID: testWS, Route: routePage, Params: sdui.Params{pageParam: id}, Viewer: "iphone", Gen: gen})
	}
	press := func(id, action string, value any) {
		raw, err := json.Marshal(value)
		require.NoError(t, err)
		_, err = e.a.uiEvent(t.Context(), nil, pluginsdk.UIEvent{WorkspaceID: testWS, Route: routePage, Params: sdui.Params{pageParam: id}, NodeID: id, Action: action, Value: raw, Viewer: "iphone"})
		require.NoError(t, err)
	}
	merge, rule, texts := mergeFormPage(b.ID), rulePage(b.ID), textsPage(b.ID, "developer")
	drafts := map[string]func(){
		merge:    func() { press(merge, actionChoose, choiceEndsPrefix+endsPR) },
		pageLink: func() { press(pageLink, actionLinkText, "half a link") },
		texts:    func() {},
	}
	for id, edit := range drafts {
		fresh := open(id)
		edit()
		draft := open(id)
		leave(id)
		pass(time.Minute)
		assert.Equal(t, draft, open(id), id)

		leave(id)
		open(pageNeeds)
		leave(pageNeeds)
		if id == texts {
			assert.NotEqual(t, draft, open(id))
			leave(id)
			continue
		}
		assert.Equal(t, fresh, open(id), id)
		edit()
		leave(id)
		pass(seatRest + time.Second)
		assert.Equal(t, fresh, open(id), id)
		edit()
		press(id, map[string]string{merge: actionCloseForm, pageLink: actionLinkClear}[id], "")
		leave(id)
		assert.NotEqual(t, draft, open(id), id)
		leave(id)
	}

	open(merge)
	press(merge, actionChoose, choiceEndsPrefix+endsPR)
	press(merge, actionChoose, choiceAddRule)
	leave(merge)
	open(rule)
	leave(rule)
	open(rule)
	assert.Equal(t, endsPR, e.a.at("iphone").form(testWS, rule).Merge.Now.Ends)
	press(rule, actionCloseForm, "")
	leave(rule)
	open(merge)
	assert.Equal(t, endsPR, e.a.at("iphone").form(testWS, merge).Merge.Now.Ends)

	leave(merge)

	idea := pageForm{Kind: pageIdea, Board: b.ID, Branch: branchPick{Value: "release"}}
	open(pageIdea)
	e.a.at("iphone").setForm(testWS, pageIdea, idea)
	leave(pageIdea)
	open(pageIdea)
	assert.Equal(t, idea, e.a.at("iphone").form(testWS, pageIdea))
	leave(pageIdea)
	pass(seatRest + time.Second)
	open(pageIdea)
	press(pageIdea, actionAdd, map[string]string{pageIdea + "/form/text": "Fix the lamp"})
	cards := e.a.store.cards(testWS, b.ID)
	require.Len(t, cards, 1)
	assert.Empty(t, cards[0].Base)
}
