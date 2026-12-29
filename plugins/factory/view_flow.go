package main

import (
	"cmp"
	"context"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"clubmate/pkg/sdui"
)

const (
	rowStep   = "step:"
	rowRole   = "role:"
	rowMerge  = "merge:"
	rowChange = "change:"

	panelSuffix = "/panel"
	markBack    = "↶ "
)

type flowView struct {
	board, rules Board
	w            workflow
	items        []sdui.Item
	waits        []sdui.Node
	at           string
	inPanel      bool
}

func stepPage(board, step string) string {
	return howtoPage(board) + "?" + url.Values{queryStep: {step}}.Encode()
}

func (a *app) flowOf(ws, id string, b Board, mac bool) flowView {
	flow := flowView{board: b, rules: b}
	if b.Pending != nil {
		flow.rules = *b.Pending
		flow.waits = append(flow.waits, a.liveChangeNode(ws, b))
	}
	if n, ok := a.suggestNode(ws, id, b); ok {
		flow.waits = append(flow.waits, n)
	}
	flow.w = workflowOf(flow.rules)
	if mac && len(flow.waits) > 0 {
		flow.items = append(flow.items, sdui.Item{ID: rowChange, Label: a.voice("A change waits until you switch it on", "A change waits until %s switches it on"), Icon: iconAlert, Tone: a.alert(toneWarning), Strong: true})
	}
	cards := a.cardsStanding(ws, b)
	first := ""
	row := func(step string) {
		item, asks := a.stepRow(ws, flow, step, cards)
		if asks && first == "" {
			first = item.ID
		}
		flow.items = append(flow.items, item)
	}
	for _, step := range flow.w.Main {
		row(step)
	}
	if len(flow.w.Side) > 0 {
		flow.items = append(flow.items, sdui.Item{ID: "beside", Label: "Beside the main steps", Section: true})
		for _, step := range flow.w.Side {
			row(step)
		}
	}
	if !mac {
		return flow
	}
	stops := flow.stops()
	flow.at = a.cursor(ws, id)
	switch {
	case slices.Contains(stops, flow.at):
	case len(flow.waits) > 0 || first == "":
		flow.at = stopOr(stops, "")
	default:
		flow.at = first
	}
	if s, ok := stepOf(flow.rules, flow.step()); ok {
		flow.inPanel = slices.Contains(rowStops(a.panelRows(ws, flow, s)), a.cursor(ws, id+panelSuffix))
	}
	return flow
}

func (f flowView) stops() []string { return rowStops(f.items) }

func (f flowView) step() string { return strings.TrimPrefix(f.at, rowStep) }

func (f flowView) list(id string) sdui.Node {
	list := sdui.WithAction(sdui.List(id+"/flow", f.items, ""), actionEntry)
	if f.at != "" {
		list = list.WithFocus(f.at).WithKeyCursor()
	}
	if f.inPanel {
		list = list.WithIdleCursor()
	}
	return list
}

func rowStops(items []sdui.Item) []string {
	var out []string
	for _, it := range items {
		if !it.Section && !it.Disabled {
			out = append(out, it.ID)
		}
	}
	return out
}

func cardsAt(cards []Card, step string) []Card {
	return slices.DeleteFunc(slices.Clone(cards), func(c Card) bool { return c.Step != step })
}

func (a *app) stepRow(ws string, flow flowView, step string, cards []Card) (row sdui.Item, asks bool) {
	b := flow.rules
	s, _ := stepOf(b, step)
	names, _, empty := a.stepWho(ws, b, s)
	if n := len(s.Experts); n > 0 {
		names += keySeparator + countNoun(n, "expert")
	}
	row = flow.w.stepItem(rowStep, step)
	row.Excerpt = names
	if n := flow.w.Out[step]; n > 0 {
		row.Excerpt += keySeparator + markBack + strconv.Itoa(n)
	}
	row.ExcerptTone = "neutral"
	if empty {
		row.ExcerptTone = toneWarning
	}
	here := cardsAt(cards, step)
	asks = slices.ContainsFunc(a.wordsOf(ws, flow.board, here), func(w cardWord) bool { return w.asks })
	tag := ""
	if flow.board.Pending != nil && !hasStep(flow.board, step) {
		tag = tagNew
	} else if isFinal(s) && flow.board.Pending != nil && mergeChanged(flow.board, b) {
		tag = tagNotOn
	}
	row.Badge, row.Tone = joinRow(tag, cardNumbers(here), a.deciderChip(ws, b, s)), "neutral"
	if asks {
		row.Tone = cmp.Or(a.alert(toneWarning), "neutral")
	}
	return row, asks
}

func (a *app) deciderChip(ws string, b Board, s Step) string {
	if !isGate(s) {
		return ""
	}
	g, who := s.Gate, a.forGate(ws, b, s).whom()
	switch {
	case opensPR(b, s):
		return "Only " + who
	case g.Decider == "":
		return upperFirst(wordsNobodyApproves)
	case g.Committee != nil:
		return upperFirst(wordsExpertsVote)
	case !isHuman(g.Decider):
		return ""
	case len(g.When) > 0:
		return "Sometimes " + who
	case g.Fallback != nil:
		return upperFirst(who) + ", then " + a.shortName(ws, g.Fallback.To)
	}
	return "Only " + who
}

func (a *app) stepPanel(ws, id string, flow flowView, step string, mac bool) []sdui.Node {
	b := flow.rules
	s, ok := stepOf(b, step)
	if !ok {
		return nil
	}
	place := "Beside the main steps"
	if n := flow.w.number(step); n > 0 {
		place = routePlace{At: n, Of: len(flow.w.Main)}.long()
	}
	var out, words []sdui.Node
	if mac {
		words = append(words, sdui.MutedText(place), sdui.TitleText(flow.w.names[step]))
	}
	lines, _ := a.stepLines(ws, b, flow.w, s)
	for i, line := range lines {
		text := sdui.MutedText(line)
		if i == 0 && isGate(s) {
			text = sdui.Text(line)
		}
		words = append(words, text)
	}
	if len(words) > 0 {
		out = append(out, section(words...))
	}
	list := sdui.WithAction(sdui.List(id+panelSuffix, a.panelRows(ws, flow, s), ""), actionEntry)
	if mac {
		list = list.WithFocus(a.cursor(ws, id+panelSuffix)).WithKeyCursor()
	}
	return append(out, list)
}

func (a *app) panelRows(ws string, flow flowView, s Step) []sdui.Item {
	b := flow.rules
	_, stands := roleOf(flow.board, s.Role)
	fixed := a.watches() || !stands
	var out []sdui.Item
	head := func(id, title string) { out = append(out, sdui.Item{ID: "head:" + id, Label: title, Section: true}) }
	if cards := cardsAt(a.cardsStanding(ws, flow.board), s.ID); len(cards) > 0 {
		head("cards", "Cards here")
		for _, w := range a.wordsOf(ws, flow.board, cards) {
			out = append(out, wordRow(w, ""))
		}
	}
	if r, ok := roleOf(b, s.Role); ok {
		head("who", "Who works here")
		names, _, empty := a.stepWho(ws, b, s)
		row := sdui.Item{ID: rowRole + r.ID, Label: r.Title, Excerpt: names, ExcerptTone: "neutral", Strong: true, Disabled: fixed}
		if empty {
			row.Excerpt, row.ExcerptTone = textNobodyDoes, toneWarning
		}
		out = append(out, row)
	}
	for _, g := range flow.w.moveGroups(s.ID) {
		if g.Kind != sdui.MovesNext && g.Kind != sdui.MovesBack {
			continue
		}
		head(g.Kind, g.Title)
		for _, ref := range g.Steps {
			row := flow.w.stepItem(g.Kind+"/"+rowStep, ref.ID)
			if ref.ID == "" {
				row.ID, row.Label, row.Disabled = g.Kind+"/"+ref.Label, ref.Label, true
			}
			row.Excerpt, row.ExcerptTone = cmp.Or(ref.Note, g.Note), "neutral"
			out = append(out, row)
		}
	}
	if isFinal(s) {
		if m, ok := a.mergeAtOf(flow.board); ok {
			line, more := a.mergeSentence(ws, flow.board, m)
			head("merge", "Merge")
			out = append(out, sdui.Item{ID: rowMerge, Label: "Merge settings", Detail: strings.TrimSpace(line + " " + more), Strong: true, Disabled: a.watches()})
		}
	}
	if r, ok := roleOf(b, s.Role); ok && !a.watches() {
		if text, _ := textsLine(b, r); text != "" {
			head("texts", wordTexts)
			out = append(out, sdui.Item{ID: textsPrefix + r.ID, Label: "What the agent is told", Excerpt: text, ExcerptTone: "neutral", Strong: true, Disabled: fixed})
		}
	}
	return out
}

func (a *app) stepPageView(ws, id string, flow flowView, step string) sdui.Node {
	meta := flow.board.Title
	if n := flow.w.number(step); n > 0 {
		meta = joinRow(routePlace{At: n, Of: len(flow.w.Main)}.long(), meta)
	}
	return sdui.VStack(sdui.Header(flow.w.names[step], sdui.HeaderProps{Meta: meta, Large: true}), asideBody(a.stepPanel(ws, id, flow, step, false)...))
}

func (a *app) pickRow(ws, id, row string) {
	a.moveCursor(ws, id, func(string) string { return row })
	a.moveCursor(ws, id+panelSuffix, func(string) string { return "" })
}

func (a *app) showStep(ctx context.Context, ws string, b Board, step string, mac bool) (any, error) {
	if !mac || a.visit != nil {
		return openPage(stepPage(b.ID, step)), nil
	}
	page := howtoPage(b.ID)
	if a.form(ws, page).Kind == formPicture {
		a.setForm(ws, page, pageForm{})
	}
	a.pickRow(ws, page, rowStep+step)
	return a.show(ctx, ws, howtoPage(b.ID), mac)
}

func (a *app) openFlowRow(ctx context.Context, ws, id string, b Board, row string, mac bool) (any, error) {
	if _, step, ok := strings.Cut(row, rowStep); ok {
		if !mac {
			return openPage(stepPage(b.ID, step)), nil
		}
		a.pickRow(ws, id, rowStep+step)
		return nil, nil
	}
	if role, ok := strings.CutPrefix(row, rowRole); ok {
		return a.showRole(ctx, ws, b, role, mac)
	}
	if role, ok := strings.CutPrefix(row, textsPrefix); ok {
		if mac {
			if _, err := a.show(ctx, ws, teamPage(b.ID), mac); err != nil {
				return nil, err
			}
		}
		return a.openTexts(ctx, ws, teamPage(b.ID), b, role, mac)
	}
	switch kind, _ := pageOf(row); {
	case kind == kindCard:
		return a.show(ctx, ws, row, mac)
	case row == rowMerge && !a.watches():
		return a.openMerge(ctx, ws, id, b, mac)
	case row == rowChange:
		a.pickRow(ws, id, row)
	}
	return nil, nil
}

func (a *app) flowKey(ctx context.Context, ws, id string, b Board, combo string) (out any, handled bool, err error) {
	if !flowFree(a.form(ws, id).Kind) {
		return nil, combo == "shift+z", nil
	}
	if combo == "shift+z" {
		return nil, true, a.showPicture(ctx, ws, id)
	}
	flow, panel := a.flowOf(ws, id, b, true), id+panelSuffix
	var rows []string
	if s, ok := stepOf(flow.rules, flow.step()); ok {
		rows = rowStops(a.panelRows(ws, flow, s))
	}
	at := a.cursor(ws, panel)
	if !slices.Contains(rows, at) {
		at = ""
	}
	enter := func() {
		if len(rows) > 0 {
			a.moveCursor(ws, panel, func(string) string { return rows[0] })
		}
	}
	if down, ok := stepsDown(combo); ok {
		if at != "" {
			a.moveCursor(ws, panel, func(string) string { return nextStop(rows, at, down) })
			return nil, true, nil
		}
		a.pickRow(ws, id, nextStop(flow.stops(), flow.at, down))
		return nil, true, nil
	}
	switch combo {
	case "tab", "shift+tab":
		if at == "" {
			enter()
		} else {
			a.moveCursor(ws, panel, func(string) string { return "" })
		}
		return nil, true, nil
	case keyReturn:
		if at == "" {
			enter()
			return nil, true, nil
		}
		out, err = a.openFlowRow(ctx, ws, id, b, at, true)
		return out, true, err
	case "esc":
		switch {
		case a.form(ws, id).Kind != "":
			return nil, false, nil
		case at != "":
			a.moveCursor(ws, panel, func(string) string { return "" })
			return nil, true, nil
		case a.cursor(ws, id) != "":
			a.pickRow(ws, id, "")
			return nil, true, nil
		}
	}
	return nil, false, nil
}

func flowFree(form string) bool { return form == "" || form == formResult }

func (a *app) showPicture(ctx context.Context, ws, id string) error {
	a.setForm(ws, id, pageForm{Kind: formPicture})
	return a.focusKeys(ctx, ws, id)
}
