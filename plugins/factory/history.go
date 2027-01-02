package main

import (
	"context"
	"slices"
	"strings"

	"clubmate/pkg/sdui"
	"clubmate/plugins/internal/agentsapi"
)

const (
	actionBack = "back"
	actionView = "view"

	nameNeeds   = "Needs you"
	nameEpics   = "Epics"
	nameTeam    = "Team"
	nameHowto   = "Workflow"
	nameJournal = "Journal"
	nameBoard   = "Board"

	nameNewBoard = "New board"

	backTitleRunes = 28
	backSuffix     = "/back"
)

func pageKey(id string) string {
	kind, ref := pageOf(id)
	switch {
	case kind == "":
		return id
	case ref == "":
		return kind
	}
	base, _ := pageQuery(ref)
	return kind + ":" + base
}

func isView(id string) bool {
	kind, ref := pageOf(id)
	switch kind {
	case kindBoard, kindTeam, kindJournal:
		return true
	case kindHowto:
		base, _ := pageQuery(ref)
		return base != boardNew
	}
	return false
}

func viewBoard(id string) string {
	if !isView(id) {
		return ""
	}
	_, ref := pageOf(id)
	base, _ := pageQuery(ref)
	return base
}

func (a *app) pageExists(ws, id string) bool {
	kind, ref := pageOf(id)
	base, q := pageQuery(ref)
	switch kind {
	case kindCard:
		_, ok := a.store.card(ws, base)
		return ok
	case kindEpic:
		c, _ := a.store.card(ws, base)
		return c.Epic != nil
	case kindTimeline, kindText, kindSteps:
		_, ok := a.store.card(ws, base)
		return ok
	case kindBoard, kindTeam, kindJournal, kindSpend:
		_, ok := a.store.board(ws, base)
		return ok
	case kindHowto:
		if base == boardNew {
			return true
		}
		_, ok := a.store.board(ws, base)
		return ok
	case kindAgent:
		_, ok := a.store.agent(ws, base)
		return ok
	case kindDoc:
		card, _, _, _ := agentsapi.CutAskDocPage(id)
		_, ok := a.store.card(ws, card)
		return ok
	case kindDay, kindDayTalk, kindDayTopic, kindDayTidy:
		_, ok := a.dayOf(ws, base)
		return ok
	case kindGate:
		b, ok := a.store.board(ws, strings.SplitN(base, ":", 2)[0])
		if !ok {
			return false
		}
		_, step, _ := strings.Cut(base, ":")
		s, ok := stepOf(b, step)
		want := q.Get("card")
		if !ok || s.Gate == nil && want == "" {
			return false
		}
		return want == "" || slices.ContainsFunc(a.gateCards(ws, b, step), func(c Card) bool { return c.ID == want })
	case "":
		return false
	}
	return true
}

func (a *app) defaultBack(ws, id string) string {
	if home := subpageHome(id); home != "" {
		return home
	}
	kind, ref := pageOf(id)
	base, q := pageQuery(ref)
	switch kind {
	case kindCard:
		c, ok := a.store.card(ws, base)
		switch {
		case ok && c.Part != nil:
			return cardPage(c.Part.Parent)
		case ok && !a.cardNeedsYou(ws, c):
			return boardPage(c.Board)
		}
		return pageNeeds
	case kindGate:
		return pageNeeds
	case kindEpic:
		return pageEpics
	case kindDoc:
		card, _, _, _ := agentsapi.CutAskDocPage(id)
		return cardPage(card)
	case kindDayTalk, kindDayTopic, kindDayTidy:
		return dayPage(base)
	case kindAgent:
		if _, ok := a.store.board(ws, q.Get("board")); ok {
			return kindTeam + ":" + q.Get("board")
		}
		return pageNeeds
	case kindTeam, kindHowto, kindJournal:
		if base != boardNew {
			return boardPage(base)
		}
	}
	return ""
}

func (a *app) back(ws, page string) (target, name string) {
	if a.visit != nil {
		target = a.defaultBack(ws, page)
		return target, a.pageName(ws, target)
	}
	if parent, ok := a.parentOfPage(ws, page); ok && pageKey(target) == cardPage(parent.ID) {
		return target, "#" + cardNo(parent)
	}
	return target, a.pageName(ws, target)
}

func (a *app) parentOfPage(ws, page string) (Card, bool) {
	_, ref := pageOf(page)
	base, _ := pageQuery(ref)
	c, ok := a.store.card(ws, base)
	if !ok || c.Part == nil {
		return Card{}, false
	}
	return a.store.card(ws, c.Part.Parent)
}

func (a *app) goBack(ctx context.Context, ws, page string) (any, error) {
	if a.visit != nil {
		a.visit.nav = &sdui.Nav{Pop: true}
		return nil, nil
	}
	target, _ := a.back(ws, page)
	return nil, a.display(ctx, ws, target)
}

func (a *app) pageName(ws, id string) string {
	kind, ref := pageOf(id)
	base, _ := pageQuery(ref)
	switch kind {
	case pageNeeds:
		if id == pageStuck {
			return wordStuck
		}
		return nameNeeds
	case pageIdea:
		return nameNewCard
	case kindBoard:
		if b, ok := a.store.board(ws, base); ok {
			return b.Title
		}
	case kindTeam:
		return nameTeam
	case kindHowto:
		if base == boardNew {
			return nameNewBoard
		}
		return nameHowto
	case kindJournal:
		return nameJournal
	case kindAgent:
		if ag, ok := a.store.agent(ws, base); ok {
			return ag.Name
		}
	case kindCard:
		if c, ok := a.store.card(ws, base); ok {
			return shortTitle(cardTitle(c))
		}
	case pageEpics:
		return nameEpics
	case kindEpic:
		c, _ := a.store.card(ws, base)
		return shortTitle(c.Title)
	case kindDoc:
		return docCrumb
	case kindTimeline:
		return nameTimeline
	case kindText:
		return nameText
	case kindSteps:
		return nameSteps
	case kindDetails:
		return nameDetails
	case kindSpend:
		return nameSpend
	case kindDay:
		return nameDay
	case kindDayTalk:
		return nameDayTalk
	case kindDayTopic:
		return nameDayTopic
	case kindDayTidy:
		return nameDayTidy
	case kindGate:
		boardID, step, _ := strings.Cut(base, ":")
		if b, ok := a.store.board(ws, boardID); ok {
			if s, ok := stepOf(b, step); ok {
				return holderTitle(b, s) + " gate"
			}
		}
	}
	return nameNeeds
}

func shortTitle(s string) string {
	r := []rune(s)
	if len(r) <= backTitleRunes {
		return s
	}
	return string(r[:backTitleRunes-1]) + "…"
}

func (a *app) boardHeader(ws, id string, b Board, props sdui.HeaderProps, actions ...sdui.Node) []sdui.Node {
	props.Icon, props.Large = "square.grid.3x2", true
	header := sdui.Header(b.Title, props, append(actions, a.boardMenu(ws, id, b)...)...)
	return []sdui.Node{sdui.WithInline(header), boardViews(b, id)}
}

// viewsHeader is boardHeader with the views where the Board page has them: in the line of the title with a pointer, under it with touch.
func (a *app) viewsHeader(ws, id string, b Board, mac bool, actions ...sdui.Node) []sdui.Node {
	nodes := a.boardHeader(ws, id, b, sdui.HeaderProps{}, actions...)
	if !mac {
		return nodes
	}
	header := nodes[0]
	header.Children = append(slices.Clone(header.Children), nodes[1:]...)
	return []sdui.Node{header}
}

func boardViews(b Board, page string) sdui.Node {
	kind, _ := pageOf(page)
	items := []sdui.Item{
		{ID: boardPage(b.ID), Label: nameBoard},
		{ID: kindTeam + ":" + b.ID, Label: nameTeam},
		{ID: kindHowto + ":" + b.ID, Label: nameHowto},
		{ID: kindJournal + ":" + b.ID, Label: nameJournal},
	}
	tabs := sdui.WithSegmented(sdui.Tabs(boardPage(b.ID)+"/views", items, kind+":"+b.ID))
	return sdui.WithAction(tabs, actionView)
}

func viewKeyTarget(combo, board string) string {
	for _, x := range viewActions(board) {
		if x.Combos[0] == combo {
			return x.Tab
		}
	}
	return ""
}
