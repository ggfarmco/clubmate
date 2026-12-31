package main

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/testutil"
	"clubmate/plugins/internal/agentsapi"
)

// limitedCard is a card whose session waits for the limit of its agent, on the real executor.
type limitedCard struct {
	t     *testing.T
	h     handoffHost
	e     *localExecutor
	a     *app
	id    string
	waits agentsapi.Session
}

func newLimitedCard(t *testing.T, runtime string) *limitedCard {
	h, e, run := handedOff(t, "fc_1")
	h.dots, h.pages = map[string]int{}, map[string]string{}
	l := &limitedCard{t: t, h: h, e: e, waits: agentsapi.Session{ID: oldSession, Agent: runtime, Status: statusError, LimitWait: &agentsapi.LimitWait{At: time.Now().Add(5 * time.Hour), Since: time.Now()}}}
	e.update(run, func(st *runState) { st.Runtime = runtime })
	h.shows(l.waits)
	dev := Agent{ID: "devi", Name: "Devi", Roles: []string{"Developer"}, Runtime: runtime}
	require.NoError(t, h.StorageSet(t.Context(), "agent/"+testWS+"/devi", dev))
	l.a = newTestAppOn(t, h.memKV, time.Now)
	b := l.a.testBoard(t)
	c := Card{ID: "fc_1", Board: b.ID, Title: "card", Step: "dev", State: stateWorking, Requester: userLocal, BroughtBy: userLocal}
	c, err := l.a.store.addCard(t.Context(), testWS, c)
	require.NoError(t, err)
	l.id = c.ID
	require.NoError(t, l.a.store.setClaimLocked(t.Context(), testWS, claim{Card: c.ID, Step: "dev", Agent: "agent:devi", Run: run, Started: true, Runtime: runtime, Session: oldSession}))
	l.a.wire(e, h.fakeHost)
	t.Cleanup(l.a.stopWork)
	l.a.startLoop()
	e.refresh(t.Context(), oldSession)
	l.wait(stateWaitsForLimit)
	return l
}

func (l *limitedCard) card() Card {
	c, _ := l.a.store.card(testWS, l.id)
	return c
}

func (l *limitedCard) claim() claim {
	cl, _ := l.a.store.claim(testWS, l.id)
	return cl
}

func (l *limitedCard) wait(state string) {
	l.t.Helper()
	testutil.Eventually(l.t, func() bool { return l.card().State == state }, waitFor)
}

func (l *limitedCard) goesTo(runtime string) agentsapi.Session {
	next := agentsapi.Session{ID: nextSession, Agent: runtime, StartModel: "picked", Status: statusRunning, Turns: 1, HandoffFrom: oldSession}
	l.h.shows(agentsapi.Session{ID: oldSession, Status: agentsapi.StatusClosed, HandoffTo: nextSession}, next)
	l.e.refresh(l.t.Context(), oldSession)
	return next
}

func TestTheTimerOfALimitedSessionDoesNothingAfterItsCardWasHandedOff(t *testing.T) {
	for from, to := range map[string]string{runtimeClaude: runtimeCodex, runtimeCodex: runtimeClaude} {
		t.Run(from+" to "+to, func(t *testing.T) {
			l := newLimitedCard(t, from)
			next := l.goesTo(to)
			l.wait(stateWorking)
			testutil.Eventually(t, func() bool { return l.claim().Session == nextSession }, waitFor)
			assert.Equal(t, []string{to, "picked"}, []string{l.claim().Runtime, l.claim().Model})
			assert.Nil(t, l.card().LimitBack)
			assert.False(t, l.e.Capacity(from, "").Free, "the model of the old session is still used up")
			assert.True(t, l.e.Capacity(to, "").Free)

			late := time.Now().Add(9 * time.Hour)
			l.e.refresh(t.Context(), oldSession)
			l.e.emit(ExecEvent{Kind: execLimit, Workspace: testWS, Card: l.id, Run: "fs_1", Session: oldSession, Until: &late})
			testutil.Never(t, func() bool { return l.card().State != stateWorking }, quietTime)

			next.Status, next.LimitWait = statusError, &agentsapi.LimitWait{At: time.Now().Add(time.Hour), Since: time.Now()}
			l.h.shows(next)
			l.e.refresh(t.Context(), nextSession)
			l.wait(stateWaitsForLimit)
			assert.Equal(t, to, l.card().Limit.Runtime)
			assert.True(t, l.card().LimitBack.Equal(next.LimitWait.At))
			l.e.emit(ExecEvent{Kind: execLimitOver, Workspace: testWS, Card: l.id, Run: "fs_1", Session: oldSession})
			testutil.Never(t, func() bool { return l.card().State != stateWaitsForLimit }, quietTime)
			assert.Empty(t, l.h.closed())
		})
	}
}
