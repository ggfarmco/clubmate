package main

import (
	"context"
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
	open := a.store.openClaims(ws)
	for _, b := range a.store.boards(ws) {
		if a.stoppedHere(ws, b.ID) {
			continue
		}
		known := true
		infos := func() []RuntimeInfo {
			rts, ok := a.exec.RuntimesNow(ws, b.Repo)
			known = ok
			return rts
		}
		waiting, held := a.pullOrder(ws, b)
		reserve := func(cards []Card) {
			for _, c := range cards {
				if d := a.decide(ws, b, c, infos, open); d.Kind == decideClaim {
					open[d.Agent.address()]++
				}
			}
		}
		reserve(waiting)
		if b.Live && len(b.Steps) > 0 && (board == "" || board == b.ID) {
			d := a.decide(ws, b, Card{Board: b.ID, Step: b.Steps[0].ID, State: stateQueued}, infos, open)
			p := factoryapi.Place{ID: b.ID, Title: b.Title, Before: strings.TrimSpace(d.Role.Title + " on")}
			switch {
			case d.Kind == decideUser:
				p.Before, p.After = "on", startsYou
			case known:
				p.After = d.starts()
			}
			out = append(out, p)
		}
		reserve(held)
	}
	return out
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
