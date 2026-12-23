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
	Busy   []busyAgent
}

func (d decision) goesOn(b Board, open loads) bool {
	return d.Kind == decideClaim && open[d.Agent.address()].on(b.ID) > 0
}

func (d decision) waitFor(list ...busyAgent) decision {
	d.Kind, d.Busy, d.Why = decideWait, list, waitsWords(list)
	if d.Why == "" {
		d.Busy = nil
	}
	return d
}

func (a *app) needsBase(c Card) bool {
	return !a.hasWorktree(c.ID) && (c.Part == nil || !a.hasWorktree(c.Part.Parent))
}

func (a *app) decide(ws string, b Board, c Card, infos func() []RuntimeInfo, open loads) decision {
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

func (a *app) pick(ws string, b Board, d decision, candidates []Agent, same Address, did Step, infos func() []RuntimeInfo, open loads) decision {
	if len(candidates) == 0 {
		d.Kind = decideNobody
		return d
	}
	runtimes := infos()
	var limited *route
	var hard []string
	var install []decision
	claimed := func(ag Agent, r route) decision {
		d.Kind, d.Agent, d.Route, d.Busy = decideClaim, ag, r, nil
		return d
	}
	for _, ag := range candidates {
		r := a.route(ag, runtimes)
		free := mayTake(ag, open[ag.address()], b.ID)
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
			if free {
				install = append(install, decision{Agent: ag, Route: r})
			} else {
				d.Busy = append(d.Busy, a.busyWith(ws, b, ag, open[ag.address()]))
			}
		default:
			if free {
				return claimed(ag, r)
			}
			held := a.busyWith(ws, b, ag, open[ag.address()])
			if ag.address() == same {
				held.Did = cmp.Or(did.Title, did.ID)
				return d.waitFor(held)
			}
			d.Busy = append(d.Busy, held)
		}
	}
	switch {
	case len(install) > 0:
		return claimed(install[0].Agent, install[0].Route)
	case len(d.Busy) > 0:
		return d.waitFor(d.Busy...)
	case limited != nil:
		d.Kind, d.Route = decideLimit, *limited
	case len(d.SignIn) > 0:
		d.Kind, d.Why = decideSignIn, fmt.Sprintf(waitsForSignIn, strings.Join(d.SignIn, ", "))
	default:
		d.Kind, d.Agent, d.Why = decideBlock, candidates[0], noRunnableWhy(d.Role, hard)
	}
	return d
}
