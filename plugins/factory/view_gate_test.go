package main

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/pkg/sdui"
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
