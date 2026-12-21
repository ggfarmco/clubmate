package main

import (
	"encoding/json"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	internalsdui "clubmate/internal/sdui"
	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/sdui"
)

func morningFixture(t *testing.T) *app {
	clk := newClock()
	a, _ := newMorningApp(t, clk)
	b := a.testBoard(t)
	a.away(t, true)
	started := clk.at
	a.settledByFallback(t, a.gateCard(t, b), started.Add(time.Hour))
	a.landedCard(t, b, "landed alone", started.Add(2*time.Hour))
	held := a.testCard(t, b, "qa", stateQueued)
	a.store.saveStoodLocked(t.Context(), testWS, stood{Card: held.ID, Runtime: runtimeClaude, From: started.Add(30 * time.Minute), To: started.Add(90 * time.Minute)})
	clk.at = started.Add(3 * time.Hour)
	a.away(t, false)
	a.waitAtGate(t, b)
	a.testCard(t, b, "dev", stateBlocked)
	return a
}

func morningGroups(t *testing.T, list sdui.Node) map[string][]string {
	t.Helper()
	out := map[string][]string{}
	for _, it := range list.Props["items"].([]sdui.Item) {
		if it.Section {
			continue
		}
		group, card, ok := strings.Cut(it.ID, "/")
		require.True(t, ok)
		if group+"/" == rowActionPrefix {
			continue
		}
		out[group] = append(out[group], card)
	}
	return out
}

func cardIDs(lines []CardLine) []string {
	var out []string
	for _, l := range lines {
		out = append(out, l.Card)
	}
	return out
}

func TestMorningPageGroupsMatchTheMorningList(t *testing.T) {
	a := morningFixture(t)
	m := a.morning(testWS)
	require.Len(t, m.LimitStood, 1)

	page := a.pageTree(t.Context(), testWS, pageMorning)

	require.NoError(t, internalsdui.Validate(page))
	want := map[string][]string{groupWaits: cardIDs(m.WaitsForYou), groupBroken: cardIDs(m.Broken), groupSettled: cardIDs(m.Settled), groupLanded: cardIDs(m.Landed)}
	for g, ids := range want {
		require.Len(t, ids, 1, g)
	}
	assert.Equal(t, want, morningGroups(t, nodeByID(t, page, pageMorning+"/cards")))
	assert.Len(t, findNodes(page, func(n sdui.Node) bool { return n.Props["text"] == limitLine(m.LimitStood[0]) }), 1)

	broken := morningPage(groupBroken)
	only := morningGroups(t, nodeByID(t, a.pageTree(t.Context(), testWS, broken), broken+"/cards"))
	assert.Equal(t, map[string][]string{groupBroken: want[groupBroken]}, only)
}

func TestMorningActionsSitUnderThePickedRow(t *testing.T) {
	a := morningFixture(t)
	a.ui = newScreenUI()
	m := a.morning(testWS)
	broken := m.Broken[0].Card
	_, err := a.morningAct(t.Context(), pluginsdk.UIEvent{WorkspaceID: testWS, Action: actionMorningRow, Value: json.RawMessage(strconv.Quote(groupBroken + "/" + broken))}, pageMorning, "", false)
	require.NoError(t, err)

	page := a.pageTree(t.Context(), testWS, pageMorning)

	var ids []string
	var waits, wont sdui.Item
	for _, it := range nodeByID(t, page, pageMorning+"/cards").Props["items"].([]sdui.Item) {
		ids = append(ids, it.ID)
		if it.ID == "act/wontDo" {
			wont = it
		}
		if strings.HasPrefix(it.ID, groupWaits+"/") {
			waits = it
		}
	}
	i := slices.Index(ids, groupBroken+"/"+broken)
	require.GreaterOrEqual(t, i, 0)
	assert.Equal(t, []string{"act/moreRounds", "act/byHand", "act/toAnalyst", "act/wontDo"}, ids[i+1:i+5])
	assert.Empty(t, findNodes(page, func(n sdui.Node) bool { return n.Type == "button" && n.ID != pageMorning+"/away" }))
	assert.Equal(t, labelApprove, waits.Badge)
	assert.Equal(t, "Archives the card", wont.Caption)
	assert.True(t, wont.Faint)
	assert.Empty(t, wont.Tone)
	assert.Contains(t, ids, "section/"+groupBroken)
}

func TestMorningKeyLineListsOnlyTheKeysOfItsGroup(t *testing.T) {
	a := morningFixture(t)

	decided := a.keyLine(testWS, morningPage(groupDecided))
	broken := a.keyLine(testWS, morningPage(groupBroken))

	assert.Contains(t, decided, "G give it back")
	assert.NotContains(t, decided, "⌥1")
	assert.Contains(t, broken, "⌥1")
	assert.NotContains(t, broken, "G give it back")
}

func TestAwayLineReadsAsBoardD(t *testing.T) {
	a := morningFixture(t)

	assert.Equal(t, "You were away 3 h; fallbacks settled 1 and 1 change landed; 1 waits for you, 1 blocked or out of rounds; 1 stood because of the limit.", awayLine(a.morning(testWS), false))
}

func TestSidebarCountsMatchTheMorningList(t *testing.T) {
	a := morningFixture(t)
	m := a.morning(testWS)
	require.Len(t, m.LimitStood, 1)

	rows := map[string]sdui.Item{}
	at := map[string]int{}
	for i, it := range a.homeTree(testWS).Props["items"].([]sdui.Item) {
		rows[it.ID], at[it.ID] = it, i
	}
	assert.Less(t, at[pageMorning], at["boards"], "the I'm away row is not a board")

	assert.Equal(t, strconv.Itoa(len(m.Broken)), rows[morningPage(groupBroken)].Detail)
	assert.Equal(t, strconv.Itoa(len(m.Settled)+len(m.Landed)), rows[morningPage(groupDecided)].Detail)
	assert.Equal(t, limitLine(m.LimitStood[0]), rows[limitRowPage].Label)
	assert.Equal(t, pageActivity(morningPage(groupBroken)), rows[morningPage(groupBroken)].Activity)
}

func TestMorningKeyActsOnThePickedCard(t *testing.T) {
	a := morningFixture(t)
	a.ui = newScreenUI()
	settled := a.morning(testWS).Settled[0].Card
	event := func(action string, value any) {
		raw, err := json.Marshal(value)
		require.NoError(t, err)
		_, err = a.morningAct(t.Context(), pluginsdk.UIEvent{WorkspaceID: testWS, Action: action, Value: raw}, pageMorning, "", false)
		require.NoError(t, err)
	}

	event(actionMorningRow, groupSettled+"/"+settled)
	event(actionKey, "m")

	m := a.morning(testWS)
	assert.Empty(t, m.Settled)
	assert.Len(t, m.Landed, 1)
}

func TestGateApplyMakesASkippedGateApply(t *testing.T) {
	a := newTestApp(t)
	a.exec = newFakeExecutor()
	b := a.testBoard(t)
	c, _, err := a.advance(t.Context(), testWS, a.gateCard(t, b).ID, "dev", architect, "")
	require.NoError(t, err)
	page := a.pageTree(t.Context(), testWS, cardPage(c.ID))
	nodeByID(t, page, cardPage(c.ID)+"/gateApply")
	args := gateApplyArgs{Card: c.ID, Step: "architect"}

	_, err = gateApplyCommand(a, t.Context(), agentCmd(args), args)
	require.ErrorIs(t, err, errUserOnlyGateApply)
	_, err = gateApplyCommand(a, t.Context(), userCmd(args), args)
	require.NoError(t, err)

	got, _ := a.store.card(testWS, c.ID)
	s, _ := stepOf(b, "architect")
	assert.True(t, gateApplies(*s.Gate, got))
	_, skipped := a.skippedGate(testWS, b, got)
	assert.False(t, skipped)
}
