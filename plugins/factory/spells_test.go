package main

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func (e *pullEnv) reopen(clk *syncClock) {
	e.a.stopWork()
	e.a = newTestAppOn(e.t, e.kv, clk.now)
	e.a.wire(e.fx, e.host)
	e.t.Cleanup(e.a.stopWork)
}

func (e *pullEnv) timesOf(card string, now time.Time) cardTime {
	c := e.cardNow(card)
	b, _ := e.a.store.board(testWS, c.Board)
	return cardTimes(b, c, e.a.store.log(testWS, card), e.a.tl.list(testWS, card, 0, 1000), e.a.store.requestsOf(testWS, card), now)
}

func (a *app) setState(t *testing.T, card, state string) {
	_, err := a.store.mutateCard(t.Context(), testWS, card, func(c *Card) error {
		c.State = state
		return nil
	})
	require.NoError(t, err)
}

func TestEveryCardWriteRecordsTheStateChange(t *testing.T) {
	clk := &syncClock{at: time.Date(2026, 12, 20, 2, 0, 0, 0, time.UTC)}
	a := newTestAppOn(t, newMemKV(), clk.now)
	b := a.testBoard(t)
	c := a.testCard(t, b, "dev", stateQueued)
	start := clk.now()

	clk.advance(time.Minute)
	a.setState(t, c.ID, stateWorking)
	clk.advance(time.Minute)
	_, err := a.store.mutateCard(t.Context(), testWS, c.ID, func(c *Card) error {
		c.Title = "renamed"
		return nil
	})
	require.NoError(t, err)
	_, _, err = a.store.mutateBoardCards(t.Context(), testWS, b.ID, func(_ *Board, cards []Card) ([]Card, error) {
		cards[0].State = stateBlocked
		return cards, nil
	})
	require.NoError(t, err)
	clk.advance(-time.Hour)
	_, _, err = a.store.mutateGate(t.Context(), testWS, c.ID, func(c *Card, _ func(Request) Request) error {
		c.Step, c.State = "qa", stateQueued
		return nil
	})
	require.NoError(t, err)

	assert.Equal(t, []spell{
		{At: start, Step: "dev", State: stateQueued},
		{At: start.Add(time.Minute), Step: "dev", State: stateWorking},
		{At: start.Add(2 * time.Minute), Step: "dev", State: stateBlocked},
		{At: start.Add(2 * time.Minute), Step: "qa", State: stateQueued},
	}, a.store.log(testWS, c.ID))
}

func TestTheLogDropsItsOldestSpellsAtTheLimit(t *testing.T) {
	at := time.Date(2026, 12, 20, 2, 0, 0, 0, time.UTC)
	var log []spell
	for i := range maxSpells + 1 {
		state := []string{stateQueued, stateWorking}[i%2]
		log = nextLog(log, Card{Step: "dev", State: state}, nil, at.Add(time.Duration(i)*time.Minute))
	}

	assert.Len(t, log, maxSpells-dropSpells+1)
	assert.Equal(t, at.Add(dropSpells*time.Minute), log[0].At)
}

func TestFiveKindsAddUpToTheVisitAndTheTotalAcrossARestart(t *testing.T) {
	e, clk := newClockEnv(t)
	e.a.stopWork()
	c := e.card(e.a.testBoard(t), "dev", "card", clk.now())
	clk.advance(2 * time.Minute)
	e.a.setState(t, c.ID, stateWorking)
	clk.advance(10 * time.Minute)

	e.reopen(clk)

	clk.advance(5 * time.Minute)
	for _, s := range []struct {
		state string
		stay  time.Duration
	}{
		{state: stateWaitsForLimit, stay: 20 * time.Minute},
		{state: stateBlocked, stay: 8 * time.Minute},
		{state: stateCapReached, stay: 3 * time.Minute},
		{state: stateWorking, stay: time.Minute},
	} {
		e.a.setState(t, c.ID, s.state)
		clk.advance(s.stay)
	}
	_, _, err := e.a.advance(t.Context(), testWS, c.ID, "qa", architect, "")
	require.NoError(t, err)
	clk.advance(4 * time.Minute)

	tm := e.timesOf(c.ID, clk.now())
	assert.Equal(t, timeSums{partQueued: 2 * time.Minute, partWork: 16 * time.Minute, partLimit: 20 * time.Minute, partBlocked: 8 * time.Minute, partWaited: 3 * time.Minute}, tm.Visits[0].sums())
	assert.Equal(t, 49*time.Minute, tm.Visits[0].total())
	assert.Equal(t, 53*time.Minute, tm.sums().total())
	assert.Equal(t, 53*time.Minute, totalOf(tm.Visits))
	assert.True(t, tm.Visits[1].Open)
}

func TestARequestGivenToAModelStopsYourWait(t *testing.T) {
	for _, kind := range []string{requestGate, requestQuestion} {
		t.Run(kind, func(t *testing.T) {
			e, clk := newClockEnv(t)
			e.a.stopWork()
			c, r := e.a.waitAtGate(t, e.a.testBoard(t))
			if kind == requestQuestion {
				_, _, err := e.a.store.mutateGate(t.Context(), testWS, c.ID, func(c *Card, put func(Request) Request) error {
					r.Kind = kind
					put(r)
					c.State = stateAsksYou
					return nil
				})
				require.NoError(t, err)
			}
			clk.advance(61 * time.Minute)
			due, err := e.a.handOver(t.Context(), testWS, clk.now(), false, func(Address) bool { return false }, nil)
			require.NoError(t, err)
			require.Len(t, due, 1)
			clk.advance(5 * time.Minute)

			e.reopen(clk)
			e.a.toUser(t.Context(), testWS, c.ID, r.ID, markNoAnswer+"it stopped")
			clk.advance(10 * time.Minute)

			sums := e.timesOf(c.ID, clk.now()).sums()
			assert.Equal(t, timeSums{partWaited: 71 * time.Minute, partWork: 5 * time.Minute}, sums)
		})
	}
}

func TestWhoIsAskedDecidesTheWait(t *testing.T) {
	const model Address = "model:fable"
	ask := func(kind string, to Address, fn ...func(*Request)) Request {
		r := Request{Step: "dev", Kind: kind, To: to}
		for _, f := range fn {
			f(&r)
		}
		return r
	}
	answered := func(r *Request) { r.Verdict = &Verdict{Kind: verdictAnswer} }
	givenBack := func(r *Request) { r.GivenBack = true }
	tests := []struct {
		name  string
		state string
		reqs  []Request
		want  string
	}{
		{name: "a question to you beside one to a model", state: stateAsksYou, reqs: []Request{ask(requestQuestion, model), ask(requestQuestion, userLocal)}, want: stateAsksYou},
		{name: "yours answered, the model's open", state: stateAsksYou, reqs: []Request{ask(requestQuestion, model), ask(requestQuestion, userLocal, answered)}, want: stateWorking},
		{name: "an older question beside a gate at a model", state: stateWaitsForApproval, reqs: []Request{ask(requestQuestion, userLocal), ask(requestGate, model)}, want: stateWorking},
		{name: "a gate given back", state: stateWaitsForApproval, reqs: []Request{ask(requestGate, model, givenBack)}, want: stateWaitsForApproval},
		{name: "no request", state: stateAsksYou, want: stateAsksYou},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, spellState(Card{Step: "dev", State: tt.state}, tt.reqs))
		})
	}
}

func TestAnOpenCardFromBeforeTheLogIsSplitFromTheUpdateOn(t *testing.T) {
	inParis(t)
	e, clk := newClockEnv(t)
	e.a.stopWork()
	b := e.a.testBoard(t)
	c, _ := e.a.waitAtGate(t, b)
	closedCard := e.a.testCard(t, b, "done", stateDone)
	for _, card := range []Card{c, closedCard} {
		require.NoError(t, e.kv.StorageSet(t.Context(), cardKey(testWS, card.ID), e.cardNow(card.ID)))
	}
	e.reopen(clk)
	clk.advance(30 * time.Minute)

	e.a.startLogs(t.Context(), testWS)
	clk.advance(10 * time.Minute)
	e.a.startLogs(t.Context(), testWS)

	assert.Len(t, e.a.store.log(testWS, c.ID), 1)
	assert.Equal(t, c.Updated, e.cardNow(c.ID).Updated)
	assert.Empty(t, e.a.store.log(testWS, closedCard.ID))
	assert.Equal(t, []string{
		"all 40 min: waited 40 min",
		"architect open | waited 03:00–03:40",
	}, timeLines(e.timesOf(c.ID, clk.now())))

	old := e.card(b, "dev", "old", clk.now())
	raw := e.cardNow(old.ID)
	log := []spell{{At: clk.now().Add(6 * time.Minute), Step: "dev", State: stateWorking}}
	assert.Equal(t, []string{
		"all 9 min: work 3 min, unknown 6 min",
		"dev open | unknown 03:40–03:46 | work 03:46–03:49",
	}, timeLines(cardTimes(b, raw, log, nil, nil, clk.now().Add(9*time.Minute))))
}
