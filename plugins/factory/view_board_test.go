package main

import (
	"encoding/json"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/sdui"
)

func boardColumns(t *testing.T, page sdui.Node, board string) map[string]sdui.Node {
	t.Helper()
	out := map[string]sdui.Node{}
	for _, col := range nodeByID(t, page, board+"/board").Children {
		out[col.Props["kind"].(string)] = col
	}
	return out
}

func columnCards(t *testing.T, col sdui.Node) []sdui.BoardCard {
	t.Helper()
	raw, err := json.Marshal(col.Props["cards"])
	require.NoError(t, err)
	var cards []sdui.BoardCard
	require.NoError(t, json.Unmarshal(raw, &cards))
	return cards
}

func TestBoardPageShowsColumnsAndCounts(t *testing.T) {
	a := newTestApp(t)
	a.exec = newFakeExecutor()
	b := a.testBoard(t)
	a.waitAtGate(t, b)
	a.testCard(t, b, "analyst", stateAsksYou)
	a.testCard(t, b, "dev", stateQueued)
	a.testCard(t, b, "dev", stateWorking)

	cols := boardColumns(t, a.pageTree(t.Context(), testWS, boardPage(b.ID)), b.ID)

	rows, err := boardsCommand(a, t.Context(), userCmd(nil))
	require.NoError(t, err)
	needs := rows.([]boardsRow)[0].NeedsYou
	assert.Equal(t, 2, needs)
	assert.Equal(t, needs, cols["needsYou"].Props["count"])
	assert.Equal(t, 2, cols["inProgress"].Props["count"])
	assert.Contains(t, cols["inProgress"].Props["groups"], sdui.BoardGroup{ID: "dev", Title: "Developer", Count: 1, Queued: 1})
	assert.NotContains(t, cols, "archive")

	var row sdui.Item
	for _, it := range a.homeTree(testWS).Props["items"].([]sdui.Item) {
		if it.ID == boardPage(b.ID) {
			row = it
		}
	}
	assert.Equal(t, "2", row.Detail)
}

func TestNeedsYouCardCarriesItsFallback(t *testing.T) {
	a := newTestApp(t)
	a.exec = newFakeExecutor()
	b := a.testBoard(t)
	gated, _ := a.waitAtGate(t, b)
	asking := a.testCard(t, b, "analyst", stateAsksYou)

	cards := map[string]sdui.BoardCard{}
	for _, c := range columnCards(t, boardColumns(t, a.pageTree(t.Context(), testWS, boardPage(b.ID)), b.ID)["needsYou"]) {
		cards[c.ID] = c
	}

	require.NotNil(t, cards[gated.ID].Fallback)
	words, _ := a.cardWords(testWS, gated)
	assert.Contains(t, words.Badge, "Fable decides ")
	assert.Equal(t, sdui.BoardFallback{Who: words.Badge}, *cards[gated.ID].Fallback)
	assert.Equal(t, "Architect · waits for your approval", cards[gated.ID].State)
	assert.Equal(t, pageActivity(gatePage(b.ID, "architect", gated.ID)), cards[gated.ID].Activity)
	require.NotNil(t, cards[asking.ID].Fallback)
	assert.Equal(t, sdui.BoardFallback{Who: "Analyst asks you"}, *cards[asking.ID].Fallback)
}

func TestNeedsYouRowsNameTheActionAndTellAQuestionFromAnApproval(t *testing.T) {
	a := newTestApp(t)
	a.exec = newFakeExecutor()
	b := a.testBoard(t)
	_, err := a.store.mutateBoard(t.Context(), testWS, b.ID, func(b *Board) error { b.Title = "Shop"; return nil })
	require.NoError(t, err)
	gated, _ := a.waitAtGate(t, b)
	asking := a.testCard(t, b, "analyst", stateAsksYou)

	rows := map[string]sdui.Item{}
	for _, r := range a.needRows(testWS, a.needList(testWS)) {
		rows[r.ID] = r
	}

	ask, approve := rows[a.cardTarget(testWS, asking.ID)], rows[a.cardTarget(testWS, gated.ID)]
	assert.Equal(t, "Answer", ask.Detail)
	assert.Equal(t, labelApproveShort, approve.Detail)
	assert.NotEqual(t, ask.Icon, approve.Icon)
	assert.Equal(t, "Analyst asks you · Shop", ask.Caption)
	assert.Contains(t, approve.Caption, "Fable decides ")
	assert.True(t, strings.HasSuffix(approve.Caption, " · Shop"))
}

func TestMacNeedsYouPicksARowAndPreviewsItWhilePhoneOpensIt(t *testing.T) {
	a := newTestApp(t)
	a.exec = newFakeExecutor()
	a.ui = newScreenUI()
	b := a.testBoard(t)
	first := a.testCard(t, b, "analyst", stateAsksYou)
	second, _ := a.waitAtGate(t, b)
	pick := func(target string) {
		_, err := a.needsAct(t.Context(), pluginsdk.UIEvent{WorkspaceID: testWS, Action: actionPickNeed, Value: json.RawMessage(strconv.Quote(target))}, true)
		require.NoError(t, err)
	}

	mac := a.needsView(t.Context(), testWS, true)
	require.NotEmpty(t, findNodes(mac, func(n sdui.Node) bool { return n.Type == "split" }))
	assert.Contains(t, treeJSON(t, mac), needsOpenPrefix+a.cardTarget(testWS, first.ID))

	pick(a.cardTarget(testWS, second.ID))

	assert.Contains(t, treeJSON(t, a.needsView(t.Context(), testWS, true)), needsOpenPrefix+a.cardTarget(testWS, second.ID))
	phone := a.needsView(t.Context(), testWS, false)
	assert.Empty(t, findNodes(phone, func(n sdui.Node) bool { return n.Type == "split" }))
	assert.Equal(t, actionOpen, nodeByID(t, phone, pageNeeds+"/cards").Props["action"])
}

func TestAutomationCardShowsWhoBroughtIt(t *testing.T) {
	a := newTestApp(t)
	a.exec = newFakeExecutor()
	b := a.testBoard(t)
	_, err := a.store.addCard(t.Context(), testWS, Card{Board: b.ID, Title: "Nightly", Step: "analyst", State: stateQueued, Requester: userLocal, BroughtBy: "cron:job_1", From: "Nightly ideas"})
	require.NoError(t, err)

	cards := columnCards(t, boardColumns(t, a.pageTree(t.Context(), testWS, boardPage(b.ID)), b.ID)["inProgress"])

	require.Len(t, cards, 1)
	assert.Equal(t, "brought by cron · from Nightly ideas", cards[0].Note)
}

func TestBoardDrawsEmptyBacklogAndBlockedAsRailsAndABlockedCardAsAColumn(t *testing.T) {
	a := newTestApp(t)
	a.exec = newFakeExecutor()
	b := a.testBoard(t)
	rail := func() (backlog, blocked bool) {
		cols := boardColumns(t, a.pageTree(t.Context(), testWS, boardPage(b.ID)), b.ID)
		return cols["backlog"].Props["rail"] == true, cols["blocked"].Props["rail"] == true
	}

	backlog, blocked := rail()
	assert.True(t, backlog)
	assert.True(t, blocked)

	a.testCard(t, b, "dev", stateBlocked)
	_, blocked = rail()
	assert.False(t, blocked)
}
