package main

import (
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/pkg/sdui"
)

const agentOne Address = "agent:fa_1"

type journalEnv struct {
	a     *app
	board Board
	t0    time.Time
	n     int
}

func newJournalEnv(t *testing.T) *journalEnv {
	a := newTestApp(t)
	a.exec = newFakeExecutor()
	return &journalEnv{a: a, board: a.testBoard(t), t0: time.Date(2026, 12, 19, 9, 0, 0, 0, time.UTC)}
}

func (j *journalEnv) card(t *testing.T, title string) Card {
	c, err := j.a.store.addCard(t.Context(), testWS, Card{Board: j.board.ID, Title: title, Step: "dev", State: stateWorking, Requester: userLocal, BroughtBy: userLocal})
	require.NoError(t, err)
	return c
}

func (j *journalEnv) add(t *testing.T, c Card, e Entry) Entry {
	j.n++
	if e.At.IsZero() {
		e.At = j.t0.Add(time.Duration(j.n) * time.Minute)
	}
	if e.By == "" {
		e.By = userLocal
	}
	out, err := j.a.tl.append(t.Context(), testWS, c.ID, e)
	require.NoError(t, err)
	return out
}

func (j *journalEnv) lines(t *testing.T, id string) []sdui.Item {
	t.Helper()
	j.a.prepare(t.Context(), testWS, id)
	items := nodeByID(t, j.a.pageTree(t.Context(), testWS, id), kindJournal+":"+j.board.ID+"/lines").Props["items"].([]sdui.Item)
	var out []sdui.Item
	for _, it := range items {
		if it.Activity == "" && !it.Section {
			out = append(out, it)
		}
	}
	return out
}

func excerpts(items []sdui.Item) []string {
	out := make([]string, 0, len(items))
	for _, it := range items {
		out = append(out, it.Excerpt)
	}
	return out
}

func TestJournalNamesACardOncePerRun(t *testing.T) {
	j := newJournalEnv(t)
	one, two := j.card(t, "Add login"), j.card(t, "Починить выгрузку отчётов")
	j.add(t, two, Entry{Kind: entryVerdict, Step: "analyst", Text: verdictApprove, Why: "scope is clear"})
	j.add(t, one, Entry{Kind: entryMove, From: "dev", To: "qa"})
	j.add(t, one, Entry{Kind: entryMove, Back: true, From: "qa", To: "dev", Why: "tests fail"})
	id := journalPage(j.board.ID, journalFilter{})
	j.a.prepare(t.Context(), testWS, id)

	var got []string
	for _, it := range nodeByID(t, j.a.pageTree(t.Context(), testWS, id), id+"/lines").Props["items"].([]sdui.Item) {
		if !it.Section || it.Strong {
			got = append(got, strings.TrimSpace(it.Label+" "+strings.TrimPrefix(it.Detail, it.Lead)))
		}
	}

	assert.Equal(t, []string{
		"#1 Add login",
		"You · sent it back  · QA → Developer · tests fail",
		"You · moved it  · Developer → QA",
		"#2 Починить выгрузку отчётов",
		"You · approved  · at Analyst · scope is clear",
	}, got)
}

func TestJournalHidesPostsUntilF(t *testing.T) {
	e := newScreenEnv(t)
	b := e.board()
	c := e.card(b, "dev", "Add login", time.Now())
	for _, entry := range []Entry{{Kind: entryPost, By: userLocal, Text: "hello"}, {Kind: entryMark, By: userLocal, Step: "merge", Text: markLanded + "abc"}} {
		_, err := e.a.tl.append(t.Context(), testWS, c.ID, entry)
		require.NoError(t, err)
	}
	ask := Request{Card: c.ID, Step: "dev", Kind: requestQuestion, To: userLocal, Created: time.Now().Add(time.Second), Ask: "Which provider?"}
	_, _, err := e.a.store.mutateGate(t.Context(), testWS, c.ID, func(_ *Card, put func(Request) Request) error { put(ask); return nil })
	require.NoError(t, err)
	id := journalPage(b.ID, journalFilter{})
	e.show(id)

	tree, _ := e.ui.tree(viewSlot(id))
	page := treeJSON(t, tree)
	assert.NotContains(t, page, "hello")
	assert.Contains(t, page, "1 post hidden · F shows them")
	assert.Contains(t, page, "Which provider?")
	assert.Contains(t, page, "landed abc")
	assert.Contains(t, page, "F show posts")

	_, err = e.event(id, actionKey, "f")
	require.NoError(t, err)
	all := journalPage(b.ID, journalFilter{Kind: filterAll})
	assert.Equal(t, viewSlot(all), e.last())
	tree, _ = e.ui.tree(e.last())
	assert.Contains(t, treeJSON(t, tree), "hello")
	assert.Contains(t, treeJSON(t, tree), "F hide posts")
}

func TestJournalStartsAtTheLastAwaySpan(t *testing.T) {
	j := newJournalEnv(t)
	c := j.card(t, "Add login")
	j.add(t, c, Entry{Kind: entryMove, From: "analyst", To: "dev", At: time.Now().Add(-48 * time.Hour)})
	j.a.away(t, true)
	j.a.away(t, false)
	id := journalPage(j.board.ID, journalFilter{})
	assert.Len(t, j.lines(t, id), 1)

	j.add(t, c, Entry{Kind: entryMove, From: "dev", To: "qa", At: time.Now().Add(time.Minute)})

	got := j.lines(t, id)
	require.Len(t, got, 1)
	assert.Contains(t, got[0].Detail, "Developer → QA")
	assert.Contains(t, treeJSON(t, j.a.pageTree(t.Context(), testWS, id)), "Show earlier")
}

func TestJournalFiltersByAgentCardAndKind(t *testing.T) {
	j := newJournalEnv(t)
	one, two := j.card(t, "Add login"), j.card(t, "Fix export")
	j.add(t, one, Entry{Kind: entryPost, By: agentOne, Text: "by the agent"})
	j.add(t, one, Entry{Kind: entryMove, Back: true, From: "qa", To: "dev"})
	j.add(t, two, Entry{Kind: entryMove, From: "dev", To: "qa"})
	j.add(t, two, Entry{Kind: entryPost, Text: "by the user"})

	back := j.lines(t, journalPage(j.board.ID, journalFilter{Kind: "back"}))
	byAgent := j.lines(t, journalPage(j.board.ID, journalFilter{Agent: "fa_1", Kind: filterAll}))
	byUser := j.lines(t, journalPage(j.board.ID, journalFilter{Agent: "user", Kind: filterAll}))
	ofCard := j.lines(t, journalPage(j.board.ID, journalFilter{Card: two.ID, Kind: filterAll}))
	moves := j.lines(t, journalPage(j.board.ID, journalFilter{Kind: "move"}))

	require.Len(t, back, 1)
	assert.Contains(t, back[0].Label, "sent it back")
	require.Len(t, byAgent, 1)
	assert.Contains(t, byAgent[0].Excerpt, "by the agent")
	assert.Len(t, byUser, 3)
	assert.Len(t, ofCard, 2)
	assert.Len(t, moves, 2)
}

func TestJournalIndexSurvivesARestart(t *testing.T) {
	kv := newMemKV()
	first := newTestAppOn(t, kv, time.Now)
	first.exec = newFakeExecutor()
	j := &journalEnv{a: first, board: first.testBoard(t), t0: time.Now().Add(-time.Hour)}
	c := j.card(t, "Add login")
	for i := range 3 {
		j.add(t, c, Entry{Kind: entryPost, Text: "post " + strconv.Itoa(i)})
	}
	want := excerpts(j.lines(t, journalPage(j.board.ID, journalFilter{Kind: filterAll})))

	second := newTestAppOn(t, kv, time.Now)
	second.exec = newFakeExecutor()
	j.a = second

	assert.Equal(t, want, excerpts(j.lines(t, journalPage(j.board.ID, journalFilter{Kind: filterAll}))))
}

func TestJournalRebuildsAnEntryTheIndexMissed(t *testing.T) {
	kv := newMemKV()
	first := newTestAppOn(t, kv, time.Now)
	first.exec = newFakeExecutor()
	j := &journalEnv{a: first, board: first.testBoard(t), t0: time.Now().Add(-time.Hour)}
	c := j.card(t, "Add login")
	for i := range 3 {
		j.add(t, c, Entry{Kind: entryPost, Text: "post " + strconv.Itoa(i)})
	}
	refs := first.tl.journal(testWS, j.board.ID)
	require.Len(t, refs, 3)
	require.NoError(t, kv.StorageSet(t.Context(), tlbKey(testWS, j.board.ID, 0), refs[:2]))

	second := newTestAppOn(t, kv, time.Now)
	second.exec = newFakeExecutor()
	j.a = second
	got := j.lines(t, journalPage(j.board.ID, journalFilter{Kind: filterAll}))

	require.Len(t, got, 3)
	assert.Contains(t, got[0].Excerpt, "post 2")
	var stored []JournalRef
	ok, err := kv.StorageGet(t.Context(), tlbKey(testWS, j.board.ID, 0), &stored)
	require.NoError(t, err)
	require.True(t, ok)
	assert.Len(t, stored, 3)
}

func TestJournalShowEarlierReplacesThePage(t *testing.T) {
	j := newJournalEnv(t)
	c := j.card(t, "Add login")
	for i := range 230 {
		j.add(t, c, Entry{Kind: entryPost, Text: "post " + strconv.Itoa(i)})
	}
	first := journalPage(j.board.ID, journalFilter{Kind: filterAll})

	page := j.lines(t, first)
	require.Len(t, page, journalLines)
	assert.Contains(t, page[0].Excerpt, "post 229")
	assert.Contains(t, page[99].Excerpt, "post 130")

	earlier := journalPage(j.board.ID, journalFilter{Kind: filterAll, Before: 130})
	next := j.lines(t, earlier)
	require.Len(t, next, journalLines)
	assert.Contains(t, next[0].Excerpt, "post 129")
	assert.Contains(t, next[99].Excerpt, "post 30")

	last := j.lines(t, journalPage(j.board.ID, journalFilter{Kind: filterAll, Before: 30}))
	assert.Len(t, last, 30)
}

func TestJournalFilterChangeResetsTheOffset(t *testing.T) {
	e := newScreenEnv(t)
	b := e.board()
	id := journalPage(b.ID, journalFilter{Before: 100, Kind: "post"})

	out, err := e.phoneEvent(id, actionJournalAgent, "fa_1")

	require.NoError(t, err)
	assert.Equal(t, openPage(journalPage(b.ID, journalFilter{Agent: "fa_1", Kind: "post"})), out)
}

func TestJournalLineOpensTheCard(t *testing.T) {
	e := newScreenEnv(t)
	b := e.board()
	c := e.card(b, "dev", "Add login", time.Now())
	entry, err := e.a.tl.append(t.Context(), testWS, c.ID, Entry{Kind: entryPost, By: userLocal, Text: "hello"})
	require.NoError(t, err)

	out, err := e.phoneEvent(journalPage(b.ID, journalFilter{}), actionEntry, entry.ID)

	require.NoError(t, err)
	assert.Equal(t, openPage(cardPage(c.ID)), out)
}

func TestJournalHasNoComposer(t *testing.T) {
	j := newJournalEnv(t)
	c := j.card(t, "Add login")
	j.add(t, c, Entry{Kind: entryPost, Text: "hello"})
	id := journalPage(j.board.ID, journalFilter{})
	j.a.prepare(t.Context(), testWS, id)

	tree := j.a.pageTree(t.Context(), testWS, id)

	assert.Empty(t, findNodes(tree, func(n sdui.Node) bool { return n.Type == "textField" || n.Type == "composer" }))
}

func TestAPostKeepsTheLinesOfItsList(t *testing.T) {
	assert.Equal(t, "Plan:\n1. add the route\n2. add the test", excerptLines("Plan:\n\n1. add the route\n2. add  the test\n"))
	assert.Equal(t, "one two three", excerptLines("one\ntwo   three"))
}

func TestAMarkWithoutAStepHasNoLeadingDot(t *testing.T) {
	j := newJournalEnv(t)
	row := j.a.eventRow(testWS, j.board, Entry{Kind: entryMark, Text: markLanded + "9c1f2ab"})
	assert.Equal(t, "landed 9c1f2ab", row.Label)
}
