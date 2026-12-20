package main

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/testutil"
)

func TestNewIdeaTalkStartsTheAnalyst(t *testing.T) {
	e := newScreenEnv(t)
	b := e.board()
	e.agent(agentWriteArgs{Name: "Ana", Roles: []string{"Analyst"}})
	e.show(pageIdea)

	_, err := e.event(pageIdea, actionTalk, map[string]string{pageIdea + "/form/text": "Export a board as a file"})
	require.NoError(t, err)

	cards := e.a.store.cards(testWS, b.ID)
	require.Len(t, cards, 1)
	assert.True(t, cards[0].Draft)
	assert.Equal(t, userLocal, cards[0].Requester)
	starts := e.starts(1)
	assert.Equal(t, "analyst", starts[0].Step)
	testutil.Eventually(t, func() bool {
		e.ui.mu.Lock()
		defer e.ui.mu.Unlock()
		return len(e.ui.focused) > 0 && e.ui.focused[len(e.ui.focused)-1] == viewSlot(cardPage(cards[0].ID))
	}, waitFor)
	assert.Equal(t, []string{starts[0].Run}, e.fx.Opened())
}

func TestNewBoardOpensTheBoardWriterSessionWithOrWithoutWords(t *testing.T) {
	e := newScreenEnv(t)
	e.show(newBoardPage)

	_, err := e.event(newBoardPage, actionChangeSend, map[string]string{newBoardPage + "/form/text": ""})
	require.NoError(t, err)
	starts := e.starts(1)
	assert.Equal(t, writerTitle+newBoardTitle, starts[0].Title)
	assert.Contains(t, starts[0].Prompt, "has said nothing yet")
	assert.Equal(t, []string{starts[0].Run}, e.fx.Opened())

	_, err = e.event(newBoardPage, actionChangeSend, map[string]string{newBoardPage + "/form/text": "We ship each Friday"})
	require.NoError(t, err)
	assert.Len(t, e.fx.Started(), 1)
	assert.Equal(t, []Delivery{{Run: starts[0].Run, Text: "We ship each Friday", Wake: true}}, e.fx.Delivered())
	assert.Equal(t, []string{starts[0].Run, starts[0].Run}, e.fx.Opened())
}

func TestNewIdeaAddsACardAsItIsAndMyIdeasListsIt(t *testing.T) {
	e := newScreenEnv(t)
	b := e.board()
	_, err := e.a.store.addCard(t.Context(), testWS, Card{Board: b.ID, Title: "From automation", Step: "dev", State: stateQueued, Requester: "cron:nightly", BroughtBy: "cron:nightly", Since: time.Now()})
	require.NoError(t, err)

	_, err = e.event(pageIdea, actionAdd, map[string]string{pageIdea + "/form/text": "Dark mode\nfor the board"})
	require.NoError(t, err)

	rows := listItems(t, e.a.pageTree(t.Context(), testWS, pageMine), pageMine+"/cards")
	require.Len(t, rows, 1)
	assert.Equal(t, "#2 Dark mode", rows[0].Label)
	assert.Equal(t, "Analyst · queued", rows[0].Caption)
	assert.Empty(t, e.fx.Started())
}
