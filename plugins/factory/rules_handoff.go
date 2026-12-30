package main

import (
	"cmp"
	"time"

	"clubmate/plugins/internal/agentsapi"
)

type following int

const (
	followStay following = iota
	followNext
	followWait
	followEnd
)

func followOf(row agentsapi.Session, found bool) following {
	switch {
	case !found:
		return followEnd
	case row.HandoffTo != "":
		return followNext
	case row.Handing != "":
		return followWait
	case row.Closed():
		return followEnd
	}
	return followStay
}

// handingOld is the age at which a mark with no handoff behind it goes: the call that ends it was lost.
const handingOld = 2 * time.Minute

const (
	noHandoffOther  = "Another session works on the step of card #%s, so this one is not handed off."
	noHandoffExpert = "An expert of card #%s gives one opinion, so its session is not handed off."
	noHandoffMoving = "Card #%s goes to another model now, so its session is not handed off."
	noHandoffLands  = "Card #%s lands now, so its session is not handed off."
	noHandoffDay    = "A session of the daily retro gives one answer, so it is not handed off. Give the answer now with the tool that your prompt names."
	noHandoffState  = "Card #%s does not work on its step now, so its session is not handed off."
	noHandoffTwice  = "Card #%s is being handed off already, so its session is not handed off again. Try again in a few minutes."
)

// noHandoff allows a card that works and one that waits for a limit, since another agent can go on with that one. A repeat of the
// request that the claim is marked with is the same handoff.
func noHandoff(c Card, cl claim, run, request string) string {
	switch {
	case run == "" || cl.Card != c.ID || cl.Run != run || cl.Step != c.Step:
		return noHandoffOther
	case cl.Moving:
		return noHandoffMoving
	case c.Landing != nil && c.Landing.Commit == "":
		return noHandoffLands
	case !cl.Started || c.State != stateWorking && c.State != stateWaitsForLimit:
		return noHandoffState
	case cl.Handing != nil && cl.Handing.Request != request:
		return noHandoffTwice
	}
	return ""
}

// runsOn is the session that a run goes on in and, when Handed is set, the agent that it was handed to.
type runsOn struct {
	Session, Runtime, Model, Effort string
	Handed                          bool
}

func (cl claim) session() string {
	return cmp.Or(cl.Session, sessionOf(cl.Run))
}

func (cl claim) behind(on runsOn) bool {
	return on.Session != "" && on.Session != cl.session()
}

// holds reports whether the event is about the run of the claim and not about a session that the run has left.
func (cl claim) holds(ev ExecEvent) bool {
	return cl.Run == ev.Run && (ev.Session == "" || ev.Session == cl.session())
}

// goesTo is the claim after the handoff. The mark says who goes on only when nobody could read it from the next session.
func (cl claim) goesTo(on runsOn) claim {
	to := cl.Handing
	cl.Session, cl.Handing = on.Session, nil
	switch {
	case on.Handed:
		cl.Runtime, cl.Model, cl.Effort = on.Runtime, on.Model, on.Effort
	case to != nil && to.Runtime != "":
		cl.Runtime, cl.Model, cl.Effort = to.Runtime, to.Model, to.Effort
	}
	return cl
}
