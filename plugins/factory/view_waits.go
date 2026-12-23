package main

import (
	"cmp"
	"context"
	"slices"
	"strconv"
	"strings"

	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/sdui"
)

const (
	actionEachBoard = "eachBoard"
	actionPickCards = "pickCards"
	actionPickPer   = "pickPer"
	eachSuffix      = "/each/"
	maxWaitRows     = 10
)

func (a *app) cardsChoiceOf(ws string, ag Agent) cardsChoice {
	c := cardsChoice{Name: ag.Name, Runtime: cmp.Or(ag.Runtime, defaultRuntime), Cards: ag.slots(), Per: ag.CardsPer}
	for _, b := range a.store.boards(ws) {
		if b.Live && slices.ContainsFunc(b.Roles, func(r Role) bool { return fills(ag, r) }) {
			c.Boards = append(c.Boards, b.Title)
		}
	}
	return c
}

func (a *app) waitsNode(ws, id string, c Card, mac bool) (sdui.Node, bool) {
	if c.State != stateQueued || len(c.WaitsFor) == 0 {
		return sdui.Node{}, false
	}
	var items []sdui.Item
	more := 0
	for _, ag := range c.WaitsFor {
		for _, held := range ag.Cards {
			busy, ok := a.store.card(ws, held.Card)
			if !ok {
				continue
			}
			if len(items) == maxWaitRows {
				more++
				continue
			}
			who := ""
			if len(c.WaitsFor) > 1 {
				who = ag.Name
			}
			items = append(items, a.waitRow(ws, busy, held, who, mac))
		}
	}
	rows := []sdui.Node{sdui.WithPickLocal(sdui.WithAction(sdui.List(id+"/waits", items, ""), actionOpen))}
	if more > 0 {
		rows = append(rows, sdui.MutedText("and "+countNoun(more, "more card")))
	}
	if _, ref, err := ParseAddress(string(c.WaitsFor[0].Agent)); err == nil && !a.watches() {
		ag, known := a.store.agent(ws, ref)
		choice := a.cardsChoiceOf(ws, ag)
		if _, ok := choice.offer(c.WaitsFor); known && ok {
			line, label := choice.offerText()
			button := sdui.WithVariant(sdui.WithAction(sdui.Button(id+eachSuffix+ag.ID, label, ""), actionEachBoard), sdui.VariantSecondary)
			if !mac {
				button = sdui.WithFill(button)
			}
			rows = append(rows, sdui.MutedText(line), sdui.HStack(button))
		}
	}
	return sdui.WithGap(sdui.VStack(rows...), headingGap), len(items) > 0
}

func (a *app) waitRow(ws string, busy Card, held busyCard, who string, mac bool) sdui.Item {
	item := sdui.Item{ID: a.cardTarget(ws, busy.ID), Label: cardTitle(busy), Icon: iconWork, Tone: toneAccent}
	state := "working"
	switch {
	case held.asks():
		state, item.Icon, item.Tone, item.Badge = "asks you", "exclamationmark.circle", toneWarning, labelAnswer
	case held.limited():
		state, item.Icon, item.Tone = "waits for the limit", "clock", ""
		if held.Back != nil {
			state += keySeparator + "back " + held.Back.Local().Format(clockLayout)
		}
	}
	item.Caption = joinRow(who, held.On, state)
	if !mac {
		return item
	}
	now := sdui.GridNow{Text: joinRow(held.On, state)}
	if held.asks() {
		now = sdui.GridNow{Text: joinRow(held.On, labelAnswer), Tone: toneWarning}
	}
	item.Badge, item.Grid = "", &sdui.ItemGrid{Label: item.Label, Wide: true, Apart: true, Now: []sdui.GridNow{now}}
	if who != "" {
		item.Grid.Label, item.Grid.Detail = who, cardTitle(busy)
	}
	return item
}

func (a *app) openEachBoard(ctx context.Context, ws, id, node string, c Card, mac bool) (any, error) {
	agent, ok := strings.CutPrefix(node, id+eachSuffix)
	if _, known := a.store.agent(ws, agent); !ok || !known {
		return nil, errAgentNotFound
	}
	page := agentPage(agent, liveBoard(c.Board))
	a.setForm(ws, page, pageForm{Kind: formEdit, Per: cardsPerBoard})
	return a.show(ctx, ws, page, mac)
}

func (a *app) cardsFields(ws, id string, ag Agent, f pageForm, mac bool) []sdui.Node {
	c := a.cardsChoiceOf(ws, ag)
	c.Cards, c.Per, c.Runtime = cmp.Or(f.Cards, c.Cards), cmp.Or(f.Per, c.Per), cmp.Or(f.Runtime, c.Runtime)
	options := make([]sdui.Option, maxCardsAtOnce)
	for i := range options {
		n := strconv.Itoa(i + 1)
		options[i] = sdui.Option{Value: n, Label: n}
	}
	number := sdui.WithAction(sdui.Select(id+"/form/cards", options, strconv.Itoa(c.Cards)), actionPickCards)
	if len(c.Boards) < 2 {
		return []sdui.Node{labeled("Cards at once", number)}
	}
	each := c.Per == cardsPerBoard
	rows := sdui.WithPickLocal(sdui.WithAction(sdui.List(id+"/form/per", []sdui.Item{
		choiceRow(cardsPerAll, "On all its boards together", c.allText(), !each, false),
		choiceRow(cardsPerBoard, "On each board", c.eachText(), each, false),
	}, ""), actionPickPer))
	if !mac {
		return []sdui.Node{labeled("Cards at once", number), rows}
	}
	return []sdui.Node{sdui.WithAlign(labeled("Cards at once", sdui.VStack(number, rows)), "top")}
}

func (a *app) pickCards(ev pluginsdk.UIEvent, id string) error {
	value, err := stringValue(ev.Value)
	if err != nil {
		return err
	}
	if ev.Action == actionPickPer {
		if perArg(value) == nil {
			return errCardsPer
		}
		a.editForm(ev.WorkspaceID, id, func(f *pageForm) { f.Per = value })
		return nil
	}
	cards, err := strconv.Atoi(value)
	if err != nil || cards < 1 || cards > maxCardsAtOnce {
		return errCardsAtOnce
	}
	a.editForm(ev.WorkspaceID, id, func(f *pageForm) { f.Cards = cards })
	return nil
}

func perArg(per string) *string {
	if per != cardsPerAll && per != cardsPerBoard {
		return nil
	}
	return &per
}
