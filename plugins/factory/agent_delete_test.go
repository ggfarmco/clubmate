package main

import (
	"slices"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/testutil"
	"clubmate/pkg/pluginsdk"
)

func (e *pullEnv) deleteAgent(cmd func(any) pluginsdk.CommandRun, id string) error {
	args := agentDeleteArgs{Agent: id}
	_, err := agentDeleteCommand(e.a, e.t.Context(), cmd(args), args)
	return err
}

func TestDeletedAgentStaysGoneAndNoWriteCanPointAtIt(t *testing.T) {
	e := newPullEnv(t)
	b := e.board()
	unused := e.agent(agentWriteArgs{Name: "Unused (was Dev-3 Fable)", Roles: []string{"unused"}})
	dev := e.developer("Dev")
	addr := unused.address()

	require.ErrorIs(t, e.deleteAgent(agentCmd, dev.ID), errAgentFillsRole)
	require.NoError(t, e.deleteAgent(agentCmd, unused.ID))
	e.restart()

	assert.Equal(t, []Agent{dev}, e.a.store.agents(testWS))
	assert.Equal(t, "a deleted agent", e.a.whoName(testWS, addr))
	assert.ErrorIs(t, e.deleteAgent(userCmd, unused.ID), errAgentNotFound)
	dev.Fallbacks = map[string]Address{fallbackQuestion: addr}
	_, err := e.a.store.putAgent(t.Context(), testWS, dev, false)
	assert.ErrorIs(t, err, errAgentNotFound)
	roles := slices.Clone(b.Roles)
	setRole(roles, "developer", exactRole(addr))
	write := boardWriteArgs{Board: b.ID, Roles: &roles}
	_, err = boardWriteCommand(e.a, t.Context(), userCmd(write), write)
	assert.ErrorIs(t, err, errAgentNotFound)
}

func TestDeletedAgentsNotesGoAlsoWhenTheMemoryPluginComesBackAfterARestart(t *testing.T) {
	e := newPullEnv(t)
	e.board()
	dev, gone := e.developer("Dev"), e.agent(agentWriteArgs{Name: "Unused", Roles: []string{"unused"}})
	kept := e.addNote(dev.ID, "run the linter")
	e.addNote(gone.ID, "use the store")
	e.host.setMemoryDown(true)

	require.NoError(t, e.deleteAgent(userCmd, gone.ID))
	e.restart()
	e.host.setMemoryDown(false)
	e.a.memoryReady()

	testutil.Eventually(t, func() bool { return len(e.host.notesOf(gone.ID)) == 0 }, waitFor)
	assert.Equal(t, []Note{kept}, e.host.notesOf(dev.ID))
	testutil.Eventually(t, func() bool {
		left, err := e.kv.StorageList(t.Context(), goneNotesKey(testWS, ""))
		return err == nil && len(left) == 0
	}, waitFor)
}

func TestAgentInUseIsNotDeletedAndEachUseIsNamed(t *testing.T) {
	e := newPullEnv(t)
	b := e.board()
	dev := e.developer("Dev")
	addr := dev.address()
	c := e.card(b, "dev", "Login", time.Now())
	e.pull()
	e.started(c.ID)
	e.fill(b, "qa", addr)
	_, err := e.a.store.mutateBoard(t.Context(), testWS, b.ID, func(b *Board) error {
		b.Steps[slices.IndexFunc(b.Steps, func(s Step) bool { return s.Gate != nil })].Gate.Decider = addr
		return nil
	})
	require.NoError(t, err)
	args := agentWriteArgs{Name: "QA", Roles: []string{"QA"}, Fallbacks: &[]string{"question=" + string(addr)}}
	_, err = agentWriteCommand(e.a, t.Context(), userCmd(args), args)
	require.NoError(t, err)
	_, _, err = e.a.store.mutateGate(t.Context(), testWS, c.ID, func(c *Card, put func(Request) Request) error {
		put(Request{Card: c.ID, Step: c.Step, Kind: requestQuestion, To: addr, Decider: addr, Created: time.Now()})
		return nil
	})
	require.NoError(t, err)

	err = e.deleteAgent(userCmd, dev.ID)

	require.ErrorIs(t, err, errAgentInUse)
	assert.Equal(t, "the agent is still in use: it works on card #1 Login; it fills the role QA of the board Dev; "+
		"it decides the gate of the step Architect of the board Dev; it is the question fallback of QA; it decides an open request on card #1 Login", err.Error())
	_, ok := e.a.store.agent(testWS, dev.ID)
	assert.True(t, ok)
}
