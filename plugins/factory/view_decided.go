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
)

const (
	actionShowThread = "showThread"

	papersSuffix = "/papers"
	threadSuffix = "/thread/"

	paramAt = "at"

	shortWords = 90
)

var cardRowKeys = []string{"j", "k", "down", "up", gateKey}

func (a *app) decidedBadge() string { return a.voice("decided for you", "decided for %s") }

const (
	decisionOpen = "decisionOpen"
	allDecisions = "allDecisions"
)

func (a *app) decisionNodes(v *cardBlocks, id string, rows []decidedRow, path func(dossier.Version) string, mac bool) {
	if len(rows) == 0 {
		return
	}
	if a.visit != nil {
		if a.visit.state == nil {
			a.visit.state = map[string]sdui.StateDef{}
		}
		a.visit.state[decisionOpen] = sdui.StateDef{Type: "string", Default: "", Scope: sdui.ScopeKept}
		a.visit.state[allDecisions] = sdui.StateDef{Type: "bool", Default: false, Scope: sdui.ScopeKept}
	}
	short := shortDecisions(rows)
	keep := map[string]bool{}
	for _, r := range short {
		keep[r.ID] = true
	}
	lead := widestLead(rows)
	var nodes []sdui.Node
	for _, row := range rows {
		token := revisionOf(row.ID)
		base := id + decidedSuffix + "/" + token
		stop := stopDecided + row.ID
		if keep[row.ID] {
			v.stops = append(v.stops, stop)
		}
		header := func(suffix, next string, open bool) sdui.Node {
			n := sdui.List(base+suffix, []sdui.Item{row.item(open)}, "")
			if mac {
				n = n.WithKeyCursor()
				if v.at == stop {
					n = n.WithFocus(row.ID)
				}
				if lead != "" {
					n = sdui.WithLead(n, lead)
				}
			}
			return sdui.WithOn(n, sdui.OnSelect, sdui.Action{Do: sdui.DoSet, State: decisionOpen, Value: next})
		}
		closed := header("/open", token, false)
		// Papers in a hidden detail must not become page cursor stops.
		details := cardBlocks{paths: map[string]string{}}
		opened := sdui.VStack(header("/close", "", true), sdui.WithLead(details.opened(base, row, path, mac), lead))
		closed.ShowIf = sdui.Expr(decisionOpen + " != '" + token + "'")
		opened.ShowIf = sdui.Expr(decisionOpen + " == '" + token + "'")
		pair := sdui.VStack(closed, opened)
		if !keep[row.ID] {
			pair.ShowIf = allDecisions
		}
		nodes = append(nodes, pair)
	}
	if hidden := len(rows) - len(short); hidden > 0 {
		toggle := sdui.Action{Do: sdui.DoToggle, State: allDecisions}
		for _, all := range []bool{false, true} {
			label, suffix, when := "Show "+countNoun(hidden, "more decision"), moreSuffix, "!"+allDecisions
			if all {
				label, suffix, when = showLess, "/less", allDecisions
			}
			n := moreRow(id+decidedSuffix+suffix, label, all, mac, v.at, stopMoreDecided, toggle)
			n.ShowIf = sdui.Expr(when)
			nodes = append(nodes, n)
		}
		v.stops = append(v.stops, stopMoreDecided)
	}
	v.decided = len(rows)
	v.decisions = []sdui.Node{sdui.VStack(nodes...)}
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
	if kind, ref := pageOf(id); kind == kindCard || kind == kindDetails {
		base, _ := pageQuery(ref)
		return kind + ":" + base
	}
	return id
}

func (a *app) blocksAct(ctx context.Context, ev pluginsdk.UIEvent, id string, c Card, mac bool) (any, error) {
	ws := ev.WorkspaceID
	switch ev.Action {
	case actionMoreRows:
		return nil, a.showMore(id, ev, mac)
	case actionShowThread:
		_, entry, ok := strings.Cut(ev.NodeID, decidedSuffix+threadSuffix)
		if !ok {
			return nil, errCardNotFound
		}
		return a.show(ctx, ws, timelineAt(c.ID, paramAt, entry, false), mac)
	}
	return nil, errCardNotFound
}

// showMore folds or unfolds what a page shows only the start of: the files of the change, or a part of a summary.
func (a *app) showMore(id string, ev pluginsdk.UIEvent, mac bool) error {
	if ev.NodeID == id+changedSuffix {
		a.fold(ev.NodeID)
		return nil
	}
	row, err := stringValue(ev.Value)
	if err != nil {
		return err
	}
	a.fold(summaryFold(id, row, mac))
	return nil
}

// acceptDocs are the documents of the acceptance that the page of a card shows.
func (a *app) acceptDocs(ctx context.Context, ws, id string, c Card) []shownDoc {
	if kind, _ := pageOf(id); kind == kindDetails {
		return nil
	}
	r, ok := a.acceptOf(ws, c)
	if !ok {
		return nil
	}
	return a.stepDocs(ctx, ws, c, r.Step)
}

func (a *app) pickedPaper(ctx context.Context, ws, id, node, path string) {
	kind, ref := pageOf(id)
	if kind != kindCard && kind != kindDetails {
		return
	}
	base, _ := pageQuery(ref)
	c, ok := a.store.card(ws, base)
	if !ok {
		return
	}
	if kind == kindCard {
		id = cardNodes(ref)
	}
	prefix := stopPaper
	if strings.HasPrefix(node, id+filesSuffix) {
		prefix = stopFile
	}
	b, _ := a.store.board(ws, c.Board)
	v := a.blocksOf(ws, id, b, c, a.acceptDocs(ctx, ws, id, c), false, true)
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

func (a *app) stopsOf(ctx context.Context, ws, id string, b Board, c Card, q map[string][]string) cardStops {
	view := a.blocksOf(ws, id, b, c, a.acceptDocs(ctx, ws, id, c), url.Values(q).Get(queryAll) == allPlaces, true)
	out := cardStops{view: view}
	if kind, _ := pageOf(id); kind != kindDetails {
		op := a.opinionsOf(ws, id, b, c, true)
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
	s := a.stopsOf(ctx, ws, id, b, c, q)
	if kind, _ := pageOf(id); kind == kindDetails {
		s.all = openStops(s.all, anyValues(ev.State), url.Values(q).Get(queryOpen))
	}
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
	case s.at == stopMoreDecided || strings.HasPrefix(s.at, stopDecided):
		// Return on a local list goes through the same binding as a click.
		return nil, true, nil
	case strings.HasPrefix(s.at, stopPlace):
		ev.Action = actionPlaceOpen
		ev.Value, _ = json.Marshal(strings.TrimPrefix(s.at, stopPlace))
		return a.attachAct(ctx, ev, id, c, q, true)
	default:
		ev.Action = actionOpenDoc
		ev.Value, _ = json.Marshal(s.view.paths[s.at])
		err = a.openDoc(ctx, ev, c.ID, s.view.paths[s.at], true)
	}
	return nil, true, err
}

func (a *app) leaveRows(ws, page string) {
	a.moveCursor(ws, cursorPage(page), func(at string) string {
		if blockStop(at) {
			return ""
		}
		return at
	})
}
