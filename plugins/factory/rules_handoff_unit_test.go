package main

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"clubmate/plugins/internal/agentsapi"
)

func TestACardHandsItsSessionOffOnlyInTheMiddleOfItsStep(t *testing.T) {
	for name, tc := range map[string]struct {
		edit func(*Card, *claim)
		run  string
		want string
	}{
		"in the middle of the step":        {run: "fs_1"},
		"it landed once and works again":   {run: "fs_1", edit: func(c *Card, _ *claim) { c.Landing = &Landing{Commit: "abc"} }},
		"the step's prompt is not there":   {run: "fs_1", want: noHandoffState, edit: func(_ *Card, cl *claim) { cl.Started = false }},
		"the step is done":                 {run: "fs_1", want: noHandoffOther, edit: func(c *Card, _ *claim) { c.Step = "qa" }},
		"a mention woke the run of before": {run: "fs_0", want: noHandoffOther},
		"no run holds the session":         {want: noHandoffOther, edit: func(_ *Card, cl *claim) { cl.Run = "" }},
		"the card goes to another model":   {run: "fs_1", want: noHandoffMoving, edit: func(_ *Card, cl *claim) { cl.Moving = true }},
		"the card lands":                   {run: "fs_1", want: noHandoffLands, edit: func(c *Card, _ *claim) { c.Landing = &Landing{Asked: true} }},
		"the card waits for your answer":   {run: "fs_1", want: noHandoffState, edit: func(c *Card, _ *claim) { c.State = stateAsksYou }},
		"the card waits for the limit":     {run: "fs_1", edit: func(c *Card, _ *claim) { c.State = stateWaitsForLimit }},
		"the same handoff again":           {run: "fs_1", edit: func(_ *Card, cl *claim) { cl.Handing = &handingMark{Request: "r1"} }},
		"another handoff":                  {run: "fs_1", want: noHandoffTwice, edit: func(_ *Card, cl *claim) { cl.Handing = &handingMark{Request: "r0"} }},
		"the card is blocked":              {run: "fs_1", want: noHandoffState, edit: func(c *Card, _ *claim) { c.State = stateBlocked }},
	} {
		c := Card{ID: "fc_1", Step: "dev", State: stateWorking}
		cl := claim{Card: "fc_1", Step: "dev", Run: "fs_1", Started: true}
		if tc.edit != nil {
			tc.edit(&c, &cl)
		}
		assert.Equal(t, tc.want, noHandoff(c, cl, tc.run, "r1"), name)
	}
}

func TestTheSpendOfAHandedOffRunStaysWithItsAgentWhenTheEarlierSessionIsDeleted(t *testing.T) {
	first := agentsapi.SpendSession{Card: "fc_1", Step: "dev", Session: "a"}
	next := agentsapi.SpendSession{Card: "fc_1", Step: "dev", Session: "x", Parent: "a", Under: agentsapi.SpendHandoff}
	ran := func() map[string]Address { return map[string]Address{"a": "agent:devi"} }
	kept := cardSpending{Card: "fc_1"}.with([]agentsapi.SpendSession{first, next}, Board{}, ran)
	next.Parent, next.Under = "", ""
	kept = kept.with([]agentsapi.SpendSession{next}, Board{}, ran)

	p := spendPlacer{byID: map[string]spendSession{}}
	for _, s := range kept.Sessions {
		p.byID[s.Session] = s
	}
	assert.Len(t, kept.Sessions, 2)
	assert.Equal(t, Address("agent:devi"), p.ranBy(p.byID["x"]))
}
