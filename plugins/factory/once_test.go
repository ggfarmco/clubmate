package main

import (
	"encoding/json"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/testutil"
	"clubmate/pkg/cmdid"
	"clubmate/pkg/pluginsdk"
)

func (e *askEnv) twice(command string, args any) (first, second any) {
	e.t.Helper()
	raw, err := json.Marshal(args)
	require.NoError(e.t, err)
	cmd := pluginsdk.CommandRun{By: testutil.Owner, ID: command, WorkspaceID: testWS, Args: raw, RequestID: "req_" + command}
	first, err = e.a.command(e.t.Context(), nil, cmd)
	require.NoError(e.t, err)
	e.reload()
	second, err = e.a.command(e.t.Context(), nil, cmd)
	require.NoError(e.t, err)
	return first, second
}

func TestARepeatedRequestChangesTheBoardOnce(t *testing.T) {
	e := newAskEnv(t)
	c, _ := e.atGate()

	first, second := e.twice(cmdid.FactoryGateAnswer, gateAnswerArgs{Card: c.ID, Verdict: verdictApprove})
	assert.Equal(t, first.(gateReply).Entries, second.(gateReply).Entries)
	assert.Equal(t, first.(gateReply).Request.ID, second.(gateReply).Request.ID)

	entries := e.a.tl.count(testWS, c.ID)
	moved, again := e.twice(cmdid.FactoryMove, moveArgs{Card: c.ID, Step: "architect"})
	assert.Equal(t, moved.(moveReply).Entries, again.(moveReply).Entries)
	assert.Equal(t, entries+len(moved.(moveReply).Entries), e.a.tl.count(testWS, c.ID))

	cards := len(e.a.store.cards(testWS, e.b.ID))
	made, same := e.twice(cmdid.FactoryIdea, ideaArgs{Text: "Search by order", Board: e.b.ID})
	assert.Equal(t, made.(Card).ID, same.(Card).ID)
	assert.Len(t, e.a.store.cards(testWS, e.b.ID), cards+1)

	e.twice(cmdid.FactoryThreadPost, threadPostArgs{Card: c.ID, Text: "@architect why?"})
	posts := 0
	for _, x := range e.a.tl.list(testWS, c.ID, 0, e.a.tl.count(testWS, c.ID)) {
		if x.Text == "@architect why?" {
			posts++
		}
	}
	assert.Equal(t, 1, posts)
}

func TestAPostWakesEachRunOnceUnderOneKey(t *testing.T) {
	e := newAskEnv(t)
	e.agent(agentWriteArgs{Name: "Devon", Roles: []string{"Developer"}})
	c, first := e.atGate()
	e.answer(gateAnswerArgs{Card: c.ID, Verdict: verdictApprove})
	second := e.starts(2)[1].Run
	testutil.Eventually(t, func() bool { cl, _ := e.a.store.claim(testWS, c.ID); return cl.Started && cl.Run == second }, waitFor)

	keys := map[string]map[string]int{}
	lost := false
	e.fx.OnDeliver = func() {
		e.fx.mu.Lock()
		defer e.fx.mu.Unlock()
		d := e.fx.Delivers[len(e.fx.Delivers)-1]
		if keys[d.Run] == nil {
			keys[d.Run] = map[string]int{}
		}
		keys[d.Run][d.Key]++
		e.fx.DeliverErr = nil
		if d.Run == second && !lost {
			lost, e.fx.DeliverErr = true, errors.New("the reply is lost")
		}
	}
	e.post(c.ID, "@architect @developer is this right?")
	testutil.Eventually(t, func() bool {
		e.a.poke(testWS)
		e.fx.mu.Lock()
		defer e.fx.mu.Unlock()
		for _, n := range keys[second] {
			return n == 2 && len(keys[first]) == 1
		}
		return false
	}, waitFor)
	e.fx.mu.Lock()
	assert.Len(t, keys[second], 1)
	assert.NotContains(t, keys[second], "")
	e.fx.mu.Unlock()

	e.says(first, c.ID, "@developer look")
	e.says(first, c.ID, "@developer look")
	testutil.Eventually(t, func() bool {
		e.a.poke(testWS)
		e.fx.mu.Lock()
		defer e.fx.mu.Unlock()
		return len(keys[second]) == 3
	}, waitFor)
}
