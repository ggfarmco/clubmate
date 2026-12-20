package main

import (
	"strconv"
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
	e.At = j.t0.Add(time.Duration(j.n) * time.Minute)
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
		if it.Activity == "" {
			out = append(out, it)
		}
	}
	return out
}

func labels(items []sdui.Item) []string {
	out := make([]string, 0, len(items))
	for _, it := range items {
		out = append(out, it.Label)
	}
	return out
}

func TestJournalListsTheBoardsEntriesNewestFirst(t *testing.T) {
	j := newJournalEnv(t)
	one, two := j.card(t, "Add login"), j.card(t, "Fix export")
	j.add(t, one, Entry{Kind: entryPost, Text: "start with OAuth"})
	j.add(t, two, Entry{Kind: entryPost, By: agentOne, Text: "export is slow"})
	j.add(t, one, Entry{Kind: entryMove, Back: true, From: "qa", To: "dev", Why: "tests fail"})
	j.add(t, two, Entry{Kind: entryVerdict, Step: "analyst", Text: "approved", Why: "scope is clear"})
	j.add(t, one, Entry{Kind: entryRetro, Run: "fs_1", Text: "keep the tests small"})

	got := j.lines(t, journalPage(j.board.ID, journalFilter{}))

	require.Len(t, got, 5)
	assert.Contains(t, got[0].Label, "#1 Add login")
	assert.Contains(t, got[0].Label, "keep the tests small")
	assert.Equal(t, "transcript", got[0].Detail)
	assert.Contains(t, got[1].Label, "#2 Fix export")
	assert.Contains(t, got[1].Label, "approved")
	assert.Contains(t, got[1].Label, "scope is clear")
	assert.Contains(t, got[2].Label, "↺")
	assert.Contains(t, got[2].Label, "tests fail")
	assert.Contains(t, got[3].Label, "export is slow")
	assert.Contains(t, got[4].Label, "start with OAuth")
	assert.Equal(t, j.t0.Add(5*time.Minute).In(time.Local).Format(entryLayout), got[0].Caption)
}

func TestJournalFiltersByAgentCardAndKind(t *testing.T) {
	j := newJournalEnv(t)
	one, two := j.card(t, "Add login"), j.card(t, "Fix export")
	j.add(t, one, Entry{Kind: entryPost, By: agentOne, Text: "by the agent"})
	j.add(t, one, Entry{Kind: entryMove, Back: true, From: "qa", To: "dev"})
	j.add(t, two, Entry{Kind: entryMove, From: "dev", To: "qa"})
	j.add(t, two, Entry{Kind: entryPost, Text: "by the user"})

	back := j.lines(t, journalPage(j.board.ID, journalFilter{Kind: "back"}))
	byAgent := j.lines(t, journalPage(j.board.ID, journalFilter{Agent: "fa_1"}))
	byUser := j.lines(t, journalPage(j.board.ID, journalFilter{Agent: "user"}))
	ofCard := j.lines(t, journalPage(j.board.ID, journalFilter{Card: two.ID}))
	moves := j.lines(t, journalPage(j.board.ID, journalFilter{Kind: "move"}))

	require.Len(t, back, 1)
	assert.Contains(t, back[0].Label, "↺")
	require.Len(t, byAgent, 1)
	assert.Contains(t, byAgent[0].Label, "by the agent")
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
	want := labels(j.lines(t, journalPage(j.board.ID, journalFilter{})))

	second := newTestAppOn(t, kv, time.Now)
	second.exec = newFakeExecutor()
	j.a = second

	assert.Equal(t, want, labels(j.lines(t, journalPage(j.board.ID, journalFilter{}))))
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
	got := j.lines(t, journalPage(j.board.ID, journalFilter{}))

	require.Len(t, got, 3)
	assert.Contains(t, got[0].Label, "post 2")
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
	first := journalPage(j.board.ID, journalFilter{})

	page := j.lines(t, first)
	require.Len(t, page, journalLines)
	assert.Contains(t, page[0].Label, "post 229")
	assert.Contains(t, page[99].Label, "post 130")

	earlier := journalPage(j.board.ID, journalFilter{Before: 130})
	next := j.lines(t, earlier)
	require.Len(t, next, journalLines)
	assert.Contains(t, next[0].Label, "post 129")
	assert.Contains(t, next[99].Label, "post 30")

	last := j.lines(t, journalPage(j.board.ID, journalFilter{Before: 30}))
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
