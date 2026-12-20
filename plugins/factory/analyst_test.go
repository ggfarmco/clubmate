package main

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/testutil"
)

func (e *pullEnv) talkIdea(text string) (Card, string) {
	e.agent(agentWriteArgs{Name: "Ana", Roles: []string{"Analyst"}})
	b := e.board()
	args := ideaArgs{Text: text, Board: b.ID, Talk: true}
	out, err := ideaCommand(e.a, e.t.Context(), userCmd(args), args)
	require.NoError(e.t, err)
	c := out.(Card)
	run := e.starts(1)[0].Run
	e.started(c.ID)
	return c, run
}

func (e *pullEnv) cardWrite(session string, args cardWriteArgs) (any, error) {
	cmd := agentCmd(args)
	cmd.Caller = session
	return cardWriteCommand(e.a, e.t.Context(), cmd, args)
}

func TestIdeaTalkMakesADraftWithTheAnalyst(t *testing.T) {
	e := newPullEnv(t)
	c, run := e.talkIdea("Dark mode for the board page\nThe cards are too bright at night.")

	s := e.fx.Started()[0]
	assert.Equal(t, c.ID, s.Card)
	assert.Equal(t, "analyst", s.Step)
	assert.Contains(t, s.Prompt, "The cards are too bright at night.")
	assert.Contains(t, s.Prompt, "factory_card_write")
	assert.Equal(t, "Dark mode for the board page", c.Title)
	assert.Equal(t, userLocal, c.Requester)

	e.fx.Push(ExecEvent{Kind: execAsks, Workspace: testWS, Card: c.ID, Run: run, Request: "req_1", Text: "Which pages?"})

	testutil.Eventually(t, func() bool { return e.cardNow(c.ID).State == stateAsksYou }, waitFor)
	assert.True(t, e.cardNow(c.ID).Draft)
	reqs := e.a.store.requestsOf(testWS, c.ID)
	require.Len(t, reqs, 1)
	assert.Nil(t, reqs[0].Fallback)
	assert.Nil(t, reqs[0].Deadline)
}

func TestOnlyTheCardsAnalystWritesTheDraft(t *testing.T) {
	e := newPullEnv(t)
	c, run := e.talkIdea("Dark mode")
	e.fx.Set(func(f *fakeExecutor) { f.Callers["agt_other"] = "fs_other" })
	title := "Dark mode on the board and card pages"

	_, err := e.cardWrite("agt_other", cardWriteArgs{Card: c.ID, Title: new("Something else")})
	require.ErrorIs(t, err, errNotAnalyst)
	_, err = e.cardWrite("agt_"+run, cardWriteArgs{
		Card:        c.ID,
		Title:       &title,
		Conditions:  &[]string{"architecture"},
		Attachments: &[]string{"spec|docs/dark-mode.md|Spec"},
	})
	require.NoError(t, err)

	got := e.cardNow(c.ID)
	assert.Equal(t, title, got.Title)
	assert.Equal(t, []string{"architecture"}, got.Conditions)
	assert.Equal(t, []Attachment{{Kind: "spec", Path: "docs/dark-mode.md", Title: "Spec"}}, got.Attachments)
}
