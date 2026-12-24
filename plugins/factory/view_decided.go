package main

import (
	"context"
	"encoding/json"
	"net/url"
	"slices"
	"strings"

	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/sdui"
	"clubmate/plugins/factory/internal/dossier"
	"clubmate/plugins/internal/factoryapi"
)

const (
	actionDecided    = "decided"
	actionShowThread = "showThread"

	papersSuffix = "/papers"
	threadSuffix = "/thread/"

	paramAt = "at"

	shortWords = 90

	rowsHints    = "J K row · ↩ open the row · "
	rowsKeyLine  = "j k row · ↩ open it"
	threadAtLine = "T thread · Esc back"
	escBack      = "Esc back"
)

var cardRowKeys = []string{"j", "k", "down", "up", gateKey}

func (a *app) decidedBadge() string { return a.voice("decided for you", "decided for %s") }

func (v *cardBlocks) decisionNodes(id string, rows []decidedRow, path func(dossier.Version) string, all bool, open string, mac bool) {
	if len(rows) == 0 {
		return
	}
	short := shortDecisions(rows)
	hidden := len(rows) - len(short)
	shown := short
	if all {
		shown = rows
	}
	lead := widestLead(shown)
	lists := rowLists{id: id + decidedSuffix, action: actionDecided, mac: mac, at: v.at, lead: lead}
	for _, row := range shown {
		stop := stopDecided + row.ID
		v.stops = append(v.stops, stop)
		lists.add(row.item(open == row.ID), stop)
		if open == row.ID {
			lists.put(sdui.WithLead(v.opened(id, row, path, mac), lead))
		}
	}
	lists.flush()
	if hidden > 0 {
		label := "Show " + countNoun(hidden, "more decision")
		if all {
			label = showLess
		}
		lists.put(moreRow(id+decidedSuffix+moreSuffix, label, all, mac, v.at, stopMoreDecided))
		v.stops = append(v.stops, stopMoreDecided)
	}
	v.decisions = []sdui.Node{section(sdui.StrongText("Decisions"), sdui.VStack(lists.nodes...))}
}

func widestLead(rows []decidedRow) string {
	lead := ""
	for _, r := range rows {
		if len(r.When) > len(lead) {
			lead = r.When
		}
	}
	return lead
}

func (r decidedRow) item(open bool) sdui.Item {
	it := sdui.Item{ID: r.ID, Lead: r.When, Icon: r.Icon, Label: r.label(), Detail: joinRow(r.Detail, r.Replaced), Strong: true, Faint: !r.current(), Excerpt: clip(r.Words, clippedPostChars), Badge: r.Badge}
	if r.Note {
		it.ExcerptTone = "neutral"
	}
	if open && r.wordsBelow() {
		it.Excerpt = ""
	}
	if open && r.asks {
		it.Detail = r.Replaced
	}
	return it
}

func (r decidedRow) wordsBelow() bool {
	return r.Question != "" || r.Full != "" && len([]rune(r.Full)) > shortWords
}

func (v *cardBlocks) opened(id string, r decidedRow, path func(dossier.Version) string, mac bool) sdui.Node {
	var nodes []sdui.Node
	put := func(n sdui.Node) {
		if !mac {
			n = phoneInset(n)
		}
		nodes = append(nodes, n)
	}
	part := func(title, text string) {
		if text != "" {
			put(sdui.WithGap(sdui.VStack(sdui.MutedText(title), sdui.Markdown(text)), 2))
		}
	}
	switch {
	case r.Question != "":
		part("Question", r.Question)
		part(r.answerTitle(), r.Answer)
	case r.wordsBelow():
		put(sdui.Markdown(r.Full))
	}
	part("Replaced by", r.By)
	part("Why", r.Why)
	if len(r.Rejected) > 0 {
		lines := make([]string, 0, len(r.Rejected))
		for _, no := range r.Rejected {
			lines = append(lines, joinRow(no.What, no.Why))
		}
		part("Rejected", strings.Join(lines, "\n\n"))
	}
	if len(r.Papers) > 0 {
		lists := rowLists{id: id + decidedSuffix + papersSuffix, action: actionOpenDoc, mac: mac, at: v.at}
		for _, paper := range r.Papers {
			v.document(&lists, paper, path, stopPaper, mac)
		}
		lists.flush()
		nodes = append(nodes, sdui.VStack(lists.nodes...))
	}
	if r.Entry != "" {
		show := sdui.WithVariant(sdui.WithAction(sdui.Button(id+decidedSuffix+threadSuffix+r.Entry, "Show in thread", ""), actionShowThread), sdui.VariantGhost)
		if mac {
			show = sdui.HStack(show)
		}
		put(show)
	}
	block := sdui.WithGap(sdui.VStack(nodes...), headingGap)
	if !mac {
		return block
	}
	return sdui.WithInset(block, sdui.InsetEvent)
}

func (r decidedRow) answerTitle() string {
	if r.Who == "You" {
		return "Your answer"
	}
	return "Answer"
}

func cursorPage(id string) string {
	if kind, ref := pageOf(id); kind == kindCard {
		base, _ := pageQuery(ref)
		return cardPage(base)
	}
	return id
}

func (a *app) blocksAct(ctx context.Context, ev pluginsdk.UIEvent, id string, c Card, mac bool) (any, error) {
	ws := ev.WorkspaceID
	switch ev.Action {
	case actionMoreRows:
		a.showMore(ws, id, strings.TrimSuffix(ev.NodeID, moreSuffix), c, mac)
		return nil, nil
	case actionShowThread:
		_, entry, ok := strings.Cut(ev.NodeID, decidedSuffix+threadSuffix)
		if !ok {
			return nil, errCardNotFound
		}
		page, _ := eventPage(ev)
		_, session := factoryapi.CardOf(page)
		return a.show(ctx, ws, factoryapi.WithSession(cardPage(c.ID)+"?"+paramAt+"="+entry, session), mac)
	}
	row, err := stringValue(ev.Value)
	if err != nil {
		return nil, err
	}
	a.toggleDecided(ws, id, row, mac)
	return nil, nil
}

func (a *app) toggleDecided(ws, id, row string, mac bool) {
	if mac {
		a.moveCursor(ws, cursorPage(id), func(string) string { return stopDecided + row })
	}
	page := foldPage(id+decidedSuffix, mac)
	f := pageForm{Kind: formPick, Step: row}
	if a.form(ws, page).Step == row {
		f = pageForm{}
	}
	a.setForm(ws, page, f)
}

func (a *app) showMore(ws, id, list string, c Card, mac bool) {
	if list != id+filesSuffix && list != id+decidedSuffix {
		return
	}
	b, _ := a.store.board(ws, c.Board)
	before := a.blocksOf(ws, id, b, c, false, mac).stops
	a.fold(ws, foldPage(list, mac))
	if !mac {
		return
	}
	next := stopMoreFiles
	prefix := stopFile
	if list == id+decidedSuffix {
		next, prefix = stopMoreDecided, stopDecided
	}
	for _, stop := range a.blocksOf(ws, id, b, c, false, mac).stops {
		if strings.HasPrefix(stop, prefix) && !slices.Contains(before, stop) {
			next = stop
			break
		}
	}
	a.moveCursor(ws, cursorPage(id), func(string) string { return next })
}

func (a *app) pickedPaper(ws, id, node, path string) {
	kind, ref := pageOf(id)
	if kind != kindCard {
		return
	}
	base, _ := pageQuery(ref)
	c, ok := a.store.card(ws, base)
	if !ok {
		return
	}
	id = cardNodes(ref)
	prefix := stopPaper
	if strings.HasPrefix(node, id+filesSuffix) {
		prefix = stopFile
	}
	b, _ := a.store.board(ws, c.Board)
	v := a.blocksOf(ws, id, b, c, false, true)
	if i := slices.IndexFunc(v.stops, func(stop string) bool { return strings.HasPrefix(stop, prefix) && v.paths[stop] == path }); i >= 0 {
		a.moveCursor(ws, cursorPage(id), func(string) string { return v.stops[i] })
	}
}

type cardStops struct {
	all   []string
	order []string
	at    string
	view  cardBlocks
}

func (s cardStops) next(step int) string {
	at := s.at
	if slices.Contains(s.view.order, s.view.at) {
		at = s.view.at
	}
	i := slices.Index(s.order, at)
	if i < 0 {
		return s.all[0]
	}
	for i += step; i >= 0 && i < len(s.order); i += step {
		if slices.Contains(s.all, s.order[i]) {
			return s.order[i]
		}
	}
	if step < 0 {
		return s.all[0]
	}
	return s.all[len(s.all)-1]
}

func (a *app) stopsOf(ws, id string, b Board, c Card, q map[string][]string) cardStops {
	view := a.blocksOf(ws, id, b, c, url.Values(q).Get(queryAll) == allPlaces, true)
	out := cardStops{view: view}
	if op := a.opinionsOf(ws, id, b, c, true); len(op.picks) > 0 {
		out.all, out.at = op.picks, op.at
	} else if parts, ok := a.partsNode(ws, id, b, c, q, true); ok {
		out.all, out.at = parts.picks, parts.at
	}
	out.all, out.order = slices.Concat(out.all, view.stops), slices.Concat(out.all, view.order)
	if slices.Contains(view.stops, view.at) {
		out.at = view.at
	}
	return out
}

func (a *app) rowKey(ctx context.Context, ev pluginsdk.UIEvent, id string, c Card, q map[string][]string, combo string) (out any, handled bool, err error) {
	ws := ev.WorkspaceID
	b, _ := a.store.board(ws, c.Board)
	s := a.stopsOf(ws, id, b, c, q)
	if len(s.all) == 0 {
		return nil, false, nil
	}
	if combo != gateKey {
		step := 1
		if combo == "k" || combo == "up" {
			step = -1
		}
		next := s.next(step)
		a.moveCursor(ws, cursorPage(id), func(string) string { return next })
		return nil, true, nil
	}
	if !blockStop(s.at) {
		return nil, false, nil
	}
	switch {
	case s.at == stopMoreFiles:
		a.showMore(ws, id, id+filesSuffix, c, true)
	case s.at == stopMoreDecided:
		a.showMore(ws, id, id+decidedSuffix, c, true)
	case strings.HasPrefix(s.at, stopDecided):
		a.toggleDecided(ws, id, strings.TrimPrefix(s.at, stopDecided), true)
	case strings.HasPrefix(s.at, stopPlace):
		ev.Action = actionPlaceOpen
		ev.Value, _ = json.Marshal(strings.TrimPrefix(s.at, stopPlace))
		return a.attachAct(ctx, ev, id, c, q, true)
	default:
		ev.Action = actionOpenDoc
		ev.Value, _ = json.Marshal(s.view.paths[s.at])
		err = a.openDoc(ctx, ev, s.view.paths[s.at], true)
	}
	return nil, true, err
}

func withRowKeys(line string, picked, gate bool) string {
	switch {
	case gate && picked:
		return joinRow(rowsKeyLine, escBack)
	case gate:
		return strings.Replace(line, escBack, "j k row"+keySeparator+escBack, 1)
	case strings.HasPrefix(line, "⌥") || strings.HasPrefix(line, "⌘") || strings.HasPrefix(line, "W "):
		return strings.Replace(line, escBack, joinRow(rowsKeyLine, escBack), 1)
	}
	return joinRow(rowsKeyLine, line)
}

func (a *app) leaveRows(ws, page string) {
	a.moveCursor(ws, cursorPage(page), func(at string) string {
		if blockStop(at) {
			return ""
		}
		return at
	})
}
