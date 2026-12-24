package main

import "clubmate/plugins/internal/agentsapi"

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

const (
	noHandoffOther  = "Another session works on the step of card #%s, so this one is not handed off."
	noHandoffExpert = "An expert of card #%s gives one opinion, so its session is not handed off."
	noHandoffMoving = "Card #%s goes to another model now, so its session is not handed off."
	noHandoffLands  = "Card #%s lands now, so its session is not handed off."
	noHandoffDay    = "A session of the daily retro gives one answer, so it is not handed off. Give the answer now with the tool that your prompt names."
	noHandoffState  = "Card #%s does not work on its step now, so its session is not handed off."
)

func noHandoff(c Card, cl claim, run string) string {
	switch {
	case run == "" || cl.Card != c.ID || cl.Run != run || cl.Step != c.Step:
		return noHandoffOther
	case cl.Moving:
		return noHandoffMoving
	case c.Landing != nil && c.Landing.Commit == "":
		return noHandoffLands
	case !cl.Started || c.State != stateWorking:
		return noHandoffState
	}
	return ""
}
