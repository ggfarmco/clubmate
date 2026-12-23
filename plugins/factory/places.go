package main

import (
	"context"
	"slices"
	"strings"
	"time"

	"clubmate/pkg/pluginsdk"
	"clubmate/plugins/internal/factoryapi"
)

const (
	startsNow      = "· starts now"
	startsWhenFree = "· starts when free"
	startsLimited  = "· waits: "
	startsSignIn   = "· waits for a sign-in to "
	startsNever    = "· no agent can run it"
	startsYou      = "· waits for you"
)

type placesArgs struct {
	Board string `json:"board"`
}

func placesCommand(a *app, _ context.Context, cmd pluginsdk.CommandRun, args placesArgs) (any, error) {
	ws := cmd.WorkspaceID
	if args.Board != "" {
		if _, ok := a.store.board(ws, args.Board); !ok {
			return nil, errBoardNotFound
		}
	}
	return factoryapi.Places{Boards: a.places(ws, args.Board)}, nil
}

func (a *app) places(ws, board string) []factoryapi.Place {
	out := []factoryapi.Place{}
	lines := a.pullLines(ws)
	for _, b := range a.store.boards(ws) {
		if b.Live && len(b.Steps) > 0 && (board == "" || board == b.ID) && !a.stoppedHere(ws, b.ID) {
			out = append(out, a.placeOn(ws, b, lines))
		}
	}
	return out
}

func (a *app) placeOn(ws string, b Board, lines [][]pullItem) factoryapi.Place {
	known := true
	infosOf := func(on Board) func() []RuntimeInfo {
		return func() []RuntimeInfo {
			rts, ok := a.exec.RuntimesNow(ws, on.Repo)
			known = known && (ok || on.Repo != b.Repo)
			return rts
		}
	}
	card := Card{Board: b.ID, Step: b.Steps[0].ID, State: stateQueued, Since: a.now()}
	open, d, found := a.store.openClaims(ws), decision{}, false
	line := append(slices.Clone(lines[0]), pullItem{Board: b, Card: card})
	fairQueue(line, func(item pullItem, first bool) bool {
		if found || a.stoppedHere(ws, item.Board.ID) {
			return false
		}
		if step, roles := seatsAhead(item.Board, item.Card); item.Card.ID != "" && len(roles) > 0 {
			return a.planSeats(ws, item, step, roles, infosOf(item.Board), open, first)
		}
		next := a.decide(ws, item.Board, item.Card, infosOf(item.Board), open)
		if first && next.goesOn(item.Board, open) {
			return true
		}
		if item.Card.ID == "" {
			d, found = next, true
			return false
		}
		if next.Kind == decideClaim {
			open.add(next.Agent.address(), item.Board.ID, item.Card.ID)
		}
		return false
	})
	p := factoryapi.Place{ID: b.ID, Title: b.Title, Before: strings.TrimSpace(d.Role.Title + " on")}
	switch {
	case d.Kind == decideUser:
		p.Before, p.After = "on", startsYou
	case known:
		p.After = d.starts()
	}
	return p
}

func seatsAhead(b Board, c Card) (Step, []Role) {
	step, ok := stepOf(b, c.Step)
	if !ok {
		return Step{}, nil
	}
	var names []string
	switch {
	case waitsSeat(c):
		for _, s := range c.atWork().Seats {
			if s.State == seatWaiting {
				names = append(names, s.Role)
			}
		}
	case needsCouncil(c, step):
		names = slices.DeleteFunc(slices.Clone(step.Experts), func(name string) bool {
			_, skipped := skipOf(c, step, name)
			return skipped
		})
	}
	var roles []Role
	for _, name := range names {
		if r, ok := roleOf(b, name); ok {
			roles = append(roles, r)
		}
	}
	return step, roles
}

func (a *app) planSeats(ws string, item pullItem, step Step, roles []Role, infos func() []RuntimeInfo, open loads, first bool) (later bool) {
	for _, r := range roles {
		d := a.pick(ws, item.Board, decision{Step: step, Role: r}, a.seatFillers(ws, item.Card, &council{Step: step.ID}, r, open), "", Step{}, infos, open)
		switch {
		case first && d.goesOn(item.Board, open):
			later = true
		case d.Kind == decideClaim:
			open.add(d.Agent.address(), item.Board.ID, item.Card.ID)
		}
	}
	return later
}

func (d decision) starts() string {
	switch d.Kind {
	case decideClaim:
		return startsNow
	case decideLimit:
		text := startsLimited + titleCase(d.Route.Runtime) + " is limited"
		if d.Route.Until != nil {
			text += " until " + d.Route.Until.In(time.Local).Format(clockLayout)
		}
		return text
	case decideSignIn:
		names := make([]string, 0, len(d.SignIn))
		for _, r := range d.SignIn {
			names = append(names, titleCase(r))
		}
		return startsSignIn + strings.Join(names, ", ")
	case decideBlock, decideNobody:
		return startsNever
	case decideWait:
		return startsWhenFree
	}
	return ""
}
