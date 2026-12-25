package main

import (
	"context"
	"maps"
	"slices"
	"strings"

	"clubmate/pkg/sdui"
	"clubmate/plugins/internal/agentsapi"
)

const (
	actionBack = "back"
	actionView = "view"

	nameNeeds   = "Needs you"
	nameTeam    = "Team"
	nameHowto   = "Workflow"
	nameJournal = "Journal"
	nameBoard   = "Board"

	nameNewBoard = "New board"

	backTitleRunes = 28
	backSuffix     = "/back"
)

type history struct{ pages []string }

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

func isPlace(id string) bool {
	kind, ref := pageOf(id)
	switch kind {
	case pageNeeds, pageIdea, pageLink, kindDay:
		return true
	case kindMove:
		return ref == boardNew
	case kindHowto:
		base, _ := pageQuery(ref)
		return base == boardNew
	}
	return false
}

func isDetail(id string) bool {
	return id != "" && !isPlace(id) && !isView(id)
}

func (h *history) last() string {
	if len(h.pages) == 0 {
		return ""
	}
	return h.pages[len(h.pages)-1]
}

func (h *history) index(id string) int {
	key := pageKey(id)
	return slices.IndexFunc(h.pages, func(p string) bool { return pageKey(p) == key })
}

func (h *history) dropDialog() {
	h.pages = slices.DeleteFunc(slices.Clone(h.pages), func(p string) bool { return p == pageIdea })
}

func (h *history) under(page string) string {
	if page != pageIdea {
		return page
	}
	beneath := *h
	beneath.dropDialog()
	return beneath.last()
}

func (h *history) push(target string) {
	h.dropDialog()
	last := h.last()
	switch {
	case target == pageIdea:
		h.pages = append(h.pages, target)
	case isPlace(target):
		h.pages = []string{target}
	case isView(target):
		if last != "" && isView(last) && viewBoard(last) == viewBoard(target) {
			h.pages[len(h.pages)-1] = target
			return
		}
		h.pages = []string{target}
	default:
		if i := h.index(target); i >= 0 {
			h.pages = append(h.pages[:i], target)
			return
		}
		h.pages = append(h.pages, target)
	}
}

func (h *history) pop(target string) {
	if i := h.index(target); i >= 0 {
		h.pages = append(h.pages[:i], target)
		return
	}
	h.pages = []string{target}
}

func (a *app) pageExists(ws, id string) bool {
	if w := a.linkOf(ws, id); w != nil {
		v := w.viewer()
		kind, _ := pageOf(id)
		return v == nil && kind == kindBoard || v != nil && v.pageExists(ws, id)
	}
	kind, ref := pageOf(id)
	base, q := pageQuery(ref)
	switch kind {
	case kindCard:
		_, ok := a.store.card(ws, base)
		if !ok {
			_, _, ok = a.joinByNeed(ws, base)
		}
		return ok
	case kindTimeline, kindText, kindSteps:
		_, ok := a.store.card(ws, base)
		return ok
	case kindBoard, kindTeam, kindJournal, kindSpend, kindServer:
		_, ok := a.store.board(ws, base)
		return ok
	case kindHowto, kindMove:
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
	case kindDay, kindDayTalk, kindDayTidy:
		_, ok := a.dayOf(ws, base)
		return ok
	case kindGate:
		b, ok := a.store.board(ws, strings.SplitN(base, ":", 2)[0])
		if !ok {
			return false
		}
		_, step, _ := strings.Cut(base, ":")
		s, ok := stepOf(b, step)
		if !ok || s.Gate == nil {
			return false
		}
		want := q.Get("card")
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
	if w := a.linkOf(ws, id); w != nil {
		if kind, _ := pageOf(id); kind == kindBoard {
			return ""
		}
		return boardPage(w.status().Board)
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
	case kindDoc:
		card, _, _, _ := agentsapi.CutAskDocPage(id)
		return cardPage(card)
	case kindDayTalk, kindDayTidy:
		return dayPage(base)
	case kindAgent:
		if _, ok := a.store.board(ws, q.Get("board")); ok {
			return kindTeam + ":" + q.Get("board")
		}
		return pageNeeds
	case kindTeam, kindHowto, kindJournal, kindMove, kindServer:
		if base != boardNew {
			return boardPage(base)
		}
	}
	return ""
}

func (a *app) entry(ws, id string) []string {
	if !isDetail(id) {
		return []string{id}
	}
	if from := a.defaultBack(ws, id); from != "" {
		return []string{from, id}
	}
	return []string{id}
}

func (a *app) push(ws, from, target string) {
	var seed []string
	if from != "" {
		seed = a.entry(ws, from)
	}
	a.ui.mu.Lock()
	defer a.ui.mu.Unlock()
	h := &a.ui.pages(ws).hist
	if from != "" {
		if i := h.index(from); i >= 0 {
			h.pages = h.pages[:i+1]
		} else {
			h.pages = seed
		}
	}
	h.push(target)
}

func (p *pagesUI) come(id string) {
	if p.front == pageIdea && id != pageIdea {
		delete(p.forms, pageIdea)
	}
	p.front = id
}

func (a *app) arrive(ws, id string) {
	pages := a.entry(ws, id)
	a.ui.mu.Lock()
	defer a.ui.mu.Unlock()
	p := a.ui.pages(ws)
	p.hist.pages = pages
	p.come(id)
}

func (a *app) arriveFront(ws, id string) {
	pages := a.entry(ws, id)
	if id == pageIdea {
		a.ui.mu.Lock()
		last := a.ui.pages(ws).hist.last()
		a.ui.mu.Unlock()
		a.openIdea(ws, last)
	}
	a.ui.mu.Lock()
	defer a.ui.mu.Unlock()
	p := a.ui.pages(ws)
	if p.front == id {
		return
	}
	p.come(id)
	if id == pageIdea {
		p.hist.push(id)
		return
	}
	p.hist.dropDialog()
	if i := p.hist.index(id); i >= 0 {
		p.hist.pages[i] = id
		return
	}
	p.hist.pages = pages
}

func (a *app) back(ws, page string) (target, name string) {
	a.ui.mu.Lock()
	h := slices.Clone(a.ui.pages(ws).hist.pages)
	a.ui.mu.Unlock()
	hist := history{pages: h}
	if i := hist.index(page); i > 0 {
		for _, p := range slices.Backward(h[:i]) {
			if a.pageExists(ws, p) {
				target = p
				break
			}
		}
	}
	if target == "" {
		target = a.defaultBack(ws, page)
		if target == "" || !a.pageExists(ws, target) {
			target = pageNeeds
		}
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
	a = a.root()
	target, _ := a.back(ws, page)
	a.ui.mu.Lock()
	a.ui.pages(ws).hist.pop(target)
	a.ui.mu.Unlock()
	return nil, a.display(ctx, ws, target)
}

func (a *app) pageName(ws, id string) string {
	if w := a.linkOf(ws, id); w != nil {
		if v := w.viewer(); v != nil {
			return v.pageName(ws, id)
		}
		return nameBoard
	}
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
	case pageLink:
		return nameLink
	case kindMove:
		if base == boardNew {
			return "Move a board"
		}
		return "Move to a server"
	case kindServer:
		if sh, ok := a.store.share(ws, base); ok {
			return serverTitle(sh.Server)
		}
		return "Server"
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
	case kindDoc:
		return docCrumb
	case kindTimeline:
		return nameTimeline
	case kindText:
		return nameText
	case kindSteps:
		return nameSteps
	case kindSpend:
		return nameSpend
	case kindDay:
		return nameDay
	case kindDayTalk:
		return nameDayTalk
	case kindDayTidy:
		return nameDayTidy
	case kindGate:
		boardID, step, _ := strings.Cut(base, ":")
		if b, ok := a.store.board(ws, boardID); ok {
			if s, ok := stepOf(b, step); ok {
				return roleTitle(b, s) + " gate"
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

func (a *app) sidebarMark(ws string) string {
	if a.ui == nil {
		return ""
	}
	a.ui.mu.Lock()
	pages := a.ui.pages(ws).hist.pages
	root := ""
	if len(pages) > 0 {
		root = pages[0]
	}
	a.ui.mu.Unlock()
	kind, ref := pageOf(root)
	switch kind {
	case pageNeeds:
		if root == pageStuck {
			return root
		}
		return kind
	case pageIdea, pageLink, kindDay:
		return kind
	case kindMove:
		return root
	case kindBoard, kindTeam, kindJournal:
		base, _ := pageQuery(ref)
		return boardPage(base)
	case kindHowto:
		if base, _ := pageQuery(ref); base != boardNew {
			return boardPage(base)
		}
		return newBoardPage
	}
	return ""
}

func (a *app) boardHeader(ws, id string, b Board, props sdui.HeaderProps, actions ...sdui.Node) []sdui.Node {
	props.Icon, props.Large = "square.grid.3x2", true
	header := sdui.Header(b.Title, props, append(actions, a.boardMenu(ws, id, b)...)...)
	return []sdui.Node{sdui.WithInline(header), boardViews(b, id)}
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

func withHeader(n sdui.Node, edit func(children []sdui.Node, i int) []sdui.Node) (sdui.Node, bool) {
	for i, c := range n.Children {
		if c.Type == "header" {
			c.Props = maps.Clone(c.Props)
			children := slices.Clone(n.Children)
			children[i] = c
			n.Children = edit(children, i)
			return n, true
		}
		if child, ok := withHeader(c, edit); ok {
			children := slices.Clone(n.Children)
			children[i] = child
			n.Children = children
			return n, true
		}
	}
	return n, false
}

func withBack(n sdui.Node, id, name string) (sdui.Node, bool) {
	return withHeader(n, func(children []sdui.Node, i int) []sdui.Node {
		if _, own := children[i].Props["back"]; own {
			return children
		}
		children[i].Props["back"] = sdui.HeaderBack{ID: id + backSuffix, Label: name, Action: actionBack}
		return children
	})
}

func withViews(n sdui.Node) (sdui.Node, bool) {
	return withHeader(n, func(children []sdui.Node, i int) []sdui.Node {
		if i+1 >= len(children) || children[i+1].Type != "tabs" {
			return children
		}
		children[i].Children = append(slices.Clone(children[i].Children), children[i+1])
		return slices.Delete(children, i+1, i+2)
	})
}
