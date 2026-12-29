package main

import (
	"context"
	"fmt"
	"strings"

	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/sdui"
)

const (
	kindSpend = "spend"
	nameSpend = "Time and cost"
)

var historyActs = map[string]sceneAct{
	actionJournalAgent: scene.pickFilter, actionJournalCard: scene.pickFilter, actionJournalPeriod: scene.pickFilter,
	actionKey: scene.historyKey,
}

func (s scene) historyView(ctx context.Context) sdui.Node {
	if s.filter().View != viewSpend {
		return s.journalView(ctx)
	}
	s.loadJournal(ctx)
	return s.spendView()
}

func (s scene) spendView() sdui.Node {
	b, f, id := s.b, s.filter(), s.id
	period := periodOf(f.Period)
	page := func(meta string, body ...sdui.Node) sdui.Node {
		header := sdui.Header(nameSpend, sdui.HeaderProps{Meta: meta, Large: true})
		return pageKeys(id, spendActions(!s.watches() && f.Card == ""), sdui.VStack(header, asideBody(body...)))
	}
	if s.watches() {
		return page(b.Title, sdui.Empty("Only the owner of the board sees its cost"))
	}
	h := s.historyOf(s.ws, b, f)
	if c, ok := s.store.card(s.ws, f.Card); ok {
		if len(h.cards()) == 0 {
			return page("#"+cardNo(c), sdui.Empty(textNoContent))
		}
		return page("#"+cardNo(c), s.spendTable(s.ws, id, b, f, h, h.sum(b)))
	}
	if len(h.cards()) == 0 {
		return page(period.label, sdui.Empty(period.empty), periodPick(id, f))
	}
	sum := h.sum(b)
	var body []sdui.Node
	if len(h.finished) > 0 {
		total := sum.summary()
		body = append(body, sdui.TimebarOf(id+spendSuffix, sdui.TimebarProps{Title: total.Title, Span: total.Span, Rows: total.Rows}))
	}
	if part, used, ok := s.boardWeek(s.ws, b); ok {
		body = append(body, sdui.MutedText(fmt.Sprintf("This week: %s of Claude’s limit on this board, %s in all.", weekPart(part), strings.TrimPrefix(weekPart(used), "≈"))))
	}
	return page(period.label, append(body, s.spendTable(s.ws, id, b, f, h, sum))...)
}

func (s scene) historyKey(ctx context.Context, ev pluginsdk.UIEvent) (*sdui.Nav, error) {
	f := s.filter()
	if f.View != viewSpend {
		return s.journalKey(ctx, ev)
	}
	combo, err := stringValue(ev.Value)
	switch {
	case err != nil:
		return nil, err
	case combo == "p" && !s.watches() && f.Card == "":
		return s.turnTo(f.with(actionJournalPeriod, periodOf(f.Period).next())), nil
	case combo == sdui.KeyEsc, combo == keyBack:
		return &sdui.Nav{Pop: true}, nil
	}
	return s.viewKey(combo)
}
