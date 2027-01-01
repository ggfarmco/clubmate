package main

import (
	"context"
	"slices"
	"strings"
	"time"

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

func stepsPage(card string) string { return kindSteps + ":" + card }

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

func (a *app) stepsView(ws, id, ref string, mac bool) sdui.Node {
	base, _ := pageQuery(ref)
	c, ok := a.store.card(ws, base)
	b, found := a.store.board(ws, c.Board)
	if !ok || !found {
		return sdui.Empty(textGone)
	}
	s := a.spendingsOf(ws, b, c)
	table := sdui.RouteTable(id+routeSuffix, labelRoute, s.spend.columns(), a.routeSteps(ws, "", b, c, s.times, s.spend))
	body := []sdui.Node{section(append([]sdui.Node{sdui.WithStepOpen(sdui.WithStepTimes(table, actionStepTimes), actionStepShow)}, a.routeExtras(ws, id, b, c, mac)...)...)}
	if n, ok := a.waiter().timeBar(id, s.times); ok {
		body = append(body, n)
	}
	if !a.watches() && (len(s.times.Visits) > 0 || len(s.spend.Steps) > 0) {
		body = append(body, spendBar(id, b, c, s.spend))
	}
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

func (a *app) sideColumn(ws, id, shown string, b Board, c Card, line lineWords) ([]sdui.Node, cardSpendings) {
	s := a.spendingsOf(ws, b, c)
	route := s.spend
	route.Shares = false
	steps := a.routeSteps(ws, shown, b, c, s.times, route)
	title := labelRoute
	if p, ok := placeOf(b, c); ok {
		title = p.long()
	}
	var table sdui.Node
	if a.atWork(ws, c) {
		table = sdui.RouteTable(id+routeSuffix, title, route.columns(), steps)
	} else {
		table = sdui.RouteTitled(id+routeSuffix, title, a.shortRoute(ws, b, c, steps))
	}
	rows := []sdui.Node{section(append([]sdui.Node{sdui.WithStepOpen(sdui.WithStepTimes(table, actionStepTimes), actionStepOpen)}, a.routeExtras(ws, id, b, c, true)...)...)}
	if button, ok := sessionToggle(id, line, a.showsPast(ws, b, c, shown)); ok {
		rows = append(rows, sdui.HStack(button))
	}
	span, cost := s.sums()
	all := sdui.Item{ID: stepsPage(c.ID), Label: nameSteps, Caption: joinRow(span, cost), Icon: "list.number"}
	if a.atWork(ws, c) && a.seesWork() {
		all.Label = nameSpend
	}
	return append(rows, pageRows(id+"/pages", all, sdui.Item{ID: boardPage(c.Board), Label: labelOnBoard, Caption: b.Title, Icon: "rectangle.split.3x1"})), s
}

func (a *app) atWork(ws string, c Card) bool {
	return (c.State == stateWorking || c.State == stateCouncil) && !a.asksNow(ws, c) && len(a.waitedPeople(ws, c)) == 0
}

func (a *app) shortRoute(ws string, b Board, c Card, steps []sdui.RouteStep) []sdui.RouteStep {
	at := slices.IndexFunc(steps, func(s sdui.RouteStep) bool { return s.ID == c.Step })
	if at < 0 {
		return steps
	}
	now := steps[at]
	if closed(c.State) {
		out := []sdui.RouteStep{now}
		if last := steps[len(steps)-1]; last.ID == retroStep {
			out = append(out, last)
		}
		return out
	}
	var out []sdui.RouteStep
	for _, e := range slices.Backward(a.tl.list(ws, c.ID, 0, a.tl.count(ws, c.ID))) {
		if e.Kind != entryMove || e.To != c.Step {
			continue
		}
		label := "Moved from "
		if e.Back {
			label = "Sent back from "
		}
		out = append(out, sdui.RouteStep{ID: "from", Label: label + placeName(b, e.From), State: sdui.StepDone, Note: joinRow(a.entryWho(ws, e), whenText(e.At, a.now()))})
		break
	}
	note := strings.TrimPrefix(strings.TrimPrefix(now.Note, "here"), keySeparator)
	now.ID, now.Note, now.Label = "now", joinRow(strings.TrimPrefix(a.workerOf(ws, b, c), now.Label), note), "Now"+keySeparator+now.Label
	out = append(out, now)
	if next, ok := mainNext(b, c.Step); ok {
		step := sdui.RouteStep{ID: "next", Label: "Next" + keySeparator + placeName(b, next), State: sdui.StepAhead}
		if i := slices.IndexFunc(steps, func(s sdui.RouteStep) bool { return s.ID == next }); i >= 0 {
			step.Gate, step.State = steps[i].Gate, steps[i].State
		}
		out = append(out, step)
	}
	return out
}

func (a *app) workerOf(ws string, b Board, c Card) string {
	if cl, ok := a.store.claim(ws, c.ID); ok {
		return a.whoName(ws, cl.Agent)
	}
	s, _ := stepOf(b, c.Step)
	return roleTitle(b, s)
}

func (a *app) pagesRow(ws, id string, b Board, c Card, s cardSpendings) sdui.Node {
	label := nameSteps
	if p, ok := placeOf(b, c); ok {
		label = joinRow(p.long(), a.workerOf(ws, b, c))
	}
	span, cost := s.sums()
	last := ""
	if e := a.tl.list(ws, c.ID, 0, 1); len(e) > 0 {
		last = "Last entry " + e[len(e)-1].At.In(time.Local).Format(entryLayout)
	}
	return pageRows(id+"/pages",
		opensPage(sdui.Item{ID: stepsPage(c.ID), Label: label, Caption: joinRow(span, cost), Icon: "list.number"}),
		opensPage(sdui.Item{ID: timelinePage(c.ID), Label: nameTimeline, Caption: last, Icon: "clock.arrow.circlepath"}))
}
