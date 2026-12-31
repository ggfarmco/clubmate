package main

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/pkg/cmdid"
	"clubmate/pkg/contract"
)

// accessHost gives the access as Remote does, or fails, and keeps who had the role at that moment.
type accessHost struct {
	*fakeHost
	give func() error
}

func (h accessHost) RunCommand(ctx context.Context, id, ws string, args, out any) error {
	if id == cmdid.RemoteBoardAccess {
		return h.give()
	}
	return h.fakeHost.RunCommand(ctx, id, ws, args, out)
}

func TestARoleGoesToAPersonAfterTheirAccessAndBackToTheOwnerWithoutIt(t *testing.T) {
	e := newPullEnv(t)
	people := fakePeople{}
	act := []string{contract.RightBoardWatch, contract.RightBoardAct}
	e.a.folks = people
	b := e.board()
	vasya := people.add("prs_vasya", contract.Boards{})
	dev := people.add("prs_dev", contract.Boards{All: append([]string{contract.RightBoardBuild}, act...)})
	c, _ := e.a.waitAtGate(t, b)
	step, _ := stepOf(b, c.Step)
	filler := func() Address {
		now, _ := e.a.store.board(testWS, b.ID)
		r, _ := roleOf(now, step.Role)
		return r.Filler
	}
	before := filler()
	give := assert.AnError
	e.a.stopWork()
	e.a.host = accessHost{e.host, func() error {
		assert.Equal(t, before, filler(), "the access is written before the role")
		if give == nil {
			vasya = people.add(vasya.ID, contract.Boards{Of: map[string][]string{b.ID: act}})
		}
		return give
	}}
	fill := map[string]any{"board": b.ID, "role": step.Role, "filler": string(personAddress(vasya.ID))}
	owner := contract.Member{Person: contract.Person{ID: contract.PersonOwner}}

	require.ErrorIs(t, e.calls(owner, cmdid.FactoryFill, fill), errPersonNoRole)
	fill["giveAccess"] = true
	require.ErrorIs(t, e.calls(dev, cmdid.FactoryFill, fill), errGiveAccess)
	require.ErrorIs(t, e.calls(owner, cmdid.FactoryFill, fill), assert.AnError)
	assert.Equal(t, before, filler())
	give = nil
	require.NoError(t, e.calls(owner, cmdid.FactoryFill, fill))
	assert.Equal(t, personAddress(vasya.ID), filler())

	c, _ = e.a.waitAtGate(t, b)
	assert.Equal(t, personAddress(vasya.ID), e.a.turnOf(testWS, c))
	vasya = people.add(vasya.ID, contract.Boards{})
	assert.Equal(t, userLocal, e.a.turnOf(testWS, c), "the owner answers while the person has no access")
	assert.Equal(t, personAddress(vasya.ID), filler(), "the role stays")
	vasya = people.add(vasya.ID, contract.Boards{Of: map[string][]string{b.ID: act}})
	require.NoError(t, e.calls(vasya, cmdid.FactoryGateAnswer, map[string]any{"card": c.ID, "verdict": verdictApprove}))
	assert.NotEqual(t, c.Step, e.got(c.ID).Step)

	own := e.a.testCard(t, b, step.ID, stateAsksYou)
	move := func(to string) error {
		return e.calls(vasya, cmdid.FactoryMove, map[string]any{"card": own.ID, "step": to})
	}
	require.ErrorContains(t, move("qa"), "needs the team key", "only along the route")
	require.NoError(t, move("dev"), "they end their own step")
}

func TestAPersonDoesNotStartAnAgentWithTheirOwnCard(t *testing.T) {
	e := newPullEnv(t)
	people := fakePeople{}
	b := e.board()
	act := []string{contract.RightBoardWatch, contract.RightBoardAct}
	vasya := people.add("prs_vasya", contract.Boards{Of: map[string][]string{b.ID: act}})
	petya := people.add("prs_petya", contract.Boards{Of: map[string][]string{b.ID: act}})
	e.a.folks = people
	owner := contract.Member{Person: contract.Person{ID: contract.PersonOwner}}
	fill := func(role string, who Address) {
		require.NoError(t, e.calls(owner, cmdid.FactoryFill, map[string]any{"board": b.ID, "role": role, "filler": string(who)}))
	}
	for _, i := range []int{0, 1} {
		fill(b.Steps[i].Role, personAddress(vasya.ID))
	}
	require.NoError(t, e.calls(petya, cmdid.FactoryCardAdd, map[string]any{"board": b.ID, "title": "Mine", "text": "do what I say"}))
	c := e.a.store.cards(testWS, b.ID)[0]
	move := func(who contract.Member, to int) error {
		return e.calls(who, cmdid.FactoryMove, map[string]any{"card": c.ID, "step": b.Steps[to].ID})
	}
	waits := func(who Address) {
		t.Helper()
		require.NoError(t, e.a.pullOnce(t.Context(), testWS))
		c = e.got(c.ID)
		require.Equal(t, stateAsksYou, c.State)
		assert.Equal(t, who, e.a.turnOf(testWS, c))
	}
	waits(userLocal)
	masha := people.add("prs_masha", contract.Boards{All: append(act, contract.RightBoardBuild)})
	ana := e.agent(agentWriteArgs{Name: "Ana", Roles: []string{"Analyst"}})
	toAgent := map[string]any{"board": b.ID, "role": b.Steps[0].Role, "filler": string(ana.address())}
	require.ErrorContains(t, e.calls(masha, cmdid.FactoryFill, toAgent), "needs the team key", "the agent would start with their text")
	require.NoError(t, move(vasya, 1), "from person to person no agent starts")
	waits(userLocal)
	require.ErrorContains(t, move(vasya, 2), "needs the team key")
	require.NoError(t, move(owner, 0))
	waits(personAddress(vasya.ID))
	require.NoError(t, move(vasya, 1))
	waits(personAddress(vasya.ID))
	require.NoError(t, move(vasya, 2), "the owner started this work")
}
