package main

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/sdui"
	"clubmate/plugins/internal/agentsapi"
)

const (
	actionPickNeed = "pickNeed"
	actionOpenNeed = "openNeed"

	needsPickList   = pageNeeds + "/pick"
	needsOpenPrefix = pageNeeds + "/open/"
	// needsAgainPrefix goes before the id of a stuck epic.
	needsAgainPrefix = pageNeeds + "/again/"
	labelOpenEpic    = "Open epic"

	sideList    = ""
	sidePreview = "preview"

	textNoNeeds = "Nothing waits for you"
)

func (a *app) needsView(ctx context.Context, ws, id string, mac bool) sdui.Node {
	needs := a.needList(ws)
	title, icon, n := nameNeeds, iconNeeds, len(needs)
	if id == pageStuck {
		title, icon, n = wordStuck, iconStuck, len(a.stuckForMe(ws))
	}
	header := sdui.Header(title, sdui.HeaderProps{Icon: icon, Meta: a.countLine(ws, n), Large: true})
	return pageKeys(id, needsActions(a.pickedAskDoc(ws, id, mac)), sdui.VStack(header, a.needsBody(ctx, ws, id, needs, mac)))
}

// emptyPage is a page with nothing in it. A phone shows it in the middle with an icon, like each other empty page of it.
func emptyPage(text, icon string, touch bool) sdui.Node {
	if !touch {
		return sdui.Empty(text)
	}
	return sdui.EmptyState(text, sdui.EmptyProps{Icon: icon, Center: true})
}

func (a *app) countLine(ws string, cards int) string {
	if cards == 0 {
		return ""
	}
	line := countNoun(cards, "card")
	if len(a.store.boards(ws)) < 2 {
		return line
	}
	return line + " on all boards"
}

func (a *app) needsAct(ctx context.Context, ev pluginsdk.UIEvent, id string, mac bool) (any, error) {
	if isDocAction(ev.Action) {
		return a.docInNeeds(ctx, ev, mac)
	}
	switch ev.Action {
	case actionPickNeed:
		return nil, a.needsPick(ev.WorkspaceID, ev)
	case actionOpenNeed:
		return a.needsOpen(ctx, ev, mac)
	case actionClose, actionKeep:
		return nil, a.answerInNeeds(ctx, ev)
	case actionBringBack:
		return nil, a.bringBackInNeeds(ctx, ev)
	case actionTryAgain:
		return nil, a.tryEpicAgain(ctx, ev)
	case actionNoteOnly:
		return nil, nil
	}
	if ev.Action == actionKey {
		switch combo, _ := stringValue(ev.Value); combo {
		case sdui.KeyTab:
			return nil, a.needsTab(ctx, ev.WorkspaceID, id)
		}
		return nil, nil
	}
	return nil, fmt.Errorf("unknown action %q", ev.Action)
}

func (a *app) needsBody(ctx context.Context, ws, id string, needs []Need, mac bool) sdui.Node {
	rows := a.needsPageRows(ws, id, needs, mac)
	if len(rows) == 0 {
		if id == pageStuck {
			return emptyPage("No card is stuck", iconStuck, !mac)
		}
		return emptyPage(textNoNeeds, iconNeeds, !mac)
	}
	if !mac {
		return sdui.WithPickLocal(sdui.WithAction(sdui.List(pageNeeds+"/cards", rows, ""), actionOpen)).WithPhoneItems(a.needPhoneItems(ws, needs, rows))
	}
	pick := slices.Clone(rows)
	for i := range pick {
		pick[i].Activity = ""
	}
	picked := a.pickedNeed(ws, rows)
	list := sdui.WithPickLocal(sdui.WithAction(sdui.List(needsPickList, pick, ""), actionPickNeed)).WithFocus(picked)
	return sdui.Split("horizontal", sdui.Scroll(list), sdui.Scroll(a.needPreview(ctx, ws, needs, picked)))
}

func (a *app) needsPageRows(ws, id string, needs []Need, mac bool) []sdui.Item {
	var rows []sdui.Item
	switch {
	case id == pageStuck:
	case mac:
		rows = a.listedNeeds(ws, needs)
	default:
		rows = a.needRows(ws, needs, false)
	}
	stuck := slices.DeleteFunc(a.stuckRows(ws, mac), func(it sdui.Item) bool {
		return slices.ContainsFunc(rows, func(row sdui.Item) bool { return row.ID == it.ID })
	})
	if len(stuck) > 0 && id != pageStuck {
		rows = append(rows, sdui.Item{ID: "stuck", Label: wordStuck, Section: true})
	}
	return append(rows, stuck...)
}

// needPhoneItems has the same ids in the same order as rows. The phone counts the age itself, so the words leave the time out.
func (a *app) needPhoneItems(ws string, needs []Need, rows []sdui.Item) []sdui.PhoneItem {
	facts := map[string]sdui.PhoneItem{}
	for _, s := range a.stuckForMe(ws) {
		facts[a.cardTarget(ws, s.Card.ID)] = sdui.PhoneItem{Detail: a.boardLabel(ws, s.Board.Title), Since: knownTime(s.Since)}
	}
	for _, n := range needs {
		c, ok := a.store.card(ws, n.ID)
		if !ok {
			continue
		}
		by, rule := a.needWords(ws, c, n)
		it := sdui.PhoneItem{Since: knownTime(n.Since)}
		if n.Deadline != nil {
			it.Deadline, rule = &sdui.PhoneDeadline{At: *n.Deadline, By: n.DeadlineBy}, ""
		}
		it.Detail = joinRow(n.Reply, by, rule, a.boardLabel(ws, n.Label))
		facts[a.cardTarget(ws, n.ID)] = it
	}
	out := make([]sdui.PhoneItem, 0, len(rows))
	for _, row := range rows {
		it := facts[row.ID]
		it.ID, it.Label, it.Icon, it.Section = row.ID, row.Label, row.Icon, row.Section
		out = append(out, it)
	}
	return out
}

func knownTime(at time.Time) *time.Time {
	if at.IsZero() {
		return nil
	}
	return &at
}

func (a *app) needRows(ws string, needs []Need, mac bool) []sdui.Item {
	rows := make([]sdui.Item, 0, len(needs))
	for _, n := range needs {
		c, ok := a.store.card(ws, n.ID)
		if !ok {
			continue
		}
		target := a.cardTarget(ws, n.ID)
		row := sdui.Item{ID: target, Label: n.Question, Excerpt: n.Title, Strong: true, Tone: toneWarning, Activity: pageActivity(target)}
		word, icon := a.needAction(ws, c)
		row.Icon = icon
		row.Detail = joinRow(a.whoWaits(ws, c, n), a.boardLabel(ws, n.Label), a.sinceText(n.Since))
		if !mac {
			row.Badge = word
		}
		rows = append(rows, row)
	}
	return rows
}

func (a *app) stuckRows(ws string, mac bool) []sdui.Item {
	var rows []sdui.Item
	for _, s := range a.stuckForMe(ws) {
		target := a.cardTarget(ws, s.Card.ID)
		row := sdui.Item{ID: target, Label: a.stuckReason(ws, s.Board, s.Card), Excerpt: cardTitle(s.Card), Strong: true, Icon: iconStuck, Tone: toneDanger, Activity: pageActivity(target)}
		row.Detail = joinRow(a.boardLabel(ws, s.Board.Title), a.sinceText(s.Since))
		if !mac {
			row.Badge = labelOpen
		}
		rows = append(rows, row)
	}
	return rows
}

func (a *app) whoWaits(ws string, c Card, n Need) string {
	by, rule := a.needWords(ws, c, n)
	return joinRow(n.Reply, by, rule)
}

func (a *app) boardLabel(ws, title string) string {
	if len(a.store.boards(ws)) < 2 {
		return ""
	}
	return title
}

func (a *app) sinceText(at time.Time) string {
	if at.IsZero() {
		return ""
	}
	return "since " + whenText(at, a.now())
}

func (a *app) pickedNeed(ws string, rows []sdui.Item) string {
	if f := a.form(ws, pageNeeds); f.Kind == formPick && slices.ContainsFunc(rows, func(r sdui.Item) bool { return r.ID == f.Step }) {
		return f.Step
	}
	if i := slices.IndexFunc(rows, func(r sdui.Item) bool { return !r.Section }); i >= 0 {
		return rows[i].ID
	}
	return ""
}

func (a *app) pickedNeedCard(ws, id string) string {
	needs := a.needList(ws)
	picked := a.pickedNeed(ws, a.needsPageRows(ws, id, needs, true))
	i := slices.IndexFunc(needs, func(n Need) bool { return a.cardTarget(ws, n.ID) == picked })
	if i < 0 {
		return ""
	}
	return needs[i].ID
}

func (a *app) pickedAskDoc(ws, id string, mac bool) string {
	if !mac {
		return ""
	}
	c, ok := a.store.card(ws, a.pickedNeedCard(ws, id))
	if !ok {
		return ""
	}
	if _, closing := a.store.closeAsk(ws, c); closing {
		return ""
	}
	w, _, _ := a.docOnCard(ws, c)
	return w.State
}

func (a *app) needPreview(ctx context.Context, ws string, needs []Need, target string) sdui.Node {
	for _, n := range needs {
		if a.cardTarget(ws, n.ID) != target {
			continue
		}
		c, ok := a.store.card(ws, n.ID)
		if !ok {
			continue
		}
		b, _ := a.store.board(ws, c.Board)
		if r, ok := a.store.closeAsk(ws, c); ok {
			return previewNode(n.Title, joinRow(a.boardLabel(ws, n.Label), a.sinceText(n.Since)), a.closeNode(pageNeeds, c, r, false), target)
		}
		about := joinRow(a.boardLabel(ws, n.Label), a.whoWaits(ws, c, n), a.sinceText(n.Since))
		if w, _, ok := a.docOnCard(ws, c); ok {
			return previewNode(n.Title, about, docBlock(pageNeeds+"/"+c.ID, w, true, true), target)
		}
		body, text := []sdui.Node{sdui.StrongText(n.Title), sdui.MutedText(about)}, ""
		if n.Kind == agentsapi.DecideQuestion || n.Kind == agentsapi.DecideYours {
			text = strings.TrimPrefix(n.Text, onTheMac)
		} else {
			body = append(body, sdui.StrongText(n.Question))
		}
		if sub := a.substituteLine(ws, c); sub != "" {
			body = append(body, sdui.MutedText(sub))
		}
		if text = a.needText(ws, c, text); text != "" {
			body = append(body, sdui.Markdown(text))
		}
		if r, ok := a.store.waitingGate(ws, c); ok && r.Cut != nil {
			body = append(body, a.cutFacts(b, c, r).preview()...)
		} else {
			body = append(body, a.summaryNodes(ws, b, c, c.Step)...)
			if docs := a.stepDocs(ctx, ws, c, c.Step); len(docs) > 0 {
				body = append(body, docsNode(pageNeeds, docs))
			}
		}
		word, icon := a.needAction(ws, c)
		return needPreviewNode(body, target, word, icon)
	}
	if n, ok := a.answeredPreview(ws, target); ok {
		return n
	}
	for _, s := range a.stuckForMe(ws) {
		if a.cardTarget(ws, s.Card.ID) == target {
			return a.stuckPreview(ws, s, target)
		}
	}
	return sdui.Empty(textNoNeeds)
}

// needText gives the words of the open form or talk of the card in place of text.
func (a *app) needText(ws string, c Card, text string) string {
	if r, ok := a.openTalkOf(ws, c); ok {
		text = a.talkOpenLine(r)
		if note := r.talkNote(); note != "" {
			text += "\n\n" + note
		}
		return text
	}
	if q, ok := a.cardQuestion(ws, c.ID); ok && q.Form != nil && a.asksNow(ws, c) {
		return q.Form.markdown()
	}
	return text
}

func (a *app) stuckPreview(ws string, s stuckOne, target string) sdui.Node {
	// The row of the list has the short words; this pane says the whole reason once.
	reason, why := a.stuckReason(ws, s.Board, s.Card), capital(shownWhy(s.Card.Why))
	if whole := strings.Join(strings.Fields(why), " "); strings.Contains(strings.ToLower(whole), strings.ToLower(reason)) {
		reason, why = why, ""
	}
	body := []sdui.Node{
		sdui.WithLines(sdui.StrongText(cardTitle(s.Card)), wholeTitle),
		sdui.MutedText(joinRow(a.boardLabel(ws, s.Board.Title), a.sinceText(s.Since))),
		sdui.WithTone(sdui.WithLines(sdui.StrongText(reason), wholeTitle), toneDanger),
	}
	if why != "" {
		body = append(body, sdui.Markdown(why))
	}
	if s.Card.Epic != nil {
		again := sdui.WithVariant(sdui.WithAction(sdui.Button(needsAgainPrefix+s.Card.ID, labelAgain, "arrow.clockwise"), actionTryAgain), sdui.VariantPrimary)
		open := sdui.WithVariant(sdui.WithAction(sdui.Button(needsOpenPrefix+target, labelOpenEpic, "chevron.right"), actionOpenNeed), sdui.VariantSecondary)
		return needPreview(body, again, open)
	}
	return needPreviewNode(body, target, labelOpenCard, "chevron.right")
}

// preview is the list of cards in short. The approval page has the whole list.
func (f cutFacts) preview() []sdui.Node {
	out := []sdui.Node{sdui.WithLines(sdui.StrongText(f.lands()), wholeTitle)}
	if f.Cut.LandsWhy != "" {
		out = append(out, sdui.Text(f.Cut.LandsWhy))
	}
	if len(f.Cut.Cards) > 0 {
		out = append(out, sdui.MutedText(f.counts()))
	}
	return out
}

func (a *app) tryEpicAgain(ctx context.Context, ev pluginsdk.UIEvent) error {
	id, _ := strings.CutPrefix(ev.NodeID, needsAgainPrefix)
	c, ok := a.store.card(ev.WorkspaceID, id)
	if !ok {
		return pluginsdk.ErrGone
	}
	if !a.mayActOn(ctx, ev.WorkspaceID, id) {
		return pluginsdk.ErrBoardRight
	}
	return a.tryAgain(ctx, ev, c)
}

func needPreviewNode(body []sdui.Node, target, word, icon string) sdui.Node {
	open := sdui.WithVariant(sdui.WithAction(sdui.Button(needsOpenPrefix+target, word, icon), actionOpenNeed), sdui.VariantPrimary)
	return needPreview(body, open)
}

func needPreview(body []sdui.Node, buttons ...sdui.Node) sdui.Node {
	return sdui.WithInset(sdui.WithGap(sdui.VStack(append(body, spaced(buttons...))...), 10), sdui.InsetPage)
}

func (a *app) needsPick(ws string, ev pluginsdk.UIEvent) error {
	target, err := stringValue(ev.Value)
	if err != nil {
		return err
	}
	a.setForm(ws, pageNeeds, pageForm{Kind: formPick, Step: target, Side: sideList})
	return nil
}

func (a *app) needsOpen(ctx context.Context, ev pluginsdk.UIEvent, mac bool) (any, error) {
	target, ok := strings.CutPrefix(ev.NodeID, needsOpenPrefix)
	if !ok {
		return nil, nil
	}
	a.setForm(ev.WorkspaceID, pageNeeds, pageForm{})
	for _, n := range a.needList(ev.WorkspaceID) {
		if n.Talk == nil || n.Page != target {
			continue
		}
		if r, ok := a.store.request(ev.WorkspaceID, n.Waits); ok && r.discussed() {
			return a.openChat(ctx, ev, r.Discuss.Run, mac)
		}
	}
	return a.show(ctx, ev.WorkspaceID, target, mac)
}

func (a *app) needsTab(ctx context.Context, ws, id string) error {
	rows := a.needsPageRows(ws, id, a.needList(ws), true)
	if len(rows) == 0 || a.uiHost == nil {
		return nil
	}
	picked := a.pickedNeed(ws, rows)
	f := a.form(ws, pageNeeds)
	side := sidePreview
	if f.Side == sidePreview {
		side = sideList
	}
	a.setForm(ws, pageNeeds, pageForm{Kind: formPick, Step: picked, Side: side})
	return nil
}
