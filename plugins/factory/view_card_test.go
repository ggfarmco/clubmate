package main

import (
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/pkg/cmdid"
	"clubmate/pkg/sdui"
	"clubmate/plugins/internal/backlogapi"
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
	assert.Equal(t, cardPage(c.ID+"?before=70"), first[0].ID)
	assert.Equal(t, pageActivity(first[0].ID), first[0].Activity)
	firstPage := treeJSON(t, a.pageTree(t.Context(), testWS, cardPage(c.ID)))
	assert.Contains(t, firstPage, "post 70")
	assert.Contains(t, firstPage, "post 119")
	assert.NotContains(t, firstPage, "post 69")

	earlier := timelineRows(t, a, first[0].ID)
	assert.Equal(t, cardPage(c.ID+"?before=20"), earlier[0].ID)
	earlierPage := treeJSON(t, a.pageTree(t.Context(), testWS, first[0].ID))
	assert.Contains(t, earlierPage, "post 20")
	assert.Contains(t, earlierPage, "post 69")
	assert.NotContains(t, earlierPage, "post 70")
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

	assert.Contains(t, page, "**You sent it back from QA**: tests fail")
	assert.Less(t, strings.Index(page, "sent it back from QA"), strings.Index(page, `"title":"Route"`))
	assert.Equal(t, 1, strings.Count(page, "#1 card"))
	assert.NotContains(t, page, "Now in")
}

func TestBringBackFromTheCardPage(t *testing.T) {
	e := newScreenEnv(t)
	c := e.card(e.board(), "dev", "Ship", time.Now())
	id := cardPage(c.ID)
	end := func(why string) string {
		_, err := e.a.store.mutateCard(t.Context(), testWS, c.ID, func(c *Card) error {
			c.Backlog, c.State, c.Ended = 7, stateWontDo, &Ended{Why: why, By: userLocal, At: time.Now()}
			return nil
		})
		require.NoError(t, err)
		return treeJSON(t, e.a.pageTree(t.Context(), testWS, id))
	}

	assert.NotContains(t, end(backlogapi.WhyDeleted), "Bring back")
	assert.Contains(t, end(backlogapi.WhyReturned), "Bring back")
	e.host.set(func() { e.host.replies = map[string]any{cmdid.BacklogGet: map[string]any{"status": "todo"}} })
	_, err := e.event(id, actionBringBack, "")
	require.NoError(t, err)
	assert.Equal(t, stateQueued, e.cardNow(c.ID).State)
	assert.NotContains(t, treeJSON(t, e.a.pageTree(t.Context(), testWS, id)), "Bring back")
}

func TestPhoneAnswerPassesTheUsersText(t *testing.T) {
	e := newScreenEnv(t)
	c := e.runningCard("fs_1")
	require.NoError(t, e.a.asks(t.Context(), ExecEvent{Kind: execAsks, Workspace: testWS, Card: c.ID, Run: "fs_1", Request: "rq_1", Text: "Which provider?"}))
	id := cardPage(c.ID)
	text := "  GitHub, and keep\nthe old one "

	page := e.a.pageTree(t.Context(), testWS, id)
	assert.Contains(t, treeJSON(t, page), "Which provider?")
	_, err := e.phoneEvent(id, actionAnswer, map[string]string{answerText(e.answerForm(c.ID)): text})
	require.NoError(t, err)

	e.fx.mu.Lock()
	defer e.fx.mu.Unlock()
	assert.Equal(t, []fakeAnswer{{Run: "fs_1", Request: "rq_1", Text: text}}, e.fx.Answers)
}

func (e *screenEnv) answerForm(card string) string {
	q, ok := openQuestion(e.a.store.requestsOf(testWS, card), "")
	require.True(e.t, ok)
	return answerForm(cardPage(card), q.ID)
}

func (e *screenEnv) runningCard(run string) Card {
	c := e.card(e.board(), "dev", "Ask me", time.Now())
	c, err := e.a.store.mutateCard(e.t.Context(), testWS, c.ID, func(c *Card) error {
		c.State = stateWorking
		return e.a.store.setClaimLocked(e.t.Context(), testWS, claim{Card: c.ID, Step: c.Step, Agent: devAgent, Run: run, Started: true})
	})
	require.NoError(e.t, err)
	return c
}

func (e *screenEnv) askWithOptions() Card {
	c := e.runningCard("fs_1")
	ev := ExecEvent{Kind: execAsks, Workspace: testWS, Card: c.ID, Run: "fs_1", Request: "rq_1", Text: "Land it apart?…"}
	require.NoError(e.t, e.a.asks(e.t.Context(), ev))
	ev.Form = &Question{Text: "Land it apart? The week resets on 28 December.", Fields: []QuestionField{{
		Key: "question_0", Kind: questionChoice, Title: "Before the 28th", Other: "question_0_custom",
		Options: []QuestionOption{{Value: "Yes, apart", Label: "Yes, apart", Description: "It lands first."}, {Value: "No", Label: "No"}},
	}}}
	require.NoError(e.t, e.a.asks(e.t.Context(), ev))
	return c
}

func TestCardQuestionShowsTheWholeTextAndItsOptionsAlsoAfterARestart(t *testing.T) {
	e := newScreenEnv(t)
	c := e.askWithOptions()
	e.restart()

	form := e.answerForm(c.ID)
	mac := e.a.pageTreeFor(t.Context(), testWS, cardPage(c.ID), true)
	assert.Contains(t, treeJSON(t, mac), "The week resets on 28 December.")
	choice := nodeByID(t, mac, answerField(form, 0))
	assert.Equal(t, []sdui.ChoiceOption{{Value: "Yes, apart", Label: "Yes, apart", Description: "It lands first.", Shortcut: "opt+1"}, {Value: "No", Label: "No", Shortcut: "opt+2"}}, choice.Props["options"])
	phone := e.a.pageTree(t.Context(), testWS, cardPage(c.ID))
	assert.Empty(t, findNodes(phone, func(n sdui.Node) bool { return n.Type == "choice" }))
	assert.Contains(t, treeJSON(t, phone), "It lands first.")
}

func TestCardQuestionSendsThePickedOptionOrTheOwnText(t *testing.T) {
	e := newScreenEnv(t)
	c := e.askWithOptions()
	id, form := cardPage(c.ID), e.answerForm(c.ID)

	_, err := e.event(id, actionAnswer, map[string]any{answerField(form, 0): "No"})
	require.NoError(t, err)
	_, err = e.event(id, actionAnswer, map[string]any{answerField(form, 0): "", otherField(form, 0): "yes, you may"})
	require.NoError(t, err)
	rows := nodeByID(t, e.a.pageTree(t.Context(), testWS, id), answerField(form, 0)+"/0").Props["items"].([]sdui.Item)
	_, err = e.phoneEvent(id, actionAnswerPick, rows[0].ID)
	require.NoError(t, err)

	_, err = e.phoneEvent(id, actionAnswerPick, "fr_older/0")
	require.ErrorIs(t, err, errNoCardQuestion)
	_, err = e.event(id, actionAnswer, map[string]any{answerField(form, 0): "Maybe"})
	require.ErrorIs(t, err, errAnswerFields)

	assert.Equal(t, []fakeAnswer{
		{Run: "fs_1", Request: "rq_1", Fields: []FieldAnswer{{Key: "question_0", Value: "No"}}},
		{Run: "fs_1", Request: "rq_1", Fields: []FieldAnswer{{Key: "question_0_custom", Value: "yes, you may"}}},
		{Run: "fs_1", Request: "rq_1", Fields: []FieldAnswer{{Key: "question_0", Value: "Yes, apart"}}},
	}, e.fx.Answered())
}

func TestCardTakesTheKeysAndTheChatsQuestionOnlyWhenItShowsAllOfIt(t *testing.T) {
	e := newScreenEnv(t)
	c := e.askWithOptions()
	form := e.answerForm(c.ID)
	mac := e.a.pageTreeFor(t.Context(), testWS, cardPage(c.ID), true)
	assert.Equal(t, sendKey, nodeByID(t, mac, form+"/send").Props["shortcut"])
	assert.Equal(t, "rq_1", e.a.needList(testWS)[0].Request)

	require.NoError(t, e.a.asks(t.Context(), ExecEvent{Kind: execAsks, Workspace: testWS, Card: c.ID, Run: "fs_1", Request: "rq_2", Text: "Sign in?"}))
	mac = e.a.pageTreeFor(t.Context(), testWS, cardPage(c.ID), true)
	assert.Nil(t, nodeByID(t, mac, form+"/send").Props["shortcut"])
	assert.Empty(t, e.a.needList(testWS)[0].Request)
}

func TestCardAnswersAQuestionLeftAtTheEndOfTheTurn(t *testing.T) {
	e := newScreenEnv(t)
	c := e.runningCard("fs_1")
	ev := ExecEvent{Kind: execAsks, Workspace: testWS, Card: c.ID, Run: "fs_1", Text: "Which one?", Form: &Question{Text: "Two ways fit.\n\nWhich one?"}}
	require.NoError(t, e.a.asks(t.Context(), ev))
	id := cardPage(c.ID)

	_, err := e.event(id, actionAnswer, map[string]string{answerText(e.answerForm(c.ID)): "The first"})
	require.NoError(t, err)

	assert.Equal(t, []fakeAnswer{{Run: "fs_1", Text: "The first"}}, e.fx.Answered())
}

func TestCardThatWaitsForTheUsersOwnStepOffersAMoveAndNoAnswerField(t *testing.T) {
	e := newScreenEnv(t)
	c := e.card(e.board(), "dev", "Mine", time.Now())
	_, err := e.a.store.mutateCard(t.Context(), testWS, c.ID, func(c *Card) error {
		c.State, c.Ask = stateAsksYou, askByHand
		return nil
	})
	require.NoError(t, err)

	page := e.a.pageTree(t.Context(), testWS, cardPage(c.ID))

	assert.Equal(t, actionMoveOpen, nodeByID(t, page, cardPage(c.ID)+"/answer/move").Props["action"])
	assert.NotContains(t, treeJSON(t, page), defaultAnswer)
}

func TestRouteShowsRoundsOfTheStepWorkWentBackTo(t *testing.T) {
	a := newTestApp(t)
	b := a.testBoard(t)
	c := Card{Step: "qa", State: stateWorking}
	_, err := moveCard(&c, b, "dev", userLocal, "fails")
	require.NoError(t, err)

	steps := a.routeSteps(testWS, b, c, cardTime{}, spendView{})

	assert.Contains(t, steps, sdui.RouteStep{ID: "dev", Label: "Developer", State: sdui.StepHere, Note: "here · ↺ 1 of 3"})
	assert.Contains(t, steps, sdui.RouteStep{ID: "qa", Label: "QA", State: sdui.StepAhead})
	assert.Contains(t, steps, sdui.RouteStep{ID: "merge", Label: "Merge", Role: "Requester", State: sdui.StepAhead, Gate: "gate · you · no fallback · final"})
}

func TestCardRouteWaitsAtTheGateAndIgnoresATapOfAStorePhone(t *testing.T) {
	e := newScreenEnv(t)
	c, _ := e.a.waitAtGate(t, e.board())
	id := cardPage(c.ID)

	route := nodeByID(t, e.a.pageTree(t.Context(), testWS, id), id+routeSuffix)
	at := route.Props["steps"].([]sdui.RouteStep)[1]
	assert.Equal(t, sdui.RouteStep{ID: "architect", Label: "Architect", State: sdui.StepWaits, Note: "waiting for you", Gate: "gate · you · only on architecture changes · 60 min → Fable (model)"}, sdui.RouteStep{ID: at.ID, Label: at.Label, State: at.State, Note: at.Note, Gate: at.Gate})
	_, err := e.phoneEvent(id, sdui.OnSelect, "architect")
	require.NoError(t, err)
}
