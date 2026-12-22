package main

import (
	"maps"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/plugins/internal/agentsapi"
)

func TestSpendOutlivesItsLogs(t *testing.T) {
	kv := newMemKV()
	at := time.Date(2026, 12, 21, 12, 0, 0, 0, time.UTC)
	a := newTestAppOn(t, kv, func() time.Time { return at })
	card := a.testCard(t, a.testBoard(t), "dev", stateWorking)
	piece := func(min int, usd float64) agentsapi.SpendPiece {
		return agentsapi.SpendPiece{From: at.Add(time.Duration(min) * time.Minute), At: at.Add(time.Duration(min+5) * time.Minute), USD: usd}
	}
	row := func(rev int64, pieces ...agentsapi.SpendPiece) agentsapi.SpendSession {
		return agentsapi.SpendSession{Session: "agt_dev", Card: card.ID, Step: "dev", Agent: "claude", Reports: true, CreatedAt: at, Rev: rev, Pieces: pieces}
	}
	save := func(rows ...agentsapi.SpendSession) {
		t.Helper()
		other := row(3, piece(0, 99))
		other.Session, other.Card = "agt_revert", card.ID+"~revert"
		require.NoError(t, a.store.saveSpend(t.Context(), testWS, agentsapi.Spend{Sessions: append(rows, other)}, func(string) map[string]Address { return nil }))
	}
	total := func() float64 {
		sum := 0.0
		for _, s := range a.store.spending(testWS, card.ID).Sessions {
			sum += spent(s.Pieces)
		}
		return sum
	}

	save(row(10, piece(0, 2)))
	save(row(20, piece(0, 2), piece(10, 3)))
	assert.InDelta(t, 5, total(), 1e-9)
	assert.Equal(t, []agentsapi.SpendHave{{Session: "agt_dev", Rev: 20}}, a.store.spendHave(testWS))

	before := maps.Clone(kv.data)
	same := row(20)
	same.Same = true
	save(same)
	assert.Equal(t, before, kv.data, "nothing new writes nothing")

	gone := row(0)
	gone.Missing = true
	save(gone)
	assert.InDelta(t, 5, total(), 1e-9, "the log is gone")
	save(row(5, piece(0, 1)))
	assert.InDelta(t, 5, total(), 1e-9, "a shorter log")
	save()
	assert.InDelta(t, 5, total(), 1e-9, "the session is gone")
	assert.Empty(t, a.store.spendHave(testWS))
	kept := a.store.spending(testWS, card.ID)
	require.Len(t, kept.Sessions, 1, "the spend of a revert run belongs to no card")
	assert.True(t, kept.Sessions[0].Gone)

	kv.failPrefix = "spend/"
	require.Error(t, a.store.saveSpend(t.Context(), testWS, agentsapi.Spend{Sessions: []agentsapi.SpendSession{row(30, piece(0, 9))}}, func(string) map[string]Address { return nil }))
	assert.Equal(t, kept, a.store.spending(testWS, card.ID), "a failed write changes nothing")
	kv.failPrefix = ""

	assert.True(t, sameJSON(kept, newTestAppOn(t, kv, a.now).store.spending(testWS, card.ID)), "after a restart")
}

func TestASessionKeepsTheAgentThatRanIt(t *testing.T) {
	a := newTestAppOn(t, newMemKV(), time.Now)
	card := a.testCard(t, a.testBoard(t), "dev", stateWorking)
	post := func(run string, by Address) {
		_, err := a.tl.append(t.Context(), testWS, card.ID, Entry{Kind: entryPost, By: by, Run: run})
		require.NoError(t, err)
	}
	save := func(runs ...string) map[string]Address {
		var rows []agentsapi.SpendSession
		for _, run := range runs {
			rows = append(rows, agentsapi.SpendSession{Session: sessionOf(run), Card: card.ID, Step: "dev"})
		}
		require.NoError(t, a.store.saveSpend(t.Context(), testWS, agentsapi.Spend{Sessions: rows}, func(c string) map[string]Address { return a.whoRan(t.Context(), testWS, c) }))
		out := map[string]Address{}
		for _, s := range a.store.spending(testWS, card.ID).Sessions {
			for _, run := range runs {
				if sessionOf(run) == s.Session {
					out[run] = s.By
				}
			}
		}
		return out
	}

	post("fs_agent", "agent:fa_1")
	post("fs_model", "model:claude/default")
	post("fs_moved", userLocal)
	assert.Equal(t, map[string]Address{"fs_agent": "agent:fa_1", "fs_model": "model:claude/default", "fs_moved": ""}, save("fs_agent", "fs_model", "fs_moved"))

	post("fs_moved", "agent:fa_2")
	post("fs_agent", "agent:fa_3")
	assert.Equal(t, map[string]Address{"fs_agent": "agent:fa_1", "fs_model": "model:claude/default", "fs_moved": "agent:fa_2"}, save("fs_agent", "fs_model", "fs_moved"))
}

func TestAClosedWeekIsFixed(t *testing.T) {
	open := agentsapi.SpendWeek{From: 100, To: 700, ResetsAt: 700, Rate: 0.1, Open: true}
	closed := agentsapi.SpendWeek{From: 100, To: 700, ResetsAt: 700, Rate: 0.2}
	next := agentsapi.SpendWeek{From: 700, To: 1300, ResetsAt: 1300, Rate: 0.4, Open: true}
	late := closed
	late.Rate = 0.3

	weeks := withWeeks(nil, []agentsapi.SpendWeek{open})
	weeks = withWeeks(weeks, []agentsapi.SpendWeek{closed, next})
	assert.Equal(t, []agentsapi.SpendWeek{closed, next}, withWeeks(weeks, []agentsapi.SpendWeek{late, next}))
	assert.Equal(t, []agentsapi.SpendWeek{closed, next}, withWeeks(weeks, nil), "agents keeps the last weeks only")
}
