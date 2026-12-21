package main

import (
	"encoding/json"
	"slices"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/pkg/pluginsdk"
)

func (e *pullEnv) set(cmd func(any) pluginsdk.CommandRun, args fillArgs) error {
	_, err := fillCommand(e.a, e.t.Context(), cmd(args), args)
	return err
}

func (e *pullEnv) onRole(board, role string) []Address {
	b, ok := e.a.store.board(testWS, board)
	require.True(e.t, ok)
	r, ok := roleOf(b, role)
	require.True(e.t, ok)
	return e.a.workers(testWS, r)
}

func (e *pullEnv) storedRole(board, role string) Role {
	b, _ := e.a.store.board(testWS, board)
	r, _ := roleOf(b, role)
	return r
}

func TestRoleKeepsItsExactAgentsAcrossARestart(t *testing.T) {
	e := newPullEnv(t)
	b := e.board()
	one, two := e.developer("Dev-1"), e.developer("Dev-2")
	arch := e.agent(agentWriteArgs{Name: "Arch-1", Roles: []string{"Architect"}})
	require.Equal(t, []Address{one.address(), two.address()}, e.onRole(b.ID, "developer"))

	require.NoError(t, e.set(userCmd, fillArgs{Board: b.ID, Role: "developer", Agents: &[]string{one.ID, two.ID}}))
	three := e.developer("Dev-3")
	assert.Equal(t, []Address{one.address(), two.address()}, e.onRole(b.ID, "developer"), "a new agent stays off a role that the user set")

	require.NoError(t, e.set(userCmd, fillArgs{Board: b.ID, Role: "developer", Agents: &[]string{one.ID}}))
	assert.Equal(t, []Address{one.address()}, e.onRole(b.ID, "developer"))
	require.NoError(t, e.set(userCmd, fillArgs{Board: b.ID, Role: "developer", Filler: arch.address()}))
	require.NoError(t, e.set(userCmd, fillArgs{Board: b.ID, Role: "architect", Agents: &[]string{}}))
	e.restart()
	require.NoError(t, e.a.store.ensure(t.Context(), testWS))

	assert.Equal(t, []Address{arch.address()}, e.onRole(b.ID, "developer"))
	assert.Empty(t, e.onRole(b.ID, "architect"), "an emptied role does not get its agents back by profile")
	assert.Equal(t, []Agent{arch, one, two, three}, e.a.store.agents(testWS), "no profile changed")
}

func TestRoleOfABoardFromBeforeTheSetKeepsItsWorkers(t *testing.T) {
	e := newPullEnv(t)
	b := e.board()
	one := e.developer("Dev-1")
	arch := e.agent(agentWriteArgs{Name: "Arch-1", Roles: []string{"Architect"}})
	raw, err := json.Marshal(b)
	require.NoError(t, err)
	var old map[string]any
	require.NoError(t, json.Unmarshal(raw, &old))
	for _, r := range old["roles"].([]any) {
		if role := r.(map[string]any); role["id"] == "developer" {
			role["filler"] = string(arch.address())
		}
	}
	e.a.stopWork()
	require.NoError(t, e.kv.StorageSet(t.Context(), boardKey(testWS, b.ID), old))
	e.a = e.start()
	require.NoError(t, e.a.store.ensure(t.Context(), testWS))

	assert.Equal(t, []Address{arch.address(), one.address()}, e.onRole(b.ID, "developer"))
	assert.Equal(t, []Address{arch.address()}, e.onRole(b.ID, "architect"))
}

func TestRoleIsNotOverwrittenWhenItChangedSinceTheCallerSawIt(t *testing.T) {
	e := newPullEnv(t)
	b := e.board()
	model := Address("model:claude/fable")
	ana := e.agent(agentWriteArgs{Name: "Ana", Roles: []string{"Analyst"}})
	require.NoError(t, e.set(userCmd, fillArgs{Board: b.ID, Role: "analyst", Filler: model}))

	err := e.set(userCmd, fillArgs{Board: b.ID, Role: "analyst", Filler: userLocal, Expect: &[]Address{ana.address()}})
	require.ErrorIs(t, err, errRoleChanged)
	assert.ErrorContains(t, err, "Fable (model) has it")
	assert.Equal(t, []Address{model}, e.onRole(b.ID, "analyst"))

	assign := fillArgs{Board: b.ID, Role: "analyst", Filler: ana.address(), Expect: &[]Address{model}}
	require.NoError(t, e.set(userCmd, assign))
	require.NoError(t, e.set(userCmd, assign), "a double tap is safe")
	assert.Equal(t, []Address{ana.address()}, e.onRole(b.ID, "analyst"))
}

func TestFillChecksItsArgumentsAndTheCaller(t *testing.T) {
	e := newPullEnv(t)
	b := e.board()
	dev := e.developer("Dev")

	assert.ErrorIs(t, e.set(agentCmd, fillArgs{Board: b.ID, Role: "qa", Agents: &[]string{dev.ID}}), errFillLiveBoard)
	assert.ErrorIs(t, e.set(userCmd, fillArgs{Board: b.ID, Role: "qa"}), errFillArgs)
	assert.ErrorIs(t, e.set(userCmd, fillArgs{Board: b.ID, Role: "qa", Agents: &[]string{"fa_gone"}}), errAgentNotFound)
	assert.ErrorContains(t, e.set(userCmd, fillArgs{Board: b.ID, Role: "qa", Agents: &[]string{dev.ID, string(dev.address())}}), "twice")
	assert.Equal(t, Role{ID: "qa", Title: "QA"}, e.storedRole(b.ID, "qa"))
}

func TestBoardWriteKeepsTheAgentsOfARoleItDoesNotName(t *testing.T) {
	e := newPullEnv(t)
	b := e.board()
	dev, qa := e.developer("Dev"), e.agent(agentWriteArgs{Name: "QA-1", Roles: []string{"QA"}})
	require.NoError(t, e.set(userCmd, fillArgs{Board: b.ID, Role: "developer", Agents: &[]string{qa.ID}}))
	require.NoError(t, e.set(userCmd, fillArgs{Board: b.ID, Role: "architect", Agents: &[]string{}}))

	roles := []Role{}
	for _, r := range b.Roles {
		r.Filler = ""
		switch r.ID {
		case "qa":
			r.Filler = dev.address()
		case "analyst":
			r.Filler = "model:claude/fable"
		}
		roles = append(roles, r)
	}
	write := boardWriteArgs{Board: b.ID, Roles: &roles}
	_, err := boardWriteCommand(e.a, t.Context(), agentCmd(write), write)
	require.NoError(t, err)
	on := boardArgs{Board: b.ID}
	_, err = boardOnCommand(e.a, t.Context(), userCmd(on), on)
	require.NoError(t, err)

	assert.Equal(t, []Address{qa.address()}, e.onRole(b.ID, "developer"))
	assert.Equal(t, &[]string{}, e.storedRole(b.ID, "architect").Agents)
	assert.Equal(t, []Address{dev.address()}, e.onRole(b.ID, "qa"), "a new agent filler is the whole set")
	assert.Equal(t, Address("model:claude/fable"), e.storedRole(b.ID, "analyst").Filler)
	assert.Equal(t, Role{ID: "security", Title: "Security"}, e.storedRole(b.ID, "security"))
	assert.Equal(t, userLocal, e.storedRole(b.ID, "requester").Filler)
}

func TestExportAndImportKeepEachStoredFormOfARole(t *testing.T) {
	e := newPullEnv(t)
	b := e.board()
	one, two := e.developer("Dev-1"), e.developer("Dev-2")
	want := map[string]Role{
		"developer": {Agents: &[]string{two.ID, one.ID}},
		"architect": {Agents: &[]string{}},
		"qa":        {Filler: one.address()},
		"analyst":   {Filler: "model:claude/fable"},
		"security":  {},
	}
	_, err := e.a.store.mutateBoard(t.Context(), testWS, b.ID, func(b *Board) error {
		for id, r := range want {
			setRole(b.Roles, id, r)
		}
		return nil
	})
	require.NoError(t, err)
	raw := e.a.exportJSON(t, b.ID)

	in := importArgs{JSON: string(raw)}
	out, err := importCommand(e.a, t.Context(), userCmd(in), in)
	require.NoError(t, err)
	got := out.(importReply).Board

	assert.JSONEq(t, string(raw), string(e.a.exportJSON(t, got.ID)))
	for id, r := range want {
		role, _ := roleOf(got, id)
		assert.Equal(t, r.Filler, role.Filler, id)
		assert.Equal(t, r.Agents, role.Agents, id)
	}

	var file boardFile
	require.NoError(t, json.Unmarshal(raw, &file))
	i := slices.IndexFunc(file.Board.Roles, func(r fileRole) bool { return r.ID == "developer" })
	file.Board.Roles[i].Agents = &[]string{"Ghost"}
	raw, err = json.Marshal(file)
	require.NoError(t, err)
	in = importArgs{JSON: string(raw), Board: b.ID}
	out, err = importCommand(e.a, t.Context(), userCmd(in), in)
	require.NoError(t, err)
	reply := out.(importReply)
	role, _ := roleOf(*reply.Board.Pending, "developer")
	assert.Equal(t, &[]string{}, role.Agents, "no known agent leaves the role empty, not by profile")
	assert.Equal(t, []string{"Ghost"}, reply.UnknownAgents)
}

func TestWorkerThatLeftTheRoleDoesNotGetTheCard(t *testing.T) {
	e := newPullEnv(t)
	stale := e.board()
	model := Address("model:claude/fable")
	c := e.card(stale, "analyst", "card", time.Now())
	step, _ := stepOf(stale, "analyst")
	require.NoError(t, e.set(userCmd, fillArgs{Board: stale.ID, Role: "analyst", Agents: &[]string{}}))

	_, ok, err := e.a.claimCard(t.Context(), testWS, stale, c.ID, step, model, route{Runtime: runtimeClaude})
	require.NoError(t, err)
	assert.False(t, ok)
	require.NoError(t, e.a.blockQueued(t.Context(), testWS, c.ID, step.ID, model, "no runtime"))
	require.NoError(t, e.a.handToUser(t.Context(), testWS, c.ID, step))
	assert.Equal(t, stateQueued, e.cardNow(c.ID).State)
}

func TestSwapLetsTheOldWorkerEndItsStepAndGivesTheNextCardToTheNewOne(t *testing.T) {
	e := newPullEnv(t)
	b := e.board()
	model := Address("model:claude/fable")
	ana := e.agent(agentWriteArgs{Name: "Ana", Roles: []string{"Analyst"}})
	require.NoError(t, e.set(userCmd, fillArgs{Board: b.ID, Role: "analyst", Filler: model}))
	first := e.card(b, "analyst", "first", time.Now())
	e.pull()
	run := e.starts(1)[0].Run
	require.Equal(t, model, e.started(first.ID).Agent)

	require.NoError(t, e.set(userCmd, fillArgs{Board: b.ID, Role: "analyst", Filler: ana.address(), Expect: &[]Address{model}}))
	next := e.card(b, "analyst", "next", time.Now())
	e.pull()
	e.starts(2)

	assert.Equal(t, ana.address(), e.started(next.ID).Agent)
	_, err := e.stepDone("agt_"+run, first.ID, "architect")
	require.NoError(t, err)
	assert.Equal(t, "architect", e.cardNow(first.ID).Step)
}

func TestAgentInTheSetOfARoleIsNotDeleted(t *testing.T) {
	e := newPullEnv(t)
	b := e.board()
	helper := e.agent(agentWriteArgs{Name: "Helper", Roles: []string{"helper"}})
	require.NoError(t, e.set(userCmd, fillArgs{Board: b.ID, Role: "qa", Agents: &[]string{helper.ID}}))

	err := e.deleteAgent(userCmd, helper.ID)

	require.ErrorIs(t, err, errAgentInUse)
	assert.ErrorContains(t, err, "it fills the role QA of the board Dev")
}
