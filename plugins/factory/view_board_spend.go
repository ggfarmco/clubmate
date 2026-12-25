package main

import (
	"context"
	"fmt"
	"net/url"
	"strings"

	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/sdui"
)

const (
	kindSpend = "spend"
	nameSpend = "Time and cost"
)

func spendPage(board, card string) string {
	id := kindSpend + ":" + board
	if card != "" {
		id += "?" + url.Values{"card": {card}}.Encode()
	}
	return id
}

func (a *app) boardSpendView(ws, id, ref string, mac bool) sdui.Node {
	base, q := pageQuery(ref)
	f := journalFilter{Card: q.Get("card")}
	b, ok := a.store.board(ws, base)
	if !ok {
		return sdui.Empty(textGone)
	}
	period := a.store.period(ws)
	page := func(meta string, body ...sdui.Node) sdui.Node {
		header := sdui.Header(nameSpend, sdui.HeaderProps{Meta: meta, Large: true})
		return pageKeys(id, spendActions(mac && !a.watches() && f.Card == ""), sdui.VStack(header, asideBody(body...)))
	}
	if a.watches() {
		return page(b.Title, sdui.Empty("Only the owner of the board sees its cost"))
	}
	h := a.historyOf(ws, b, f)
	if c, ok := a.store.card(ws, f.Card); ok {
		if len(h.cards()) == 0 {
			return page("#"+cardNo(c), sdui.Empty(textNoContent))
		}
		return page("#"+cardNo(c), a.spendTable(ws, id, b, f, h, h.sum(b)))
	}
	if len(h.cards()) == 0 {
		return page(period.label, sdui.Empty(period.empty), a.periodPick(ws, id))
	}
	sum := h.sum(b)
	var body []sdui.Node
	if len(h.finished) > 0 {
		total := sum.summary()
		body = append(body, sdui.TimebarOf(id+spendSuffix, sdui.TimebarProps{Title: total.Title, Span: total.Span, Rows: total.Rows}))
	}
	if part, used, ok := a.boardWeek(ws, b); ok {
		body = append(body, sdui.MutedText(fmt.Sprintf("This week: %s of Claude’s limit on this board, %s in all.", weekPart(part), strings.TrimPrefix(weekPart(used), "≈"))))
	}
	return page(period.label, append(body, a.spendTable(ws, id, b, f, h, sum))...)
}

func (a *app) boardSpendAct(ctx context.Context, ev pluginsdk.UIEvent, id, ref string, mac bool) (any, error) {
	value, err := stringValue(ev.Value)
	switch {
	case ev.Action == actionJournalPeriod && !a.watches():
		if err != nil {
			return nil, err
		}
		return nil, a.store.setPeriod(ctx, ev.WorkspaceID, value)
	case ev.Action == actionKey && value == "p" && !a.watches():
		if _, q := pageQuery(ref); q.Get("card") != "" {
			return nil, nil
		}
		return nil, a.store.setPeriod(ctx, ev.WorkspaceID, a.store.period(ev.WorkspaceID).next())
	}
	return a.subpageAct(ctx, ev, id, mac)
}
