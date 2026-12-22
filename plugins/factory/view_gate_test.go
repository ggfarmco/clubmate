package main

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/pkg/cmdid"
	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/sdui"
	"clubmate/plugins/internal/gitrepo"
)

func TestGateFormsSendTheGateCommands(t *testing.T) {
	e := newScreenEnv(t)
	b := e.board()
	asked, _ := e.a.waitAtGate(t, b)
	sent, _ := e.a.waitAtGate(t, b)
	approved, _ := e.a.waitAtGate(t, b)
	page := func(c Card) string { return gatePage(b.ID, "architect", c.ID) }
	notes := func(c Card, text string) map[string]string { return map[string]string{page(c) + "/form/notes": text} }
	do := func(c Card, action string, value any) {
		t.Helper()
		_, err := e.event(page(c), action, value)
		require.NoError(t, err)
	}

	do(asked, actionKey, "q")
	assert.NotEmpty(t, findNodes(e.a.pageTree(t.Context(), testWS, page(asked)), func(n sdui.Node) bool { return n.ID == page(asked)+"/form" }))
	do(asked, actionAsk, notes(asked, "Why a new table?"))
	r, ok := e.a.openGateOf(testWS, e.cardNow(asked.ID))
	require.True(t, ok)
	assert.True(t, r.Paused)
	do(asked, actionRevise, notes(asked, "Keep one table"))
	assert.Equal(t, stateQueued, e.cardNow(asked.ID).State)

	do(sent, actionBackOpen, nil)
	do(sent, actionBackStep, "analyst")
	do(sent, actionSendBack, notes(sent, "Needs a clearer goal"))
	assert.Equal(t, "analyst", e.cardNow(sent.ID).Step)

	do(approved, actionKey, "a")
	assert.Equal(t, "dev", e.cardNow(approved.ID).Step)

	var posts []string
	for _, entry := range e.a.tl.list(testWS, asked.ID, 0, 50) {
		if entry.Kind == entryPost {
			posts = append(posts, entry.Text)
		}
	}
	assert.Equal(t, []string{"Why a new table?"}, posts)
}

func TestNeedsYouRowOpensTheGateOnThePhone(t *testing.T) {
	e := newScreenEnv(t)
	b := e.board()
	c, _ := e.a.waitAtGate(t, b)
	gate := gatePage(b.ID, "architect", c.ID)

	items, _ := e.a.homeTree(testWS).Props["items"].([]sdui.Item)
	ids := make([]string, 0, len(items))
	for _, it := range items {
		ids = append(ids, it.ID)
	}
	res, err := e.phoneEvent(pageNeeds, actionOpen, gate)

	require.NoError(t, err)
	assert.Contains(t, ids, gate)
	assert.NotContains(t, ids, cardPage(c.ID))
	assert.Equal(t, openPage(gate), res)
}

func TestGatePageKeepsTheDecisionLeftAndTheQueueRight(t *testing.T) {
	e := newScreenEnv(t)
	b := e.board()
	e.a.waitAtGate(t, b)
	e.a.waitAtGate(t, b)
	queue := e.a.gateCards(testWS, b, "architect")

	page := e.a.pageTreeFor(t.Context(), testWS, gatePage(b.ID, "architect", queue[0].ID), true)

	split := findNodes(page, func(n sdui.Node) bool { return n.Type == "split" })
	require.Len(t, split, 1)
	require.Len(t, split[0].Children, 2)
	left, right := treeJSON(t, split[0].Children[0]), treeJSON(t, split[0].Children[1])
	assert.Contains(t, left, "Approve #"+strconv.Itoa(queue[0].Number))
	words, _ := e.a.cardWords(testWS, queue[0])
	assert.Contains(t, left, words.Line)
	assert.Contains(t, words.Line, "Fable approves the card or sends it back.")
	assert.NotContains(t, left, cardTitle(queue[1]))
	assert.Contains(t, right, cardTitle(queue[1]))
	assert.Contains(t, right, words.Badge)
}

func TestGatePageAndDeciderReadOneSummaryAndOnlyAnAskPauses(t *testing.T) {
	e := newScreenEnv(t)
	b := e.board()
	c, _ := e.a.waitAtGate(t, b)
	_, err := e.a.record(t.Context(), testWS, c, []Entry{
		{Kind: entryPost, By: "agent:fa_1", Step: "architect", Text: "one table, no migration"},
		{Kind: entryPost, By: userLocal, Step: "architect", Text: "why not two tables?"},
	})
	require.NoError(t, err)
	page := func() string {
		return treeJSON(t, e.a.pageTree(t.Context(), testWS, gatePage(b.ID, "architect", c.ID)))
	}

	assert.Contains(t, page(), "why not two tables?")
	assert.NotContains(t, page(), "until your question is answered")
	_, err = e.a.answer(t, c.ID, answerAsk, "", "why not two tables?")
	require.NoError(t, err)

	assert.Contains(t, page(), "Fable waits until your question is answered. Then you have 1 hour left.")
	note, _ := stepNoteOf(e.a.tl.list(testWS, c.ID, 0, 100), "architect")
	got, _ := e.a.stepSummary(testWS, e.cardNow(c.ID), "architect")
	assert.Equal(t, note, got)
}

func TestGateThreadClickOpensAPostWholeAndIgnoresAMove(t *testing.T) {
	e := newScreenEnv(t)
	b := e.board()
	c, _ := e.a.waitAtGate(t, b)
	long := strings.Repeat("a long line of the post ", 20) + "THE END"
	for _, text := range []string{long, "short"} {
		_, err := e.a.tl.append(t.Context(), testWS, c.ID, Entry{Kind: entryPost, By: userLocal, Step: "architect", Text: text})
		require.NoError(t, err)
	}
	entries := e.a.tl.list(testWS, c.ID, 0, 100)
	post := entries[len(entries)-2]
	id := gatePage(b.ID, "architect", c.ID)
	page := func() string { return treeJSON(t, e.a.pageTree(t.Context(), testWS, id)) }
	e.show(id)

	assert.NotContains(t, page(), "THE END")
	_, err := e.event(id, actionEntry, post.ID)
	require.NoError(t, err)
	assert.Contains(t, page(), "THE END")
	_, err = e.event(id, actionEntry, post.ID)
	require.NoError(t, err)
	assert.NotContains(t, page(), "THE END")

	for _, en := range entries {
		if en.Kind != entryPost {
			_, err = e.event(id, actionEntry, en.ID)
			require.NoError(t, err)
		}
	}
}

func TestGateWithNoPostOfItsOwnShowsTheSummaryTheCardArrivedWith(t *testing.T) {
	entries := []Entry{
		{Kind: entryPost, By: "agent:fa_1", Step: "analyst", Text: "accepted: the scope is clear"},
		{Kind: entryPost, By: userLocal, Step: "analyst", Text: "ok"},
		{Kind: entryMove, By: "agent:fa_1", From: "analyst", To: "requester"},
	}

	own, _ := stepNoteOf(entries, "analyst")
	arrived, ok := stepNoteOf(entries, "requester")

	require.True(t, ok)
	assert.Equal(t, stepNote{Text: "ok"}, own)
	assert.Equal(t, stepNote{Text: "accepted: the scope is clear", From: "analyst"}, arrived)
	_, none := stepNoteOf(entries[:2], "requester")
	assert.False(t, none)
}

func TestADateTurnsIntoAClockTimeOnTheTick(t *testing.T) {
	var offset atomic.Int64
	start := time.Now()
	e := newScreenEnvAt(t, func() time.Time { return start.Add(time.Duration(offset.Load())) })
	b := e.mergeGate(30*time.Hour, opusModel)
	c := e.toMerge(b, "Ship")
	id := gatePage(b.ID, "merge", c.ID)
	date := "by " + e.openRequests(c.ID)[0].Deadline.In(time.Local).Format(whenLayout)
	page := func() string { return treeJSON(t, e.a.pageTree(t.Context(), testWS, id)) }
	drawsAgain := func() bool {
		e.a.ui.mu.Lock()
		defer e.a.ui.mu.Unlock()
		p := e.a.ui.pages(testWS)
		again := p.dirty.cards[c.ID]
		p.dirty = scope{}
		return again
	}
	e.a.stopWork()
	e.a.tick(t.Context(), testWS)
	drawsAgain()

	e.a.tick(t.Context(), testWS)
	assert.False(t, drawsAgain())
	assert.Contains(t, page(), date)

	offset.Store(int64(6*time.Hour + time.Second))
	e.a.tick(t.Context(), testWS)
	assert.True(t, drawsAgain())
	assert.NotContains(t, page(), date)
}

func TestGateWithNoBackMoveOffersNoSendBackAndKeepsTheActionsInTwoRows(t *testing.T) {
	e := newScreenEnv(t)
	b := e.board()
	c, _ := e.a.waitAtGate(t, b)
	id := gatePage(b.ID, "architect", c.ID)
	page := func() string { return treeJSON(t, e.a.pageTree(t.Context(), testWS, id)) }
	assert.Contains(t, page(), "Send back to…")
	assert.Contains(t, page(), "B send back")
	assert.Contains(t, page(), `"twoRows":true`)
	_, err := e.a.store.mutateBoard(t.Context(), testWS, b.ID, func(b *Board) error {
		b.Moves = slices.DeleteFunc(b.Moves, func(m Move) bool { return m.Back })
		return nil
	})
	require.NoError(t, err)

	assert.NotContains(t, page(), "Send back to…")
	assert.NotContains(t, page(), "B send back")
	assert.NotContains(t, e.a.keyLine(testWS, id), "B send back")
	_, err = e.event(id, actionBackOpen, nil)
	require.NoError(t, err)
	assert.Equal(t, "", e.a.form(testWS, id).Kind)
}

func TestSummaryOfAWaitingCardShowsAfterARestart(t *testing.T) {
	kv := newMemKV()
	a := newTestAppOn(t, kv, time.Now)
	b := a.testBoard(t)
	c, _ := a.waitAtGate(t, b)
	_, err := a.record(t.Context(), testWS, c, []Entry{{Kind: entryPost, By: architect, Step: c.Step, Text: "two tables, one index"}})
	require.NoError(t, err)

	for _, id := range []string{pageNeeds, kindGate + ":" + b.ID + ":architect"} {
		again := newTestAppOn(t, kv, time.Now)
		again.exec = newFakeExecutor()
		again.ui = newScreenUI()
		require.NoError(t, again.store.ensure(t.Context(), testWS))
		again.prepare(t.Context(), testWS, id)

		assert.Contains(t, treeJSON(t, again.pageTreeFor(t.Context(), testWS, id, true)), "two tables, one index", id)
	}
}

func TestGateListsTheDocumentsOfTheStepAndOpensThem(t *testing.T) {
	e := newScreenEnv(t)
	folder := gitrepo.Canonical(filepath.Join(t.TempDir(), "my shop"))
	file := func(name, text string) string {
		path := filepath.Join(folder, name)
		require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o700))
		require.NoError(t, os.WriteFile(path, []byte(text), 0o600))
		return path
	}
	final := file("build/final.html", "<title>Final boards</title>")
	plan, spec := file("docs/plan.md", "# The plan"), file("docs/spec.md", "# Spec")
	file("docs/cited.md", "# Cited")
	outside := filepath.Join(t.TempDir(), "secret.md")
	require.NoError(t, os.WriteFile(outside, []byte("# Secret"), 0o600))
	e.a.docDirs = func(context.Context, string) []string { return []string{folder} }
	b := e.board()
	c, _ := e.a.waitAtGate(t, b)
	_, err := e.a.store.mutateCard(t.Context(), testWS, c.ID, func(c *Card) error {
		c.Attachments = []Attachment{{Kind: "spec", Path: "docs/spec.md", Title: "The spec"}, {Kind: "image", Path: "shot.png"}}
		return nil
	})
	require.NoError(t, err)
	_, err = e.a.record(t.Context(), testWS, c, []Entry{
		{Kind: entryPost, By: "agent:fa_1", Step: "architect", Text: "Ready: `" + final + "`, the plan is [here](" + plan + "). It follows docs/cited.md. Not " + folder + "/gone.md or " + outside},
		{Kind: entryPost, By: userLocal, Step: "architect", Text: "why this one?"},
	})
	require.NoError(t, err)
	id := gatePage(b.ID, "architect", c.ID)

	list := nodeByID(t, e.a.pageTree(t.Context(), testWS, id), id+docsSuffix)
	assert.Equal(t, actionOpenDoc, list.Props["action"])
	assert.Equal(t, []sdui.Item{
		{ID: final, Label: "Final boards", Caption: "build/final.html", Icon: "doc.richtext"},
		{ID: plan, Label: "The plan", Caption: "docs/plan.md", Icon: "doc.richtext"},
		{ID: spec, Label: "The spec", Caption: "docs/spec.md", Icon: "doc.richtext"},
	}, list.Props["items"])
	e.show(id)
	shown, _ := e.ui.tree(viewSlot(id))
	assert.Contains(t, treeJSON(t, shown), "V open document")

	_, err = e.event(id, actionOpenDoc, plan)
	require.NoError(t, err)
	_, err = e.event(id, actionKey, keyOpenDoc)
	require.NoError(t, err)
	_, err = e.phoneEvent(id, actionOpenDoc, plan)
	require.ErrorIs(t, err, errDocOnMac)
	_, err = e.a.uiEvent(t.Context(), nil, pluginsdk.UIEvent{WorkspaceID: testWS, Slot: viewSlot(id), Action: actionOpenDoc, Value: json.RawMessage(strconv.Quote(plan)), Agent: true})
	require.ErrorIs(t, err, errUserOnlyDoc)
	assert.Equal(t, []hostCall{
		{ID: cmdid.DocsOpen, Args: map[string]string{"path": plan}},
		{ID: cmdid.DocsOpen, Args: map[string]string{"path": final}},
	}, e.host.sentTo(cmdid.DocsOpen))
}
