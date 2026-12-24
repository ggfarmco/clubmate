package main

import (
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/testutil"
	"clubmate/plugins/internal/agentsapi"
)

func (e *pullEnv) asksRef(c Card, run, request, text string) string {
	ref := askRef("agt_"+run, request, 1)
	e.fx.Push(ExecEvent{Kind: execAsks, Workspace: testWS, Card: c.ID, Run: run, Request: request, Text: text, Ref: ref})
	testutil.Eventually(e.t, func() bool {
		q, ok := openQuestion(e.a.store.requestsOf(testWS, c.ID), run)
		return ok && q.Ref == ref
	}, waitFor)
	return ref
}

func (e *pullEnv) byRef(card, ref string) Request {
	for _, r := range e.a.store.requestsOf(testWS, card) {
		if r.Ref == ref {
			return r
		}
	}
	return Request{}
}

func (e *pullEnv) read(card, ref, state string) Request {
	testutil.Eventually(e.t, func() bool {
		a := e.byRef(card, ref).Answer
		return a != nil && a.State == state
	}, waitFor)
	return e.byRef(card, ref)
}

func TestAnAnswerIsReadAfterARestartAndACancelledQuestionHasNone(t *testing.T) {
	e := newPullEnv(t)
	b := e.board()
	e.developer("Dev one")
	c := e.card(b, "dev", "Answers", time.Now())
	require.NoError(t, e.a.pullOnce(t.Context(), testWS))
	run := e.starts(1)[0].Run

	ref := e.asksRef(c, run, "el-1", "Which store?")
	e.fx.Set(func(f *fakeExecutor) { f.AskErr = errors.New("agents is away") })
	e.fx.Push(ExecEvent{Kind: execAnswered, Workspace: testWS, Card: c.ID, Run: run})
	testutil.Eventually(t, func() bool { return !e.a.answerPause(e.byRef(c.ID, ref).ID).until.IsZero() }, waitFor)
	require.Nil(t, e.byRef(c.ID, ref).Answer)

	e.a.stopWork()
	e.fx.Set(func(f *fakeExecutor) {
		f.AskErr = nil
		f.Asks = map[string]agentsapi.Asked{ref: {State: agentsapi.AskedAnswered, Text: "Redis"}}
	})
	e.a = e.start()
	require.NoError(t, e.a.store.ensure(t.Context(), testWS))
	e.a.pokeDossier(testWS)
	assert.Equal(t, "Redis", e.read(c.ID, ref, agentsapi.AskedAnswered).Answer.Text)

	second := e.asksRef(c, run, "el-2", "Which key?")
	third := e.asksRef(c, run, "el-3", "Which name?")
	assert.Equal(t, whyAsksElse, e.byRef(c.ID, second).Verdict.Notes)
	e.fx.Set(func(f *fakeExecutor) {
		f.Asks[second] = agentsapi.Asked{State: agentsapi.AskedClosed}
		f.Asks[third] = agentsapi.Asked{State: agentsapi.AskedAnswered, Text: "Shop"}
	})
	e.fx.Push(ExecEvent{Kind: execAnswered, Workspace: testWS, Card: c.ID, Run: run})
	assert.Equal(t, "Shop", e.read(c.ID, third, agentsapi.AskedAnswered).Answer.Text)
	if e.byRef(c.ID, second).Answer == nil {
		e.a.answerRead(e.byRef(c.ID, second).ID)
		e.a.pokeDossier(testWS)
	}
	e.read(c.ID, second, agentsapi.AskedClosed)
}
