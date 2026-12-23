package main

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
)

const (
	decideNone   = ""
	decideUser   = "user"
	decideClaim  = "claim"
	decideWait   = "wait"
	decideNobody = "nobody"
	decideSignIn = "signIn"
	decideLimit  = "limit"
	decideBlock  = "block"
)

type decision struct {
	Kind   string
	Step   Step
	Role   Role
	Agent  Agent
	Route  route
	Why    string
	SignIn []string
}

func (ag Agent) slots() int {
	return max(1, ag.CardsAtOnce)
}

func (a *app) needsBase(c Card) bool {
	return !a.hasWorktree(c.ID) && (c.Part == nil || !a.hasWorktree(c.Part.Parent))
}

func (a *app) decide(ws string, b Board, c Card, infos func() []RuntimeInfo, open map[Address]int) decision {
	step, ok := stepOf(b, c.Step)
	if !ok {
		return decision{}
	}
	role, ok := roleOf(b, step.Role)
	if !ok {
		return decision{}
	}
	d := decision{Step: step, Role: role}
	if isUserAddress(role.Filler) {
		d.Kind = decideUser
		return d
	}
	if step.Code && a.needsBase(c) && a.prs.basePaused(boardRef(ws, liveBoard(b.ID)), a.now()) {
		d.Kind, d.Why = decideWait, waitsForBase
		return d
	}
	same, did := a.sameAgent(ws, b, c, step)
	return a.pick(ws, b, d, a.candidates(ws, b, c, step, role, open), same, did, infos, open)
}

func (a *app) pick(ws string, b Board, d decision, candidates []Agent, same Address, did Step, infos func() []RuntimeInfo, open map[Address]int) decision {
	if len(candidates) == 0 {
		d.Kind = decideNobody
		return d
	}
	runtimes := infos()
	var limited *route
	var hard []string
	var install []decision
	busy := false
	claimed := func(ag Agent, r route) decision {
		d.Kind, d.Agent, d.Route = decideClaim, ag, r
		return d
	}
	for _, ag := range candidates {
		r := a.route(ag, runtimes)
		full := open[ag.address()] >= ag.slots()
		switch r.Kind {
		case routeHard:
			hard = append(hard, fmt.Sprintf("%s runs on %s: %s", ag.Name, r.Runtime, r.Why))
		case routeLimited:
			if limited == nil || r.Until != nil && (limited.Until == nil || r.Until.After(*limited.Until)) {
				limited = &r
			}
		case routeSignIn:
			if !slices.Contains(d.SignIn, r.Runtime) {
				d.SignIn = append(d.SignIn, r.Runtime)
			}
		case routeInstall:
			if busy = busy || full; !full {
				install = append(install, decision{Agent: ag, Route: r})
			}
		default:
			if !full {
				return claimed(ag, r)
			}
			busy = true
			if ag.address() == same {
				d.Kind, d.Why = decideWait, waitsForAgentWords(ag.Name, cmp.Or(did.Title, did.ID), a.busyWith(ws, b, ag.address()))
				return d
			}
		}
	}
	switch {
	case len(install) > 0:
		return claimed(install[0].Agent, install[0].Route)
	case busy:
		d.Kind = decideWait
	case limited != nil:
		d.Kind, d.Route = decideLimit, *limited
	case len(d.SignIn) > 0:
		d.Kind, d.Why = decideSignIn, fmt.Sprintf(waitsForSignIn, strings.Join(d.SignIn, ", "))
	default:
		d.Kind, d.Agent, d.Why = decideBlock, candidates[0], noRunnableWhy(d.Role, hard)
	}
	return d
}
