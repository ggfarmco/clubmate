package main

import (
	"context"

	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/sdui"
)

const (
	kindSteps = "steps"
	nameSteps = "All steps"

	actionStepShow = "stepShow"

	labelOnBoard = "On the board"
	labelRoute   = "Route"
)

type cardSpendings struct {
	times cardTime
	spend spendView
}

func (a *app) spendingsOf(ws string, b Board, c Card) cardSpendings {
	if !a.seesWork() {
		return cardSpendings{}
	}
	tm := a.timesOf(ws, b, c)
	return cardSpendings{times: tm, spend: a.spendOf(ws, b, c, tm)}
}

func (s cardSpendings) sums() (span, cost string) {
	if len(s.times.Visits) > 0 {
		span = totalWords(s.times)
	}
	if s.spend.Known {
		cost = s.spend.cost() + atRates
	}
	return span, cost
}

// offersGate says that the page has the button Make this gate apply. Only the owner has it.
func (a *app) offersGate(ws string, b Board, c Card) bool {
	_, ok := a.skippedGate(ws, b, c)
	return ok && a.ownerReads()
}

func (a *app) routeExtras(ws, id string, b Board, c Card, mac bool) []sdui.Node {
	var out []sdui.Node
	if a.offersGate(ws, b, c) {
		apply := sdui.HStack(sdui.WithAction(sdui.Button(id+"/gateApply", "Make this gate apply", "checkmark.seal"), actionGateApply))
		if !mac {
			apply = phoneInset(apply)
		}
		out = append(out, apply)
	}
	if note := a.cardNote(ws, c); note != "" {
		out = append(out, sdui.MutedText(note))
	}
	return out
}

// stepsNodes are the steps of the card with the time and the spend of each, on their own page and in Details. n is how many steps there are.
func (a *app) stepsNodes(ws, id string, b Board, c Card, sums cardSpendings, mac bool) (nodes []sdui.Node, n int) {
	steps := a.routeSteps(ws, "", b, c, sums.times, sums.spend)
	table := sdui.RouteTable(id+routeSuffix, labelRoute, sums.spend.columns(), steps)
	nodes = []sdui.Node{section(append([]sdui.Node{sdui.WithStepOpen(sdui.WithStepTimes(table, actionStepTimes), actionStepShow)}, a.routeExtras(ws, id, b, c, mac)...)...)}
	if bar, ok := a.waiter().timeBar(id, sums.times); ok {
		nodes = append(nodes, bar)
	}
	if !a.watches() && (len(sums.times.Visits) > 0 || len(sums.spend.Steps) > 0) {
		nodes = append(nodes, spendBar(id, b, c, sums.spend))
	}
	return nodes, len(steps)
}

func (a *app) stepsView(ws, id, ref string, mac bool) sdui.Node {
	base, _ := pageQuery(ref)
	c, ok := a.store.card(ws, base)
	b, found := a.store.board(ws, c.Board)
	if !ok || !found {
		return sdui.Empty(textGone)
	}
	body, _ := a.stepsNodes(ws, id, b, c, a.spendingsOf(ws, b, c), mac)
	return cardSubpage{id: id, title: nameSteps, card: c, mac: mac, actions: stepsActions(a.offersGate(ws, b, c), mac), body: body}.node()
}

func (a *app) stepsAct(ctx context.Context, ev pluginsdk.UIEvent, id, ref string, mac bool) (any, error) {
	base, _ := pageQuery(ref)
	c, ok := a.store.card(ev.WorkspaceID, base)
	if !ok {
		return nil, errCardNotFound
	}
	switch ev.Action {
	case actionStepShow:
		return a.openStep(ctx, ev, cardPage(c.ID), mac)
	case actionGateApply:
		return a.gateApply(ctx, ev, c)
	case actionKey:
		if combo, _ := stringValue(ev.Value); combo == "y" {
			return a.gateApply(ctx, ev, c)
		}
	}
	return a.subpageAct(ctx, ev, id, mac)
}

func (a *app) atWork(ws string, c Card) bool {
	return (c.State == stateWorking || c.State == stateCouncil) && !a.asksNow(ws, c) && len(a.waitedPeople(ws, c)) == 0
}
