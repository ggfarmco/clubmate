package main

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const architect Address = "agent:fa_arch"

func (a *app) gateCard(t *testing.T, b Board, conditions ...string) Card {
	c, err := a.store.addCard(t.Context(), testWS, Card{Board: b.ID, Title: "card", Step: "architect", State: stateWorking, Conditions: conditions, Requester: userLocal, BroughtBy: userLocal})
	require.NoError(t, err)
	return c
}

func (a *app) waitAtGate(t *testing.T, b Board) (Card, Request) {
	c := a.gateCard(t, b, "architecture")
	c, _, err := a.advance(t.Context(), testWS, c.ID, "dev", architect, "")
	require.NoError(t, err)
	reqs := a.store.requestsOf(testWS, c.ID)
	require.Len(t, reqs, 1)
	return c, reqs[0]
}

func (a *app) answer(t *testing.T, card, verdict, step, notes string) (gateReply, error) {
	args := gateAnswerArgs{Card: card, Verdict: verdict, Step: step, Notes: notes}
	reply, err := gateAnswerCommand(a, t.Context(), userCmd(args), args)
	if err != nil {
		return gateReply{}, err
	}
	return reply.(gateReply), nil
}

func TestGateAppliesOnlyWithItsCondition(t *testing.T) {
	now := time.Date(2026, 12, 20, 2, 0, 0, 0, time.UTC)
	a := newTestAppOn(t, newMemKV(), func() time.Time { return now })
	pub := a.pub.(*fakePublisher)
	b := a.testBoard(t)

	plain := a.gateCard(t, b)
	c, _, err := a.advance(t.Context(), testWS, plain.ID, "dev", architect, "")
	require.NoError(t, err)
	assert.Equal(t, "dev", c.Step)
	entries := a.tl.list(testWS, c.ID, 0, 10)
	require.Len(t, entries, 2)
	assert.Equal(t, Entry{Kind: entryMark, Step: "architect", Text: "skipped by the Analyst: no architecture"}, Entry{Kind: entries[0].Kind, Step: entries[0].Step, Text: entries[0].Text})

	c, r := a.waitAtGate(t, b)
	assert.Equal(t, "architect", c.Step)
	assert.Equal(t, stateWaitsForApproval, c.State)
	assert.Equal(t, columnNeedsYou, a.withColumn(testWS, c).Column)
	assert.Equal(t, userLocal, r.To)
	require.Equal(t, []string{topicCardMoved, topicGateWaits}, pub.topics)
	var waits map[string]any
	require.NoError(t, json.Unmarshal(pub.body[1], &waits))
	assert.Equal(t, map[string]any{
		"workspace": testWS, "card": c.ID, "board": b.ID, "step": "architect",
		"decider": "user:local", "deadline": now.Add(time.Hour).Format(time.RFC3339),
	}, waits)
}

func TestAgentCannotDecideAUserGate(t *testing.T) {
	a := newTestApp(t)
	a.runOf = func(string, string) (string, bool) { return "fs_1", true }
	_, r := a.waitAtGate(t, a.testBoard(t))

	args := verdictArgs{Request: r.ID, Verdict: verdictApprove, Notes: "fine"}
	_, err := verdictCommand(a, t.Context(), agentCmd(args), args)
	require.EqualError(t, err, "only the user decides this gate")
}

func TestReviseKeepsTheStepAndQueuesItsAgent(t *testing.T) {
	a := newTestApp(t)
	c, _ := a.waitAtGate(t, a.testBoard(t))

	reply, err := a.answer(t, c.ID, verdictRevise, "", "split the store first")
	require.NoError(t, err)
	assert.Equal(t, "architect", reply.Card.Step)
	assert.Equal(t, stateQueued, reply.Card.State)
	assert.Equal(t, verdictRevise, reply.Request.Verdict.Kind)
	entries := a.tl.list(testWS, c.ID, 0, 10)
	last := entries[len(entries)-1]
	assert.Equal(t, Entry{Kind: entryVerdict, By: userLocal, Step: "architect", Text: verdictRevise, Why: "split the store first"}, Entry{Kind: last.Kind, By: last.By, Step: last.Step, Text: last.Text, Why: last.Why})
}

func TestSendBackOnlyToAnAllowedStep(t *testing.T) {
	a := newTestApp(t)
	c, _ := a.waitAtGate(t, a.testBoard(t))

	_, err := a.answer(t, c.ID, verdictSendBack, "qa", "")
	require.EqualError(t, err, "the board has no back move architect → qa")

	reply, err := a.answer(t, c.ID, verdictSendBack, "analyst", "the scope is unclear")
	require.NoError(t, err)
	assert.Equal(t, "analyst", reply.Card.Step)
	assert.Equal(t, 1, reply.Card.Loops["architect>analyst"])
}
