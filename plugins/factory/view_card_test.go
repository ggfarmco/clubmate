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

func timelineRows(t *testing.T, a *app, id string) []sdui.Item {
	t.Helper()
	return nodeByID(t, a.pageTree(t.Context(), testWS, id), id+"/timeline").Props["items"].([]sdui.Item)
}

func TestTimelinePagesReplaceEachOther(t *testing.T) {
	a := newTestApp(t)
	a.exec = newFakeExecutor()
	b := a.testBoard(t)
	c := a.testCard(t, b, "dev", stateWorking)
	for i := range 120 {
		_, err := a.tl.append(t.Context(), testWS, c.ID, Entry{Kind: entryPost, By: userLocal, Text: "post " + strconv.Itoa(i)})
		require.NoError(t, err)
	}

	first := timelineRows(t, a, cardPage(c.ID))
	require.Len(t, first, 1)
	assert.Equal(t, cardPage(c.ID+"?before=70"), first[0].ID)
	assert.Equal(t, pageActivity(first[0].ID), first[0].Activity)
	firstPage := treeJSON(t, a.pageTree(t.Context(), testWS, cardPage(c.ID)))
	assert.Contains(t, firstPage, `"text":"post 70"`)
	assert.Contains(t, firstPage, `"text":"post 119"`)
	assert.NotContains(t, firstPage, `"text":"post 69"`)

	earlier := timelineRows(t, a, first[0].ID)
	require.Len(t, earlier, 1)
	assert.Equal(t, cardPage(c.ID+"?before=20"), earlier[0].ID)
	earlierPage := treeJSON(t, a.pageTree(t.Context(), testWS, first[0].ID))
	assert.Contains(t, earlierPage, `"text":"post 20"`)
	assert.Contains(t, earlierPage, `"text":"post 69"`)
	assert.NotContains(t, earlierPage, `"text":"post 70"`)
}

func TestCardPageSaysWhyItCameBackAboveTheRouteAndNamesTheTitleOnce(t *testing.T) {
	a := newTestApp(t)
	a.exec = newFakeExecutor()
	b := a.testBoard(t)
	c := a.testCard(t, b, "qa", stateWorking)
	_, err := a.tl.append(t.Context(), testWS, c.ID, Entry{Kind: entryMove, By: userLocal, From: "qa", To: "dev", Back: true, Why: "tests fail"})
	require.NoError(t, err)
	_, err = a.store.mutateCard(t.Context(), testWS, c.ID, func(c *Card) error { c.Step = "dev"; return nil })
	require.NoError(t, err)

	page := treeJSON(t, a.pageTree(t.Context(), testWS, cardPage(c.ID)))

	assert.Contains(t, page, "↩ Came back from QA: tests fail")
	assert.Less(t, strings.Index(page, "Came back from QA"), strings.Index(page, `"text":"Route"`))
	assert.Equal(t, 1, strings.Count(page, "#1 card"))
	assert.NotContains(t, page, "Now in")
}

func TestPhoneAnswerPassesTheUsersText(t *testing.T) {
	e := newScreenEnv(t)
	c := e.card(e.board(), "dev", "Ask me", time.Now())
	_, err := e.a.store.mutateCard(t.Context(), testWS, c.ID, func(c *Card) error {
		c.State = stateWorking
		return nil
	})
	require.NoError(t, err)
	require.NoError(t, e.a.asks(t.Context(), ExecEvent{Kind: execAsks, Workspace: testWS, Card: c.ID, Run: "fs_1", Request: "rq_1", Text: "Which provider?"}))
	id := cardPage(c.ID)
	text := "  GitHub, and keep\nthe old one "

	page := e.a.pageTree(t.Context(), testWS, id)
	assert.Contains(t, treeJSON(t, page), "Which provider?")
	_, err = e.phoneEvent(id, actionAnswer, map[string]string{id + "/answer/text": text})
	require.NoError(t, err)

	e.fx.mu.Lock()
	defer e.fx.mu.Unlock()
	assert.Equal(t, []fakeAnswer{{Run: "fs_1", Request: "rq_1", Text: text}}, e.fx.Answers)
}

func TestRouteShowsRoundsOfTheStepWorkWentBackTo(t *testing.T) {
	a := newTestApp(t)
	b := a.testBoard(t)
	c := Card{Step: "qa", State: stateWorking}
	_, err := moveCard(&c, b, "dev", userLocal, "fails")
	require.NoError(t, err)

	lines := a.routeLines(testWS, b, c)

	assert.Contains(t, lines, "● Developer · here · ↺ 1 of 3")
	assert.Contains(t, lines, "○ QA")
	assert.Contains(t, lines, "○ Merge · Requester")
}
